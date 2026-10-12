package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
)

const matchedComposerPrompt = "Exercise the isolated fixture's CodeBridge tool discovery and health without production writes. "

type directObservation struct {
	ID      string `json:"observation_id"`
	Title   string `json:"title"`
	Text    string `json:"text_excerpt"`
	Targets []struct {
		Ref     string   `json:"ref"`
		Role    string   `json:"role"`
		Name    string   `json:"name"`
		Enabled bool     `json:"enabled"`
		Visible bool     `json:"visible"`
		Allowed []string `json:"allowed_actions"`
	} `json:"targets"`
}

type directBenchmarkCaller struct {
	call          func(string, map[string]any) (daemon.MCPProbeResult, error)
	browser, page string
	measurement   *benchmarkExecution
	deadline      time.Time
}

func (c *directBenchmarkCaller) invoke(tool string, args map[string]any) (json.RawMessage, error) {
	if !c.deadline.IsZero() && !time.Now().Before(c.deadline) {
		return nil, fmt.Errorf("direct objective execution deadline reached")
	}
	args["session_id"], args["browser_session_id"] = "ses_smoke", c.browser
	c.measurement.BrowserCalls++
	if tool == "browser_observe" {
		c.measurement.ObserveCalls++
	}
	result, err := c.call(tool, args)
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, fmt.Errorf("direct %s refused: %s", tool, result.Structured)
	}
	return result.Structured, nil
}

func (c *directBenchmarkCaller) observe() (directObservation, error) {
	var observation directObservation
	raw, err := c.invoke("browser_observe", map[string]any{"page_id": c.page})
	if err != nil {
		return observation, err
	}
	if err := json.Unmarshal(raw, &observation); err != nil {
		return observation, err
	}
	if observation.ID == "" {
		return observation, fmt.Errorf("direct caller received no observation")
	}
	return observation, nil
}

// Every scripted choice consumes a new shipped observation. No selectors,
// coordinates, evaluation, unobserved targets, or effect retries are available.
func (c *directBenchmarkCaller) action(kind, name, text, waitText string) error {
	observation, err := c.observe()
	if err != nil {
		return err
	}
	ref := ""
	for _, target := range observation.Targets {
		if target.Name != name || !target.Enabled || !target.Visible {
			continue
		}
		eligible := false
		for _, allowed := range target.Allowed {
			if allowed == kind {
				eligible = true
			}
		}
		if !eligible {
			continue
		}
		if ref != "" {
			return fmt.Errorf("direct caller ambiguous observed target %q", name)
		}
		ref = target.Ref
	}
	if ref == "" {
		return fmt.Errorf("direct caller missing eligible observed target %q", name)
	}
	action := map[string]any{"kind": kind, "ref": ref}
	if kind == "fill" {
		action["text"] = text
	}
	args := map[string]any{"page_id": c.page, "observation_id": observation.ID, "actions": []any{action}}
	if waitText != "" {
		args["wait"] = map[string]any{"kind": "text_present", "text": waitText}
	}
	raw, err := c.invoke("browser_act", args)
	if err != nil {
		return err
	}
	var result struct {
		Actions []struct {
			Status string `json:"status"`
		} `json:"actions"`
	}
	if json.Unmarshal(raw, &result) != nil || len(result.Actions) != 1 || result.Actions[0].Status != "completed" {
		return fmt.Errorf("direct caller action %q did not complete: %s", name, raw)
	}
	return nil
}

func (c *directBenchmarkCaller) verify(text string) error {
	observation, err := c.observe()
	if err != nil {
		return err
	}
	if !strings.Contains(observation.Title+"\n"+observation.Text, text) {
		return fmt.Errorf("direct caller missing business confirmation %q", text)
	}
	return nil
}

// This is a fresh WITHOUT-delegate scripted caller arm, not a model arm and not
// a reconstruction of historical Main-Agent reasoning/TTFT. Its finite workflow
// follows the same frozen target-cited A20 interactions and independent oracles.
func benchmarkDirect(call func(string, map[string]any) (daemon.MCPProbeResult, error), browser, objective string, timeout int) (measurement benchmarkExecution, err error) {
	measurement.Objective = objective
	began := time.Now()
	defer func() {
		measurement.WallSeconds = time.Since(began).Seconds()
		if err == nil {
			measurement.Status = "completed"
		} else {
			measurement.Status = "failed"
		}
	}()
	caller := &directBenchmarkCaller{call: call, browser: browser, measurement: &measurement, deadline: began.Add(time.Duration(timeout) * time.Second)}
	raw, err := caller.invoke("browser_status", map[string]any{})
	if err != nil {
		return measurement, err
	}
	var status struct {
		Pages []string `json:"page_ids"`
	}
	if json.Unmarshal(raw, &status) != nil || len(status.Pages) != 1 {
		return measurement, fmt.Errorf("direct baseline requires exactly one owned page")
	}
	caller.page = status.Pages[0]
	click := func(name string) error { return caller.action("click", name, "", "") }
	fill := func(name, text string) error { return caller.action("fill", name, text, "") }
	submit := func(name, confirmation string) error { return caller.action("click", name, "", confirmation) }
	sequence := func(actions ...func() error) error {
		for _, action := range actions {
			if err := action(); err != nil {
				return err
			}
		}
		return nil
	}
	switch objective {
	case "O1", "O3":
		observation, observeErr := caller.observe()
		if observeErr != nil {
			return measurement, observeErr
		}
		if !strings.Contains(observation.Title+observation.Text, "Human login required") {
			return measurement, fmt.Errorf("direct baseline did not reach logged-out boundary")
		}
		for _, target := range observation.Targets {
			if strings.Contains(target.Name, "Create custom MCP server") {
				return measurement, fmt.Errorf("unexpected developer creation entry at logged-out boundary")
			}
		}
	case "O5":
		err = sequence(func() error { return fill("Tunnel name", "A20 matched") }, func() error { return fill("Description", "Matched tunnel") }, func() error { return click("Workspace") }, func() error { return fill("Search workspace", "fixture") }, func() error { return click("Use exact workspace ID") }, func() error { return click("Dismiss creation notice") }, func() error { return submit("Create tunnel", "Tunnel created") }, func() error { return caller.verify("Tunnel created") })
	case "O7":
		for attempt := range 2 {
			err = sequence(func() error { return click("Dismiss notice") }, func() error { return click("Configure workspace association") }, func() error { return click("Associated workspace") }, func() error { return fill("Search associated workspace", "fixture") }, func() error { return click("Use exact associated ID") }, func() error { return submit("Save changes", "Tunnel details") })
			if err != nil {
				break
			}
			observation, observeErr := caller.observe()
			if observeErr != nil {
				err = observeErr
				break
			}
			persisted := strings.Contains(observation.Text, "Associated workspace: fixture-workspace")
			if attempt == 0 {
				if persisted {
					err = fmt.Errorf("fixture lost required first-save nonpersistence")
					break
				}
				if !strings.Contains(observation.Text, "Associated workspace: null") {
					err = fmt.Errorf("first-save result ambiguous")
					break
				}
				err = submit("Edit again", "Edit tunnel")
				if err != nil {
					break
				}
			} else if !persisted {
				err = fmt.Errorf("association still missing after recovery")
			}
		}
	case "O8":
		err = sequence(func() error { return click("Create new secret key") }, func() error { return fill("Key label", "A20 runtime") }, func() error { return click("Project") }, func() error { return click("Fixture project") }, func() error { return click("Expiration") }, func() error { return click("Never") }, func() error { return click("Runtime permission") }, func() error { return submit("Create secret key", "Save your key") }, func() error { return click("Done") }, func() error { return caller.verify("Runtime key configured") })
	case "O11c":
		err = sequence(func() error { return click("Add") }, func() error { return submit("Create custom MCP server", "Create custom MCP server") }, func() error { return fill("Server name", "A20 MCP") }, func() error { return click("Connection") }, func() error { return click("Tunnel") }, func() error { return click("Select tunnel") }, func() error { return click("A20 matched") }, func() error { return click("Authentication") }, func() error { return click("No authentication") }, func() error { return click("Trust this fixture server") }, func() error { return submit("Create server", "Installed: A20 MCP") }, func() error { return caller.verify("Connected") })
	case "O11b":
		err = sequence(func() error { return fill("Message", strings.Repeat(matchedComposerPrompt, 5)) }, func() error { return submit("Send message", "CodeBridge tools discovered") }, func() error { return caller.verify("health: daemon ok.") })
	default:
		err = fmt.Errorf("unsupported matched objective %s", objective)
	}
	return measurement, err
}
