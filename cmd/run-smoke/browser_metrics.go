package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edynasty/codebridge/internal/agentprovider"
)

// Acceptance-only counters. No native content, arguments or fingerprints are
// retained. Pointer counters distinguish absent instrumentation from zero.
type nativeBrowserMetrics struct {
	RequestedModel           string   `json:"requestedModel"`
	Thinking                 string   `json:"thinking"`
	Requests                 *int     `json:"requests"`
	DecisionRounds           *int     `json:"decisionRounds"`
	BrowserCalls             *int     `json:"browserCalls"`
	RepeatedCallbackRequests *int     `json:"repeatedCallbackRequests"`
	RepeatedExactActions     *int     `json:"repeatedExactActions"`
	ToolNames                []string `json:"toolNames"`
	ReturnedModels           []string `json:"returnedModels"`
	WireBoundaryFailed       *bool    `json:"wireBoundaryFailed"`
	Callbacks                map[string]struct {
		Attempted int `json:"attempted"`
		Completed int `json:"completed"`
		Refused   int `json:"refused"`
		Failed    int `json:"failed"`
	} `json:"callbacks"`
}

func readBrowserMetrics(dir, runID, model, thinking string) (*nativeBrowserMetrics, error) {
	if dir == "" {
		return nil, nil // Unsupported provider/scripted baseline, not zero turns.
	}
	if runID == "" || filepath.Base(runID) != runID || strings.ContainsAny(runID, "/\\") {
		return nil, errors.New("native metrics have no safe owned Run identity")
	}
	file, err := os.Open(filepath.Join(dir, runID+".json"))
	if err != nil {
		return nil, errors.New("native acceptance metrics unavailable")
	}
	defer file.Close()
	const limit = 128 << 10
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(raw) > limit {
		return nil, errors.New("native acceptance metrics exceed bounded read")
	}
	var metrics nativeBrowserMetrics
	if json.Unmarshal(raw, &metrics) != nil || metrics.RequestedModel != model || metrics.Thinking != thinking || metrics.WireBoundaryFailed == nil {
		return nil, errors.New("native acceptance metrics identity or schema mismatch")
	}
	for _, value := range []*int{metrics.Requests, metrics.DecisionRounds, metrics.BrowserCalls, metrics.RepeatedCallbackRequests, metrics.RepeatedExactActions} {
		if value == nil || *value < 0 {
			return nil, errors.New("native acceptance counter is absent or invalid")
		}
	}
	allowed := agentprovider.BrowserTools()
	if len(metrics.ToolNames) != len(allowed) || len(metrics.Callbacks) != len(allowed) {
		return nil, errors.New("native metrics registry is not six callbacks")
	}
	seen := make(map[string]bool, len(allowed))
	for _, name := range metrics.ToolNames {
		known := false
		for _, approved := range allowed {
			if name == approved {
				known = true
				break
			}
		}
		if !known || seen[name] {
			return nil, errors.New("native metrics registry widened or duplicated")
		}
		seen[name] = true
		counts, ok := metrics.Callbacks[name]
		if !ok || counts.Attempted < 0 || counts.Completed < 0 || counts.Refused < 0 || counts.Failed < 0 || counts.Refused > counts.Completed || counts.Completed+counts.Failed > counts.Attempted {
			return nil, errors.New("native callback accounting is inconsistent")
		}
	}
	return &metrics, nil
}
