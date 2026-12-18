package signin_test

import (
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

	"busypeople.tech/server/internal/pkg/rest/resources/signin"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	signinPkg "busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
)

func TestResources_SSO(t *testing.T) {
	conn := types.NewIDV7Random()
	method := "oidc:" + conn.String()

	t.Run("starts at a connection", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("Start", mock.Anything, signinPkg.StartParams{Provider: method, Workspace: "ws"}).
			Return(signinPkg.Started{URL: "https://sso.example.com/auth", Cookie: "bind", Expires: time.Now()}, nil).
			Once()

		req := mux.SetURLVars(
			httptest.NewRequest(http.MethodGet, "/auth/sso/"+conn.String()+"/start?workspace=ws", nil),
			map[string]string{"connection": conn.String()},
		)
		rec := httptest.NewRecorder()
		r.HandleSSOStart(rec, req)

		assert.Equal(t, http.StatusFound, rec.Code)
		assert.Equal(t, "https://sso.example.com/auth", rec.Header().Get("Location"))
	})

	t.Run("an invalid connection is not found", func(t *testing.T) {
		r, _ := getInstance(t)
		for _, handle := range []http.HandlerFunc{r.HandleSSOStart, r.HandleSSOCallback} {
			req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/auth/sso/nope/start", nil),
				map[string]string{"connection": "nope"})
			rec := httptest.NewRecorder()
			handle(rec, req)
			assert.Equal(t, http.StatusNotFound, rec.Code)
		}
	})

	t.Run("takes a connection's answer", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("Callback", mock.Anything, method, signinPkg.CallbackParams{State: "st", Code: "c"}).
			Return("https://acme.example.com/auth/callback?code=x", nil).Once()

		req := mux.SetURLVars(
			httptest.NewRequest(http.MethodGet, "/auth/sso/"+conn.String()+"/callback?state=st&code=c", nil),
			map[string]string{"connection": conn.String()})
		rec := httptest.NewRecorder()
		r.HandleSSOCallback(rec, req)

		assert.Equal(t, http.StatusSeeOther, rec.Code)
		assert.Equal(t, "https://acme.example.com/auth/callback?code=x", rec.Header().Get("Location"))
	})

	t.Run("links an identity at a connection", func(t *testing.T) {
		r, s := getInstance(t)
		in := linkInput(t, signinPkg.IntentLink)
		s.On("ConnectionMethodOf", mock.Anything, conn).Return(method, nil).Once()
		s.On("Ticket", mock.Anything, in.User.ID(), in.WorkspaceID, method, signinPkg.IntentLink, "/me").
			Return("https://api.example.com/auth/sso/x/start?ticket=t", nil).Once()

		resp, err := r.HandlePostSSOLink(t.Context(), signin.PostSSOLinkInput{
			AuthenticatedWorkspaceUser: in.AuthenticatedWorkspaceUser,
			Connection:                 conn,
			Intent:                     in.Intent,
			Return:                     in.Return,
		})
		require.NoError(t, err)
		assert.Equal(t, signin.LinkOutput{StartURL: "https://api.example.com/auth/sso/x/start?ticket=t"}, resp.Response)
	})
	t.Run("an unknown connection cannot be linked", func(t *testing.T) {
		r, s := getInstance(t)
		in := linkInput(t, signinPkg.IntentLink)
		s.On("ConnectionMethodOf", mock.Anything, conn).Return("", signinPkg.ErrNotAllowed).Once()

		_, err := r.HandlePostSSOLink(t.Context(), signin.PostSSOLinkInput{
			AuthenticatedWorkspaceUser: in.AuthenticatedWorkspaceUser,
			Connection:                 conn,
			Intent:                     in.Intent,
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Forbidden, restErr.Type)
	})
}

func TestResources_SAML(t *testing.T) {
	conn := types.NewIDV7Random()
	method := "saml:" + conn.String()
	vars := map[string]string{"connection": conn.String()}

	t.Run("starts at a SAML connection", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("Start", mock.Anything, signinPkg.StartParams{Provider: method, Workspace: "ws"}).
			Return(signinPkg.Started{URL: "https://idp.example.com/sso?SAMLRequest=x", Cookie: "bind"}, nil).Once()

		req := mux.SetURLVars(
			httptest.NewRequest(http.MethodGet, "/auth/saml/"+conn.String()+"/start?workspace=ws", nil), vars)
		rec := httptest.NewRecorder()
		r.HandleSAMLStart(rec, req)

		assert.Equal(t, http.StatusFound, rec.Code)
		assert.Equal(t, "https://idp.example.com/sso?SAMLRequest=x", rec.Header().Get("Location"))
	})

	t.Run("takes the identity provider's posted response", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("Callback", mock.Anything, method, signinPkg.CallbackParams{
			State: "st", SAMLResponse: "resp", Cookie: "bind",
		}).Return("https://acme.example.com/auth/callback?code=x", nil).Once()

		form := url.Values{"SAMLResponse": {"resp"}, "RelayState": {"st"}}
		req := httptest.NewRequest(http.MethodPost, "/auth/saml/"+conn.String()+"/acs",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: signinPkg.CookieName, Value: "bind"})
		rec := httptest.NewRecorder()
		r.HandleSAMLACS(rec, mux.SetURLVars(req, vars))

		assert.Equal(t, http.StatusSeeOther, rec.Code)
		assert.Equal(t, "https://acme.example.com/auth/callback?code=x", rec.Header().Get("Location"))
	})

	t.Run("serves the connection's metadata", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("SAMLMetadata", mock.Anything, conn).Return([]byte("<md/>"), nil).Once()

		req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/auth/saml/"+conn.String()+"/metadata", nil), vars)
		rec := httptest.NewRecorder()
		r.HandleSAMLMetadata(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "application/samlmetadata+xml", rec.Header().Get("Content-Type"))
		assert.Equal(t, "<md/>", rec.Body.String())
	})

	t.Run("an unknown or other connection has no metadata", func(t *testing.T) {
		r, s := getInstance(t)
		s.On("SAMLMetadata", mock.Anything, conn).Return(nil, signinPkg.ErrNotSAML).Once()
		for _, v := range []map[string]string{vars, {"connection": "nope"}} {
			req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/auth/saml/x/metadata", nil), v)
			rec := httptest.NewRecorder()
			r.HandleSAMLMetadata(rec, req)
			assert.Equal(t, http.StatusNotFound, rec.Code)
		}
	})

	t.Run("an invalid connection is not found", func(t *testing.T) {
		r, _ := getInstance(t)
		for _, handle := range []http.HandlerFunc{r.HandleSAMLStart, r.HandleSAMLACS} {
			req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/auth/saml/nope/start", nil),
				map[string]string{"connection": "nope"})
			rec := httptest.NewRecorder()
			handle(rec, req)
			assert.Equal(t, http.StatusNotFound, rec.Code)
		}
	})
}
