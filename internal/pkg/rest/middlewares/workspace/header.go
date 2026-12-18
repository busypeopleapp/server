package workspace

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Header is the HTTP header used to pass the workspace identifier.
const (
	Header = "X-Busypeople-Workspace"
)

// getWorkspaceFromRequest reads the workspace of the request from its
// header. An integration's token names its workspace: without the header,
// the request runs in it, and a header naming another one is refused. A
// session works only in the workspace it was opened in: a header naming
// another one, or any header with a session opened outside a workspace,
// is refused with SessionWrongWorkspace. A session whose user's email is
// outside the workspace's allowed email domains is refused with
// EmailDomainNotAllowed, one signed in with a method the workspace no
// longer allows with SignInMethodRevoked, and one without a second factor
// in a workspace that requires one with MfaRequired.
func (c *Middleware) getWorkspaceFromRequest(w http.ResponseWriter, r *http.Request) (wsPkg.Workspace, bool) {
	wsHeader := r.Header.Get(Header)
	access, isIntegration := integrations.GetAccess(r.Context())
	if wsHeader == "" && !isIntegration {
		return nil, true
	}

	loc := locale.Get(r.Context())

	id := access.Workspace
	if wsHeader != "" {
		var err error
		id, err = types.NewIDV7(strings.TrimSpace(wsHeader))
		if err != nil {
			c.send(w, r, resterrors.NewBadRequest(loc.Get("invalid workspace identifier")))
			return nil, false
		}
	}
	if restErr := refuseOtherWorkspace(r, id, access.Workspace, isIntegration); restErr != nil {
		c.send(w, r, restErr)
		return nil, false
	}

	ws, err := c.ws.Get(r.Context(), id)
	if errors.Is(err, wsPkg.ErrNoSuchWorkspace) {
		c.send(w, r, resterrors.NewNotFound(loc.Get("no such workspace")))
		return nil, false
	}
	if err != nil {
		c.logger.Warn("failed to get workspace", zap.Error(err))
		c.send(w, r, resterrors.NewServer())
		return nil, false
	}

	if restErr := c.refuseEmailDomain(r, id, isIntegration); restErr != nil {
		c.send(w, r, restErr)
		return nil, false
	}
	if restErr := c.refuseRevokedMethod(r, id); restErr != nil {
		c.send(w, r, restErr)
		return nil, false
	}
	if restErr := c.refuseWithoutMFA(r, id, isIntegration); restErr != nil {
		c.send(w, r, restErr)
		return nil, false
	}

	return ws, true
}

// refuseOtherWorkspace refuses a request whose token is not for the
// workspace id: an integration's token names its workspace, and a session
// works only in the workspace it was opened in.
func refuseOtherWorkspace(
	r *http.Request,
	id, integrationWorkspace types.IDV7,
	isIntegration bool,
) *resterrors.Error {
	if isIntegration && id != integrationWorkspace {
		return resterrors.NewForbidden(locale.Get(r.Context()).Get("the integration's token is for another workspace"))
	}
	if sess := authctx.GetSession(r.Context()); sess != nil && (!sess.Workspace.Valid || sess.Workspace.IDV7 != id) {
		return resterrors.NewSessionWrongWorkspace()
	}
	return nil
}

// refuseEmailDomain refuses a session whose user's email is outside the
// allowed email domains of the workspace id. Integrations and bots are
// exempt: they have no email.
func (c *Middleware) refuseEmailDomain(r *http.Request, id types.IDV7, isIntegration bool) *resterrors.Error {
	if isIntegration || authctx.GetSession(r.Context()) == nil {
		return nil
	}
	usr := authctx.GetUser(r.Context())
	if usr == nil || usr.Bot() {
		return nil
	}
	domains, err := c.wsSettings.EmailDomains(r.Context(), id)
	if err != nil {
		c.logger.Warn("failed to read the workspace's allowed email domains", zap.Error(err))
		return resterrors.NewServer()
	}
	if workspacesettings.EmailDomainAllowed(domains, usr.Email()) {
		return nil
	}
	return resterrors.NewEmailDomainNotAllowed()
}

// refuseRevokedMethod refuses a session whose sign-in method the workspace
// no longer allows: a connection (`oidc:<id>`, `saml:<id>`) that no longer
// signs in, a password the workspace turned off, or another method's
// `auth.methods.<method>` setting, which reads as off while the instance
// turned the method off. A method without such a setting is not checked
// here.
func (c *Middleware) refuseRevokedMethod(r *http.Request, id types.IDV7) *resterrors.Error {
	sess := authctx.GetSession(r.Context())
	if sess == nil || sess.Method == "" {
		return nil
	}
	allowed, err := c.methodAllowed(r.Context(), id, sess.Method)
	if errors.Is(err, workspacesettings.ErrUnknownSetting) {
		return nil
	}
	if err != nil {
		c.logger.Warn("failed to read whether the workspace allows a sign-in method", zap.Error(err))
		return resterrors.NewServer()
	}
	if !allowed {
		return resterrors.NewSignInMethodRevoked().WithMethod(sess.Method)
	}
	return nil
}

// methodAllowed tells whether a workspace allows the sessions of a sign-in
// method.
func (c *Middleware) methodAllowed(ctx context.Context, id types.IDV7, method string) (bool, error) {
	if strings.Contains(method, ":") {
		return c.connections.MethodAllowed(ctx, id, method)
	}
	if method == methodPassword {
		return c.connections.PasswordAllowed(ctx, id)
	}
	return c.wsSettings.Bool(
		ctx,
		id,
		workspacesettings.AuthCategory+workspacesettings.Key(".methods."+method),
	)
}

// methodPassword is the method of the sessions opened with a password.
const methodPassword = "password"

// refuseWithoutMFA refuses a session that did not pass a second factor in
// a workspace that requires one. A session restricted to adding one passes:
// its routes are limited by the auth inputs instead. Integrations have no
// session.
func (c *Middleware) refuseWithoutMFA(r *http.Request, id types.IDV7, isIntegration bool) *resterrors.Error {
	sess := authctx.GetSession(r.Context())
	if isIntegration || sess == nil || sess.Mfa || sess.Restricted.Valid {
		return nil
	}
	required, err := c.mfa.Required(r.Context(), id)
	if err != nil {
		c.logger.Warn("failed to read whether the workspace requires a second factor", zap.Error(err))
		return resterrors.NewServer()
	}
	if required {
		return resterrors.NewMfaRequired()
	}
	return nil
}

// send writes a REST error as the response.
func (c *Middleware) send(w http.ResponseWriter, r *http.Request, restErr *resterrors.Error) {
	if errSend := restErr.Send(r.Context(), w); errSend != nil {
		c.logger.Warn("failed to send error", zap.Error(errSend))
	}
}
