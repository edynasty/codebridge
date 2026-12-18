package mcphub

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const minGzipResponseBytes = 512

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return gw
	},
}

// gzipMiddleware compresses eligible JSON/text responses when the client
// advertises Accept-Encoding: gzip. Streaming SSE (text/event-stream),
// WebSocket upgrades, HEAD requests, already-encoded bodies, and tiny payloads
// (< 512 bytes) pass through untouched.
func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead ||
			isUpgradeRequest(r) ||
			isSSEEndpointPath(r.URL.Path) ||
			!acceptsGzip(r.Header.Values("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}

		grw := &gzipResponseWriter{
			ResponseWriter: w,
		}
		defer grw.Close()
		next.ServeHTTP(grw, r)
	})
}

func isUpgradeRequest(r *http.Request) bool {
	return strings.TrimSpace(r.Header.Get("Upgrade")) != ""
}

func isSSEEndpointPath(p string) bool {
	return p == "/sse" || strings.HasSuffix(p, "/sse")
}

// acceptsGzip checks RFC 9110 Accept-Encoding values for gzip with q > 0.
func acceptsGzip(values []string) bool {
	if len(values) == 0 {
		return false
	}
	gzipExplicit := false
	gzipAllowed := false
	wildcardAllowed := false
	for _, header := range values {
		for _, part := range strings.Split(header, ",") {
			token := strings.TrimSpace(part)
			if token == "" {
				continue
			}
			encoding := token
			q := 1.0
			if semi := strings.IndexByte(token, ';'); semi >= 0 {
				encoding = strings.TrimSpace(token[:semi])
				params := token[semi+1:]
				for _, param := range strings.Split(params, ";") {
					kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
					if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
						if parsed, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64); err == nil {
							q = parsed
						}
					}
				}
			}
			switch strings.ToLower(encoding) {
			case "gzip", "x-gzip":
				gzipExplicit = true
				gzipAllowed = q > 0
			case "*":
				if q > 0 {
					wildcardAllowed = true
				}
			}
		}
	}
	if gzipExplicit {
		return gzipAllowed
	}
	return wildcardAllowed
}

func isCompressibleContentType(ct string) bool {
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = ct[:semi]
	}
	ct = strings.ToLower(strings.TrimSpace(ct))
	switch ct {
	case "application/json", "application/problem+json", "text/plain", "text/html":
		return true
	default:
		return strings.HasSuffix(ct, "+json")
	}
}

func appendVaryHeader(h http.Header, token string) {
	for _, existing := range h.Values("Vary") {
		for _, part := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return
			}
		}
	}
	h.Add("Vary", token)
}

type gzipResponseWriter struct {
	http.ResponseWriter

	statusCode  int
	wroteHeader bool
	bypass      bool
	compressing bool
	buf         bytes.Buffer
	gw          *gzip.Writer
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.statusCode = code

	// Non-body statuses or already-encoded responses pass straight through.
	if code < 200 || code == http.StatusNoContent || code == http.StatusNotModified ||
		w.Header().Get("Content-Encoding") != "" {
		w.bypass = true
		w.ResponseWriter.WriteHeader(code)
		return
	}

	ct := w.Header().Get("Content-Type")
	if ct != "" && !isCompressibleContentType(ct) {
		w.bypass = true
		w.ResponseWriter.WriteHeader(code)
		return
	}
	// If Content-Length is already known and small, skip buffering and pass through.
	if clStr := strings.TrimSpace(w.Header().Get("Content-Length")); clStr != "" {
		if cl, err := strconv.Atoi(clStr); err == nil && cl < minGzipResponseBytes {
			w.bypass = true
			w.ResponseWriter.WriteHeader(code)
			return
		}
	}
	// Delay committing headers until we know whether body >= minGzipResponseBytes
	// (or until Flush / Close).
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", http.DetectContentType(p))
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.bypass {
		return w.ResponseWriter.Write(p)
	}
	if w.compressing {
		return w.gw.Write(p)
	}
	if len(p) == 0 {
		return 0, nil
	}
	// Check Content-Type again in case handler set it after WriteHeader? (rare)
	if ct := w.Header().Get("Content-Type"); ct != "" && !isCompressibleContentType(ct) {
		if err := w.flushRawBypass(); err != nil {
			return 0, err
		}
		return w.ResponseWriter.Write(p)
	}

	if w.buf.Len()+len(p) < minGzipResponseBytes {
		return w.buf.Write(p)
	}

	if err := w.startGzip(); err != nil {
		return 0, err
	}
	if w.buf.Len() > 0 {
		if _, err := w.gw.Write(w.buf.Bytes()); err != nil {
			return 0, err
		}
		w.buf.Reset()
	}
	return w.gw.Write(p)
}

func (w *gzipResponseWriter) startGzip() error {
	h := w.Header()
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	appendVaryHeader(h, "Accept-Encoding")
	code := w.statusCode
	if code == 0 {
		code = http.StatusOK
	}
	w.ResponseWriter.WriteHeader(code)
	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(w.ResponseWriter)
	w.gw = gw
	w.compressing = true
	return nil
}

func (w *gzipResponseWriter) flushRawBypass() error {
	w.bypass = true
	code := w.statusCode
	if code == 0 {
		code = http.StatusOK
	}
	w.ResponseWriter.WriteHeader(code)
	if w.buf.Len() > 0 {
		_, err := w.ResponseWriter.Write(w.buf.Bytes())
		w.buf.Reset()
		return err
	}
	return nil
}

func (w *gzipResponseWriter) Flush() {
	if w.compressing && w.gw != nil {
		_ = w.gw.Flush()
	} else if !w.bypass && w.wroteHeader {
		_ = w.flushRawBypass()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *gzipResponseWriter) Close() {
	if w.compressing && w.gw != nil {
		_ = w.gw.Close()
		w.gw.Reset(io.Discard)
		gzipWriterPool.Put(w.gw)
		w.gw = nil
		return
	}
	if !w.bypass && w.wroteHeader {
		_ = w.flushRawBypass()
	}
}
