package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/edynasty/codebridge/internal/agentprovider"
)

func TestNativeAcceptanceMetricsMissingNeverMeansZero(t *testing.T) {
	dir := t.TempDir()
	if metrics, err := readBrowserMetrics(dir, "run_owned", "local/fixture", "off"); err == nil || metrics != nil {
		t.Fatal("missing evidence was reported as measured zero")
	}
	callbacks := map[string]any{}
	for _, name := range agentprovider.BrowserTools() {
		callbacks[name] = map[string]int{"attempted": 0, "completed": 0, "refused": 0, "failed": 0}
	}
	payload := map[string]any{"requestedModel": "local/fixture", "thinking": "off", "requests": 0, "decisionRounds": 0, "browserCalls": 0, "repeatedCallbackRequests": 0, "repeatedExactActions": 0, "toolNames": agentprovider.BrowserTools(), "returnedModels": []string{}, "wireBoundaryFailed": false, "callbacks": callbacks}
	path := filepath.Join(dir, "run_owned.json")
	write := func() {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	metrics, err := readBrowserMetrics(dir, "run_owned", "local/fixture", "off")
	if err != nil || metrics == nil || metrics.DecisionRounds == nil || *metrics.DecisionRounds != 0 {
		t.Fatal("measured no-decision snapshot was confused with missing evidence")
	}
	delete(payload, "decisionRounds")
	write()
	if metrics, err := readBrowserMetrics(dir, "run_owned", "local/fixture", "off"); err == nil || metrics != nil {
		t.Fatal("partial/older evidence silently fabricated zero decision rounds")
	}
	payload["decisionRounds"] = 0
	payload["requestedModel"] = "local/other"
	write()
	if metrics, err := readBrowserMetrics(dir, "run_owned", "local/fixture", "off"); err == nil || metrics != nil {
		t.Fatal("another model's measurement was attributed to selected model")
	}
}
