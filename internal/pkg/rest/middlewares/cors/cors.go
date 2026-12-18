package cors

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/IGLOU-EU/go-wildcard/v2"
	"github.com/go-http-utils/headers"
	"github.com/gorilla/mux"
	"go.uber.org/zap"
)

// AllowsOrigin tells whether the request's Origin is one of the allowed
// CORS origins. WebSocket handshakes are not covered by CORS, so the
// realtime endpoint checks their origin with it.
func (c *Middleware) AllowsOrigin(r *http.Request) bool {
	return c.validOrigin(r)
}

func (c *Middleware) validOrigin(r *http.Request) bool {
	debug := func(message string) {
		if !c.debug {
			return
		}
		c.logger.Debug(
			message,
			zap.String("origin", r.Header.Get(headers.Origin)),
			zap.String("step", "matching origin"),
		)
	}

	if c.disabled {
		debug("CORS disabled, no match")
		return false
	}
	origin := r.Header.Get(headers.Origin)
	if origin == "" {
		debug("no origin, no match")
		return false
	}
	if c.allowAll {
		debug("allowAll is true, match")
		return true
	}
	if slices.Contains(c.allowedOrigins, origin) {
		debug("simple match")
		return true
	}
	for _, allowed := range c.allowedOriginsWildcard {
		if wildcard.Match(allowed, origin) {
			debug("wildcard match")
			return true
		}
	}
	debug("no match, no match")
	return false
}

func (c *Middleware) validRequest(r *http.Request, cfgs map[string]*pathConfig) bool {
	debug := func(message string, fields ...zap.Field) {
		if !c.debug {
			return
		}
		fields = append(fields,
			zap.String("origin", r.Header.Get(headers.Origin)),
			zap.String("step", "validating request"),
		)
		c.logger.Debug(message, fields...)
	}

	method := strings.ToUpper(r.Header.Get(headers.AccessControlRequestMethod))
	headers := strings.Split(r.Header.Get(headers.AccessControlRequestHeaders), ",")
	for i := range headers {
		headers[i] = http.CanonicalHeaderKey(strings.TrimSpace(headers[i]))
	}

	if method == "" && len(headers) == 0 {
		debug("no method, no headers, valid")
		return true
	}

	path, err := mux.CurrentRoute(r).GetPathTemplate()
	if err != nil || path == "" {
		debug("failed getting path, invalid", zap.Error(err))
		return false
	}

	cfg, ok := cfgs[path]
	if !ok {
		debug("not a known path, invalid")
		return false
	}

	if method != "" && !slices.Contains(cfg.methods, method) {
		debug("method not allowed, invalid", zap.String("method", method), zap.Strings("allowed", cfg.methods))
		return false
	}

	for i := range headers {
		if headers[i] == "" {
			continue
		}
		if !slices.Contains(cfg.inHeaders[method], headers[i]) {
			debug(
				"header not allowed, invalid",
				zap.String("header", headers[i]),
				zap.Strings("allowed", cfg.inHeaders[method]),
			)
			return false
		}
	}
	debug("valid")
	return true
}

func (c *Middleware) addCors(w http.ResponseWriter, r *http.Request, cfgs map[string]*pathConfig) {
	debug := func(message string, fields ...zap.Field) {
		if !c.debug {
			return
		}
		fields = append(fields,
			zap.String("origin", r.Header.Get(headers.Origin)),
			zap.String("step", "sending cors"),
		)
		c.logger.Debug(message, fields...)
	}

	w.Header().Set(headers.AccessControlAllowCredentials, "true")
	w.Header().Set(headers.AccessControlAllowOrigin, r.Header.Get(headers.Origin))
	w.Header().Set(headers.AccessControlMaxAge, strconv.Itoa(int(c.maxAge)))

	path, err := mux.CurrentRoute(r).GetPathTemplate()
	if err != nil || path == "" {
		debug("failed getting path", zap.Error(err))
		return
	}

	cfg, ok := cfgs[path]
	if !ok {
		debug("not a known path")
		return
	}

	if r.Method == http.MethodOptions {
		c.addPreflightCors(w, r, cfg)
		return
	}

	outList, okOut := cfg.outHeaders[r.Method]
	if okOut {
		w.Header().Set(headers.AccessControlExposeHeaders, strings.Join(outList, ", "))
	}
}

func (c *Middleware) addPreflightCors(w http.ResponseWriter, r *http.Request, cfg *pathConfig) {
	method := r.Header.Get(headers.AccessControlRequestMethod)
	w.Header().Set(headers.AccessControlAllowMethods, strings.Join(cfg.methods, ", "))

	allowedList, okIn := cfg.inHeaders[method]
	if okIn {
		var okList []string
		for requested := range strings.SplitSeq(r.Header.Get(headers.AccessControlRequestHeaders), ",") {
			requested = strings.TrimSpace(requested)
			if slices.ContainsFunc(allowedList, func(allowed string) bool {
				return strings.EqualFold(allowed, requested)
			}) {
				okList = append(okList, requested)
			}
		}
		if len(okList) > 0 {
			w.Header().Set(headers.AccessControlAllowHeaders, strings.Join(okList, ", "))
		}
	}
}
