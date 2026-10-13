package daemon

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestIngressDiscoveryRouting(t *testing.T) {
	d := &Daemon{
		token: "test-ingress-secret",
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		servers: map[CallerClass]*mcp.Server{
			CallerLocalMCP: mcp.NewServer(&mcp.Implementation{Name: "local-discovery-test", Version: "test"}, nil),
			CallerRemoteAI: mcp.NewServer(&mcp.Implementation{Name: "remote-discovery-test", Version: "test"}, nil),
		},
	}
	handler := d.ingressHandler()
	request := func(method, path, authorization, accept, body string, peer *hostipc.PeerCred, host string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		r.Host = host
		if peer != nil {
			r = r.WithContext(context.WithValue(r.Context(), connCredKey{}, *peer))
		}
		if authorization != "" {
			r.Header.Set("Authorization", authorization)
		}
		r.Header.Set("Accept", accept)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	peer := hostipc.PeerCred{UID: uint32(os.Getuid())}
	paths := []string{
		"/.well-known/oauth-protected-resource/mcp",
		"/.well-known/oauth-protected-resource",
		"/.well-known/oauth-authorization-server",
		"/.well-known/oauth-authorization-server/mcp",
		"/.well-known/openid-configuration",
		"/mcp/.well-known/openid-configuration",
		"/",
		"/mcp/",
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			// Tunnel supplies a discovery bearer; same-UID local discovery
			// without a bearer retains the existing local_mcp identity rules.
			for _, authorization := range []string{"", "Bearer " + d.token} {
				w := request(http.MethodGet, path, authorization, "application/json", "", &peer, "localhost")
				if w.Code != http.StatusNotFound {
					t.Fatalf("discovery status = %d, want 404", w.Code)
				}
				if w.Header().Get("WWW-Authenticate") != "" || strings.Contains(w.Body.String(), "issuer") {
					t.Fatal("no-OAuth daemon advertised OAuth discovery")
				}
			}
			// An MCP payload on a discovery path must not reach the MCP server.
			w := request(http.MethodPost, path, "Bearer "+d.token, "application/json, text/event-stream", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"test"}}}`, &peer, "localhost")
			if w.Code != http.StatusNotFound {
				t.Fatalf("discovery POST status = %d, want 404", w.Code)
			}
			for _, tc := range []struct {
				name          string
				authorization string
				peer          *hostipc.PeerCred
				host          string
				status        int
			}{
				{"wrong bearer", "Bearer wrong", &peer, "localhost", http.StatusUnauthorized},
				{"missing peer", "Bearer " + d.token, nil, "localhost", http.StatusUnauthorized},
				{"wrong uid", "Bearer " + d.token, &hostipc.PeerCred{UID: peer.UID + 1}, "localhost", http.StatusUnauthorized},
				{"invalid host", "Bearer " + d.token, &peer, "untrusted.example", http.StatusForbidden},
			} {
				t.Run(tc.name, func(t *testing.T) {
					w := request(http.MethodGet, path, tc.authorization, "application/json", "", tc.peer, tc.host)
					if w.Code != tc.status {
						t.Fatalf("status = %d, want %d", w.Code, tc.status)
					}
				})
			}
		})
	}
	for _, tc := range []struct {
		name          string
		authorization string
	}{
		{"local-discovery-test", ""},
		{"remote-discovery-test", "Bearer " + d.token},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(http.MethodPost, "/mcp", tc.authorization, "application/json, text/event-stream", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"test"}}}`, &peer, "localhost")
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.name) {
				t.Fatalf("MCP initialize status = %d, body = %s", w.Code, w.Body.String())
			}
		})
	}
}
