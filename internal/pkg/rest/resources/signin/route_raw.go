package signin

import (
	"cmp"
	"errors"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/rest"
	signinPkg "busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
)

// HandleStart sends the browser to a provider to sign in: GET
// /auth/{provider}/start with workspace (its identifier), and optionally
// return, intent (signin, activate) and activation (the invitation's
// token), or a ticket of POST /auth/{provider}/link. It sets a cookie that
// binds the sign-in to this browser. A sign-in that cannot start goes back
// to the workspace's /auth/callback with an error.
func (r *Resources) HandleStart(w http.ResponseWriter, req *http.Request) {
	provider := mux.Vars(req)["provider"]
	if !signinPkg.KnownProvider(provider) {
		http.NotFound(w, req)
		return
	}
	r.start(w, req, provider)
}

// HandleSSOStart sends the browser to a workspace's identity provider to
// sign in: GET /auth/sso/{connection}/start, as HandleStart.
func (r *Resources) HandleSSOStart(w http.ResponseWriter, req *http.Request) {
	method, ok := signinPkg.ConnectionMethod(connections.KindOIDC, mux.Vars(req)["connection"])
	if !ok {
		http.NotFound(w, req)
		return
	}
	r.start(w, req, method)
}

// HandleSAMLStart sends the browser to a workspace's SAML identity
// provider to sign in: GET /auth/saml/{connection}/start, as HandleStart.
func (r *Resources) HandleSAMLStart(w http.ResponseWriter, req *http.Request) {
	method, ok := signinPkg.ConnectionMethod(connections.KindSAML, mux.Vars(req)["connection"])
	if !ok {
		http.NotFound(w, req)
		return
	}
	r.start(w, req, method)
}

// HandleCallback takes a provider's answer: GET (or POST, for Apple's
// form_post) /auth/{provider}/callback. It sends the browser to the
// workspace's /auth/callback with a one-time code, or an error.
func (r *Resources) HandleCallback(w http.ResponseWriter, req *http.Request) {
	provider := mux.Vars(req)["provider"]
	if !signinPkg.KnownProvider(provider) {
		http.NotFound(w, req)
		return
	}
	r.callback(w, req, provider)
}

// HandleSSOCallback takes a workspace's identity provider's answer: GET
// (or POST) /auth/sso/{connection}/callback, as HandleCallback.
func (r *Resources) HandleSSOCallback(w http.ResponseWriter, req *http.Request) {
	method, ok := signinPkg.ConnectionMethod(connections.KindOIDC, mux.Vars(req)["connection"])
	if !ok {
		http.NotFound(w, req)
		return
	}
	r.callback(w, req, method)
}

// HandleSAMLACS takes a workspace's SAML identity provider's answer: POST
// /auth/saml/{connection}/acs (HTTP-POST binding), with SAMLResponse and
// RelayState. It sends the browser on as HandleCallback.
func (r *Resources) HandleSAMLACS(w http.ResponseWriter, req *http.Request) {
	method, ok := signinPkg.ConnectionMethod(connections.KindSAML, mux.Vars(req)["connection"])
	if !ok {
		http.NotFound(w, req)
		return
	}
	r.callback(w, req, method)
}

// HandleSAMLMetadata serves a SAML connection's metadata, for its identity
// provider: GET /auth/saml/{connection}/metadata.
func (r *Resources) HandleSAMLMetadata(w http.ResponseWriter, req *http.Request) {
	id, err := types.NewIDV7(mux.Vars(req)["connection"])
	if err != nil {
		http.NotFound(w, req)
		return
	}
	data, err := r.signin.SAMLMetadata(req.Context(), id)
	if errors.Is(err, connections.ErrNoSuchConnection) || errors.Is(err, signinPkg.ErrNotSAML) {
		http.NotFound(w, req)
		return
	}
	if err != nil {
		r.logger.Warn("failed to serve SAML metadata", zap.Error(err))
		http.Error(w, "The metadata could not be built.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data) //nolint:gosec // G705: XML the server built, served as SAML metadata
}

// RegisterStartRoute registers GET /auth/{provider}/start, GET
// /auth/sso/{connection}/start and GET /auth/saml/{connection}/start.
func (r *Resources) RegisterStartRoute(s *rest.Server) {
	s.AddRawRoute(ResourceID, http.MethodGet, "/sso/{connection}/start", r.HandleSSOStart)
	s.AddRawRoute(ResourceID, http.MethodGet, "/saml/{connection}/start", r.HandleSAMLStart)
	s.AddRawRoute(ResourceID, http.MethodGet, "/{provider}/start", r.HandleStart)
}

// RegisterCallbackRoutes registers GET and POST /auth/{provider}/callback
// and /auth/sso/{connection}/callback, POST /auth/saml/{connection}/acs
// and GET /auth/saml/{connection}/metadata.
func (r *Resources) RegisterCallbackRoutes(s *rest.Server) {
	s.AddRawRoute(ResourceID, http.MethodPost, "/saml/{connection}/acs", r.HandleSAMLACS)
	s.AddRawRoute(ResourceID, http.MethodGet, "/saml/{connection}/metadata", r.HandleSAMLMetadata)
	s.AddRawRoute(ResourceID, http.MethodGet, "/sso/{connection}/callback", r.HandleSSOCallback)
	s.AddRawRoute(ResourceID, http.MethodPost, "/sso/{connection}/callback", r.HandleSSOCallback)
	s.AddRawRoute(ResourceID, http.MethodGet, "/{provider}/callback", r.HandleCallback)
	s.AddRawRoute(ResourceID, http.MethodPost, "/{provider}/callback", r.HandleCallback)
}

// start starts a sign-in with a provider or a connection's method.
func (r *Resources) start(w http.ResponseWriter, req *http.Request, provider string) {
	q := req.URL.Query()
	started, err := r.signin.Start(req.Context(), signinPkg.StartParams{
		Provider:   provider,
		Workspace:  q.Get("workspace"),
		Return:     q.Get("return"),
		Intent:     q.Get("intent"),
		Activation: q.Get("activation"),
		Ticket:     q.Get("ticket"),
	})
	if err != nil {
		r.fail(w, req, err)
		return
	}
	//nolint:gosec // G124: SameSite None, as Apple's callback is a cross-site POST; Secure and HttpOnly
	http.SetCookie(w, &http.Cookie{
		Name:     signinPkg.CookieName,
		Value:    started.Cookie,
		Path:     "/",
		Expires:  started.Expires,
		MaxAge:   int(signinPkg.FlowTTL.Seconds()),
		HttpOnly: true,
		Secure:   true,
		// Apple's callback is a cross-site POST.
		SameSite: http.SameSiteNoneMode,
	})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, req, started.URL, http.StatusFound)
}

// callback ends a sign-in with a provider or a connection's method: a
// SAML identity provider posts SAMLResponse with the state as RelayState.
func (r *Resources) callback(w http.ResponseWriter, req *http.Request, provider string) {
	// A SAML response, signed and maybe encrypted, is larger than a code.
	req.Body = http.MaxBytesReader(w, req.Body, 512<<10)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	var cookie string
	if c, err := req.Cookie(signinPkg.CookieName); err == nil {
		cookie = c.Value
	}
	//nolint:gosec // G124: clears the cookie set by HandleStart, with its attributes
	http.SetCookie(w, &http.Cookie{
		Name: signinPkg.CookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true,
		SameSite: http.SameSiteNoneMode,
	})
	redirect, err := r.signin.Callback(req.Context(), provider, signinPkg.CallbackParams{
		State:        cmp.Or(req.Form.Get("state"), req.PostForm.Get("RelayState")),
		Code:         req.Form.Get("code"),
		SAMLResponse: req.PostForm.Get("SAMLResponse"),
		Error:        req.Form.Get("error"),
		Cookie:       cookie,
	})
	if err != nil {
		r.fail(w, req, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, req, redirect, http.StatusSeeOther) //nolint:gosec // G710: a workspace address the server built
}

// fail ends a sign-in that went wrong: back to the workspace with the
// error when it is known, else a plain page.
func (r *Resources) fail(w http.ResponseWriter, req *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if flowErr, ok := errors.AsType[*signinPkg.FlowError](err); ok {
		if redirect := flowErr.Redirect(); redirect != "" {
			//nolint:gosec // G710: a workspace address the server built
			http.Redirect(w, req, redirect, http.StatusSeeOther)
			return
		}
		http.Error(w, "This sign-in expired or is not valid: go back to the sign-in page and start again.",
			http.StatusBadRequest)
		return
	}
	r.logger.Warn("failed to run a sign-in", zap.Error(err))
	http.Error(w, "The sign-in failed: go back to the sign-in page and try again.", http.StatusInternalServerError)
}
