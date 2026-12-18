package signin_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	signinPkg "busypeople.tech/server/internal/pkg/signin"
)

func TestResources_HandleStart(t *testing.T) {
	t.Run("binds the flow to the browser and goes to the provider", func(t *testing.T) {
		r, s := getInstance(t)
		expires := time.Now().Add(signinPkg.FlowTTL)
		s.On("Start", mock.Anything, signinPkg.StartParams{
			Provider: signinPkg.ProviderGoogle, Workspace: "ws", Return: "/home", Intent: "activate", Activation: "tok",
		}).Return(signinPkg.Started{URL: "https://idp.example.com/auth", Cookie: "bind", Expires: expires}, nil).Once()

		req := httptest.NewRequest(
			http.MethodGet,
			"/auth/google/start?workspace=ws&return=/home&intent=activate&activation=tok",
			nil,
		)
		req = mux.SetURLVars(req, map[string]string{"provider": "google"})
		rec := httptest.NewRecorder()
		r.HandleStart(rec, req)

		assert.Equal(t, http.StatusFound, rec.Code)
		assert.Equal(t, "https://idp.example.com/auth", rec.Header().Get("Location"))
		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		assert.Equal(t, signinPkg.CookieName, cookies[0].Name)
		assert.Equal(t, "bind", cookies[0].Value)
		assert.True(t, cookies[0].HttpOnly)
		assert.True(t, cookies[0].Secure)
		assert.Equal(t, http.SameSiteNoneMode, cookies[0].SameSite)
	})

	t.Run("an unknown provider is not found", func(t *testing.T) {
		r, _ := getInstance(t)
		req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/auth/nope/start", nil),
			map[string]string{"provider": "nope"})
		rec := httptest.NewRecorder()
		r.HandleStart(rec, req)
		assert.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("a flow with nowhere to go back to gets an error page", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("Start", mock.Anything, mock.Anything).
			Return(signinPkg.Started{}, &signinPkg.FlowError{Code: signinPkg.ErrorStateExpired}).Once()

		req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/auth/google/start", nil),
			map[string]string{"provider": "google"})
		rec := httptest.NewRecorder()
		r.HandleStart(rec, req)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Empty(t, rec.Result().Cookies())
	})
}

func TestResources_HandleCallback(t *testing.T) {
	t.Run("a form post goes back to the web app and clears the cookie", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("Callback", mock.Anything, signinPkg.ProviderApple, signinPkg.CallbackParams{
			State: "st", Code: "c", Cookie: "bind",
		}).Return("https://acme.example.com/auth/callback?code=x", nil).Once()

		form := url.Values{"state": {"st"}, "code": {"c"}}
		req := httptest.NewRequest(http.MethodPost, "/auth/apple/callback", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: signinPkg.CookieName, Value: "bind"})
		req = mux.SetURLVars(req, map[string]string{"provider": "apple"})
		rec := httptest.NewRecorder()
		r.HandleCallback(rec, req)

		assert.Equal(t, http.StatusSeeOther, rec.Code)
		assert.Equal(t, "https://acme.example.com/auth/callback?code=x", rec.Header().Get("Location"))
		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		assert.Equal(t, -1, cookies[0].MaxAge)
	})

	t.Run("a failure answers a server error page", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("Callback", mock.Anything, signinPkg.ProviderGoogle, mock.Anything).
			Return("", errors.New("boom")).Once()

		req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/auth/google/callback?state=st&error=x", nil),
			map[string]string{"provider": "google"})
		rec := httptest.NewRecorder()
		r.HandleCallback(rec, req)
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
	})
}
