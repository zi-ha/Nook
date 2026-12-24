package api

import (
	"compress/gzip"
	"net/http"
	"strings"
	"sync"
)

// gzipMiddleware compresses JSON/XML/text responses (series lists, metadata,
// OPDS feeds, JS/CSS) when the client accepts gzip. Images and range requests
// pass through untouched.
func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.Header.Get("Range") != "" ||
			!strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: w}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}

var gzipPool = sync.Pool{
	New: func() any {
		zw, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
		return zw
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	zw       *gzip.Writer
	decided  bool
	compress bool
	wrote    bool
}

func compressibleType(ct string) bool {
	ct = strings.ToLower(ct)
	if strings.Contains(ct, "image/") && !strings.Contains(ct, "svg") {
		return false
	}
	switch {
	case strings.HasPrefix(ct, "application/json"),
		strings.Contains(ct, "+json"),
		strings.HasPrefix(ct, "text/"),
		strings.HasPrefix(ct, "application/atom+xml"),
		strings.HasPrefix(ct, "application/xml"),
		strings.HasPrefix(ct, "application/javascript"),
		strings.HasPrefix(ct, "application/xhtml+xml"),
		strings.Contains(ct, "svg"):
		return true
	}
	return false
}

func (w *gzipResponseWriter) decide(status int) {
	if w.decided {
		return
	}
	w.decided = true
	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified {
		return
	}
	if w.Header().Get("Content-Encoding") != "" {
		return
	}
	if !compressibleType(w.Header().Get("Content-Type")) {
		return
	}
	w.compress = true
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Add("Vary", "Accept-Encoding")
	w.Header().Del("Content-Length")
	w.Header().Del("Accept-Ranges")
	zw := gzipPool.Get().(*gzip.Writer)
	zw.Reset(w.ResponseWriter)
	w.zw = zw
}

func (w *gzipResponseWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.decide(status)
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	if w.compress {
		return w.zw.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

// Flush passes through for handlers that stream.
func (w *gzipResponseWriter) Flush() {
	if w.compress && w.zw != nil {
		_ = w.zw.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *gzipResponseWriter) close() {
	if w.zw != nil {
		_ = w.zw.Close()
		gzipPool.Put(w.zw)
		w.zw = nil
	}
}
