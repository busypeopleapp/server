package caldav

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
)

// maxBodySize bounds a request body.
const maxBodySize = 1 << 20

// kind is what a path names.
type kind int

const (
	kindRoot kind = iota
	kindPrincipal
	kindHome
	kindCollection
	kindObject
)

// target is a resource of a request: what it is, its collection and
// object names.
type target struct {
	kind       kind
	collection string
	object     string
}

// request is a request of a signed-in account, with the snapshots it
// read.
type request struct {
	h         *Handler
	ctx       context.Context
	acc       calendars.DavAccount
	snapshots map[string]calendars.DavSnapshot
	listed    []calendars.DavCollection
}

// ServeHTTP serves CalDAV, read-only, and measures the request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	h.serve(sw, r)
	method := metricMethod(r.Method)
	RequestsTotal.Inc(method, sw.status)
	RequestsDurationSeconds.Since(start, method)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == WellKnownPath {
		http.Redirect(w, r, Path+"/", http.StatusMovedPermanently)
		return
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("DAV", "1, 3, calendar-access")
		w.Header().Set("Allow", allowed)
		w.WriteHeader(http.StatusOK)
		return
	}
	username, password, ok := r.BasicAuth()
	if !ok {
		unauthorized(w)
		return
	}
	acc, err := h.calendars.DavSignIn(r.Context(), username, password)
	if errors.Is(err, calendars.ErrDavUnauthorized) {
		RequestsSignInFailuresTotal.Inc()
		unauthorized(w)
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	t, ok := h.route(r.URL.EscapedPath(), acc)
	if !ok {
		http.NotFound(w, r)
		return
	}
	req := &request{h: h, ctx: r.Context(), acc: acc, snapshots: map[string]calendars.DavSnapshot{}}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	switch r.Method {
	case "PROPFIND":
		err = req.propfind(w, r, t)
	case "REPORT":
		err = req.report(w, r, t)
	case http.MethodGet, http.MethodHead:
		err = req.get(w, r, t)
	default:
		w.Header().Set("Allow", allowed)
		writeError(w, http.StatusForbidden, "need-privileges")
		return
	}
	switch {
	case errors.Is(err, calendars.ErrNoSuchCalendar), errors.Is(err, errNotFound):
		http.NotFound(w, r)
	case errors.Is(err, errBadRequest):
		http.Error(w, "bad request", http.StatusBadRequest)
	case err != nil:
		h.fail(w, err)
	}
}

// allowed are the methods served: reads only.
const allowed = "OPTIONS, GET, HEAD, PROPFIND, REPORT"

var (
	errNotFound   = errors.New("not found")
	errBadRequest = errors.New("bad request")
)

// route reads what a path names, for the account: the paths of another
// member are not found.
func (h *Handler) route(p string, acc calendars.DavAccount) (target, bool) {
	rest, ok := strings.CutPrefix(p, Path)
	if !ok {
		return target{}, false
	}
	var parts []string
	for s := range strings.SplitSeq(rest, "/") {
		if s != "" {
			parts = append(parts, s)
		}
	}
	user := acc.User.String()
	switch {
	case len(parts) == 0:
		return target{kind: kindRoot}, true
	case len(parts) == 2 && parts[0] == "principals" && parts[1] == user:
		return target{kind: kindPrincipal}, true
	case len(parts) >= 2 && len(parts) <= 4 && parts[0] == "calendars" && parts[1] == user:
		t := target{kind: kindHome + kind(len(parts)-2)}
		if len(parts) > 2 {
			t.collection = parts[2]
		}
		if len(parts) > 3 {
			object, err := url.PathUnescape(parts[3])
			if err != nil {
				return target{}, false
			}
			t.object = url.PathEscape(object)
		}
		return t, true
	}
	return target{}, false
}

// propfind serves PROPFIND, at depth 0 or 1 (infinity reads as 1).
func (r *request) propfind(w http.ResponseWriter, hr *http.Request, t target) error {
	body, err := parseBody(hr.Body)
	if err != nil {
		return errBadRequest
	}
	names := requested(body)
	deep := hr.Header.Get("Depth") != "0"
	var out []response
	switch t.kind {
	case kindRoot, kindPrincipal, kindHome:
		out = append(out, r.respond(r.href(t), r.props(t, nil), names))
		if t.kind == kindHome && deep {
			if out, err = r.collectionResponses(out, names); err != nil {
				return err
			}
		}
	case kindCollection:
		if _, err = r.collection(t.collection); err != nil {
			return err
		}
		out = append(out, r.respond(r.href(t), r.props(t, nil), names))
		if deep {
			if out, err = r.objectResponses(out, t.collection, names); err != nil {
				return err
			}
		}
	case kindObject:
		o, objErr := r.object(t)
		if objErr != nil {
			return objErr
		}
		out = append(out, r.objectResponse(t.collection, o, names))
	}
	writeMultistatus(w, out, "")
	return nil
}

// collectionResponses adds the account's collections to a PROPFIND.
func (r *request) collectionResponses(out []response, names []xml.Name) ([]response, error) {
	collections, err := r.collections()
	if err != nil {
		return nil, err
	}
	for _, c := range collections {
		ct := target{kind: kindCollection, collection: c.Name}
		out = append(out, r.respond(r.href(ct), r.props(ct, nil), names))
	}
	return out, nil
}

// objectResponses adds the objects of a collection to a PROPFIND.
func (r *request) objectResponses(out []response, collection string, names []xml.Name) ([]response, error) {
	s, err := r.snapshot(collection)
	if err != nil {
		return nil, err
	}
	for k := range s.Objects {
		out = append(out, r.objectResponse(collection, &s.Objects[k], names))
	}
	return out, nil
}

// report serves the calendar-multiget, calendar-query and
// sync-collection reports of a collection.
func (r *request) report(w http.ResponseWriter, hr *http.Request, t target) error {
	body, err := parseBody(hr.Body)
	if err != nil || body == nil {
		return errBadRequest
	}
	if t.kind != kindCollection {
		return errNotFound
	}
	if _, err = r.collection(t.collection); err != nil {
		return err
	}
	s, err := r.snapshot(t.collection)
	if err != nil {
		return err
	}
	names := requested(body)
	var out []response
	switch {
	case is(body.name, nsCalDAV, "calendar-multiget"):
		for _, c := range body.children {
			if !is(c.name, nsDAV, "href") {
				continue
			}
			ref := strings.TrimSpace(c.text)
			o, objErr := r.object(target{kind: kindObject, collection: t.collection, object: objectName(ref)})
			if objErr != nil {
				out = append(out, response{href: ref, status: http.StatusNotFound})
				continue
			}
			out = append(out, r.objectResponse(t.collection, o, names))
		}
	case is(body.name, nsCalDAV, "calendar-query"):
		// Every object, unfiltered: a superset of what the query asks.
		for k := range s.Objects {
			out = append(out, r.objectResponse(t.collection, &s.Objects[k], names))
		}
	case is(body.name, nsDAV, "sync-collection"):
		return r.sync(w, body, t, s, names)
	default:
		writeError(w, http.StatusForbidden, "supported-report")
		return nil
	}
	writeMultistatus(w, out, "")
	return nil
}

// sync serves a sync-collection report: everything for an initial sync,
// else what changed since the token.
func (r *request) sync(
	w http.ResponseWriter,
	body *node,
	t target,
	s calendars.DavSnapshot,
	names []xml.Name,
) error {
	since := ""
	if n := body.child(nsDAV, "sync-token"); n != nil {
		since = strings.TrimSpace(n.text)
	}
	updated, deleted := s.Objects, []string(nil)
	if since != "" {
		var err error
		updated, deleted, err = r.h.calendars.DavChanges(r.ctx, r.acc, s, since)
		if errors.Is(err, calendars.ErrInvalidSyncToken) {
			RequestsSyncsTotal.Inc("invalid_token")
			writeError(w, http.StatusForbidden, "valid-sync-token")
			return nil
		}
		if err != nil {
			return err
		}
		RequestsSyncsTotal.Inc("incremental")
	} else {
		RequestsSyncsTotal.Inc("full")
	}
	out := make([]response, 0, len(updated)+len(deleted))
	for k := range updated {
		out = append(out, r.objectResponse(t.collection, &updated[k], names))
	}
	for _, name := range deleted {
		out = append(out, response{href: r.href(target{kind: kindObject, collection: t.collection, object: name}),
			status: http.StatusNotFound})
	}
	writeMultistatus(w, out, s.Token)
	return nil
}

// get serves an object as iCalendar.
func (r *request) get(w http.ResponseWriter, hr *http.Request, t target) error {
	if t.kind != kindObject {
		w.Header().Set("Allow", allowed)
		http.Error(w, "not a calendar object", http.StatusMethodNotAllowed)
		return nil
	}
	o, err := r.object(t)
	if err != nil {
		return err
	}
	etag := `"` + o.ETag + `"`
	w.Header().Set("ETag", etag)
	if hr.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(o.Data)))
	w.WriteHeader(http.StatusOK)
	if hr.Method != http.MethodHead {
		_, _ = w.Write(o.Data)
	}
	return nil
}

// collections lists the account's collections, once per request.
func (r *request) collections() ([]calendars.DavCollection, error) {
	if r.listed == nil {
		listed, err := r.h.calendars.DavCollections(r.ctx, r.acc)
		if err != nil {
			return nil, err
		}
		r.listed = append([]calendars.DavCollection{}, listed...)
	}
	return r.listed, nil
}

// collection is one of the account's collections; [errNotFound] for any
// other.
func (r *request) collection(name string) (calendars.DavCollection, error) {
	collections, err := r.collections()
	if err != nil {
		return calendars.DavCollection{}, err
	}
	for _, c := range collections {
		if c.Name == name {
			return c, nil
		}
	}
	return calendars.DavCollection{}, errNotFound
}

// snapshot reads a collection now, once per request.
func (r *request) snapshot(name string) (calendars.DavSnapshot, error) {
	if s, ok := r.snapshots[name]; ok {
		return s, nil
	}
	s, err := r.h.calendars.DavSnapshot(r.ctx, r.acc, name)
	if err != nil {
		return calendars.DavSnapshot{}, err
	}
	r.snapshots[name] = s
	return s, nil
}

// object is an object of one of the account's collections.
func (r *request) object(t target) (*calendars.DavObject, error) {
	if _, err := r.collection(t.collection); err != nil {
		return nil, err
	}
	s, err := r.snapshot(t.collection)
	if err != nil {
		return nil, err
	}
	for k := range s.Objects {
		if s.Objects[k].Name == t.object {
			return &s.Objects[k], nil
		}
	}
	return nil, errNotFound
}

// href is the path of a resource of the account.
func (r *request) href(t target) string {
	user := r.acc.User.String()
	switch t.kind {
	case kindPrincipal:
		return Path + "/principals/" + user + "/"
	case kindHome:
		return Path + "/calendars/" + user + "/"
	case kindCollection:
		return Path + "/calendars/" + user + "/" + t.collection + "/"
	case kindObject:
		return Path + "/calendars/" + user + "/" + t.collection + "/" + t.object
	case kindRoot:
	}
	return Path + "/"
}

// respond answers the properties asked of a resource: all it has when
// none are named.
func (r *request) respond(ref string, props map[xml.Name]func() (string, bool), names []xml.Name) response {
	out := response{href: ref}
	if names == nil {
		for name, value := range props {
			if is(name, nsCalDAV, "calendar-data") {
				continue // never part of allprop
			}
			if v, ok := value(); ok {
				out.found = append(out.found, prop{name: name, value: v})
			}
		}
		return out
	}
	for _, name := range names {
		if value, ok := props[name]; ok {
			if v, has := value(); has {
				out.found = append(out.found, prop{name: name, value: v})
				continue
			}
		}
		out.missing = append(out.missing, name)
	}
	return out
}

// objectResponse answers the properties asked of an object.
func (r *request) objectResponse(collection string, o *calendars.DavObject, names []xml.Name) response {
	t := target{kind: kindObject, collection: collection, object: o.Name}
	return r.respond(r.href(t), r.props(t, o), names)
}

// unauthorized asks for the email and an app password.
func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="BusyPeople", charset="UTF-8"`)
	http.Error(w, "sign in with your email and an app password", http.StatusUnauthorized)
}

// objectName is the object name an href ends with, as served.
func objectName(ref string) string {
	if u, err := url.Parse(ref); err == nil {
		ref = u.Path
	}
	name, err := url.PathUnescape(path.Base(ref))
	if err != nil {
		return ""
	}
	return url.PathEscape(name)
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	h.logger.Warn("failed to serve CalDAV", zap.Error(err))
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// metricMethod is the method as a label: other for a method CalDAV does
// not serve, which a client can make up.
func metricMethod(method string) string {
	switch method {
	case http.MethodOptions, http.MethodGet, http.MethodHead, "PROPFIND", "REPORT":
		return method
	}
	return "other"
}

// statusWriter remembers the status written to the client.
type statusWriter struct {
	http.ResponseWriter

	status      int
	wroteHeader bool
}

// WriteHeader records the status, then writes it.
func (w *statusWriter) WriteHeader(status int) {
	if !w.wroteHeader {
		w.status, w.wroteHeader = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write writes the body, with the implicit 200 status.
func (w *statusWriter) Write(b []byte) (int, error) {
	w.wroteHeader = true
	return w.ResponseWriter.Write(b)
}

// Unwrap is the underlying writer, for [http.ResponseController].
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
