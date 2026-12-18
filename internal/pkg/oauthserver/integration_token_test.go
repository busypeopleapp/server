package oauthserver_test

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/testhelpers"
)

func Test_Handler_Token_ClientCredentials(t *testing.T) {
	path := "/oauth/" + slug + "/token"
	form := func() url.Values {
		return url.Values{"grant_type": {"client_credentials"}, "client_id": {"inst"}, "client_secret": {"sec"}}
	}

	t.Run("issues an integration's token, without refresh token", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		ws := testhelpers.GetTestWorkspace(t).ID()
		m.integrations.On("IssueToken", mock.Anything, ws, "inst", "sec").Return(integrations.Token{
			AccessToken: "at",
			ExpiresIn:   time.Hour,
			Scopes:      []integrations.Scope{integrations.ScopeTasksRead, integrations.ScopeChatsWrite},
		}, nil).Once()
		w := serve(h, http.MethodPost, path, form())
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "no-cache", w.Header().Get("Pragma"))
		body := decode(t, w)
		assert.Equal(t, "at", body["access_token"])
		assert.Equal(t, "Bearer", body["token_type"])
		assert.InDelta(t, 3600, body["expires_in"], 0)
		assert.Equal(t, "tasks:read chats:write", body["scope"])
		assert.NotContains(t, body, "refresh_token")
	})

	t.Run("with Basic credentials", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.integrations.On("IssueToken", mock.Anything, mock.Anything, "inst", "s:ec").
			Return(integrations.Token{AccessToken: "at"}, nil).Once()
		req := newFormRequest(path, url.Values{"grant_type": {"client_credentials"}})
		req.SetBasicAuth("inst", url.QueryEscape("s:ec"))
		w := serveRequest(h, req)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "at", decode(t, w)["access_token"])
	})

	t.Run("a wrong secret is invalid_client", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.integrations.On("IssueToken", mock.Anything, mock.Anything, "inst", "sec").
			Return(integrations.Token{}, integrations.ErrInvalidClient).Once()
		w := serve(h, http.MethodPost, path, form())
		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Empty(t, w.Header().Get("WWW-Authenticate"), "no challenge without Basic")
		assert.Equal(t, "invalid_client", decode(t, w)["error"])
	})

	t.Run("a wrong secret with Basic is a 401 challenge", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.integrations.On("IssueToken", mock.Anything, mock.Anything, "inst", "nope").
			Return(integrations.Token{}, integrations.ErrInvalidClient).Once()
		req := newFormRequest(path, url.Values{"grant_type": {"client_credentials"}})
		req.SetBasicAuth("inst", "nope")
		w := serveRequest(h, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Basic")
		assert.Equal(t, "invalid_client", decode(t, w)["error"])
	})

	t.Run("integrations off is unauthorized_client", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.integrations.On("IssueToken", mock.Anything, mock.Anything, "inst", "sec").
			Return(integrations.Token{}, &integrations.UnavailableError{By: integrations.StoppedByPlan}).Once()
		w := serve(h, http.MethodPost, path, form())
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "unauthorized_client", decode(t, w)["error"])
	})

	t.Run("another failure is server_error", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.integrations.On("IssueToken", mock.Anything, mock.Anything, "inst", "sec").
			Return(integrations.Token{}, errors.New("boom")).Once()
		w := serve(h, http.MethodPost, path, form())
		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Equal(t, "server_error", decode(t, w)["error"])
	})
}
