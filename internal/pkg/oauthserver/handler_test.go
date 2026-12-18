package oauthserver_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/oauthserver"
)

const issuer = publicURL + "/oauth/" + slug

func Test_Handler_Metadata(t *testing.T) {
	t.Run("the authorization server of a workspace", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		w := serve(h, http.MethodGet, oauthserver.MetadataPath+"/oauth/"+slug, nil)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))
		md := decode(t, w)
		assert.Equal(t, issuer, md["issuer"])
		assert.Equal(t, issuer+"/authorize", md["authorization_endpoint"])
		assert.Equal(t, issuer+"/token", md["token_endpoint"])
		assert.Equal(t, issuer+"/register", md["registration_endpoint"])
		assert.Subset(t, md["scopes_supported"], []any{"notes:read", "notes:write"})
		assert.Equal(t, []any{"S256"}, md["code_challenge_methods_supported"])
		assert.Equal(t, true, md["client_id_metadata_document_supported"])
	})

	t.Run("an unknown workspace", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectNoWorkspace("nope")
		w := serve(h, http.MethodGet, oauthserver.MetadataPath+"/oauth/nope", nil)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("a preflight", func(t *testing.T) {
		h, _ := getHandler(t)
		w := serve(h, http.MethodOptions, oauthserver.MetadataPath+"/oauth/"+slug, nil)
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Contains(t, w.Header().Get("Access-Control-Allow-Methods"), http.MethodGet)
	})
}

func Test_Handler_ResourceMetadata(t *testing.T) {
	t.Run("a registered resource of a workspace", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		w := serve(h, http.MethodGet, oauthserver.ResourceMetadataPath+"/notes/"+slug, nil)
		require.Equal(t, http.StatusOK, w.Code)
		md := decode(t, w)
		assert.Equal(t, publicURL+"/notes/"+slug, md["resource"])
		assert.Equal(t, []any{issuer}, md["authorization_servers"])
		assert.Equal(t, []any{"notes:read", "notes:write"}, md["scopes_supported"])
		assert.Equal(t, []any{"header"}, md["bearer_methods_supported"])
	})

	for name, path := range map[string]string{
		"an unregistered resource": "/boards/" + slug,
		"no slug":                  "/notes",
		"an empty slug":            "/notes/",
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := getHandler(t)
			w := serve(h, http.MethodGet, oauthserver.ResourceMetadataPath+path, nil)
			assert.Equal(t, http.StatusNotFound, w.Code)
		})
	}

	t.Run("the URL its challenge points to", func(t *testing.T) {
		h, _ := getHandler(t)
		r, err := oauth.Resource(notes)
		require.NoError(t, err)
		assert.Equal(t, publicURL+oauthserver.ResourceMetadataPath+"/notes/"+slug, h.ResourceMetadataURL(r, slug))
	})
}

func Test_Handler_Authorize(t *testing.T) {
	query := func(resource string) string {
		q := url.Values{
			"response_type": {"code"}, "client_id": {"c"}, "redirect_uri": {"https://app.example/cb"},
			"state": {"xyz"}, "code_challenge": {"ch"}, "code_challenge_method": {"S256"},
		}
		if resource != "" {
			q.Set("resource", resource)
		}
		return "/oauth/" + slug + "/authorize?" + q.Encode()
	}

	t.Run("sends the browser to the consent page, for the resource asked", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		req := oauth.Request{ID: "req1"}
		m.oauth.On("Authorize", mock.Anything, mock.MatchedBy(func(p oauth.AuthorizeParams) bool {
			return p.Resource == notes && p.Issuer == issuer && p.ClientID == "c" && p.State == "xyz"
		})).Return(req, oauth.Client{}, nil).Once()
		m.oauth.On("ConsentURL", mock.Anything, req).
			Return("https://test-slug.app.example/consent?request=req1", nil).
			Once()
		w := serve(h, http.MethodGet, query(publicURL+"/notes/"+slug+"/"), nil)
		assert.Equal(t, http.StatusFound, w.Code)
		assert.Equal(t, "https://test-slug.app.example/consent?request=req1", w.Header().Get("Location"))
	})

	t.Run("without resource, the only one registered", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.oauth.On("Authorize", mock.Anything, mock.MatchedBy(func(p oauth.AuthorizeParams) bool {
			return p.Resource == notes
		})).Return(oauth.Request{}, oauth.Client{}, nil).Once()
		m.oauth.On("ConsentURL", mock.Anything, mock.Anything).Return("https://consent", nil).Once()
		w := serve(h, http.MethodGet, query(""), nil)
		assert.Equal(t, http.StatusFound, w.Code)
	})

	t.Run("a resource of another workspace goes back to the client as invalid_target", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.oauth.On("Authorize", mock.Anything, mock.MatchedBy(func(p oauth.AuthorizeParams) bool {
			return p.Resource == ""
		})).Return(oauth.Request{}, oauth.Client{}, oauth.ErrInvalidTarget).Once()
		w := serve(h, http.MethodGet, query(publicURL+"/notes/other"), nil)
		require.Equal(t, http.StatusFound, w.Code)
		u, err := url.Parse(w.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "app.example", u.Host)
		assert.Equal(t, "invalid_target", u.Query().Get("error"))
		assert.Contains(t, u.Query().Get("error_description"), "not a resource of this workspace")
		assert.Equal(t, issuer, u.Query().Get("iss"))
		assert.Equal(t, "xyz", u.Query().Get("state"))
	})

	for name, err := range map[string]error{
		"an unknown client":           oauth.ErrInvalidClient,
		"an unregistered redirection": oauth.ErrInvalidRedirectURI,
	} {
		t.Run(name+" is told in the browser, never redirected", func(t *testing.T) {
			h, m := getHandler(t)
			m.expectWorkspace(t)
			m.oauth.On("Authorize", mock.Anything, mock.Anything).Return(oauth.Request{}, oauth.Client{}, err).Once()
			w := serve(h, http.MethodGet, query(publicURL+"/notes/other"), nil)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Empty(t, w.Header().Get("Location"))
			assert.Contains(t, w.Header().Get("Content-Type"), "text/html")
		})
	}

	t.Run("an unknown workspace", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectNoWorkspace(slug)
		w := serve(h, http.MethodGet, query(""), nil)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}

func Test_Handler_Token(t *testing.T) {
	path := "/oauth/" + slug + "/token"

	t.Run("exchanges a code", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.oauth.On("Exchange", mock.Anything, mock.MatchedBy(func(p oauth.ExchangeParams) bool {
			return p.Code == "code" && p.ClientID == "c" && p.CodeVerifier == "v" && p.Resource == notes
		})).Return(oauth.Tokens{
			AccessToken: "at", RefreshToken: "rt", ExpiresIn: time.Hour, Scopes: []oauth.Scope{"notes:read"},
		}, nil).Once()
		w := serve(h, http.MethodPost, path, url.Values{
			"grant_type": {"authorization_code"}, "code": {"code"}, "client_id": {"c"}, "code_verifier": {"v"},
			"redirect_uri": {"https://app.example/cb"}, "resource": {publicURL + "/notes/" + slug},
		})
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		body := decode(t, w)
		assert.Equal(t, "at", body["access_token"])
		assert.Equal(t, "rt", body["refresh_token"])
		assert.Equal(t, "Bearer", body["token_type"])
		assert.InDelta(t, 3600, body["expires_in"], 0)
		assert.Equal(t, "notes:read", body["scope"])
	})

	t.Run("refreshes, with the client's Basic credentials", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.oauth.On("Refresh", mock.Anything, mock.MatchedBy(func(p oauth.RefreshParams) bool {
			return p.RefreshToken == "rt" && p.ClientID == "c id" && p.ClientSecret == "s:ecret" && p.Resource == ""
		})).Return(oauth.Tokens{AccessToken: "at2", RefreshToken: "rt2"}, nil).Once()
		r := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"rt"}}
		req := newFormRequest(path, r)
		req.SetBasicAuth(url.QueryEscape("c id"), url.QueryEscape("s:ecret"))
		w := serveRequest(h, req)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "rt2", decode(t, w)["refresh_token"])
	})

	t.Run("a wrong secret with Basic is a 401 challenge", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.oauth.On("Refresh", mock.Anything, mock.Anything).
			Return(oauth.Tokens{}, fmt.Errorf("%w: wrong client secret", oauth.ErrInvalidClient)).Once()
		req := newFormRequest(path, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"rt"}})
		req.SetBasicAuth("c", "nope")
		w := serveRequest(h, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Basic")
		assert.Equal(t, "invalid_client", decode(t, w)["error"])
	})

	for name, tc := range map[string]struct {
		form url.Values
		code string
	}{
		"an unsupported grant type": {url.Values{"grant_type": {"password"}}, "unsupported_grant_type"},
		"a resource of no workspace": {
			url.Values{"grant_type": {"refresh_token"}, "resource": {"https://other.example/notes/" + slug}},
			"invalid_target",
		},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectWorkspace(t)
			w := serve(h, http.MethodPost, path, tc.form)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Equal(t, tc.code, decode(t, w)["error"])
		})
	}

	t.Run("an invalid grant", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.oauth.On("Exchange", mock.Anything, mock.Anything).Return(oauth.Tokens{}, oauth.ErrInvalidGrant).Once()
		w := serve(h, http.MethodPost, path, url.Values{"grant_type": {"authorization_code"}})
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "invalid_grant", decode(t, w)["error"])
	})

	t.Run("only POST", func(t *testing.T) {
		h, _ := getHandler(t)
		w := serve(h, http.MethodGet, path, nil)
		assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
	})
}

func Test_Handler_Register(t *testing.T) {
	path := "/oauth/" + slug + "/register"
	body := `{"client_name": "Notes app", "redirect_uris": ["https://app.example/cb"]}`

	t.Run("registers a client", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.expectRegistrations(1)
		m.oauth.On("RegisterClient", mock.Anything, mock.MatchedBy(func(p oauth.RegisterParams) bool {
			return p.Name == "Notes app"
		})).Return(oauth.Client{
			ClientID:     "cid",
			Name:         "Notes app",
			AuthMethod:   oauth.AuthNone,
			RedirectURIs: []string{"https://app.example/cb"},
		}, "", nil).Once()
		w := serveRequest(h, newJSONRequest(path, body))
		require.Equal(t, http.StatusCreated, w.Code)
		out := decode(t, w)
		assert.Equal(t, "cid", out["client_id"])
		assert.NotContains(t, out, "client_secret")
	})

	t.Run("limits the registrations of an address", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.expectRegistrations(oauthserver.MaxRegistrationsPerHour + 1)
		w := serveRequest(h, newJSONRequest(path, body))
		assert.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Equal(t, "3600", w.Header().Get("Retry-After"))
	})

	t.Run("refuses a body that is not JSON", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectWorkspace(t)
		m.expectRegistrations(1)
		w := serveRequest(h, newJSONRequest(path, "client_name=x"))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "invalid_client_metadata", decode(t, w)["error"])
	})
}

func Test_Handler_Unknown(t *testing.T) {
	h, _ := getHandler(t)
	assert.Equal(t, http.StatusNotFound, serve(h, http.MethodGet, "/oauth/"+slug+"/nothing", nil).Code)
}

func newFormRequest(path string, form url.Values) *http.Request {
	r, _ := http.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func newJSONRequest(path, body string) *http.Request {
	r, _ := http.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}
