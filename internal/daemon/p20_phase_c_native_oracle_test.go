package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/agentprovider"
	"github.com/edynasty/codebridge/internal/runtime"
)

// This oracle reads only the isolated fixture's live native RPC events.
// It observes the actual model-facing results; it never executes or replays them.
type p20NativeToolOracle struct {
	Calls, Results map[string]int
	CommitVisible  bool
	OperationID    string
	buttonRefs     map[string]bool
	started        map[string]string
	marker         string
}

func newP20NativeToolOracle() *p20NativeToolOracle {
	return &p20NativeToolOracle{Calls: map[string]int{}, Results: map[string]int{}, buttonRefs: map[string]bool{}, started: map[string]string{}}
}

func (o *p20NativeToolOracle) record(raw []byte, browserID string) error {
	var event struct {
		Type       string          `json:"type"`
		ToolCallID string          `json:"toolCallId"`
		ToolName   string          `json:"toolName"`
		Args       json.RawMessage `json:"args"`
		IsError    bool            `json:"isError"`
		Result     struct {
			IsError bool `json:"isError"`
			Details struct {
				IsError bool `json:"isError"`
			} `json:"details"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &event) != nil {
		return errors.New("invalid isolated native event")
	}
	if event.Type != "tool_execution_start" && event.Type != "tool_execution_end" {
		return nil
	}
	if event.ToolCallID == "" || (event.ToolName != "browser_status" && event.ToolName != "browser_observe" && event.ToolName != "browser_act") {
		return errors.New("unexpected native operation")
	}
	if event.Type == "tool_execution_start" {
		if o.started[event.ToolCallID] != "" {
			return errors.New("duplicate native call identity")
		}
		if event.ToolName == "browser_act" {
			var input browserActInput
			if json.Unmarshal(event.Args, &input) != nil || len(input.Actions) != 1 || input.Actions[0].Kind != "click" || !o.buttonRefs[input.Actions[0].Ref] {
				return errors.New("native action is not the single observed commit click")
			}
		}
		o.started[event.ToolCallID] = event.ToolName
		o.Calls[event.ToolName]++
		return nil
	}
	if o.started[event.ToolCallID] != event.ToolName || event.IsError || event.Result.IsError || event.Result.Details.IsError {
		return errors.New("native callback failed or is unpaired")
	}
	delete(o.started, event.ToolCallID)
	o.Results[event.ToolName]++
	if event.ToolName == "browser_status" {
		return nil
	}
	if len(event.Result.Content) != 1 || event.Result.Content[0].Type != "text" {
		return errors.New("native observation envelope unavailable")
	}
	var observation *observationOutput
	if event.ToolName == "browser_act" {
		var result browserResultOutput
		if json.Unmarshal([]byte(event.Result.Content[0].Text), &result) != nil || result.BrowserSessionID != browserID || result.Error != nil || result.OperationID == "" || len(result.Actions) != 1 || result.Actions[0].Index != 0 || result.Actions[0].Status != "completed" || o.OperationID != "" {
			return errors.New("native action did not complete exactly once")
		}
		o.OperationID, observation = result.OperationID, result.Observation
	} else {
		observation = &observationOutput{}
		if json.Unmarshal([]byte(event.Result.Content[0].Text), observation) != nil {
			return errors.New("native observation is malformed")
		}
	}
	if observation == nil {
		return nil // A transition may require a subsequent explicit observation.
	}
	if observation.BrowserSessionID != browserID || observation.ObservationID == "" {
		return errors.New("native observation has the wrong browser binding")
	}
	for _, target := range observation.Targets {
		if target.Name == "Commit task" {
			o.buttonRefs[target.Ref] = true
		}
	}
	if o.OperationID != "" && p20NativeMarkerPresent(observation) && (o.marker == "" || strings.Contains(observation.Title, o.marker)) {
		o.CommitVisible = true
	}
	return nil
}

type p20NativeCallbackCounts struct {
	Attempted, Completed, Refused, Failed int
}

func p20NativeCallbacksReconciled(calls, results map[string]int, native *p20NativeToolOracle, measured map[string]p20NativeCallbackCounts) bool {
	if len(measured) != len(agentprovider.BrowserTools()) {
		return false
	}
	for _, tool := range agentprovider.BrowserTools() {
		outcome, ok := measured[tool]
		if !ok || outcome.Attempted != calls[tool] || outcome.Completed != calls[tool] || outcome.Refused != 0 || outcome.Failed != 0 || results[tool] != calls[tool] || native.Calls[tool] != calls[tool] || native.Results[tool] != calls[tool] {
			return false
		}
		if tool != "browser_status" && tool != "browser_observe" && tool != "browser_act" && outcome.Attempted != 0 {
			return false
		}
	}
	return true
}

// Observation is confined to this isolated test. Events pass unchanged to the
// real RunManager, whose production raw-metadata retention stays untouched.
type p20NativeEventObserver struct {
	agentport.Provider
	mu        sync.Mutex
	browserID string
	marker    string
	runs      map[string]*p20NativeToolOracle
	failures  map[string]error
}

type p20NativeObservedExecution struct {
	agentport.Execution
	events    chan agentport.Event
	forwarded chan struct{}
	stop      chan struct{}
	stopOnce  sync.Once
}

func (e *p20NativeObservedExecution) Events() <-chan agentport.Event { return e.events }

func (e *p20NativeObservedExecution) Wait() (agentport.Outcome, error) {
	outcome, err := e.Execution.Wait()
	<-e.forwarded
	return outcome, err
}

func (e *p20NativeObservedExecution) Cancel() error {
	e.stopOnce.Do(func() { close(e.stop) })
	return e.Execution.Cancel()
}

func (p *p20NativeEventObserver) Start(ctx context.Context, spec agentport.StartSpec) (agentport.Execution, error) {
	execution, err := p.Provider.Start(ctx, spec)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.runs[spec.RunID] = newP20NativeToolOracle()
	p.runs[spec.RunID].marker = p.marker
	p.mu.Unlock()
	observed := &p20NativeObservedExecution{Execution: execution, events: make(chan agentport.Event), forwarded: make(chan struct{}), stop: make(chan struct{})}
	go func() {
		defer close(observed.forwarded)
		defer close(observed.events)
		for event := range execution.Events() {
			if len(event.Raw) != 0 {
				p.mu.Lock()
				if p.failures[spec.RunID] == nil {
					p.failures[spec.RunID] = p.runs[spec.RunID].record(event.Raw, p.browserID)
				}
				p.mu.Unlock()
			}
			select {
			case observed.events <- event:
			case <-observed.stop:
			case <-ctx.Done():
			}
		}
	}()
	return observed, nil
}

func (p *p20NativeEventObserver) snapshot(runID string) (*p20NativeToolOracle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.runs[runID], p.failures[runID]
}

func p20NativeJournal(store *runtime.Store, stream string, after int64) ([]runtime.Event, error) {
	var out []runtime.Event
	cursor := after
	for {
		page, err := store.EventsForStream(stream, cursor, 512)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			return out, nil
		}
		if len(out)+len(page) > 16384 {
			return nil, errors.New("native qualification journal exceeds bound")
		}
		for _, event := range page {
			if event.Seq <= cursor || event.Stream != stream {
				return nil, errors.New("native qualification journal cursor mismatch")
			}
			cursor = event.Seq
			out = append(out, event)
		}
	}
}
