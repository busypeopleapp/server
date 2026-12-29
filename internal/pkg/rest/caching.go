package rest

import (
	"bufio"
	"net"
	"net/http"

	"github.com/go-http-utils/headers"
)

const (
	// noStoreErrors is the cache policy of every error.
	noStoreErrors = "no-store"
	// noStorePrivate is the cache policy of the resources given to
	// [Server.NoStore].
	noStorePrivate = "private, no-store"
)

// NoStore keeps every answer of a resource out of the caches, whichever
// route of it answers: for what is read with a secret sent in a header,
// where one URL gives different answers. It applies to all the routes of
// the resource, added before or after. Call it before the server starts.
func (s *Server) NoStore(resource string) {
	s.noStore[getResource(resource)] = struct{}{}
}

// withCachePolicy sets the cache policy of a resource before its handler
// runs.
func (s *Server) withCachePolicy(resource string, next http.HandlerFunc) http.HandlerFunc {
	resource = getResource(resource)
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.noStore[resource]; ok {
			w.Header().Set(headers.CacheControl, noStorePrivate)
		}
		next(w, r)
	}
}

// noStoreErrorsHandler sends every error of next with Cache-Control:
// no-store, whoever writes it: a route, a middleware, a raw handler or the
// router itself. Some errors are cacheable by default (RFC 9110, section
// 15.1), and browsers keep a 410 without an expiry.
func noStoreErrorsHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&errorWriter{ResponseWriter: w}, r)
	})
}

// errorWriter sets the cache policy of the errors written through it.
type errorWriter struct{ http.ResponseWriter }

// WriteHeader replaces the cache policy when the status is an error: the
// one already set was for the success answer.
func (w *errorWriter) WriteHeader(status int) {
	if status >= http.StatusBadRequest {
		w.Header().Set(headers.CacheControl, noStoreErrors)
	}
	w.ResponseWriter.WriteHeader(status)
}

// Flush flushes the underlying writer.
func (w *errorWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack hands the connection over (WebSocket upgrades).
func (w *errorWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return h.Hijack()
}

// Unwrap is the underlying writer, for [http.ResponseController].
func (w *errorWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
