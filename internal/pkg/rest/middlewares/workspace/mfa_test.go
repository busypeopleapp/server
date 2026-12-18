package workspace_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/middlewares/workspace"
)

func TestMiddleware_SecondFactor(t *testing.T) {
	t.Run("a session without a second factor is refused where one is required", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		mk.mfa.EXPECT().Required(mock.Anything, wsID).Return(true, nil)

		called, rec := serveSession(t, m, wsID, &repository.Session{})

		assert.False(t, called)
		assertErrorType(t, rec, resterrors.MfaRequired)
	})

	t.Run("a session without a second factor passes where none is required", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		mk.mfa.EXPECT().Required(mock.Anything, wsID).Return(false, nil)

		called, _ := serveSession(t, m, wsID, &repository.Session{})

		assert.True(t, called)
	})

	t.Run("a session that passed one is not checked", func(t *testing.T) {
		m, _, wsID := getMFAInstance(t)

		called, _ := serveSession(t, m, wsID, &repository.Session{Mfa: true})

		assert.True(t, called)
	})

	t.Run("a session restricted to adding one is left to the auth inputs", func(t *testing.T) {
		m, _, wsID := getMFAInstance(t)

		called, _ := serveSession(t, m, wsID, &repository.Session{
			Restricted: db.NullString(authPkg.RestrictedMFAEnrollment),
		})

		assert.True(t, called)
	})

	t.Run("fails when the requirement cannot be read", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		mk.mfa.EXPECT().Required(mock.Anything, wsID).Return(false, errors.New("boom"))

		called, rec := serveSession(t, m, wsID, &repository.Session{})

		assert.False(t, called)
		assertErrorType(t, rec, resterrors.Server)
	})
}

// getMFAInstance is getInstance without a default for the workspace's
// second factor requirement, for a workspace that allows any email.
func getMFAInstance(t *testing.T) (*workspace.Middleware, *mocks, types.IDV7) {
	t.Helper()
	mk := &mocks{
		ws: wsMocks.NewWS(
			t,
		),
		wsSettings: wsMocks.NewSettings(t),
		mfa:        wsMocks.NewMFA(t),
		conns:      wsMocks.NewConnections(t),
	}
	wsID := types.NewIDV7Random()
	mk.ws.EXPECT().Get(mock.Anything, wsID).Return(testhelpers.GetTestWorkspace(t, wsID.String(), "ws"), nil)
	mk.wsSettings.EXPECT().EmailDomains(mock.Anything, wsID).Return(nil, nil)
	return workspace.New(mk.ws, mk.wsSettings, mk.mfa, mk.conns, nil, zap.NewNop()), mk, wsID
}

// serveSession serves a request in workspace wsID with sess, opened there
// for the test user, telling whether the next handler was called.
func serveSession(
	t *testing.T,
	m *workspace.Middleware,
	wsID types.IDV7,
	sess *repository.Session,
) (bool, *httptest.ResponseRecorder) {
	t.Helper()
	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))
	usr := testhelpers.GetTestUser(t)
	sess.ID = types.NewIDV7Random()
	sess.User = usr.ID()
	sess.Workspace = types.NewNullIDV7FromIDV7(&wsID)
	req := requestWithWorkspaceHeader(wsID.String())
	ctx := authctx.WithSession(req.Context(), sess)
	req = req.WithContext(authctx.WithUser(ctx, usr))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return called, rec
}
