package caldav_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/caldav"
	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	caldavMocks "busypeople.tech/server/testhelpers/mocks/internals/caldav"
)

func TestHandler(t *testing.T) {
	me := types.NewIDV7Random()
	acc := calendars.DavAccount{Workspace: types.NewIDV7Random(), User: me, Email: "me@example.com",
		Locale: i18n.DefaultLocale}
	home := "/dav/calendars/" + me.String() + "/"
	work := calendars.DavCollection{Name: types.NewIDV7Random().String(), DisplayName: "Work & co", Color: "#3927be"}
	object := calendars.DavObject{
		Name: "weekly@test.ics",
		ETag: "abc",
		Data: []byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"),
	}
	snapshot := calendars.DavSnapshot{Collection: work, Token: "urn:busypeople:sync:1", CTag: "1",
		Objects: []calendars.DavObject{object}}

	// serve sends a request as `me`, signed in, or not with "".
	serve := func(t *testing.T, m *caldavMocks.Calendars, method, path, body string, header ...string) *http.Response {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		for k := 0; k+1 < len(header); k += 2 {
			r.Header.Set(header[k], header[k+1])
		}
		r.SetBasicAuth("me@example.com", "secret")
		m.EXPECT().DavSignIn(mock.Anything, "me@example.com", "secret").Return(acc, nil).Maybe()
		w := httptest.NewRecorder()
		caldav.New(m, zap.NewNop()).ServeHTTP(w, r)
		return w.Result()
	}
	read := func(t *testing.T, res *http.Response) string {
		t.Helper()
		b, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return string(b)
	}
	withCollections := func(m *caldavMocks.Calendars) {
		m.EXPECT().DavCollections(mock.Anything, acc).Return([]calendars.DavCollection{work}, nil).Maybe()
		m.EXPECT().DavSnapshot(mock.Anything, acc, work.Name).Return(snapshot, nil).Maybe()
	}

	t.Run("discovery: well-known, OPTIONS without credentials, 401 with wrong ones", func(t *testing.T) {
		m := caldavMocks.NewCalendars(t)
		h := caldav.New(m, zap.NewNop())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "PROPFIND", caldav.WellKnownPath, nil))
		assert.Equal(t, http.StatusMovedPermanently, w.Code)
		assert.Equal(t, "/dav/", w.Header().Get("Location"))

		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/dav/", nil))
		assert.Equal(t, "1, 3, calendar-access", w.Header().Get("DAV"))

		w = httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), "PROPFIND", "/dav/", nil)
		r.SetBasicAuth("me@example.com", "wrong")
		m.EXPECT().DavSignIn(mock.Anything, "me@example.com", "wrong").Return(calendars.DavAccount{},
			calendars.ErrDavUnauthorized).Once()
		failures := testhelpers.WatchMetric(t, "bp_caldav_requests_sign_in_failures_total")
		unauthorized := testhelpers.WatchMetric(t, "bp_caldav_requests_total", "method", "PROPFIND", "status", "401")
		timed := testhelpers.WatchMetric(t, "bp_caldav_requests_duration_seconds", "method", "PROPFIND")
		h.ServeHTTP(w, r)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Basic")
		failures(1)
		unauthorized(1)
		timed(1)
	})

	t.Run("the principal leads to the home, which lists the collections", func(t *testing.T) {
		m := caldavMocks.NewCalendars(t)
		withCollections(m)
		res := serve(t, m, "PROPFIND", "/dav/principals/"+me.String()+"/",
			`<d:propfind xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:prop><c:calendar-home-set/>`+
				`<c:schedule-inbox-URL/></d:prop></d:propfind>`, "Depth", "0")
		assert.Equal(t, http.StatusMultiStatus, res.StatusCode)
		body := read(t, res)
		assert.Contains(t, body, "<c:calendar-home-set><d:href>"+home+"</d:href></c:calendar-home-set>")
		assert.Contains(t, body, "<c:schedule-inbox-URL/></d:prop><d:status>HTTP/1.1 404 Not Found")

		body = read(t, serve(t, m, "PROPFIND", home,
			`<d:propfind xmlns:d="DAV:" xmlns:cs="http://calendarserver.org/ns/" xmlns:ic="http://apple.com/ns/ical/">`+
				`<d:prop><d:displayname/><cs:getctag/><ic:calendar-color/><d:current-user-privilege-set/></d:prop>`+
				`</d:propfind>`, "Depth", "1"))
		assert.Contains(t, body, "<d:href>"+home+work.Name+"/</d:href>")
		assert.Contains(t, body, "<d:displayname>Work &amp; co</d:displayname>")
		assert.Contains(t, body, "<cs:getctag>1</cs:getctag>")
		assert.Contains(t, body, "<ic:calendar-color>#3927be</ic:calendar-color>")
		assert.Contains(t, body, "<d:privilege><d:read/></d:privilege>")
		assert.NotContains(t, body, "<d:write")
	})

	t.Run("objects: listing, multiget, GET", func(t *testing.T) {
		m := caldavMocks.NewCalendars(t)
		withCollections(m)
		collection := home + work.Name + "/"
		body := read(t, serve(t, m, "PROPFIND", collection,
			`<d:propfind xmlns:d="DAV:"><d:prop><d:getetag/></d:prop></d:propfind>`, "Depth", "1"))
		assert.Contains(t, body, "<d:href>"+collection+object.Name+"</d:href>")
		assert.Contains(t, body, "<d:getetag>&#34;abc&#34;</d:getetag>")

		body = read(t, serve(t, m, "REPORT", collection,
			`<c:calendar-multiget xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:prop><c:calendar-data/>`+
				`</d:prop><d:href>`+collection+`weekly@test.ics</d:href><d:href>`+collection+`gone.ics</d:href>`+
				`</c:calendar-multiget>`))
		assert.Contains(t, body, "<c:calendar-data>BEGIN:VCALENDAR")
		assert.Contains(t, body, "gone.ics</d:href><d:status>HTTP/1.1 404 Not Found</d:status>")

		res := serve(t, m, http.MethodGet, collection+object.Name, "")
		assert.Equal(t, http.StatusOK, res.StatusCode)
		assert.Equal(t, `"abc"`, res.Header.Get("ETag"))
		assert.Equal(t, string(object.Data), read(t, res))
		res = serve(t, m, http.MethodGet, collection+"weekly%40test.ics", "")
		assert.Equal(t, http.StatusOK, res.StatusCode, "however the client escapes the name")
		res = serve(t, m, http.MethodGet, collection+object.Name, "", "If-None-Match", `"abc"`)
		assert.Equal(t, http.StatusNotModified, res.StatusCode)
	})

	t.Run("sync: everything first, then the changes, or a full sync again", func(t *testing.T) {
		m := caldavMocks.NewCalendars(t)
		withCollections(m)
		collection := home + work.Name + "/"
		sync := func(token string) string {
			return `<d:sync-collection xmlns:d="DAV:"><d:sync-token>` + token + `</d:sync-token>` +
				`<d:sync-level>1</d:sync-level><d:prop><d:getetag/></d:prop></d:sync-collection>`
		}
		full := testhelpers.WatchMetric(t, "bp_caldav_requests_syncs_total", "result", "full")
		incremental := testhelpers.WatchMetric(t, "bp_caldav_requests_syncs_total", "result", "incremental")
		invalid := testhelpers.WatchMetric(t, "bp_caldav_requests_syncs_total", "result", "invalid_token")
		body := read(t, serve(t, m, "REPORT", collection, sync("")))
		full(1)
		assert.Contains(t, body, object.Name)
		assert.Contains(t, body, "<d:sync-token>urn:busypeople:sync:1</d:sync-token>")

		m.EXPECT().DavChanges(mock.Anything, acc, snapshot, "urn:busypeople:sync:0").
			Return(nil, []string{"old.ics"}, nil).Once()
		body = read(t, serve(t, m, "REPORT", collection, sync("urn:busypeople:sync:0")))
		incremental(1)
		assert.Contains(t, body, "old.ics</d:href><d:status>HTTP/1.1 404 Not Found</d:status>")
		assert.NotContains(t, body, object.Name)

		m.EXPECT().DavChanges(mock.Anything, acc, snapshot, "urn:old").
			Return(nil, nil, calendars.ErrInvalidSyncToken).Once()
		res := serve(t, m, "REPORT", collection, sync("urn:old"))
		assert.Equal(t, http.StatusForbidden, res.StatusCode)
		invalid(1)
		assert.Contains(t, read(t, res), "<d:valid-sync-token/>")
	})

	t.Run("read-only, and only one's own paths", func(t *testing.T) {
		m := caldavMocks.NewCalendars(t)
		withCollections(m)
		for _, method := range []string{http.MethodPut, http.MethodDelete, "PROPPATCH", "MKCALENDAR"} {
			res := serve(t, m, method, home+work.Name+"/"+object.Name, "x")
			assert.Equal(t, http.StatusForbidden, res.StatusCode, method)
		}
		res := serve(t, m, "PROPFIND", "/dav/calendars/"+types.NewIDV7Random().String()+"/", "")
		assert.Equal(t, http.StatusNotFound, res.StatusCode)
		res = serve(t, m, "PROPFIND", home+types.NewIDV7Random().String()+"/", "")
		assert.Equal(t, http.StatusNotFound, res.StatusCode, "a collection not of the account")
	})
}
