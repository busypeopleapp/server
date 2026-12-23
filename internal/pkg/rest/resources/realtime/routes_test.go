package realtime_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	module "busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/realtime/changes"
	"busypeople.tech/server/internal/pkg/rest/resources/realtime"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Resource_HandlePostTicket(t *testing.T) {
	for kind, native := range map[string]bool{
		"web": false, "unknown": false, "": false, "nonsense": false,
		"cli": true, "desktop": true, "android": true, "iphone": true, "ipad": true,
	} {
		t.Run("a "+kind+" session's ticket", func(t *testing.T) {
			user, session := types.NewIDV7Random(), types.NewIDV7Random()
			r, m := getInstance(t)
			expires := time.Now().Add(module.TicketTTL)
			m.realtime.EXPECT().CreateTicket(mock.Anything, user, session, native).Return("tkt", expires, nil).Once()

			ctx := authctx.WithSession(t.Context(), &repository.Session{ID: session, User: user, ClientKind: kind})
			var in realtime.PostTicketInput
			in.User = testhelpers.GetTestUser(t, user)
			resp, err := r.HandlePostTicket(ctx, in)
			require.NoError(t, err)
			assert.Equal(t, http.StatusCreated, resp.StatusCode)
			out, ok := resp.Response.(realtime.TicketOutput)
			require.True(t, ok)
			assert.Equal(t, "tkt", out.Ticket)
		})
	}
}

func Test_Resource_HandleGetPresence(t *testing.T) {
	ws, member, stranger := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.workspaces.EXPECT().IsMember(mock.Anything, ws, member).Return(true, nil).Once()
	m.workspaces.EXPECT().IsMember(mock.Anything, ws, stranger).Return(false, nil).Once()
	m.realtime.EXPECT().GetPresence(mock.Anything, []types.IDV7{member}).
		Return([]module.Presence{{User: member, Status: module.StatusDND}}, nil).Once()

	var in realtime.GetPresenceInput
	in.WorkspaceID = ws
	in.Users = []types.IDV7{member, stranger}
	resp, err := r.HandleGetPresence(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(realtime.PresencesOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "dnd", out.List[0].Status)
}

func Test_Resource_HandleGetEvents(t *testing.T) {
	user, ws, after := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	setup := func(t *testing.T) (*realtime.Resources, *mocks, realtime.GetEventsInput) {
		t.Helper()
		r, m := getInstance(t)
		w := wsMocks.NewWorkspace(t)
		w.EXPECT().ID().Return(ws)
		m.workspaces.EXPECT().GetUserWorkspaces(mock.Anything, user).Return([]workspaces.Workspace{w}, nil).Once()
		var in realtime.GetEventsInput
		in.User = testhelpers.GetTestUser(t, user)
		in.After = after
		return r, m, in
	}

	t.Run("the first page", func(t *testing.T) {
		r, m, in := setup(t)
		id := types.NewIDV7Random()
		m.changes.EXPECT().List(mock.Anything, user, []types.IDV7{ws}, after, (*types.IDV7)(nil)).
			Return(changes.Page{
				Changes: []module.Frame{
					{ID: &id, Type: module.FrameProjectEvent, Workspace: &ws, Data: []byte(`{"a":1}`)},
				},
				Next: &id,
			}, nil).Once()
		resp, err := r.HandleGetEvents(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, realtime.EventsOutput{
			List: []realtime.EventOutput{
				{ID: id, Type: module.FrameProjectEvent, Workspace: &ws, Data: []byte(`{"a":1}`)},
			},
			Next: &id,
		}, resp.Response)
	})

	t.Run("a next page, the last", func(t *testing.T) {
		r, m, in := setup(t)
		page, cursor := types.NewIDV7Random(), types.NewIDV7Random()
		in.Page = types.NewNullIDV7FromIDV7(&page)
		m.changes.EXPECT().List(mock.Anything, user, []types.IDV7{ws}, after, &page).
			Return(changes.Page{LastEventID: &cursor}, nil).Once()
		resp, err := r.HandleGetEvents(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, realtime.EventsOutput{List: []realtime.EventOutput{}, LastEventID: &cursor}, resp.Response)
	})

	t.Run("changes no longer kept are a 410", func(t *testing.T) {
		r, m, in := setup(t)
		m.changes.EXPECT().List(mock.Anything, user, []types.IDV7{ws}, after, (*types.IDV7)(nil)).
			Return(changes.Page{}, module.ErrChangesGap).Once()
		_, err := r.HandleGetEvents(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.Gone, restErr.Type)
	})
}

func Test_Resource_HandlePutPresence(t *testing.T) {
	user := types.NewIDV7Random()
	r, m := getInstance(t)
	m.realtime.EXPECT().SetStatus(mock.Anything, user, module.StatusAway).Return(nil).Once()

	var in realtime.PutPresenceInput
	in.User = testhelpers.GetTestUser(t, user)
	in.Status = "away"
	_, err := r.HandlePutPresence(t.Context(), in)
	require.NoError(t, err)
}

func Test_Resource_HandleSocket(t *testing.T) {
	t.Run("an invalid ticket is refused before upgrading", func(t *testing.T) {
		r, m := getInstance(t)
		m.realtime.EXPECT().ConsumeTicket(mock.Anything, "bad").
			Return(module.Ticket{}, module.ErrInvalidTicket).Once()

		w := httptest.NewRecorder()
		r.HandleSocket(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/realtime?ticket=bad", nil))
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	for name, origin := range map[string]string{"a foreign origin": "https://elsewhere.example", "no origin": ""} {
		t.Run("a browser's ticket with "+name+" is refused", func(t *testing.T) {
			r, m := getInstance(t)
			m.realtime.EXPECT().ConsumeTicket(mock.Anything, "ok").
				Return(module.Ticket{User: types.NewIDV7Random(), Session: types.NewIDV7Random()}, nil).Once()
			m.origins.EXPECT().AllowsOrigin(mock.MatchedBy(func(req *http.Request) bool {
				return req.Header.Get("Origin") == origin
			})).Return(false).Once()

			w := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/realtime?ticket=ok", nil)
			if origin != "" {
				req.Header.Set("Origin", origin)
			}
			r.HandleSocket(w, req)
			assert.Equal(t, http.StatusForbidden, w.Code)
		})
	}

	for name, origin := range map[string]string{"a foreign origin": "https://elsewhere.example", "no origin": ""} {
		t.Run("a native app's ticket with "+name+" opens a socket that gets frames", func(t *testing.T) {
			r, m := getInstance(t)
			user, session, last := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
			m.realtime.EXPECT().ConsumeTicket(mock.Anything, "app").
				Return(module.Ticket{User: user, Session: session, Native: true}, nil).Once()
			m.realtime.EXPECT().Serve(mock.Anything, mock.Anything, user, session, &last).
				RunAndReturn(func(_ context.Context, conn *websocket.Conn, _, _ types.IDV7, _ *types.IDV7) error {
					return conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"hello"}`))
				}).
				Once()

			srv := httptest.NewServer(http.HandlerFunc(r.HandleSocket))
			t.Cleanup(srv.Close)
			header := http.Header{}
			if origin != "" {
				header.Set("Origin", origin)
			}
			conn, resp, err := websocket.DefaultDialer.Dial(
				"ws"+strings.TrimPrefix(srv.URL, "http")+"?ticket=app&last_event_id="+last.String(),
				header,
			)
			require.NoError(t, err)
			_ = resp.Body.Close()
			t.Cleanup(func() { _ = conn.Close() })
			require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
			_, frame, err := conn.ReadMessage()
			require.NoError(t, err)
			assert.JSONEq(t, `{"type":"hello"}`, string(frame))
		})
	}

	t.Run("a malformed last event id is refused before the ticket is used", func(t *testing.T) {
		r, _ := getInstance(t)

		w := httptest.NewRecorder()
		r.HandleSocket(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/realtime?ticket=ok&last_event_id=nope", nil))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("an integration's ticket opens its socket from any origin, with its last event id", func(t *testing.T) {
		r, m := getInstance(t)
		it := module.IntegrationTicket{
			Integration: types.NewIDV7Random(), Workspace: types.NewIDV7Random(), Bot: types.NewIDV7Random(),
		}
		last := types.NewIDV7Random()
		m.realtime.EXPECT().ConsumeTicket(mock.Anything, "int").
			Return(module.Ticket{User: it.Bot, Integration: &it}, nil).Once()
		served := make(chan struct{})
		m.realtime.EXPECT().ServeIntegration(mock.Anything, mock.Anything, it, &last).
			RunAndReturn(func(_ context.Context, conn *websocket.Conn, _ module.IntegrationTicket, _ *types.IDV7) error {
				close(served)
				return conn.Close()
			}).
			Once()

		srv := httptest.NewServer(http.HandlerFunc(r.HandleSocket))
		t.Cleanup(srv.Close)
		header := http.Header{"Origin": []string{"https://elsewhere.example"}}
		conn, resp, err := websocket.DefaultDialer.Dial(
			"ws"+strings.TrimPrefix(srv.URL, "http")+"?ticket=int&last_event_id="+last.String(), header)
		require.NoError(t, err)
		_ = resp.Body.Close()
		t.Cleanup(func() { _ = conn.Close() })
		select {
		case <-served:
		case <-time.After(2 * time.Second):
			t.Fatal("the integration's socket was not served")
		}
	})
}

func Test_Resource_HandlePostTicket_Integration(t *testing.T) {
	r, m := getInstance(t)
	access := integrations.Access{
		Integration: types.NewIDV7Random(), Workspace: types.NewIDV7Random(), Bot: types.NewIDV7Random(),
		Generation: 2,
	}
	m.realtime.EXPECT().CreateIntegrationTicket(mock.Anything, module.IntegrationTicket{
		Integration: access.Integration, Workspace: access.Workspace, Bot: access.Bot, Generation: 2,
	}).Return("tkt", time.Now().Add(module.TicketTTL), nil).Once()

	var in realtime.PostTicketInput
	in.User = testhelpers.GetTestUser(t, access.Bot)
	resp, err := r.HandlePostTicket(integrations.WithAccess(t.Context(), access), in)
	require.NoError(t, err)
	out, ok := resp.Response.(realtime.TicketOutput)
	require.True(t, ok)
	assert.Equal(t, "tkt", out.Ticket)
}

func Test_Resource_RealtimeDisabled(t *testing.T) {
	user, session := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("no ticket without the cache store", func(t *testing.T) {
		r, m := getInstance(t)
		m.realtime.EXPECT().CreateTicket(mock.Anything, user, session, false).
			Return("", time.Time{}, module.ErrDisabled).Once()
		ctx := authctx.WithSession(t.Context(), &repository.Session{ID: session, User: user})
		var in realtime.PostTicketInput
		in.User = testhelpers.GetTestUser(t, user)
		_, err := r.HandlePostTicket(ctx, in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.NoRealtime, restErr.Type)
	})

	t.Run("no status without the cache store", func(t *testing.T) {
		r, m := getInstance(t)
		m.realtime.EXPECT().SetStatus(mock.Anything, user, module.StatusAway).Return(module.ErrDisabled).Once()
		var in realtime.PutPresenceInput
		in.User = testhelpers.GetTestUser(t, user)
		in.Status = "away"
		_, err := r.HandlePutPresence(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.NoRealtime, restErr.Type)
	})

	t.Run("no socket without the cache store", func(t *testing.T) {
		r, m := getInstance(t)
		m.realtime.EXPECT().ConsumeTicket(mock.Anything, "tkt").
			Return(module.Ticket{}, module.ErrDisabled).Once()
		w := httptest.NewRecorder()
		r.HandleSocket(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/realtime?ticket=tkt", nil))
		assert.Equal(t, http.StatusNotImplemented, w.Code)
	})
}
