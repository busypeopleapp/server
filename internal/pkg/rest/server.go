package rest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/middlewares/logger"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/internal/pkg/rest/middlewares/timeout"
	"busypeople.tech/server/internal/pkg/runner"
)

// ReadHeaderTimeout is the maximum duration for reading request headers.
var ReadHeaderTimeout = 10 * time.Second

// ShutdownTimeout is how long the requests in progress have to finish when
// the server stops: part of [runner.StopTimeout], the rest being for the
// other modules, which stop after it.
const ShutdownTimeout = 4 * time.Second

// Start opens the port, then serves in the background until [Server.Shutdown].
// It fails when the port cannot be opened, such as one already taken.
func (s *Server) Start(ctx context.Context) error {
	stdLog, err := zap.NewStdLogAt(
		s.logger.With(zap.String("go", "net/http")),
		zap.ErrorLevel,
	)
	if err != nil {
		return fmt.Errorf("failed to initialize a stdlib logger: %w", err)
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.config.BindAddress)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.config.BindAddress, err)
	}
	s.srv = &http.Server{
		Addr:              s.config.BindAddress,
		Handler:           s.Handler(),
		IdleTimeout:       s.config.Timeout.KeepAlive,
		ErrorLog:          stdLog,
		ReadHeaderTimeout: s.config.Timeout.Headers,
		// These timeouts are handled by the
		// [busypeople.tech/server/internal/pkg/rest/middlewares/timeout]
		// middleware.
		ReadTimeout:  -1,
		WriteTimeout: -1,
	}

	s.authMiddleware.SetRoutes(s.routes)

	// Middleware execution order matters.
	// Each middleware may depend on context values set by a previous one.
	// When adding or reordering middlewares, verify that all upstream
	// dependencies are satisfied.
	// Please keep the inline comments up to date when adding/removing middlewares.
	s.router.Use(
		// RouteMiddleware: tells the metrics which route matched.
		RouteMiddleware(s.routeLabels),
		// timeout: first so the deadline covers the entire request lifecycle,
		// including all subsequent middlewares and the handler.
		timeout.Middleware(s.routes, s.config.Timeout),
		// cors: early to short-circuit preflight OPTIONS requests.
		s.cors.Middleware(s.routes),
		// remoteaddr: resolves the client IP (X-Forwarded-For of trusted proxies only); used by ratelimit and logger.
		s.remoteAddr.Middleware,
		// requestid: used by logger.
		requestid.Middleware,
		// logger: records the request log line; needs requestid.
		logger.Middleware,
		// locale: detects the client locale for translated error messages.
		s.localeMiddleware.Middleware,
		// appversion: refuses the apps older than the instance's minimum
		// versions (426); needs locale for error translation. Before auth,
		// so that an old app is told to update whatever its session.
		s.appVersion.Middleware(s.routes),
		// auth: authenticates the caller; needs locale for error translation.
		s.authMiddleware.Middleware,
		// workspace: resolves the workspace from the authenticated user; needs auth.
		s.workspaceMiddleware.Middleware,
		// saas: gives the routes a SaaS calls the verifier of its tokens.
		s.saasMiddleware.Middleware,
		// ratelimit: enforces per-client request rate limits; needs auth for user identification.
		s.rateLimitMiddleware.Middleware(s.routes),
	)

	go func() {
		if serveErr := s.srv.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			s.logger.Error("server failed", zap.Error(serveErr))
		}
	}()
	s.logger.Info("server started", zap.String("listen_address", listener.Addr().String()))
	return nil
}

// Shutdown stops the server: the requests in progress have [ShutdownTimeout]
// to finish, then they are cut.
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info("stopping server")
	if err := runner.ShutdownHTTP(ctx, s.srv, ShutdownTimeout); err != nil {
		s.logger.Warn("failed to gracefully shutdown the server", zap.Error(err))
		return nil
	}
	s.logger.Info("server stopped")
	return nil
}
