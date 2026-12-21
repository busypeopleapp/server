package users_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	authInput "busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// signedIn is the auth part of an input: the test user and their session.
func signedIn(t *testing.T) authInput.AuthenticatedUser {
	t.Helper()
	return authInput.AuthenticatedUser{
		Session: *testhelpers.GetTestSession(t),
		User:    testhelpers.GetTestUser(t),
	}
}

func Test_Resource_HandleGetMeSessions(t *testing.T) {
	r, m := getInstance(t)
	in := users.GetMeSessionsInput{AuthenticatedUser: signedIn(t)}
	current := in.Session
	ws := types.NewIDV7Random()
	addr := netip.MustParseAddr("203.0.113.4")
	other := repository.Session{
		ID:            types.NewIDV7Random(),
		User:          current.User,
		Created:       time.Now().Add(-time.Hour),
		Expiration:    time.Now().Add(time.Hour),
		Workspace:     types.NewNullIDV7FromIDV7(&ws),
		Method:        "oidc:acme",
		ClientKind:    "desktop",
		ClientVersion: db.FromString("1.4.2"),
		UserAgent:     "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/130.0.0.0 Electron/33.2.0 Safari/537.36",
		Ip:            &addr,
		Country:       db.FromString("FR"),
		LastUsedAt:    time.Now(),
		Name:          db.FromString("Work laptop"),
		DeviceName:    db.FromString("Julien's MacBook Pro"),
	}
	adminHost := current
	adminHost.Workspace = types.NullIDV7{}
	adminHost.ClientKind = "tv"

	// Without a Range header, a page of 20.
	m.auth.On("ListUserSessions", mock.Anything, current.User, current.ID, int32(0), int32(20)).
		Return([]*repository.SelectSessionsActiveByUserRow{
			{Session: other, WorkspaceName: db.FromString("Acme"), WorkspaceSlug: db.FromString("acme")},
			{Session: adminHost},
		}, int64(2), nil).Once()
	m.signin.On("MethodName", mock.Anything, "oidc:acme").Return("Acme SSO", true).Once()
	m.signin.On("MethodName", mock.Anything, "password").Return("", false).Once()

	resp, err := r.HandleGetMeSessions(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	list, ok := resp.Response.(users.UserSessionsOutput)
	require.True(t, ok)
	out := list.List
	require.Len(t, out, 2)

	got := out[0]
	assert.Equal(t, new("Work laptop"), got.Name)
	assert.Equal(t, new("Julien's MacBook Pro"), got.DeviceName)
	assert.Equal(t, "desktop", got.Client.Kind)
	assert.Equal(t, "Desktop app", got.Client.Name)
	assert.Equal(t, new("1.4.2"), got.Client.Version)
	assert.Equal(t, new("Electron"), got.Browser)
	assert.Equal(t, new("macOS"), got.OS)
	assert.Equal(t, new("203.0.113.4"), got.IP)
	require.NotNil(t, got.Location)
	assert.Equal(t, "FR", got.Location.Country)
	// A country-only database: no region, no city.
	assert.Nil(t, got.Location.Region)
	assert.Nil(t, got.Location.City)
	assert.Equal(t, new("Acme SSO"), got.MethodName)
	assert.Equal(t, &users.UserSessionWorkspaceOutput{ID: ws, Name: "Acme", Slug: "acme"}, got.Workspace)
	assert.False(t, got.Current)

	// Unknown values are null; an unknown kind is unknown.
	got = out[1]
	assert.True(t, got.Current)
	assert.Equal(t, "unknown", got.Client.Kind)
	assert.Equal(t, "Unknown device", got.Client.Name)
	assert.Nil(t, got.Client.Version)
	assert.Nil(t, got.Browser)
	assert.Nil(t, got.OS)
	assert.Nil(t, got.IP)
	assert.Nil(t, got.Location)
	assert.Nil(t, got.MethodName)
	assert.Nil(t, got.Workspace)
	assert.Nil(t, got.Name)
	assert.Nil(t, got.DeviceName)
}

func Test_Resource_HandleGetMeSessions_Pages(t *testing.T) {
	page := func(t *testing.T, rng string) (context.Context, users.GetMeSessionsInput) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/users/me/sessions", nil)
		ctx := route.WithRequest(t.Context(), r)
		in := users.GetMeSessionsInput{
			AuthenticatedUser: signedIn(t),
			RangeValue:        rng,
		}
		require.Nil(t, in.UnmarshalHeaders(ctx))
		return ctx, in
	}
	rows := func(in users.GetMeSessionsInput, n int) []*repository.SelectSessionsActiveByUserRow {
		out := make([]*repository.SelectSessionsActiveByUserRow, 0, n)
		for range n {
			s := in.Session
			s.ID = types.NewIDV7Random()
			out = append(out, &repository.SelectSessionsActiveByUserRow{Session: s})
		}
		return out
	}

	t.Run("a first page of more, then the last one", func(t *testing.T) {
		r, m := getInstance(t)
		m.signin.On("MethodName", mock.Anything, mock.Anything).Return("", false)

		ctx, in := page(t, "items=0-1")
		m.auth.On("ListUserSessions", mock.Anything, in.User.ID(), in.Session.ID, int32(0), int32(2)).
			Return(rows(in, 2), int64(3), nil).Once()
		resp, err := r.HandleGetMeSessions(ctx, in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, "items=0-1/3", resp.Headers.Get("Content-Range"))
		assert.Contains(t, resp.Headers.Get("Link"), `rel="next"; range="2-2"`)
		assert.Len(t, resp.Response.(users.UserSessionsOutput).List, 2)

		ctx, in = page(t, "items=2-3")
		m.auth.On("ListUserSessions", mock.Anything, in.User.ID(), in.Session.ID, int32(2), int32(2)).
			Return(rows(in, 1), int64(3), nil).Once()
		resp, err = r.HandleGetMeSessions(ctx, in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, "items=2-2/3", resp.Headers.Get("Content-Range"))
		assert.NotContains(t, resp.Headers.Get("Link"), `rel="next"`)
		assert.Len(t, resp.Response.(users.UserSessionsOutput).List, 1)
	})

	t.Run("all on one page", func(t *testing.T) {
		r, m := getInstance(t)
		m.signin.On("MethodName", mock.Anything, mock.Anything).Return("", false)

		ctx, in := page(t, "")
		m.auth.On("ListUserSessions", mock.Anything, in.User.ID(), in.Session.ID, int32(0), int32(20)).
			Return(rows(in, 3), int64(3), nil).Once()
		resp, err := r.HandleGetMeSessions(ctx, in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Empty(t, resp.Headers.Get("Content-Range"))
	})

	t.Run("past the end", func(t *testing.T) {
		r, m := getInstance(t)

		ctx, in := page(t, "items=3-4")
		m.auth.On("ListUserSessions", mock.Anything, in.User.ID(), in.Session.ID, int32(3), int32(2)).
			Return([]*repository.SelectSessionsActiveByUserRow(nil), int64(3), nil).Once()
		_, err := r.HandleGetMeSessions(ctx, in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.RangeNotSatisfiable, restErr.Type)
	})
}

func Test_Resource_HandleDeleteMeSession(t *testing.T) {
	t.Run("another session ends elsewhere", func(t *testing.T) {
		r, m := getInstance(t)
		in := users.DeleteMeSessionInput{AuthenticatedUser: signedIn(t), ID: types.NewIDV7Random()}
		m.auth.On("EndUserSession", mock.Anything, in.Session.User, in.ID, auth.EndReasonEndedElsewhere).
			Return(nil).Once()

		_, err := r.HandleDeleteMeSession(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("the current session signs out", func(t *testing.T) {
		r, m := getInstance(t)
		in := users.DeleteMeSessionInput{AuthenticatedUser: signedIn(t)}
		in.ID = in.Session.ID
		m.auth.On("EndUserSession", mock.Anything, in.Session.User, in.ID, auth.EndReasonSignedOut).
			Return(nil).Once()

		_, err := r.HandleDeleteMeSession(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("another user's session is not found", func(t *testing.T) {
		r, m := getInstance(t)
		in := users.DeleteMeSessionInput{AuthenticatedUser: signedIn(t), ID: types.NewIDV7Random()}
		m.auth.On("EndUserSession", mock.Anything, in.Session.User, in.ID, auth.EndReasonEndedElsewhere).
			Return(auth.ErrSessionNotFound).Once()

		_, err := r.HandleDeleteMeSession(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}

func Test_Resource_HandleDeleteMeSessions(t *testing.T) {
	t.Run("ends the others, keeps the current one", func(t *testing.T) {
		r, m := getInstance(t)
		in := users.DeleteMeSessionsInput{AuthenticatedUser: signedIn(t)}
		in.Session.AuthenticatedAt = time.Now()
		m.auth.On("EndOtherSessions", mock.Anything, in.Session.User, types.NewNullIDV7FromIDV7(&in.Session.ID),
			auth.EndReasonEndedElsewhere).
			Return([]types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}, nil).Once()

		resp, err := r.HandleDeleteMeSessions(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, users.EndedSessionsOutput{Ended: 2}, resp.Response)
	})

	t.Run("needs a recent sign-in", func(t *testing.T) {
		r, _ := getInstance(t)
		in := users.DeleteMeSessionsInput{AuthenticatedUser: signedIn(t)}
		in.Session.AuthenticatedAt = time.Now().Add(-time.Hour)

		_, err := r.HandleDeleteMeSessions(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.RecentAuthRequired, restErr.Type)
	})
}
