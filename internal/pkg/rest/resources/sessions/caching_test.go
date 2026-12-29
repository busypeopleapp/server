package sessions_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/testhelpers"
)

// The answers hold the token of the session, at the same URL for everyone.
func Test_Module_NoStore(t *testing.T) {
	r, m := getInstance(t)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	app := fx.New(
		fx.NopLogger,
		fx.Supply(s),
		sessions.Module,
		fx.Decorate(func() *sessions.Resources { return r }),
	)
	require.NoError(t, app.Err())

	sess := testhelpers.GetTestSession(t)
	ctx := authctx.WithToken(t.Context(), "jwt")
	ctx = authctx.WithSession(ctx, sess)
	ctx = authctx.WithUser(ctx, testhelpers.GetTestUser(t))
	m.auth.EXPECT().RefreshSession(mock.Anything, mock.Anything, "").Return(sess, "refreshed", nil).Once()

	reads := 0
	for _, o := range s.Routes() {
		if o.Method != http.MethodGet && o.Method != http.MethodHead {
			continue
		}
		reads++
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, o.Method, o.Path, nil))
		assert.Less(t, rec.Code, http.StatusBadRequest, o.Name)
		assert.Equal(t, []string{"private, no-store"}, rec.Header().Values("Cache-Control"), o.Name)

		rec = httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), o.Method, o.Path, nil))
		assert.GreaterOrEqual(t, rec.Code, http.StatusBadRequest, o.Name)
		assert.Equal(t, []string{"no-store"}, rec.Header().Values("Cache-Control"), o.Name)
	}
	assert.GreaterOrEqual(t, reads, 3)
}
