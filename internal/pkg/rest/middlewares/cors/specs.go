package cors

import (
	"net/http"
	"slices"
	"sync"

	"github.com/go-http-utils/headers"

	"busypeople.tech/server/internal/pkg/auth"
	language "busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
)

var (
	// DefaultInHeaders is the default set of allowed request headers for CORS.
	DefaultInHeaders = []string{
		headers.Authorization,
		headers.ContentType,
		language.Header,
		requestid.Header,
		workspace.Header,
		auth.ClientHeader, auth.DeviceHeader,
	}
	// DefaultOutHeaders is the default set of exposed response headers for CORS.
	DefaultOutHeaders = []string{
		headers.ContentType,
		language.Header,
		requestid.Header,
		headers.RetryAfter,
		headers.XRatelimitLimit,
		headers.XRatelimitRemaining,
		headers.XRatelimitReset,
	}
)

type headerDef struct {
	In  []string
	Out []string
}

//nolint:gochecknoglobals // Populated at init time by generated code.
var (
	registeredHeadersMu sync.RWMutex
	registeredHeaders   = map[string]map[string]headerDef{}
)

// ResetPathHeaders clears all registered headers (for testing).
func ResetPathHeaders() {
	registeredHeadersMu.Lock()
	defer registeredHeadersMu.Unlock()
	registeredHeaders = map[string]map[string]headerDef{}
}

// RegisterPathHeaders registers custom input/output headers for a route path and method.
func RegisterPathHeaders(path, method string, in, out []string) {
	registeredHeadersMu.Lock()
	defer registeredHeadersMu.Unlock()
	if registeredHeaders[path] == nil {
		registeredHeaders[path] = make(map[string]headerDef)
	}
	registeredHeaders[path][method] = headerDef{In: in, Out: out}
}

type pathConfig struct {
	inHeaders  map[string][]string
	outHeaders map[string][]string
	methods    []string
}

func getPathConfig(routes []route.Options) map[string]*pathConfig {
	res := make(map[string]*pathConfig)
	for _, r := range routes {
		mergeConfig(res, r.Method, r.Path, getPathConfigRoute(r))
	}
	addMethods(res)
	return res
}

func getPathConfigRoute(r route.Options) *pathConfig {
	inHeaders := make(map[string][]string)
	outHeaders := make(map[string][]string)

	registeredHeadersMu.RLock()
	hdr, hasPath := registeredHeaders[r.Path]
	var h headerDef
	if hasPath {
		h = hdr[r.Method]
	}
	registeredHeadersMu.RUnlock()

	in := slices.Clone(DefaultInHeaders)
	in = append(in, h.In...)
	canonical(in)
	slices.Sort(in)
	inHeaders[r.Method] = slices.Compact(in)

	if len(r.Responses) > 0 {
		out := slices.Clone(DefaultOutHeaders)
		out = append(out, h.Out...)
		if r.PaginationOutput {
			out = append(out, headers.AcceptRanges, headers.ContentRange, headers.Link)
		}
		canonical(out)
		slices.Sort(out)
		outHeaders[r.Method] = slices.Compact(out)
	}

	return &pathConfig{inHeaders: inHeaders, outHeaders: outHeaders}
}

// canonical writes header names in their canonical form, the one requests
// are matched in: a header declared as X-BusyPeople-Client is allowed when
// a preflight asks for x-busypeople-client.
func canonical(names []string) {
	for i := range names {
		names[i] = http.CanonicalHeaderKey(names[i])
	}
}

func mergeConfig(res map[string]*pathConfig, method, path string, cfg *pathConfig) {
	routeCfg, ok := res[path]
	if !ok {
		res[path] = cfg
		return
	}
	routeCfg.inHeaders[method] = cfg.inHeaders[method]
	routeCfg.outHeaders[method] = cfg.outHeaders[method]
}

func addMethods(res map[string]*pathConfig) {
	for path, cfg := range res {
		methods := make([]string, len(cfg.inHeaders))
		i := 0
		for method := range cfg.inHeaders {
			methods[i] = method
			i++
		}
		res[path].methods = methods
	}
}
