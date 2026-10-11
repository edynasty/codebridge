package main

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHostSecurityOnlyHasNoPeerAuthority(t *testing.T) {
	b := &broker{sessions: map[string]*session{}, ttl: time.Minute, renderOnly: true}
	defer b.closeAll()
	server := mcp.NewServer(&mcp.Implementation{Name: "host-security-test", Version: "test"}, nil)
	b.register(server)
	host := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer host.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "host-security-consumer", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: host.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "phase2_peer_probe" {
		t.Fatal("render-only authority surface incorrect")
	}
	for range 2 {
		r, e := session.CallTool(ctx, &mcp.CallToolParams{Name: "phase2_peer_probe", Arguments: map[string]any{}})
		if e != nil || r.IsError {
			t.Fatal("render bootstrap rejected")
		}
		data, ok := r.StructuredContent.(map[string]any)
		if !ok || len(data) != 0 || len(b.sessions) != 0 {
			t.Fatal("render bootstrap issued session/output state")
		}
		for _, key := range []string{"peer_capability", "peer_ice", "peer_answer"} {
			if _, exists := r.Meta[key]; exists {
				t.Fatal("render bootstrap issued peer authority")
			}
		}
	}
	for _, name := range []string{"phase2_peer_exchange", "phase2_peer_status", "phase2_peer_close"} {
		r, e := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		if e == nil && (r == nil || !r.IsError) {
			t.Fatal("peer operation admitted in render-only mode")
		}
	}
}
