package auth

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-http-utils/headers"
	"github.com/gorilla/mux"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// IsIntegration tells whether a request runs for an integration: it
// carries an integration's access token, and runs as its bot.
func IsIntegration(ctx context.Context) bool {
	_, ok := integrations.GetAccess(ctx)
	return ok
}

// CheckIntegration refuses a request made with an integration's token
// that its route does not open to it: the route declares no scope
// ([route.WithScope]), or one the token does not hold. Nil for any other
// request. The rest server runs it before decoding every route's input,
// and the auth inputs run it again.
func CheckIntegration(r *http.Request) error {
	ctx := r.Context()
	access, ok := integrations.GetAccess(ctx)
	if !ok {
		return nil
	}
	scope := route.GetScope(ctx)
	if call := getCall(ctx); call != nil {
		call.scope = string(scope)
	}
	switch {
	case scope == "":
		return deny(ctx)
	case scope == route.ScopeAnyIntegration:
		return nil
	case !access.Grants(integrations.Scope(scope)):
		return deny(ctx, string(scope))
	}
	return nil
}

// RefuseIntegration refuses any request made with an integration's token:
// the admin inputs (instance and workspace administrators) run it, as no
// integration ever gets admin rights, and the raw routes. Handlers may run
// it for what no integration may reach. Nil for any other request.
func RefuseIntegration(ctx context.Context) error {
	if !IsIntegration(ctx) {
		return nil
	}
	return deny(ctx)
}

// RequireScope refuses a request made with an integration's token that
// does not hold `scope`; nil for any other request. It is for the
// handlers of routes open to any integration
// ([route.WithAnyIntegration]) that decide by what they read, such as a
// file, which follows the area it belongs to.
func RequireScope(ctx context.Context, scope string) error {
	access, ok := integrations.GetAccess(ctx)
	if !ok || access.Grants(integrations.Scope(scope)) {
		return nil
	}
	return deny(ctx, scope)
}

// isSessionToken tells a session token, a JWT (three parts separated by
// dots), from an integration's access token (random, without dots), so
// that session tokens never pay the database lookup of integrations.
func isSessionToken(token string) bool {
	return strings.Count(token, ".") == 2
}

// serveIntegration authenticates a request made with an integration's
// access token, counts it against the integration's calls per minute,
// then serves it as the integration's bot, and records it in the
// integration's call history.
func (c *Middleware) serveIntegration(w http.ResponseWriter, r *http.Request, token string, next http.Handler) {
	start := time.Now()
	ctx := r.Context()
	loc := locale.Get(ctx)

	access, err := c.integrations.Authenticate(ctx, token)
	if err != nil {
		c.refuseIntegrationToken(w, r, err)
		return
	}

	call := &integrationCall{}
	ctx = context.WithValue(ctx, callKey{}, call)
	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	rate := integrations.Rate{Allowed: true}
	if !c.isUncounted(r) {
		rate, err = c.integrations.CountCall(ctx, access)
	}
	if err != nil {
		// Counting failed: the call goes on, rather than fail for it.
		c.logger.Warn("failed to count an integration call", zap.Error(err))
		rate = integrations.Rate{Allowed: true}
	}
	defer func() {
		c.recordCall(r, sw, call, access, start, !rate.Allowed && !rate.FirstRefused)
	}()

	if !rate.Allowed {
		retry := max(int(time.Until(rate.Reset).Round(time.Second).Seconds()), 1)
		sw.Header().Set(headers.RetryAfter, strconv.Itoa(retry))
		c.send(r.Context(), sw, resterrors.NewRateLimit(
			loc.Get("the integration made too many calls this minute"),
		))
		return
	}

	bot, err := c.users.Get(ctx, access.Bot)
	if err != nil {
		c.logger.Warn("failed to get the bot of an integration", zap.Error(err))
		c.send(r.Context(), sw, resterrors.NewBadAuthentication())
		return
	}

	ctx = authctx.WithToken(ctx, token)
	ctx = authctx.WithUser(ctx, bot)
	ctx = integrations.WithAccess(ctx, access)
	next.ServeHTTP(sw, r.WithContext(ctx))
}

// isUncounted tells whether the route of a request is left out of the
// integrations' calls per minute.
func (c *Middleware) isUncounted(r *http.Request) bool {
	cur := mux.CurrentRoute(r)
	if cur == nil {
		return false
	}
	tpl, err := cur.GetPathTemplate()
	return err == nil && c.uncounted[r.Method+" "+tpl]
}

// refuseIntegrationToken answers a request whose integration token was
// refused: unknown or expired (401), or its integration stopped by a
// switch (403, naming it).
func (c *Middleware) refuseIntegrationToken(w http.ResponseWriter, r *http.Request, err error) {
	loc := locale.Get(r.Context())
	if unavailable, ok := errors.AsType[*integrations.UnavailableError](err); ok {
		integrations.CallsTokensRefusedTotal.Inc("off")
		c.send(r.Context(), w, resterrors.NewIntegrationsOff(string(unavailable.By)))
		return
	}
	if errors.Is(err, integrations.ErrInvalidToken) {
		integrations.CallsTokensRefusedTotal.Inc("invalid")
		c.send(r.Context(), w, resterrors.NewBadAuthentication(loc.Get("invalid token")))
		return
	}
	c.logger.Warn("failed to authenticate an integration", zap.Error(err))
	c.send(r.Context(), w, resterrors.NewServer())
}

// recordCall records an integration's call once answered: its route's
// template (never the path called), the scope the route declares, the
// status and what the path names.
func (c *Middleware) recordCall(
	r *http.Request,
	sw *statusWriter,
	call *integrationCall,
	access integrations.Access,
	start time.Time,
	noHistory bool,
) {
	p := integrations.CallParams{
		Access:    access,
		Method:    r.Method,
		Route:     unmatchedRoute,
		Scope:     call.scope,
		Status:    sw.status,
		Outcome:   integrations.OutcomeOf(sw.status, call.denied),
		Duration:  time.Since(start),
		At:        start,
		NoHistory: noHistory,
	}
	if cur := mux.CurrentRoute(r); cur != nil {
		if tpl, err := cur.GetPathTemplate(); err == nil {
			p.Route = tpl
			p.Target = callTarget(tpl, mux.Vars(r))
		}
	}
	c.integrations.RecordCall(p)
}

// send sends an error, logging a failure to.
func (c *Middleware) send(ctx context.Context, w http.ResponseWriter, e *resterrors.Error) {
	if err := e.Send(ctx, w); err != nil {
		c.logger.Warn("failed to send error", zap.Error(err))
	}
}

// unmatchedRoute is the route recorded for a call that matched none.
const unmatchedRoute = "unmatched"

// callKey is the context key of the [integrationCall] of a request.
type callKey struct{}

// integrationCall is what the checks learn of an integration's call, for
// its record: the scope its route declares, and whether its token was
// denied.
type integrationCall struct {
	scope  string
	denied bool
}

// getCall returns the integration's call of a request, nil when it is not
// one.
func getCall(ctx context.Context) *integrationCall {
	c, _ := ctx.Value(callKey{}).(*integrationCall)
	return c
}

// deny marks the call denied and returns the error refusing it: with the
// scope missing as its detail, without details when the route is closed
// to integrations.
func deny(ctx context.Context, scope ...string) *resterrors.Error {
	if call := getCall(ctx); call != nil {
		call.denied = true
	}
	return resterrors.NewIntegrationScope(scope...)
}

// pathParam matches a parameter of a route template.
var pathParam = regexp.MustCompile(`\{(\w+)(?::[^}]*)?\}`)

// callTarget is what a call acted on: the last identifier its path
// names. Its type is the parameter's name without `_id` (`task` for
// `{task_id}`), the route's resource for a plain `{id}`.
func callTarget(tpl string, vars map[string]string) *integrations.Target {
	params := pathParam.FindAllStringSubmatch(tpl, -1)
	for _, param := range slices.Backward(params) {
		name := param[1]
		id, err := types.NewIDV7(vars[name])
		if err != nil {
			continue
		}
		kind := strings.TrimSuffix(name, "_id")
		if kind == "id" {
			kind, _, _ = strings.Cut(strings.TrimPrefix(tpl, "/"), "/")
		}
		return &integrations.Target{Type: kind, ID: id.String()}
	}
	return nil
}

// statusWriter remembers the status written to the client.
type statusWriter struct {
	http.ResponseWriter

	status      int
	wroteHeader bool
}

// WriteHeader records the status, then writes it.
func (w *statusWriter) WriteHeader(status int) {
	if !w.wroteHeader && status >= http.StatusOK {
		w.status, w.wroteHeader = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write writes the body, with the implicit 200 status.
func (w *statusWriter) Write(b []byte) (int, error) {
	w.wroteHeader = true
	return w.ResponseWriter.Write(b)
}

// Flush flushes the underlying writer.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap is the underlying writer, for [http.ResponseController].
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
