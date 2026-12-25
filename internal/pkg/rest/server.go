package rest

import (
	"context"
	"fmt"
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

func (s *Server) start(ctx context.Context) error {
	stdLog, err := zap.NewStdLogAt(
		s.logger.With(zap.String("go", "net/http")),
		zap.ErrorLevel,
	)
	if err != nil {
		return fmt.Errorf("failed to initialize a stdlib logger: %w", err)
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

	// give one second to check if server started
	stop := make(chan error, 1)
	go func() {
		s.logger.With(zap.String("listen_address", s.srv.Addr)).Info("starting server")
		if listenErr := s.srv.ListenAndServe(); listenErr != nil && listenErr != http.ErrServerClosed {
			stop <- listenErr
		}
	}()

	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	select {
	case stopErr := <-stop:
		s.logger.With(zap.Error(stopErr)).Warn("failed to start the server")
		return err
	case <-ctx.Done():
		s.logger.Info("server started", zap.String("listen_address", s.srv.Addr))
		return nil
	}
}

func (s *Server) shutdown(ctx context.Context) error {
	s.logger.Info("stopping server")
	if err := runner.ShutdownHTTP(ctx, s.srv, ShutdownTimeout); err != nil {
		s.logger.Warn("failed to gracefully shutdown the server", zap.Error(err))
		return nil
	}
	s.logger.Info("server stopped")
	return nil
}
