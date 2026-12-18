package rest

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// RouteLabels are the labels of the request metrics of a route.
type RouteLabels struct {
	// Custom is the name given with [route.WithCustomMetric].
	Custom string
	// Resource is the resource the route belongs to.
	Resource string
}

// Instrument measures the requests of the router: count by method,
// resource, status and custom name of the route, duration, and requests in
// flight. A handler that panics is counted as a 500 (499 for
// [http.ErrAbortHandler]), then the panic goes on. An upgraded WebSocket is
// counted when it is upgraded, with status 101.
func Instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		holder := &routeHolder{labels: RouteLabels{Resource: unmatchedResource, Custom: noCustom}}
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK, method: metricMethod(r.Method), route: holder}
		RequestsInFlight.Inc()
		defer func() {
			p := recover()
			if p != nil {
				sw.status = http.StatusInternalServerError
				if p == http.ErrAbortHandler { //nolint:errorlint,err113 // the sentinel value net/http panics with
					sw.status = statusClientClosedRequest
				}
			}
			if !sw.hijacked {
				RequestsInFlight.Dec()
				RequestsDurationSeconds.Since(start, sw.method, holder.labels.Resource, holder.labels.Custom)
				RequestsTotal.Inc(sw.method, holder.labels.Resource, sw.status, holder.labels.Custom)
			}
			if p != nil {
				panic(p)
			}
		}()
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), routeKey{}, holder)))
	})
}

// RouteMiddleware tells [Instrument] which route the request matched, by
// the name it was registered with in `labels`: it runs only for matched
// routes, and a matched route without labels counts as other.
func RouteMiddleware(labels map[string]RouteLabels) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if holder, ok := r.Context().Value(routeKey{}).(*routeHolder); ok {
				holder.labels = RouteLabels{Resource: otherResource, Custom: noCustom}
				if cur := mux.CurrentRoute(r); cur != nil {
					if l, found := labels[cur.GetName()]; found {
						holder.labels = l
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

const (
	// unmatchedResource is the resource label of requests that match no route.
	unmatchedResource = "unmatched"
	// otherResource is the resource label of routes registered without one
	// (the specifications, Swagger UI).
	otherResource = "other"
	// noCustom is the custom label of routes without a custom name.
	noCustom = "N/A"
	// statusClientClosedRequest is the status of a request its handler
	// aborted, as the client went away.
	statusClientClosedRequest = 499
)

// routeKey is the context key of the [routeHolder] of a request.
type routeKey struct{}

// routeHolder receives the labels of the route a request matched, set by
// [RouteMiddleware] once the router has matched it.
type routeHolder struct{ labels RouteLabels }

// metricMethod is the method as a label: other for what is not a standard
// one, which a client can make up.
func metricMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions:
		return method
	}
	if strings.TrimSpace(method) == "" {
		return http.MethodGet
	}
	return "other"
}

// statusWriter remembers the status written to the client.
type statusWriter struct {
	http.ResponseWriter

	status      int
	wroteHeader bool
	hijacked    bool
	// method and route label the request when it is counted on a hijack.
	method string
	route  *routeHolder
}

// WriteHeader records the status, then writes it.
func (w *statusWriter) WriteHeader(status int) {
	if !w.wroteHeader && status >= 200 {
		w.status, w.wroteHeader = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write writes the body, with the implicit 200 status.
func (w *statusWriter) Write(b []byte) (int, error) {
	w.wroteHeader = true
	return w.ResponseWriter.Write(b)
}

// Flush flushes the underlying writer.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack hands the connection over (WebSocket upgrades): the request is
// counted then, as switching protocols, and no longer in flight.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	conn, rw, err := h.Hijack()
	if err == nil {
		w.hijacked, w.status = true, http.StatusSwitchingProtocols
		RequestsInFlight.Dec()
		RequestsTotal.Inc(w.method, w.route.labels.Resource, w.status, w.route.labels.Custom)
	}
	return conn, rw, err
}

// Unwrap is the underlying writer, for [http.ResponseController].
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
