package daemon

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	cfProxyDialTimeout = 10 * time.Second
)

// defaultCFEdgeTargets mirrors Cloudflare's canonical _v2-origintunneld._tcp.argotunnel.com
// SRV targets across 4 slots so cloudflared opens all 4 HA HTTP/2 connections
// through the local proxy bridge while letting the upstream proxy resolve edge
// DNS to its nearest Cloudflare POP (e.g. NRT/HKG/SIN instead of direct ISP LAX).
var defaultCFEdgeTargets = []string{
	"region1.v2.argotunnel.com:7844",
	"region2.v2.argotunnel.com:7844",
	"region1.v2.argotunnel.com:7844",
	"region2.v2.argotunnel.com:7844",
}

func normalizeCFProxyURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	return strings.TrimRight(s, "/")
}

func validateCFProxyURL(raw string) error {
	s := normalizeCFProxyURL(raw)
	if s == "" {
		return nil
	}
	if len(s) > 512 || strings.ContainsAny(s, "\x00\r\n\t ") {
		return errors.New("proxy_url must not contain whitespace or control characters")
	}
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("proxy_url is invalid: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "socks5", "socks5h":
	default:
		return errors.New("proxy_url scheme must be http://, socks5://, or socks5h://")
	}
	host := strings.TrimSpace(u.Hostname())
	portStr := strings.TrimSpace(u.Port())
	if host == "" || portStr == "" {
		return errors.New("proxy_url must include host and port (e.g. http://127.0.0.1:7897 or socks5://127.0.0.1:7897)")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("proxy_url port must be between 1 and 65535")
	}
	if u.Path != "" && u.Path != "/" {
		return errors.New("proxy_url must not include a URL path")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return errors.New("proxy_url must not include query parameters or fragments")
	}
	return nil
}

func redactCFProxyURL(raw string) string {
	s := normalizeCFProxyURL(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return "<invalid-proxy>"
	}
	if u.User != nil {
		if _, hasPass := u.User.Password(); hasPass {
			u.User = url.UserPassword(u.User.Username(), "***")
		}
	}
	return u.String()
}

// cfEdgeProxyBridge opens loopback TCP forwarders for cloudflared's --edge
// addresses and tunnels each connection through an HTTP CONNECT or SOCKS5 proxy.
// cloudflared still performs full end-to-end TLS verification against Cloudflare
// certificates over the forwarded TCP stream.
type cfEdgeProxyBridge struct {
	proxyURL    *url.URL
	listeners   []net.Listener
	addrs       []string
	onDialError func(error)

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	closed  bool
	conns   map[net.Conn]struct{}
}

func startCFEdgeProxyBridge(parent context.Context, rawProxyURL string, targets []string) (*cfEdgeProxyBridge, error) {
	norm := normalizeCFProxyURL(rawProxyURL)
	if err := validateCFProxyURL(norm); err != nil {
		return nil, err
	}
	parsed, err := url.Parse(norm)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		targets = defaultCFEdgeTargets
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	b := &cfEdgeProxyBridge{
		proxyURL:  parsed,
		listeners: make([]net.Listener, 0, len(targets)),
		addrs:     make([]string, 0, len(targets)),
		ctx:       ctx,
		cancel:    cancel,
		conns:     make(map[net.Conn]struct{}),
	}

	for _, target := range targets {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			_ = b.Close()
			return nil, fmt.Errorf("cloudflare proxy bridge listen: %w", err)
		}
		b.listeners = append(b.listeners, ln)
		b.addrs = append(b.addrs, ln.Addr().String())
		b.wg.Add(1)
		go b.acceptLoop(ln, target)
	}
	return b, nil
}

func (b *cfEdgeProxyBridge) EdgeAddrs() []string {
	out := make([]string, len(b.addrs))
	copy(out, b.addrs)
	return out
}

func (b *cfEdgeProxyBridge) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	active := make([]net.Conn, 0, len(b.conns))
	for c := range b.conns {
		active = append(active, c)
	}
	b.mu.Unlock()

	b.cancel()
	for _, ln := range b.listeners {
		_ = ln.Close()
	}
	for _, c := range active {
		_ = c.Close()
	}
	b.wg.Wait()
	return nil
}

func (b *cfEdgeProxyBridge) trackConn(c net.Conn) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	b.conns[c] = struct{}{}
	return true
}

func (b *cfEdgeProxyBridge) untrackConn(c net.Conn) {
	b.mu.Lock()
	delete(b.conns, c)
	b.mu.Unlock()
}

func (b *cfEdgeProxyBridge) acceptLoop(ln net.Listener, targetAddr string) {
	defer b.wg.Done()
	for {
		cli, err := ln.Accept()
		if err != nil {
			return
		}
		if !b.trackConn(cli) {
			_ = cli.Close()
			return
		}
		b.wg.Add(1)
		go b.handleConn(cli, targetAddr)
	}
}

func (b *cfEdgeProxyBridge) handleConn(cli net.Conn, targetAddr string) {
	defer b.wg.Done()
	defer func() {
		b.untrackConn(cli)
		_ = cli.Close()
	}()

	dialCtx, cancel := context.WithTimeout(b.ctx, cfProxyDialTimeout)
	up, err := dialViaCFProxy(dialCtx, b.proxyURL, targetAddr)
	cancel()
	if err != nil {
		if b.onDialError != nil && b.ctx.Err() == nil {
			b.onDialError(err)
		}
		return
	}
	if !b.trackConn(up) {
		_ = up.Close()
		return
	}
	defer func() {
		b.untrackConn(up)
		_ = up.Close()
	}()

	done := make(chan struct{}, 2)
	pipe := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go pipe(up, cli)
	go pipe(cli, up)
	<-done
	// Ensure both directions unblock promptly once either side terminates.
	_ = cli.SetDeadline(time.Now().Add(2 * time.Second))
	_ = up.SetDeadline(time.Now().Add(2 * time.Second))
	<-done
}

type bufferedNetConn struct {
	net.Conn
	r io.Reader
}

func (c *bufferedNetConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func (c *bufferedNetConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func dialViaCFProxy(ctx context.Context, proxyURL *url.URL, targetAddr string) (net.Conn, error) {
	if proxyURL == nil {
		return nil, errors.New("proxy URL is nil")
	}
	switch strings.ToLower(proxyURL.Scheme) {
	case "http":
		return dialViaHTTPConnect(ctx, proxyURL, targetAddr)
	case "socks5", "socks5h":
		return dialViaSOCKS5(ctx, proxyURL, targetAddr)
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", proxyURL.Scheme)
	}
}

func dialViaHTTPConnect(ctx context.Context, proxyURL *url.URL, targetAddr string) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", proxyURL.Host)
	if err != nil {
		return nil, fmt.Errorf("dial http proxy %s: %w", proxyURL.Host, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	var reqBuf strings.Builder
	reqBuf.WriteString("CONNECT ")
	reqBuf.WriteString(targetAddr)
	reqBuf.WriteString(" HTTP/1.1\r\nHost: ")
	reqBuf.WriteString(targetAddr)
	reqBuf.WriteString("\r\nProxy-Connection: Keep-Alive\r\n")
	if proxyURL.User != nil {
		user := proxyURL.User.Username()
		pass, _ := proxyURL.User.Password()
		cred := base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
		reqBuf.WriteString("Proxy-Authorization: Basic ")
		reqBuf.WriteString(cred)
		reqBuf.WriteString("\r\n")
	}
	reqBuf.WriteString("\r\n")

	if _, err := io.WriteString(conn, reqBuf.String()); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("write CONNECT request: %w", err)
	}

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("read CONNECT response: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("http proxy CONNECT %s rejected: %s", targetAddr, resp.Status)
	}
	if br.Buffered() > 0 {
		return &bufferedNetConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

func dialViaSOCKS5(ctx context.Context, proxyURL *url.URL, targetAddr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return nil, fmt.Errorf("invalid target address %q: %w", targetAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid target port %q", portStr)
	}

	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", proxyURL.Host)
	if err != nil {
		return nil, fmt.Errorf("dial socks5 proxy %s: %w", proxyURL.Host, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	hasAuth := proxyURL.User != nil && proxyURL.User.Username() != ""
	var greeting []byte
	if hasAuth {
		greeting = []byte{0x05, 0x02, 0x00, 0x02}
	} else {
		greeting = []byte{0x05, 0x01, 0x00}
	}
	if _, err := conn.Write(greeting); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 greeting write: %w", err)
	}

	methodReply := make([]byte, 2)
	if _, err := io.ReadFull(conn, methodReply); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 greeting read: %w", err)
	}
	if methodReply[0] != 0x05 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 unexpected version %d", methodReply[0])
	}
	switch methodReply[1] {
	case 0x00:
		// No authentication required.
	case 0x02:
		if !hasAuth {
			_ = conn.Close()
			return nil, errors.New("socks5 proxy requires username/password authentication")
		}
		user := proxyURL.User.Username()
		pass, _ := proxyURL.User.Password()
		if len(user) > 255 || len(pass) > 255 {
			_ = conn.Close()
			return nil, errors.New("socks5 credentials exceed 255 bytes")
		}
		authReq := make([]byte, 0, 3+len(user)+len(pass))
		authReq = append(authReq, 0x01, byte(len(user)))
		authReq = append(authReq, user...)
		authReq = append(authReq, byte(len(pass)))
		authReq = append(authReq, pass...)
		if _, err := conn.Write(authReq); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("socks5 auth write: %w", err)
		}
		authReply := make([]byte, 2)
		if _, err := io.ReadFull(conn, authReply); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("socks5 auth read: %w", err)
		}
		if authReply[1] != 0x00 {
			_ = conn.Close()
			return nil, errors.New("socks5 authentication failed")
		}
	default:
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 proxy rejected auth methods (0x%02x)", methodReply[1])
	}

	// Build CONNECT request. Always use ATYP=0x03 (domain name) for hostnames so
	// the upstream proxy resolves Cloudflare Edge DNS from its own vantage point.
	req := make([]byte, 0, 7+len(host))
	req = append(req, 0x05, 0x01, 0x00)
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(req, 0x01)
			req = append(req, ip4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			_ = conn.Close()
			return nil, errors.New("socks5 target hostname too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, host...)
	}
	var portBuf [2]byte
	binary.BigEndian.PutUint16(portBuf[:], uint16(port))
	req = append(req, portBuf[:]...)

	if _, err := conn.Write(req); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 connect write: %w", err)
	}

	replyHead := make([]byte, 4)
	if _, err := io.ReadFull(conn, replyHead); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 connect reply read: %w", err)
	}
	if replyHead[0] != 0x05 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 unexpected reply version %d", replyHead[0])
	}
	if replyHead[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 CONNECT failed with code 0x%02x", replyHead[1])
	}

	// Drain BND.ADDR + BND.PORT.
	var discardLen int
	switch replyHead[3] {
	case 0x01:
		discardLen = 4 + 2
	case 0x04:
		discardLen = 16 + 2
	case 0x03:
		var lenBuf [1]byte
		if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("socks5 reply domain len: %w", err)
		}
		discardLen = int(lenBuf[0]) + 2
	default:
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 unknown reply atyp 0x%02x", replyHead[3])
	}
	if _, err := io.CopyN(io.Discard, conn, int64(discardLen)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 reply addr drain: %w", err)
	}
	return conn, nil
}
