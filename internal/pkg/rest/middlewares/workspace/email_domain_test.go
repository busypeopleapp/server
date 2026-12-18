package workspace_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestMiddleware_EmailDomain(t *testing.T) {
	t.Run("lets in an email of an allowed domain", func(t *testing.T) {
		m, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		mk.ws.EXPECT().Get(mock.Anything, wsID).Return(testhelpers.GetTestWorkspace(t, wsID.String(), "ws"), nil)
		mk.wsSettings.EXPECT().EmailDomains(mock.Anything, wsID).Return([]string{"bar.com"}, nil)

		called, rec := serveWithUser(m, wsID, testhelpers.GetTestUser(t))

		assert.True(t, called)
		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("refuses an email outside the domains", func(t *testing.T) {
		m, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		mk.ws.EXPECT().Get(mock.Anything, wsID).Return(testhelpers.GetTestWorkspace(t, wsID.String(), "ws"), nil)
		mk.wsSettings.EXPECT().EmailDomains(mock.Anything, wsID).Return([]string{"example.com"}, nil)

		called, rec := serveWithUser(m, wsID, testhelpers.GetTestUser(t))

		assert.False(t, called)
		assertErrorType(t, rec, resterrors.EmailDomainNotAllowed)
	})

	t.Run("bots are exempt", func(t *testing.T) {
		m, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		mk.ws.EXPECT().Get(mock.Anything, wsID).Return(testhelpers.GetTestWorkspace(t, wsID.String(), "ws"), nil)

		bot := users.UserFromDB(&repository.User{
			ID:    types.NewIDV7Random(),
			Kind:  repository.UserKindBot,
			Email: "bot@bots.invalid",
		}, nil, nil, nil, nil)
		called, _ := serveWithUser(m, wsID, bot)

		assert.True(t, called)
	})

	t.Run("integrations are exempt", func(t *testing.T) {
		m, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		mk.ws.EXPECT().Get(mock.Anything, wsID).Return(testhelpers.GetTestWorkspace(t, wsID.String(), "ws"), nil)

		called := false
		handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}))
		// No EmailDomains expectation: the mock fails if it is read.
		req := withSession(httptest.NewRequest(http.MethodGet, "/", nil), types.NewNullIDV7FromIDV7(&wsID))
		ctx := authctx.WithUser(req.Context(), testhelpers.GetTestUser(t))
		req = req.WithContext(integrations.WithAccess(ctx, integrations.Access{Workspace: wsID}))
		handler.ServeHTTP(httptest.NewRecorder(), req)

		assert.True(t, called)
	})

	t.Run("fails when the domains cannot be read", func(t *testing.T) {
		m, mk := getInstance(t)
		wsID := types.NewIDV7Random()
		mk.ws.EXPECT().Get(mock.Anything, wsID).Return(testhelpers.GetTestWorkspace(t, wsID.String(), "ws"), nil)
		mk.wsSettings.EXPECT().EmailDomains(mock.Anything, wsID).Return(nil, errors.New("boom"))

		called, rec := serveWithUser(m, wsID, testhelpers.GetTestUser(t))

		assert.False(t, called)
		assertErrorType(t, rec, resterrors.Server)
	})
}

// serveWithUser serves a request in workspace wsID with a session of usr
// opened there, telling whether the next handler was called.
func serveWithUser(
	m interface {
		Middleware(http.Handler) http.Handler
	},
	wsID types.IDV7,
	usr users.User,
) (bool, *httptest.ResponseRecorder) {
	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))
	req := withSession(requestWithWorkspaceHeader(wsID.String()), types.NewNullIDV7FromIDV7(&wsID))
	req = req.WithContext(authctx.WithUser(req.Context(), usr))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return called, rec
}
