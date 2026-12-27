package mcphub

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6455 §1.3 mandates SHA-1 for Sec-WebSocket-Accept
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

	// DefaultWSMaxMessageBytes caps single reassembled WebSocket messages (4 MiB).
	DefaultWSMaxMessageBytes = 4 << 20

	wsCompressionHeader = "X-CodeBridge-WS-Compression"
	wsCompressionGzip   = "gzip"
	wsMinGzipBytes      = 512

	wsOpContinuation byte = 0x0
	wsOpText         byte = 0x1
	wsOpBinary       byte = 0x2
	wsOpClose        byte = 0x8
	wsOpPing         byte = 0x9
	wsOpPong         byte = 0xA
)

// WSDialOptions configures an outbound RFC 6455 WebSocket connection.
type WSDialOptions struct {
	MaxMessageBytes  int
	AllowInsecureLAN bool
	TLSConfig        *tls.Config
	Headers          http.Header
	OnPong           func([]byte)
}

var wsGzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return gw
	},
}

// WSConn is a minimal, bounded RFC 6455 WebSocket connection with zero external
// dependencies. Concurrent writes are safe; ReadMessage/ReadJSON should be
// driven by a single reader goroutine.
type WSConn struct {
	conn         net.Conn
	br           *bufio.Reader
	isClient     bool
	compressJSON bool
	maxMsgSize   int
	onPong       func([]byte)

	writeMu   sync.Mutex
	closeOnce sync.Once
}

// UpgradeWebSocket performs a server-side RFC 6455 handshake on w/r.
func UpgradeWebSocket(w http.ResponseWriter, r *http.Request, maxMessageBytes int) (*WSConn, error) {
	if r.Method != http.MethodGet {
		return nil, errors.New("websocket upgrade requires GET")
	}
	if !headerContainsToken(r.Header.Get("Connection"), "upgrade") ||
		!strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return nil, errors.New("missing websocket upgrade headers")
	}
	if strings.TrimSpace(r.Header.Get("Sec-WebSocket-Version")) != "13" {
		return nil, errors.New("unsupported Sec-WebSocket-Version")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, errors.New("missing Sec-WebSocket-Key")
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("http server does not support hijacking")
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, fmt.Errorf("hijack connection: %w", err)
	}

	compressJSON := headerContainsToken(r.Header.Get(wsCompressionHeader), wsCompressionGzip)
	accept := computeWSAccept(key)
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n"
	if compressJSON {
		resp += wsCompressionHeader + ": " + wsCompressionGzip + "\r\n"
	}
	resp += "\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("write 101 response: %w", err)
	}
	if err := rw.Flush(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("flush 101 response: %w", err)
	}

	if maxMessageBytes <= 0 {
		maxMessageBytes = DefaultWSMaxMessageBytes
	}
	return &WSConn{
		conn:         conn,
		br:           rw.Reader,
		isClient:     false,
		compressJSON: compressJSON,
		maxMsgSize:   maxMessageBytes,
	}, nil
}

// DialWebSocket opens a client-side RFC 6455 WebSocket connection.
// Remote URLs require wss:// with verified TLS unless opts.AllowInsecureLAN is
// explicitly set; loopback ws:// is always permitted. Respects HTTP_PROXY /
// HTTPS_PROXY via http.ProxyFromEnvironment.
func DialWebSocket(ctx context.Context, rawURL string, opts WSDialOptions) (*WSConn, error) {
	u, err := parseWSURL(rawURL)
	if err != nil {
		return nil, err
	}
	useTLS := u.Scheme == "wss"
	if !useTLS && !IsLoopbackHost(u.Hostname()) && !opts.AllowInsecureLAN {
		return nil, fmt.Errorf("refusing insecure ws:// connection to non-loopback host %q (use wss:// or enable AllowInsecureLAN)", u.Hostname())
	}

	targetAddr := u.Host
	if u.Port() == "" {
		if useTLS {
			targetAddr = net.JoinHostPort(u.Hostname(), "443")
		} else {
			targetAddr = net.JoinHostPort(u.Hostname(), "80")
		}
	}

	conn, err := dialWithOptionalProxy(ctx, u, targetAddr, useTLS, opts.TLSConfig)
	if err != nil {
		return nil, err
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = conn.Close()
		return nil, err
	}
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	reqURI := u.RequestURI()
	if reqURI == "" {
		reqURI = "/"
	}
	var reqBuf strings.Builder
	fmt.Fprintf(&reqBuf, "GET %s HTTP/1.1\r\n", reqURI)
	fmt.Fprintf(&reqBuf, "Host: %s\r\n", u.Host)
	reqBuf.WriteString("Upgrade: websocket\r\n")
	reqBuf.WriteString("Connection: Upgrade\r\n")
	fmt.Fprintf(&reqBuf, "Sec-WebSocket-Key: %s\r\n", wsKey)
	reqBuf.WriteString("Sec-WebSocket-Version: 13\r\n")
	fmt.Fprintf(&reqBuf, "%s: %s\r\n", wsCompressionHeader, wsCompressionGzip)
	for k, vals := range opts.Headers {
		for _, v := range vals {
			fmt.Fprintf(&reqBuf, "%s: %s\r\n", k, v)
		}
	}
	reqBuf.WriteString("\r\n")

	if _, err := io.WriteString(conn, reqBuf.String()); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("write websocket upgrade request: %w", err)
	}

	br := bufio.NewReaderSize(conn, 8192)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("read websocket upgrade response: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket upgrade rejected with HTTP %d", resp.StatusCode)
	}
	wantAccept := computeWSAccept(wsKey)
	if strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")) != wantAccept {
		_ = conn.Close()
		return nil, errors.New("invalid Sec-WebSocket-Accept from server")
	}

	// Clear handshake deadline; caller manages per-read deadlines afterward.
	_ = conn.SetDeadline(time.Time{})

	maxBytes := opts.MaxMessageBytes
	if maxBytes <= 0 {
		maxBytes = DefaultWSMaxMessageBytes
	}
	compressJSON := headerContainsToken(resp.Header.Get(wsCompressionHeader), wsCompressionGzip)
	return &WSConn{
		conn:         conn,
		br:           br,
		isClient:     true,
		compressJSON: compressJSON,
		maxMsgSize:   maxBytes,
		onPong:       opts.OnPong,
	}, nil
}

// SetOnPong installs a callback invoked whenever a Pong control frame arrives.
func (c *WSConn) SetOnPong(fn func([]byte)) {
	c.onPong = fn
}

// SetReadDeadline sets the read deadline on the underlying net.Conn.
func (c *WSConn) SetReadDeadline(t time.Time) error {
	return c.conn.SetReadDeadline(t)
}

// Close closes the WebSocket connection cleanly.
func (c *WSConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		_ = c.writeControlFrame(wsOpClose, nil)
		err = c.conn.Close()
	})
	return err
}

// WriteJSON encodes v as JSON and sends it in a text frame, or a gzip-compressed
// binary frame when compression was negotiated and the payload is >= 512 bytes
// and shrinks under gzip.
func (c *WSConn) WriteJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if c.compressJSON && len(b) >= wsMinGzipBytes {
		var compressed bytes.Buffer
		gw := wsGzipWriterPool.Get().(*gzip.Writer)
		gw.Reset(&compressed)
		_, werr := gw.Write(b)
		cerr := gw.Close()
		gw.Reset(io.Discard)
		wsGzipWriterPool.Put(gw)
		if werr == nil && cerr == nil && compressed.Len() < len(b) && compressed.Len() <= c.maxMsgSize {
			return c.WriteMessage(wsOpBinary, compressed.Bytes())
		}
	}
	return c.WriteMessage(wsOpText, b)
}

// ReadJSON reads the next text/binary message (decompressing gzip binary
// payloads bounded by maxMsgSize) and unmarshals it into dst.
func (c *WSConn) ReadJSON(dst any) error {
	op, data, err := c.ReadMessage()
	if err != nil {
		return err
	}
	if op == wsOpBinary && len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		gr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("websocket gzip open: %w", err)
		}
		decompressed, rerr := io.ReadAll(io.LimitReader(gr, int64(c.maxMsgSize)+1))
		cerr := gr.Close()
		if rerr != nil {
			return fmt.Errorf("websocket gzip read: %w", rerr)
		}
		if cerr != nil {
			return fmt.Errorf("websocket gzip close: %w", cerr)
		}
		if len(decompressed) > c.maxMsgSize {
			return fmt.Errorf("websocket decompressed message exceeds max %d", c.maxMsgSize)
		}
		data = decompressed
	}
	return json.Unmarshal(data, dst)
}

// WritePing sends a WebSocket Ping control frame.
func (c *WSConn) WritePing(payload []byte) error {
	if len(payload) > 125 {
		return errors.New("websocket ping payload exceeds 125 bytes")
	}
	return c.writeControlFrame(wsOpPing, payload)
}

// WriteMessage sends a complete data frame (text or binary).
func (c *WSConn) WriteMessage(opcode byte, payload []byte) error {
	if len(payload) > c.maxMsgSize {
		return fmt.Errorf("websocket message size %d exceeds max %d", len(payload), c.maxMsgSize)
	}
	return c.writeRawFrame(true, opcode, payload)
}

func (c *WSConn) writeControlFrame(opcode byte, payload []byte) error {
	if len(payload) > 125 {
		payload = payload[:125]
	}
	return c.writeRawFrame(true, opcode, payload)
}

func (c *WSConn) writeRawFrame(fin bool, opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	var header [14]byte
	n := 0
	b0 := opcode & 0x0F
	if fin {
		b0 |= 0x80
	}
	header[n] = b0
	n++

	var maskBit byte
	if c.isClient {
		maskBit = 0x80
	}
	plen := len(payload)
	switch {
	case plen < 126:
		header[n] = maskBit | byte(plen)
		n++
	case plen <= 0xFFFF:
		header[n] = maskBit | 126
		n++
		binary.BigEndian.PutUint16(header[n:n+2], uint16(plen))
		n += 2
	default:
		header[n] = maskBit | 127
		n++
		binary.BigEndian.PutUint64(header[n:n+8], uint64(plen))
		n += 8
	}

	var maskKey [4]byte
	if c.isClient {
		if _, err := rand.Read(maskKey[:]); err != nil {
			return err
		}
		copy(header[n:n+4], maskKey[:])
		n += 4
	}

	if err := writeFull(c.conn, header[:n]); err != nil {
		return err
	}
	if plen == 0 {
		return nil
	}
	if !c.isClient {
		return writeFull(c.conn, payload)
	}
	masked := make([]byte, plen)
	for i := range plen {
		masked[i] = payload[i] ^ maskKey[i&3]
	}
	return writeFull(c.conn, masked)
}

// ReadMessage reads and reassembles one complete data message (text or binary),
// automatically replying to Ping control frames and invoking OnPong on Pong.
func (c *WSConn) ReadMessage() (byte, []byte, error) {
	var (
		msgOp byte
		buf   []byte
	)
	for {
		fin, op, payload, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch op {
		case wsOpPing:
			_ = c.writeControlFrame(wsOpPong, payload)
			continue
		case wsOpPong:
			if c.onPong != nil {
				c.onPong(payload)
			}
			continue
		case wsOpClose:
			_ = c.writeControlFrame(wsOpClose, nil)
			return 0, nil, io.EOF
		case wsOpText, wsOpBinary:
			if msgOp != 0 {
				return 0, nil, errors.New("websocket protocol error: interleaved data frame")
			}
			msgOp = op
			if len(payload) > c.maxMsgSize {
				return 0, nil, errors.New("websocket message exceeds max size")
			}
			buf = append(buf, payload...)
			if fin {
				return msgOp, buf, nil
			}
		case wsOpContinuation:
			if msgOp == 0 {
				return 0, nil, errors.New("websocket protocol error: unexpected continuation frame")
			}
			if len(buf)+len(payload) > c.maxMsgSize {
				return 0, nil, errors.New("websocket fragmented message exceeds max size")
			}
			buf = append(buf, payload...)
			if fin {
				return msgOp, buf, nil
			}
		default:
			return 0, nil, fmt.Errorf("websocket unsupported opcode 0x%x", op)
		}
	}
}

func (c *WSConn) readFrame() (fin bool, opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = hdr[0]&0x80 != 0
	if hdr[0]&0x70 != 0 {
		return false, 0, nil, errors.New("websocket protocol error: reserved bits set")
	}
	opcode = hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	// RFC 6455 §5.1: client->server frames MUST be masked; server->client MUST NOT.
	if !c.isClient && !masked {
		return false, 0, nil, errors.New("websocket protocol error: client frame must be masked")
	}
	if c.isClient && masked {
		return false, 0, nil, errors.New("websocket protocol error: server frame must not be masked")
	}

	var plen uint64
	switch lengthCode := hdr[1] & 0x7F; lengthCode {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		plen = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		plen = binary.BigEndian.Uint64(ext[:])
		if plen&(1<<63) != 0 {
			return false, 0, nil, errors.New("websocket protocol error: invalid 64-bit length")
		}
	default:
		plen = uint64(lengthCode)
	}

	isControl := opcode&0x08 != 0
	if isControl {
		if !fin || plen > 125 {
			return false, 0, nil, errors.New("websocket protocol error: invalid control frame")
		}
	}
	if plen > uint64(c.maxMsgSize) {
		return false, 0, nil, fmt.Errorf("websocket frame length %d exceeds cap %d", plen, c.maxMsgSize)
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}

	if plen > 0 {
		payload = make([]byte, int(plen))
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return false, 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i&3]
			}
		}
	}
	return fin, opcode, payload, nil
}

func dialWithOptionalProxy(ctx context.Context, target *url.URL, targetAddr string, useTLS bool, tlsCfg *tls.Config) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}

	httpProbeURL := *target
	if useTLS {
		httpProbeURL.Scheme = "https"
	} else {
		httpProbeURL.Scheme = "http"
	}
	proxyURL, err := http.ProxyFromEnvironment(&http.Request{URL: &httpProbeURL})
	if err != nil {
		return nil, fmt.Errorf("resolve proxy: %w", err)
	}

	var rawConn net.Conn
	if proxyURL != nil {
		proxyAddr := proxyURL.Host
		if proxyURL.Port() == "" {
			if proxyURL.Scheme == "https" {
				proxyAddr = net.JoinHostPort(proxyURL.Hostname(), "443")
			} else {
				proxyAddr = net.JoinHostPort(proxyURL.Hostname(), "80")
			}
		}
		rawConn, err = dialer.DialContext(ctx, "tcp", proxyAddr)
		if err != nil {
			return nil, fmt.Errorf("dial proxy %s: %w", proxyAddr, err)
		}
		connectReq := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n", targetAddr, targetAddr)
		if proxyURL.User != nil {
			pw, _ := proxyURL.User.Password()
			cred := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.Username() + ":" + pw))
			connectReq += "Proxy-Authorization: Basic " + cred + "\r\n"
		}
		connectReq += "\r\n"
		if _, err := io.WriteString(rawConn, connectReq); err != nil {
			_ = rawConn.Close()
			return nil, fmt.Errorf("proxy CONNECT write: %w", err)
		}
		pbr := bufio.NewReader(rawConn)
		resp, err := http.ReadResponse(pbr, &http.Request{Method: http.MethodConnect})
		if err != nil {
			_ = rawConn.Close()
			return nil, fmt.Errorf("proxy CONNECT response: %w", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			_ = rawConn.Close()
			return nil, fmt.Errorf("proxy CONNECT rejected: HTTP %d", resp.StatusCode)
		}
	} else {
		rawConn, err = dialer.DialContext(ctx, "tcp", targetAddr)
		if err != nil {
			return nil, err
		}
	}

	if !useTLS {
		return rawConn, nil
	}
	var cfg *tls.Config
	if tlsCfg != nil {
		cfg = tlsCfg.Clone()
	} else {
		cfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if cfg.ServerName == "" {
		cfg.ServerName = target.Hostname()
	}
	tlsConn := tls.Client(rawConn, cfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("tls handshake: %w", err)
	}
	return tlsConn, nil
}

func parseWSURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid websocket URL %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "ws", "wss":
		u.Scheme = strings.ToLower(u.Scheme)
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return nil, fmt.Errorf("unsupported websocket URL scheme %q", u.Scheme)
	}
	return u, nil
}

func computeWSAccept(key string) string {
	h := sha1.New() //nolint:gosec // RFC 6455 §1.3
	_, _ = h.Write([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func headerContainsToken(hdr, token string) bool {
	for _, part := range strings.Split(hdr, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func writeFull(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}
