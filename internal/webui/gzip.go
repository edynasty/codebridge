package webui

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

// gzipMiddleware compresses eligible JSON/text/SVG responses when the client
// advertises Accept-Encoding: gzip. HEAD requests, 204/304 responses, already
// encoded bodies, attachment downloads (ZIP/tar.gz), non-compressible types,
// and payloads smaller than 512 bytes pass through untouched.
func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead ||
			strings.TrimSpace(r.Header.Get("Upgrade")) != "" ||
			!acceptsGzip(r.Header.Values("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		grw := &gzipResponseWriter{ResponseWriter: w}
		defer grw.Close()
		next.ServeHTTP(grw, r)
	})
}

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
				for _, param := range strings.Split(token[semi+1:], ";") {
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
	case "application/json", "application/problem+json",
		"text/html", "text/css", "text/plain",
		"application/javascript", "text/javascript",
		"image/svg+xml":
		return true
	default:
		return strings.HasSuffix(ct, "+json")
	}
}

func isAttachment(cd string) bool {
	return strings.Contains(strings.ToLower(cd), "attachment")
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

	if code < 200 || code == http.StatusNoContent || code == http.StatusNotModified ||
		w.Header().Get("Content-Encoding") != "" ||
		isAttachment(w.Header().Get("Content-Disposition")) {
		w.bypass = true
		w.ResponseWriter.WriteHeader(code)
		return
	}

	if ct := w.Header().Get("Content-Type"); ct != "" && !isCompressibleContentType(ct) {
		w.bypass = true
		w.ResponseWriter.WriteHeader(code)
		return
	}

	if clStr := strings.TrimSpace(w.Header().Get("Content-Length")); clStr != "" {
		if cl, err := strconv.Atoi(clStr); err == nil && cl < minGzipResponseBytes {
			w.bypass = true
			w.ResponseWriter.WriteHeader(code)
			return
		}
	}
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
	// Double-check headers set lazily before first Write.
	if w.Header().Get("Content-Encoding") != "" ||
		isAttachment(w.Header().Get("Content-Disposition")) ||
		(w.Header().Get("Content-Type") != "" && !isCompressibleContentType(w.Header().Get("Content-Type"))) {
		w.bypass = true
		if w.buf.Len() > 0 {
			w.ResponseWriter.WriteHeader(w.statusCode)
			_, _ = w.ResponseWriter.Write(w.buf.Bytes())
			w.buf.Reset()
		} else {
			w.ResponseWriter.WriteHeader(w.statusCode)
		}
		return w.ResponseWriter.Write(p)
	}

	w.buf.Write(p)
	if w.buf.Len() >= minGzipResponseBytes {
		if err := w.startGzip(); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (w *gzipResponseWriter) startGzip() error {
	h := w.Header()
	appendVaryHeader(h, "Accept-Encoding")
	h.Set("Content-Encoding", "gzip")
	h.Del("Content-Length")
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	w.ResponseWriter.WriteHeader(w.statusCode)

	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(w.ResponseWriter)
	w.gw = gw
	w.compressing = true

	if w.buf.Len() > 0 {
		_, err := gw.Write(w.buf.Bytes())
		w.buf.Reset()
		return err
	}
	return nil
}

func (w *gzipResponseWriter) Flush() {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.compressing && w.gw != nil {
		_ = w.gw.Flush()
	} else if !w.bypass && w.buf.Len() > 0 {
		w.bypass = true
		w.ResponseWriter.WriteHeader(w.statusCode)
		_, _ = w.ResponseWriter.Write(w.buf.Bytes())
		w.buf.Reset()
	}
	if fl, ok := w.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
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
	if !w.bypass && w.wroteHeader && w.buf.Len() > 0 {
		appendVaryHeader(w.Header(), "Accept-Encoding")
		w.ResponseWriter.WriteHeader(w.statusCode)
		_, _ = w.ResponseWriter.Write(w.buf.Bytes())
		w.buf.Reset()
	}
}
