package daemon

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCFProxyURLNormalizeValidateAndRedact(t *testing.T) {
	if got := normalizeCFProxyURL("127.0.0.1:7897"); got != "http://127.0.0.1:7897" {
		t.Fatalf("normalize bare host:port = %q", got)
	}
	if got := normalizeCFProxyURL("socks5://127.0.0.1:7897/"); got != "socks5://127.0.0.1:7897" {
		t.Fatalf("normalize socks5 = %q", got)
	}
	if got := redactCFProxyURL("http://alice:supersecret@127.0.0.1:7897"); strings.Contains(got, "supersecret") || !strings.Contains(got, "127.0.0.1:7897") {
		t.Fatalf("redactCFProxyURL leaked or mangled: %q", got)
	}

	valid := []string{
		"",
		"127.0.0.1:7897",
		"http://127.0.0.1:7897",
		"http://user:pass@127.0.0.1:7897",
		"socks5://127.0.0.1:1080",
		"socks5h://user:pass@127.0.0.1:1080",
	}
	for _, v := range valid {
		if err := validateCFProxyURL(v); err != nil {
			t.Errorf("validateCFProxyURL(%q) unexpected error: %v", v, err)
		}
	}

	invalid := []string{
		"https://127.0.0.1:7897",
		"ftp://127.0.0.1:21",
		"http://127.0.0.1",
		"http://127.0.0.1:99999",
		"http://127.0.0.1:7897/path",
		"http://127.0.0.1:7897?a=1",
		"http://127.0.0.1:7897\nhttp://evil",
	}
	for _, v := range invalid {
		if err := validateCFProxyURL(v); err == nil {
			t.Errorf("validateCFProxyURL(%q) expected error, got nil", v)
		}
	}
}

func startMockEchoServer(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func TestCFEdgeProxyBridgeHTTPConnectAndBasicAuth(t *testing.T) {
	echoAddr, stopEcho := startMockEchoServer(t)
	defer stopEcho()

	var sawTarget string
	var sawAuth string
	proxyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("proxy listen: %v", err)
	}
	defer proxyLn.Close()

	go func() {
		for {
			cli, err := proxyLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				sawTarget = req.Host
				sawAuth = req.Header.Get("Proxy-Authorization")
				up, err := net.Dial("tcp", echoAddr)
				if err != nil {
					_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer up.Close()
				_, _ = io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
				go func() { _, _ = io.Copy(up, br) }()
				_, _ = io.Copy(c, up)
			}(cli)
		}
	}()

	proxyURL := "http://alice:pw123@" + proxyLn.Addr().String()
	bridge, err := startCFEdgeProxyBridge(context.Background(), proxyURL, []string{"region1.v2.argotunnel.com:7844"})
	if err != nil {
		t.Fatalf("startCFEdgeProxyBridge: %v", err)
	}
	defer bridge.Close()

	edges := bridge.EdgeAddrs()
	if len(edges) != 1 {
		t.Fatalf("edges = %v, want 1", edges)
	}
	conn, err := net.DialTimeout("tcp", edges[0], 3*time.Second)
	if err != nil {
		t.Fatalf("dial edge: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	msg := "hello-cloudflare-http-connect"
	if _, err := io.WriteString(conn, msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(buf) != msg {
		t.Fatalf("echo = %q, want %q", string(buf), msg)
	}
	if sawTarget != "region1.v2.argotunnel.com:7844" {
		t.Fatalf("CONNECT target = %q, want region1.v2.argotunnel.com:7844", sawTarget)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:pw123"))
	if sawAuth != wantAuth {
		t.Fatalf("Proxy-Authorization = %q, want %q", sawAuth, wantAuth)
	}
}

func TestCFEdgeProxyBridgeSOCKS5DomainAndAuth(t *testing.T) {
	echoAddr, stopEcho := startMockEchoServer(t)
	defer stopEcho()

	var sawDomain string
	var sawPort uint16
	var sawUser, sawPass string
	proxyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("socks5 listen: %v", err)
	}
	defer proxyLn.Close()

	go func() {
		for {
			cli, err := proxyLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				head := make([]byte, 2)
				if _, err := io.ReadFull(c, head); err != nil || head[0] != 0x05 {
					return
				}
				methods := make([]byte, head[1])
				if _, err := io.ReadFull(c, methods); err != nil {
					return
				}
				// Require username/password auth (0x02).
				_, _ = c.Write([]byte{0x05, 0x02})

				authHead := make([]byte, 2)
				if _, err := io.ReadFull(c, authHead); err != nil || authHead[0] != 0x01 {
					return
				}
				uBuf := make([]byte, authHead[1])
				if _, err := io.ReadFull(c, uBuf); err != nil {
					return
				}
				pLen := make([]byte, 1)
				if _, err := io.ReadFull(c, pLen); err != nil {
					return
				}
				pBuf := make([]byte, pLen[0])
				if _, err := io.ReadFull(c, pBuf); err != nil {
					return
				}
				sawUser = string(uBuf)
				sawPass = string(pBuf)
				_, _ = c.Write([]byte{0x01, 0x00})

				reqHead := make([]byte, 4)
				if _, err := io.ReadFull(c, reqHead); err != nil || reqHead[0] != 0x05 || reqHead[1] != 0x01 || reqHead[3] != 0x03 {
					return
				}
				dLen := make([]byte, 1)
				if _, err := io.ReadFull(c, dLen); err != nil {
					return
				}
				dBuf := make([]byte, dLen[0])
				if _, err := io.ReadFull(c, dBuf); err != nil {
					return
				}
				portBuf := make([]byte, 2)
				if _, err := io.ReadFull(c, portBuf); err != nil {
					return
				}
				sawDomain = string(dBuf)
				sawPort = binary.BigEndian.Uint16(portBuf)

				up, err := net.Dial("tcp", echoAddr)
				if err != nil {
					return
				}
				defer up.Close()
				_, _ = c.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
				go func() { _, _ = io.Copy(up, c) }()
				_, _ = io.Copy(c, up)
			}(cli)
		}
	}()

	proxyURL := "socks5://bob:s3cret@" + proxyLn.Addr().String()
	bridge, err := startCFEdgeProxyBridge(context.Background(), proxyURL, []string{"region2.v2.argotunnel.com:7844"})
	if err != nil {
		t.Fatalf("startCFEdgeProxyBridge socks5: %v", err)
	}
	defer bridge.Close()

	conn, err := net.DialTimeout("tcp", bridge.EdgeAddrs()[0], 3*time.Second)
	if err != nil {
		t.Fatalf("dial edge: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	msg := "hello-cloudflare-socks5"
	if _, err := io.WriteString(conn, msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(buf) != msg {
		t.Fatalf("echo = %q, want %q", string(buf), msg)
	}
	if sawDomain != "region2.v2.argotunnel.com" || sawPort != 7844 {
		t.Fatalf("SOCKS5 target = %s:%d, want region2.v2.argotunnel.com:7844", sawDomain, sawPort)
	}
	if sawUser != "bob" || sawPass != "s3cret" {
		t.Fatalf("SOCKS5 auth = %q/%q, want bob/s3cret", sawUser, sawPass)
	}
}

func TestCloudflareTunnelDirectTransportEdgeIPAndProxyBridgeArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture is unix-only")
	}
	d := startDaemon(t, nil)
	d.cfTunnel.disablePublicProbe = true
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if _, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	}); err != nil {
		t.Fatalf("enable embedded hub: %v", err)
	}

	tokenFile := filepath.Join(d.Config().DataDir, "private", cloudflareTokenFilename)
	if err := os.MkdirAll(filepath.Dir(tokenFile), 0o700); err != nil {
		t.Fatalf("mkdir private: %v", err)
	}
	if err := os.WriteFile(tokenFile, []byte("eyJ0ZXN0IjoidG9rZW4ifQ==\n"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}

	recordPath := filepath.Join(t.TempDir(), "record.txt")
	fakeBin := writeFakeCloudflared(t, t.TempDir(), `
printf "ARGS=%s\nPROTO=%s\nIPVER=%s\nNO_PRECHECKS=%s\nHTTP_PROXY=%s\nNO_PROXY=%s\n" "$*" "$TUNNEL_TRANSPORT_PROTOCOL" "$TUNNEL_EDGE_IP_VERSION" "$TUNNEL_NO_PRECHECKS" "$HTTP_PROXY" "$NO_PROXY" > "`+recordPath+`"
echo "2026-12-18T00:00:00Z INF Initial protocol http2" >&2
echo "2026-12-18T00:00:00Z INF Registered tunnel connection connIndex=0 location=nrt07 protocol=http2" >&2
echo "2026-12-18T00:00:00Z INF Registered tunnel connection connIndex=1 location=nrt05 protocol=http2" >&2
trap 'exit 0' TERM INT
sleep 30 &
wait $!
`)

	// 1. Direct mode with explicit HTTP/2 + IPv4.
	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:       true,
		Mode:          CFModeNamed,
		PublicURL:     "https://mcp.example.com",
		TokenFile:     tokenFile,
		BinaryPath:    fakeBin,
		Protocol:      CFProtocolHTTP2,
		EdgeIPVersion: CFEdgeIPv4,
	}); err != nil {
		t.Fatalf("ConfigureCloudflareTunnel direct http2+ipv4: %v", err)
	}

	running := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.ReadyConnections >= 2 && len(st.EdgeLocations) == 2
	})
	if running.ConfiguredProtocol != CFProtocolHTTP2 || running.EdgeIPVersion != CFEdgeIPv4 || running.Protocol != CFProtocolHTTP2 {
		t.Fatalf("unexpected direct status: %+v", running)
	}
	wantLocs := []string{"NRT05", "NRT07"}
	if !reflect.DeepEqual(running.EdgeLocations, wantLocs) {
		t.Fatalf("edge_locations = %v, want %v", running.EdgeLocations, wantLocs)
	}

	rec1, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatalf("read record1: %v", err)
	}
	s1 := string(rec1)
	if !strings.Contains(s1, "--protocol http2") || !strings.Contains(s1, "--edge-ip-version 4") || !strings.Contains(s1, "PROTO=http2") || !strings.Contains(s1, "IPVER=4") {
		t.Fatalf("direct record missing expected flags/env:\n%s", s1)
	}

	// 2. Proxy mode forces HTTP/2, injects 4 --edge loopback bridges, and sets HTTP_PROXY + NO_PROXY.
	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeNamed,
		PublicURL:  "https://mcp.example.com",
		TokenFile:  tokenFile,
		BinaryPath: fakeBin,
		ProxyURL:   "127.0.0.1:7897",
	}); err != nil {
		t.Fatalf("ConfigureCloudflareTunnel proxy: %v", err)
	}

	proxied := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.ProxyURL == "http://127.0.0.1:7897" && st.ReadyConnections >= 2
	})
	if proxied.Protocol != CFProtocolHTTP2 {
		t.Fatalf("proxied protocol = %q, want http2", proxied.Protocol)
	}

	rec2, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatalf("read record2: %v", err)
	}
	s2 := string(rec2)
	if strings.Count(s2, "--edge 127.0.0.1:") != 4 {
		t.Fatalf("expected 4 --edge loopback flags in proxy mode, got:\n%s", s2)
	}
	if !strings.Contains(s2, "--protocol http2") || !strings.Contains(s2, "NO_PRECHECKS=true") || !strings.Contains(s2, "HTTP_PROXY=http://127.0.0.1:7897") || !strings.Contains(s2, "NO_PROXY=127.0.0.1,localhost,::1") {
		t.Fatalf("proxy record missing expected flags/env:\n%s", s2)
	}

	// Clean stop.
	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    false,
		Mode:       CFModeNamed,
		PublicURL:  "https://mcp.example.com",
		TokenFile:  tokenFile,
		BinaryPath: fakeBin,
	}); err != nil {
		t.Fatalf("stop: %v", err)
	}
}
