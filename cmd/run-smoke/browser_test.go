package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/edynasty/codebridge/internal/runtime"
)

func TestMatchedOracleCannotBeForgedByNavigation(t *testing.T) {
	fixture := newA20MatchedFixture()
	defer fixture.close()
	for _, path := range []string{"/checkpoint?name=tunnel_created", "/associate"} {
		request := httptest.NewRequest(http.MethodGet, fixture.platform.URL+path, nil)
		request.AddCookie(&http.Cookie{Name: "a20_platform", Value: "signed-in"})
		response := httptest.NewRecorder()
		fixture.serve(response, request)
		if response.Code != http.StatusMethodNotAllowed {
			t.Fatalf("oracle GET %s accepted: %d", path, response.Code)
		}
	}
	if fixture.checkpoints["tunnel_created"] || fixture.checkpoints["workspace_saved"] || fixture.associationSaves != 0 {
		t.Fatal("navigation forged business completion")
	}
}

func TestMatchedAssociationRetainsAcknowledgedNonPersistence(t *testing.T) {
	fixture := newA20MatchedFixture()
	defer fixture.close()
	for attempt := 1; attempt <= 2; attempt++ {
		request := httptest.NewRequest(http.MethodPost, fixture.platform.URL+"/associate", nil)
		request.AddCookie(&http.Cookie{Name: "a20_platform", Value: "signed-in"})
		response := httptest.NewRecorder()
		fixture.serve(response, request)
		want := attempt == 2
		if response.Code != http.StatusOK || fixture.checkpoints["workspace_saved"] != want {
			t.Fatalf("attempt %d lost A20 persistence recovery dependency: %d %s", attempt, response.Code, response.Body.String())
		}
	}
}

func TestBrowserCallbackAccountingExcludesNativeLifecycleDuplicates(t *testing.T) {
	events := []runtime.Event{
		{Kind: "run.provider_event", TurnRef: "native-call-1", Payload: `{"kind":"tool_call","tool":"browser_act"}`},
		{Kind: "run.provider_event", TurnRef: "native-call-1", Payload: `{"kind":"tool_call","tool":"browser_act"}`},
		{Kind: "run.provider_event", Payload: `{"kind":"tool_call","tool":"browser_act"}`},
		{Kind: "run.provider_event", Payload: `{"kind":"tool_result","tool":"browser_act"}`},
		// A second actual admission must count even for the same operation.
		{Kind: "run.provider_event", Payload: `{"kind":"tool_call","tool":"browser_act"}`},
		{Kind: "run.provider_event", TurnRef: "native-call-2", Payload: `{"kind":"tool_call","tool":"browser_observe"}`},
		{Kind: "run.provider_event", Payload: `{"kind":"tool_call","tool":"browser_observe"}`},
	}
	counts := map[string]int{}
	for _, event := range events {
		if tool := browserCallbackTool(event); tool != "" {
			counts[tool]++
		}
	}
	if counts["browser_act"] != 2 || counts["browser_observe"] != 1 || len(counts) != 2 {
		t.Fatalf("native lifecycle events changed admitted-operation accounting: %+v", counts)
	}
}
