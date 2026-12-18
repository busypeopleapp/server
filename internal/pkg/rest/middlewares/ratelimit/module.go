// Package ratelimit is a middleware that handles request rate limiting.
package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/go-http-utils/headers"
	"github.com/gorilla/mux"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/config"
)

// Module is the fx module for the middlewares/ratelimit.
var Module = fx.Module("middlewares/ratelimit",
	fx.Provide(newConfig),
	fx.Provide(New),
	fx.Invoke(RegisterHooks),
)

// Middleware handles request rate limiting.
type Middleware struct {
	cache  cachestore.Storer
	config Config
	logger *zap.Logger
}

// RequestSpecs holds the resolved rate limit configuration for a request.
type RequestSpecs struct {
	Anonymous             uint32
	Authenticated         uint32
	DisabledAnonymous     bool
	DisabledAuthenticated bool
	Route                 string
}

// CheckResult holds the outcome of a rate limit check.
type CheckResult struct {
	Blocked   bool
	Limit     uint32
	Remaining uint32
	Reset     time.Time
}

// ErrCacheRequired is returned when rate limiting is enabled but the cache (Redis) is not.
var ErrCacheRequired = errors.New("rate limiting requires cache (Redis) to be enabled: " +
	"set REDIS_ENABLED=true or disable rate limiting with REST_RATELIMIT_ENABLED=false")

// New creates a rate limit middleware.
func New(cfg Config, cache cachestore.Storer, logger *zap.Logger) *Middleware {
	return &Middleware{
		cache:  cache,
		config: cfg,
		logger: log.ComponentLogger(logger, "middlewares", "ratelimit"),
	}
}

// RegisterHooks wires the rate limiter's start-up validation into the
// application lifecycle: rate limiting requires the cache to be enabled. It is
// exported so external tests can drive the check through an fxtest.Lifecycle.
func RegisterHooks(lc fx.Lifecycle, m *Middleware) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			if !m.config.Enabled {
				return nil
			}
			redisCfg, err := config.Parse[cachestore.Config]("REDIS")
			if err != nil {
				return err
			}
			if !redisCfg.Enabled {
				return ErrCacheRequired
			}
			return nil
		},
	})
}

// Middleware returns a mux.MiddlewareFunc that enforces rate limits.
func (m *Middleware) Middleware(routes []route.Options) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !m.config.Enabled {
				next.ServeHTTP(w, r)
				return
			}

			specs := getLimits(r, routes, m.config)
			isAuth := authctx.GetUser(r.Context()) != nil

			if (isAuth && specs.DisabledAuthenticated) || (!isAuth && specs.DisabledAnonymous) {
				next.ServeHTTP(w, r)
				return
			}

			var res CheckResult

			if isAuth {
				res = m.CheckAuth(r, specs)
			} else {
				res = m.CheckAnonymous(r, specs)
			}

			w.Header().Set(headers.XRatelimitLimit, strconv.FormatUint(uint64(res.Limit), 10))
			w.Header().Set(headers.XRatelimitRemaining, strconv.FormatUint(uint64(res.Remaining), 10))
			w.Header().Set(headers.XRatelimitReset, strconv.FormatInt(res.Reset.Unix(), 10))

			if res.Blocked {
				w.Header().Set(headers.RetryAfter, strconv.FormatInt(retryAfter(res.Reset, time.Now()), 10))
				RatelimitRejectedTotal.Inc(userLabel(isAuth))
				if sendErr := resterrors.NewRateLimit().Send(r.Context(), w); sendErr != nil {
					m.logger.Warn("failed to send rate limit error", zap.Error(sendErr))
				}
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CheckAuth checks the rate limit for an authenticated request.
func (m *Middleware) CheckAuth(r *http.Request, specs RequestSpecs) CheckResult {
	usr := authctx.GetUser(r.Context())

	if usr == nil {
		m.logger.Error("this should never happen !")
		return CheckResult{}
	}

	return m.check(
		r.Context(),
		fmt.Sprintf("ratelimit:authenticated:%s:%s", usr.ID().String(), specs.Route),
		specs.Authenticated,
	)
}

// CheckAnonymous checks the rate limit for an anonymous request.
func (m *Middleware) CheckAnonymous(r *http.Request, specs RequestSpecs) CheckResult {
	ip := "unknown-ip"
	if remoteaddr.Get(r.Context()).IP != nil {
		ip = remoteaddr.Get(r.Context()).IP.String()
	}
	return m.check(
		r.Context(),
		fmt.Sprintf("ratelimit:anonymous:%s:%s", ip, specs.Route),
		specs.Anonymous,
	)
}

func (m *Middleware) check(ctx context.Context, cacheKey string, limit uint32) CheckResult {
	res := CheckResult{
		Limit: limit,
	}

	// Count the request even if the client cancels it meanwhile: with the
	// request context, a cancel fails the increment and the request goes
	// uncounted. Bounded so a slow cache can't hold the request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkTimeout)
	defer cancel()

	// A fixed window: the key expires a minute after the window's first
	// request, whatever comes next. The reset is when the key expires.
	count64 := m.cache.Incr(ctx, cacheKey, window)
	count := uint32(min(count64, math.MaxUint32))

	res.Blocked = count > limit
	if count < limit {
		res.Remaining = limit - count
	}
	ttl := m.cache.TTL(ctx, cacheKey)
	if ttl <= 0 || ttl > window {
		ttl = window
	}
	res.Reset = time.Now().Add(ttl)
	return res
}

func getLimits(r *http.Request, routes []route.Options, cfg Config) RequestSpecs {
	res := RequestSpecs{
		Anonymous:     cfg.Anonymous,
		Authenticated: cfg.Authenticated,
		Route:         "general",
	}

	cur := mux.CurrentRoute(r)
	if cur == nil {
		return res
	}
	path, err := cur.GetPathTemplate()
	if err != nil {
		return res
	}

	hasSpecific := false
	for _, r := range routes {
		if r.Path == path {
			res.DisabledAnonymous = r.RatelimitAnonymousDisabled
			if r.RatelimitAnonymous != 0 {
				hasSpecific = true
				res.Anonymous = r.RatelimitAnonymous
			}
			res.DisabledAuthenticated = r.RatelimitAuthenticatedDisabled
			if r.RatelimitAuthenticated != 0 {
				hasSpecific = true
				res.Authenticated = r.RatelimitAuthenticated
			}
			break
		}
	}
	if hasSpecific {
		res.Route = path
	}
	return res
}

// newConfig parses the rate limit configuration from the environment.
func newConfig() (Config, error) {
	return config.Parse[Config]("REST_RATELIMIT")
}

const (
	// checkTimeout bounds the cache calls of one rate limit check.
	checkTimeout = 2 * time.Second
	// window is how long the requests are counted: the limits are per minute.
	window = time.Minute
)

// userLabel is the user label of the rejected requests.
func userLabel(authenticated bool) string {
	if authenticated {
		return "authenticated"
	}
	return "anonymous"
}

// retryAfter is how many seconds until the window resets, at least 1.
func retryAfter(reset, now time.Time) int64 {
	return max(int64(math.Ceil(reset.Sub(now).Seconds())), 1)
}
