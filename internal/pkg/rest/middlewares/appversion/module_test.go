package appversion_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/appversions"
	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/appversion"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/appversions"
)

// testRoute is a route of the test router.
type testRoute struct {
	method, path string
	anyVersion   bool
}

// The routes an app too old for the instance still calls, and others,
// among them the sign-in trade (POST /sessions with code), which shares
// its path with signing out.
var testRoutes = []testRoute{
	{http.MethodGet, "/monitoring/version", true},
	{http.MethodGet, "/settings/public", true},
	{http.MethodDelete, "/sessions", true},
	{http.MethodPost, "/sessions", false},
	{http.MethodGet, "/users/me", false},
	{http.MethodPost, "/realtime/ticket", false},
}

// serve returns a handler with the middleware over testRoutes, the
// instance's desktop minimum set to desktopMin.
func serve(t *testing.T, desktopMin string) http.Handler {
	t.Helper()
	s := mocks.NewSettings(t)
	for kind, key := range appversions.Kinds {
		value := ""
		if kind == auth.ClientKindDesktop {
			value = desktopMin
		}
		s.On("GetString", mock.Anything, appversions.SettingsCategory, key, true).Return(value, nil).Maybe()
	}
	m := appversion.New(appversions.New(mocks.NewBroker(t), s, nil, zap.NewNop()), zap.NewNop())

	router := mux.NewRouter()
	opts := make([]route.Options, 0, len(testRoutes))
	for _, r := range testRoutes {
		name := r.method + " " + r.path
		router.HandleFunc(r.path, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTeapot)
		}).Methods(r.method).Name(name)
		opts = append(opts, route.Options{Name: name, Method: r.method, Path: r.path, AnyAppVersion: r.anyVersion})
	}
	router.Use(m.Middleware(opts))
	return router
}

func call(t *testing.T, h http.Handler, method, path, client string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	if client != "" {
		req.Header.Set(auth.ClientHeader, client)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func Test_Middleware(t *testing.T) {
	t.Run("without minimum, every version passes", func(t *testing.T) {
		h := serve(t, "")
		for _, r := range testRoutes {
			assert.Equal(t, http.StatusTeapot, call(t, h, r.method, r.path, "desktop/0.0.1").Code, r.path)
		}
	})

	t.Run("below the minimum, a route that needs a session and the sign-in trade answer 426", func(t *testing.T) {
		h := serve(t, "1.2.0")
		for _, target := range []testRoute{
			{method: http.MethodGet, path: "/users/me"},
			{method: http.MethodPost, path: "/sessions"},
			{method: http.MethodPost, path: "/realtime/ticket"},
		} {
			rec := call(t, h, target.method, target.path, "desktop/1.1.0")
			require.Equal(t, http.StatusUpgradeRequired, rec.Code, target.path)
			var body resterrors.Error
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, resterrors.AppUpdateRequired, body.Type)
			require.NotNil(t, body.Data)
			assert.Equal(t, new("desktop"), body.Data.AppKind)
			assert.Equal(t, new("1.2.0"), body.Data.MinVersion)
		}
	})

	t.Run("at the minimum and above, apps pass", func(t *testing.T) {
		h := serve(t, "1.2.0")
		for _, client := range []string{"desktop/1.2.0", "desktop/1.3.0"} {
			assert.Equal(t, http.StatusTeapot, call(t, h, http.MethodPost, "/sessions", client).Code, client)
			assert.Equal(t, http.StatusTeapot, call(t, h, http.MethodGet, "/users/me", client).Code, client)
		}
	})

	t.Run("the version, the public settings and signing out answer an app below the minimum", func(t *testing.T) {
		h := serve(t, "1.2.0")
		for _, r := range testRoutes {
			if r.anyVersion {
				assert.Equal(
					t,
					http.StatusTeapot,
					call(t, h, r.method, r.path, "desktop/1.0.0").Code,
					r.method+" "+r.path,
				)
			}
		}
	})

	t.Run("dev, no header, web, an unknown kind and an unreadable version are never refused", func(t *testing.T) {
		h := serve(t, "99.0.0")
		for _, client := range []string{"desktop/dev", "", "web/0.0.1", "toaster/0.0.1", "desktop/1.2", "desktop/%%%"} {
			assert.Equal(t, http.StatusTeapot, call(t, h, http.MethodGet, "/users/me", client).Code, "%q", client)
		}
	})
}
