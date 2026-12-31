// Package auth holds the authentication middleware.
package auth

import (
	"errors"
	"net/http"

	"go.uber.org/fx"
	"go.uber.org/zap"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/users"
)

// Module is the fx module for the auth middleware.
var Module = fx.Module("middlewares/auth",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*authPkg.I), new(*users.Instance), new(*integrations.Instance), new(*mfa.Instance)),
	)),
	fx.Invoke(func(*Middleware) {}),
)

// Middleware is the authentication middleware.
type Middleware struct {
	auth         Auth
	users        Users
	integrations Integrations
	logger       *zap.Logger
	mfa          MFA
	// uncounted are the routes left out of the integrations' calls per
	// minute, by method and path template.
	uncounted map[string]bool
}

// New creates the authentication middleware. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(auth Auth, users Users, in Integrations, m MFA, logger *zap.Logger) *Middleware {
	return &Middleware{
		auth:         auth,
		users:        users,
		integrations: in,
		logger:       log.ComponentLogger(logger, "middlewares", "auth"),
		mfa:          m,
	}
}

// SetRoutes tells the routes of the server, before it starts: some are left
// out of the integrations' calls per minute ([route.WithoutIntegrationCount]).
func (c *Middleware) SetRoutes(routes []route.Options) {
	c.uncounted = map[string]bool{}
	for _, r := range routes {
		if r.IntegrationsUncounted {
			c.uncounted[r.Method+" "+r.Path] = true
		}
	}
}

// Middleware returns an HTTP middleware that extracts and validates Bearer
// tokens: a session's (a JWT), or an integration's access token, whose
// request then runs as the integration's bot (see serveIntegration).
func (c *Middleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loc := locale.Get(r.Context())
		token, ok := c.getTokenFromBearer(w, r)
		if !ok {
			return
		}
		if token == "" {
			next.ServeHTTP(w, r)
			return
		}
		if !isSessionToken(token) {
			c.serveIntegration(w, r, token, next)
			return
		}

		sess, err := c.auth.ParseToken(r.Context(), token)

		if c.sendSessionEnded(w, r, err) {
			return
		}

		if message := tokenErrorMessage(loc, err); message != "" {
			err = resterrors.NewBadAuthentication(message).Send(r.Context(), w)
			if err != nil {
				c.logger.Warn("failed to send error", zap.Error(err))
			}
			return
		}

		usr, ok := c.getSessionUser(w, r, sess)
		if !ok {
			return
		}

		ctx := r.Context()
		ctx = authctx.WithSession(ctx, sess)
		ctx = authctx.WithToken(ctx, token)
		ctx = authctx.WithUser(ctx, usr)
		ctx = c.withAdminMFA(ctx, sess, usr)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// getSessionUser gets the user of a session, or answers the request and
// tells it did not: a deactivated account's sessions end with it, and one
// that was missed is refused all the same.
func (c *Middleware) getSessionUser(
	w http.ResponseWriter,
	r *http.Request,
	sess *repository.Session,
) (users.User, bool) {
	usr, err := c.users.Get(r.Context(), sess.User)
	if err != nil {
		c.logger.Warn("failed to get user from session", zap.Error(err))
		err = resterrors.NewBadAuthentication().Send(r.Context(), w)
		if err != nil {
			c.logger.Warn("failed to send error", zap.Error(err))
		}
		return nil, false
	}
	if !usr.Active() {
		c.sendSessionEnded(w, r, &authPkg.SessionEndedError{Reason: authPkg.EndReasonAccountDeactivated})
		return nil, false
	}
	return usr, true
}

// sendSessionEnded answers a request with an ended session with
// SessionEnded and why, and tells whether it did.
func (c *Middleware) sendSessionEnded(w http.ResponseWriter, r *http.Request, err error) bool {
	ended, isEnded := errors.AsType[*authPkg.SessionEndedError](err)
	if !isEnded {
		return false
	}
	if errSend := resterrors.NewSessionEnded().
		WithEndReason(ended.Reason.String()).
		Send(r.Context(), w); errSend != nil {
		c.logger.Warn("failed to send error", zap.Error(errSend))
	}
	return true
}

// tokenErrorMessage is why a session token was refused, or empty when it
// was not.
func tokenErrorMessage(loc i18n.Locale, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, authPkg.ErrTokenInvalid):
		return loc.Get("invalid token")
	case errors.Is(err, authPkg.ErrTokenDate):
		return loc.Get("session has expired")
	case errors.Is(err, authPkg.ErrInvalidSession):
		return loc.Get("token is invalid")
	default:
		return loc.Get("failed to parse token")
	}
}
