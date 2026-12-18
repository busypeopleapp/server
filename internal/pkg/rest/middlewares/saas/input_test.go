package saas_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/middlewares/saas"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
	saasMock "busypeople.tech/server/testhelpers/mocks/internals/rest/middlewares/saas"
)

func Test_Middleware(t *testing.T) {
	v := saasMock.NewVerifier(t)
	var got saas.Verifier
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = saas.GetVerifier(r.Context())
	})

	saas.New(v).Middleware(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Same(t, v, got)
}

func Test_AuthenticatedSaaS_Check(t *testing.T) {
	request := func(v saas.Verifier) *http.Request {
		r := httptest.NewRequest(http.MethodPut, "/saas/workspaces/acme", nil)
		r.Header.Set(saas.HeaderName, "the-token")
		if v != nil {
			r = r.WithContext(saas.WithVerifier(r.Context(), v))
		}
		return r
	}

	t.Run("a valid token passes", func(t *testing.T) {
		v := saasMock.NewVerifier(t)
		v.On("Verify", mock.Anything, "the-token").Return(nil).Once()

		require.NoError(t, (&saas.AuthenticatedSaaS{}).Check(request(v)))
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"disabled, every token is refused": {saasPkg.ErrDisabled, resterrors.SaaSDisabled},
		"an invalid token is refused":      {fmt.Errorf("%w: expired", saasPkg.ErrInvalidToken), resterrors.BadAuthentication},
	} {
		t.Run(name, func(t *testing.T) {
			v := saasMock.NewVerifier(t)
			v.On("Verify", mock.Anything, "the-token").Return(tc.err).Once()

			var restErr *resterrors.Error
			require.ErrorAs(t, (&saas.AuthenticatedSaaS{}).Check(request(v)), &restErr)
			assert.Equal(t, tc.want, restErr.Type)
		})
	}

	t.Run("another failure is returned as it is", func(t *testing.T) {
		v := saasMock.NewVerifier(t)
		v.On("Verify", mock.Anything, "the-token").Return(assert.AnError).Once()

		require.ErrorIs(t, (&saas.AuthenticatedSaaS{}).Check(request(v)), assert.AnError)
	})

	t.Run("without the middleware, it is a server error", func(t *testing.T) {
		var restErr *resterrors.Error
		require.ErrorAs(t, (&saas.AuthenticatedSaaS{}).Check(request(nil)), &restErr)
		assert.Equal(t, resterrors.Server, restErr.Type)
	})
}
