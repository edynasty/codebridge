package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pion/webrtc/v4"
)

// These consumers exercise the registered MCP tools, not an authorization mock.
// Supplied Widget metadata is server-side isolation evidence, not proof that
// ChatGPT supplies or attests the field. No installed daemon or STUN/TURN is used.
type isolationConsumer struct {
	t       *testing.T
	ctx     context.Context
	b       *broker
	clients [2]*mcp.ClientSession
}

func newIsolationConsumer(t *testing.T) *isolationConsumer {
	t.Helper()
	b := &broker{sessions: map[string]*session{}, ttl: time.Minute}
	server := mcp.NewServer(&mcp.Implementation{Name: "isolation-peer", Version: "test"}, nil)
	b.register(server)
	host := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	c := &isolationConsumer{t: t, ctx: ctx, b: b}
	t.Cleanup(func() {
		for _, client := range c.clients {
			if client != nil {
				_ = client.Close()
			}
		}
		b.closeAll()
		host.Close()
		cancel()
	})
	for i := range c.clients {
		client := mcp.NewClient(&mcp.Implementation{Name: "isolation-consumer", Version: "test"}, nil)
		var err error
		c.clients[i], err = client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: host.URL}, nil)
		if err != nil {
			t.Fatal("isolated MCP connection failed")
		}
	}
	return c
}

func (c *isolationConsumer) call(client int, name string, args any, host string) (*mcp.CallToolResult, error) {
	params := &mcp.CallToolParams{Name: name, Arguments: args}
	if host != "" {
		params.Meta = mcp.Meta{"openai/widgetSessionId": host}
	}
	return c.clients[client].CallTool(c.ctx, params)
}

func (c *isolationConsumer) expect(client int, name string, in input, host string, accepted bool) *mcp.CallToolResult {
	c.t.Helper()
	r, err := c.call(client, name, in, host)
	if err != nil || r == nil {
		c.t.Fatal("isolated MCP call failed at transport level")
	}
	if r.IsError == accepted {
		c.t.Fatalf("%s acceptance mismatch (expected accepted=%t)", name, accepted)
	}
	return r
}

func (c *isolationConsumer) bootstrap(host string) input {
	c.t.Helper()
	r, err := c.call(0, "phase2_peer_probe", map[string]any{}, host)
	if err != nil || r == nil || r.IsError {
		c.t.Fatal("isolated bootstrap rejected")
	}
	data, ok := r.StructuredContent.(map[string]any)
	if !ok {
		c.t.Fatal("bootstrap content unavailable")
	}
	id, idOK := data["probe_id"].(string)
	capability, capOK := r.Meta["peer_capability"].(string)
	if !idOK || !capOK || id == "" || capability == "" {
		c.t.Fatal("isolated bootstrap authority unavailable")
	}
	return input{ID: id, Capability: capability, Nonce: "synthetic-widget-nonce-a"}
}

// Create a genuine Pion data-channel offer without gathering or dialing any
// candidate. Only the isolated responder gathers; no remote address is offered.
func isolationOffer(t *testing.T) string {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal("isolated offer peer creation failed")
	}
	defer pc.Close()
	if _, err = pc.CreateDataChannel("independent-peer", nil); err != nil {
		t.Fatal("isolated offer channel creation failed")
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal("isolated offer creation failed")
	}
	return offer.SDP
}

// Minimal failing-before scenario: bootstrap without a host ID; exchange with
// host-a; a second MCP consumer reuses that probe/capability/nonce with host-b.
// Before first-use host fencing its status and close calls both succeeded.
func TestMCPFirstExchangeHostFence(t *testing.T) {
	for _, test := range []struct {
		name string
		host string
		tool string
	}{
		{"changed-host-status", "host-b", "phase2_peer_status"},
		{"missing-host-status", "", "phase2_peer_status"},
		{"changed-host-close", "host-b", "phase2_peer_close"},
		{"missing-host-close", "", "phase2_peer_close"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := newIsolationConsumer(t)
			in := c.bootstrap("")
			in.SDP = isolationOffer(t)
			c.expect(0, "phase2_peer_exchange", in, "host-a", true)
			in.SDP = ""
			c.expect(1, test.tool, in, test.host, false)
			c.expect(0, "phase2_peer_status", in, "host-a", true)
			c.expect(0, "phase2_peer_close", in, "host-a", true)
			c.expect(0, "phase2_peer_status", in, "host-a", false)
		})
	}
}

func TestMCPRejectedAuthorityDoesNotPoisonSession(t *testing.T) {
	c := newIsolationConsumer(t)
	in := c.bootstrap("")
	other := c.bootstrap("")
	in.SDP = isolationOffer(t)
	badCapability, badProbe, badNonce, crossCapability, crossProbe, longNonce, noOffer := in, in, in, in, in, in, in
	badCapability.Capability = "synthetic-invalid-capability"
	badProbe.ID = "synthetic-unknown-probe"
	badNonce.Nonce = "short"
	crossCapability.Capability = other.Capability
	crossProbe.ID = other.ID
	longNonce.Nonce = string(make([]byte, 129))
	noOffer.SDP = ""
	for _, bad := range []input{badCapability, badProbe, badNonce, crossCapability, crossProbe, longNonce, noOffer} {
		c.expect(1, "phase2_peer_exchange", bad, "host-b", false)
	}
	// Status/close must not bind an otherwise valid unbound probe.
	c.expect(1, "phase2_peer_status", in, "host-b", false)
	c.expect(1, "phase2_peer_close", in, "host-b", false)
	c.expect(0, "phase2_peer_exchange", in, "host-a", true)
	in.SDP = ""
	wrongNonce := in
	wrongNonce.Nonce = "synthetic-widget-nonce-b"
	for _, bad := range []input{badCapability, badProbe, crossCapability, crossProbe, wrongNonce} {
		for _, name := range []string{"phase2_peer_status", "phase2_peer_close"} {
			c.expect(1, name, bad, "host-a", false)
			c.expect(0, "phase2_peer_status", in, "host-a", true)
		}
	}
	// Replay must neither rebind the host nor consume the legitimate close.
	in.SDP = isolationOffer(t)
	c.expect(1, "phase2_peer_exchange", in, "host-b", false)
	c.expect(0, "phase2_peer_exchange", in, "host-a", false)
	in.SDP = ""
	c.expect(0, "phase2_peer_status", in, "host-a", true)
	c.expect(0, "phase2_peer_close", in, "host-a", true)
}

func TestMCPHostAbsentAndBootstrapBoundIsolation(t *testing.T) {
	for _, host := range []string{"", "host-a"} {
		t.Run(map[bool]string{true: "absent", false: "bootstrap-bound"}[host == ""], func(t *testing.T) {
			c := newIsolationConsumer(t)
			in := c.bootstrap(host)
			in.SDP = isolationOffer(t)
			if host != "" {
				c.expect(1, "phase2_peer_exchange", in, "host-b", false)
				c.expect(1, "phase2_peer_exchange", in, "", false)
			}
			c.expect(0, "phase2_peer_exchange", in, host, true)
			in.SDP = ""
			wrongNonce := in
			wrongNonce.Nonce = "synthetic-widget-nonce-b"
			c.expect(1, "phase2_peer_status", wrongNonce, host, false)
			c.expect(1, "phase2_peer_close", wrongNonce, host, false)
			c.expect(0, "phase2_peer_status", in, host, true)
			if host == "" {
				// No host attestation at first use: retain the documented nonce
				// fallback, rather than binding on a later status request.
				c.expect(1, "phase2_peer_status", in, "host-b", true)
				c.expect(0, "phase2_peer_status", in, "", true)
			}
			c.expect(0, "phase2_peer_close", in, host, true)
		})
	}
}

func TestMCPExpiredAndClosedAuthority(t *testing.T) {
	for _, mode := range []string{"expire-before-exchange", "expire-bound", "close-bound"} {
		t.Run(mode, func(t *testing.T) {
			c := newIsolationConsumer(t)
			in := c.bootstrap("")
			in.SDP = isolationOffer(t)
			if mode != "expire-before-exchange" {
				c.expect(0, "phase2_peer_exchange", in, "host-a", true)
			}
			if mode == "close-bound" {
				c.expect(0, "phase2_peer_close", in, "host-a", true)
			} else {
				// Advance only this isolated session's expiry without wall-clock
				// sleeps or racing its timer. All refusals still go through MCP.
				c.b.mu.Lock()
				s := c.b.sessions[in.ID]
				s.mu.Lock()
				s.expires = time.Now().Add(-time.Second)
				s.mu.Unlock()
				c.b.mu.Unlock()
			}
			for _, name := range []string{"phase2_peer_exchange", "phase2_peer_status", "phase2_peer_close"} {
				c.expect(0, name, in, "host-a", false)
			}
		})
	}
}

func TestMCPConcurrentAdmissionAndClose(t *testing.T) {
	c := newIsolationConsumer(t)
	in := c.bootstrap("")
	in.SDP = isolationOffer(t)
	type outcome struct {
		result *mcp.CallToolResult
		err    error
	}
	results := make(chan outcome, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for client := range c.clients {
		wg.Add(1)
		go func(client int) {
			defer wg.Done()
			<-start
			r, err := c.call(client, "phase2_peer_exchange", in, "host-a")
			results <- outcome{r, err}
		}(client)
	}
	close(start)
	wg.Wait()
	accepted := 0
	for range c.clients {
		out := <-results
		if out.err != nil || out.result == nil {
			t.Fatal("concurrent admission transport failed")
		}
		if !out.result.IsError {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatal("concurrent offers did not admit exactly one exchange")
	}
	in.SDP = ""
	start = make(chan struct{})
	for client := range c.clients {
		wg.Add(1)
		go func(client int) {
			defer wg.Done()
			<-start
			r, err := c.call(client, "phase2_peer_close", in, "host-a")
			results <- outcome{r, err}
		}(client)
	}
	close(start)
	wg.Wait()
	closed := 0
	for range c.clients {
		out := <-results
		if out.err != nil || out.result == nil {
			t.Fatal("concurrent close transport failed")
		}
		// Both may authorize before removal; teardown remains idempotent.
		if !out.result.IsError {
			closed++
		}
	}
	if closed == 0 {
		t.Fatal("concurrent legitimate closes were both rejected")
	}
	for client := range c.clients {
		c.expect(client, "phase2_peer_status", in, "host-a", false)
		c.expect(client, "phase2_peer_close", in, "host-a", false)
		in.SDP = isolationOffer(t)
		c.expect(client, "phase2_peer_exchange", in, "host-a", false)
	}
}
