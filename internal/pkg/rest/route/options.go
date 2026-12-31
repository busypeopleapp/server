package route

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"time"

	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// Option is the routes options type.
type Option func(opts *Options) error

// InputDecoder decodes an HTTP request into a typed input value.
type InputDecoder func(r *http.Request, decodeBody bool) (any, error)

// Options holds the full configuration for a registered route.
type Options struct {
	DecodeBody                     bool
	Deprecated                     bool
	CustomMetric                   string
	Description                    string
	HiddenFromSpecs                bool
	Input                          any
	InputDecoder                   InputDecoder
	IntegrationsUncounted          bool
	Method                         string
	Name                           string
	PaginationInput                bool
	PaginationOutput               bool
	Path                           string
	RatelimitAnonymous             uint32
	RatelimitAnonymousDisabled     bool
	RatelimitAuthenticated         uint32
	RatelimitAuthenticatedDisabled bool
	ReadTimeout                    time.Duration
	Resource                       string
	Responses                      map[int]ResponseDescriptor
	Scope                          Scope
	Summary                        string
	Tag                            string
	Timeout                        time.Duration
	WorkspaceStates                WorkspaceStates
	AllowRestrictedSession         bool
	AnyAppVersion                  bool
}

// ResponseDescriptor describes an HTTP response for OpenAPI specification generation.
type ResponseDescriptor struct {
	Description string
	Schema      any
}

// WithDecodeBody tells that body is encoding/json and should be marshaled
// as handler input.
func WithDecodeBody() Option {
	return func(opts *Options) error {
		opts.DecodeBody = true
		return nil
	}
}

// customMetricPattern is what a custom metric name looks like.
var customMetricPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// WithCustomMetric names the route in the request metrics (their `custom`
// label), to tell it apart from the other routes of its resource. Use it
// only for routes worth watching on their own, with a static, bounded
// name: `[a-z][a-z0-9_]*`, 64 characters at most.
func WithCustomMetric(name string) Option {
	return func(opts *Options) error {
		if len(name) > 64 || !customMetricPattern.MatchString(name) {
			return fmt.Errorf("invalid custom metric name %q: want [a-z][a-z0-9_]*, 64 characters at most", name)
		}
		opts.CustomMetric = name
		return nil
	}
}

// WithDescription adds a description to route.
func WithDescription(desc string) Option {
	return func(opts *Options) error {
		opts.Description = desc
		return nil
	}
}

// WithSummary adds a summary to route.
func WithSummary(summary string) Option {
	return func(opts *Options) error {
		opts.Summary = summary
		return nil
	}
}

// WithDeprecated marks route as deprecated.
func WithDeprecated() Option {
	return func(opts *Options) error {
		opts.Deprecated = true
		return nil
	}
}

// WithoutSpecs keeps the route out of the OpenAPI specification: an
// internal tool (the orchestrator's probes) that clients never call.
func WithoutSpecs() Option {
	return func(opts *Options) error {
		opts.HiddenFromSpecs = true
		return nil
	}
}

// WithPagination marks route as paginated.
func WithPagination() Option {
	return func(opts *Options) error {
		opts.PaginationInput = true
		return nil
	}
}

// WithPaginatedResponse adds 200 and 206 responses for paginated endpoints.
// 200 is returned when all results fit on a single page.
// 206 is returned when more pages are available (partial content).
func WithPaginatedResponse(responseType any, description string) Option {
	return func(opts *Options) error {
		if description == "" {
			return errors.New("failed to add paginated response: empty description")
		}

		opts.PaginationOutput = true
		if opts.Responses == nil {
			opts.Responses = make(map[int]ResponseDescriptor)
		}

		desc := ResponseDescriptor{
			Description: description,
			Schema:      responseType,
		}
		opts.Responses[http.StatusOK] = desc
		desc = ResponseDescriptor{
			Description: description + " (pagination)",
			Schema:      responseType,
		}
		opts.Responses[http.StatusPartialContent] = desc
		opts.Responses[http.StatusRequestedRangeNotSatisfiable] = ResponseDescriptor{
			Description: "requested range is not satisfiable",
			Schema:      &resterrors.Error{},
		}
		return nil
	}
}

// WithResponse adds a response to specification for given status code.
// response must be a pointer to a struct with optional validate tags or nil if not content.
// If a field has a `json` tag, it will be added to response object schema.
// If a field has a `header` tag, it will be added to response headers.
func WithResponse(status int, responseType any, description string) Option {
	return func(opts *Options) error {
		if status < http.StatusContinue || status > 599 {
			return fmt.Errorf("failed to add response: invalid status code: %d", status)
		}

		if description == "" {
			return errors.New("failed to add response: empty description")
		}

		// The spec only describes the body of a pointer to a struct: any
		// other value would silently get a response without a schema.
		if v := reflect.ValueOf(responseType); responseType != nil &&
			(v.Kind() != reflect.Pointer || v.Type().Elem().Kind() != reflect.Struct) {
			return fmt.Errorf("failed to add response: %T is not a pointer to a struct", responseType)
		}

		if opts.Responses == nil {
			opts.Responses = make(map[int]ResponseDescriptor)
		}

		opts.Responses[status] = ResponseDescriptor{
			Description: description,
			Schema:      responseType,
		}
		return nil
	}
}

// WithReadTimeout sets a specific timeout for reading input on this route.
// By default, it uses `DefaultTimeoutRead` from
// [busypeople.tech/server/internal/pkg/rest.Config].
// Can be used for routes with a big request body.
func WithReadTimeout(timeout time.Duration) Option {
	return func(opts *Options) error {
		if opts.Timeout != 0 && timeout > opts.Timeout {
			return errors.New("read timeout cannot be greater than route timeout")
		}
		opts.ReadTimeout = timeout
		return nil
	}
}

// WithRouteTimeout sets a specific timeout for this route.
// By default, it uses `DefaultTimeout` from
// [busypeople.tech/server/internal/pkg/rest.Config].
// Can be used for long routes.
func WithRouteTimeout(timeout time.Duration) Option {
	return func(opts *Options) error {
		if opts.ReadTimeout != 0 && timeout < opts.ReadTimeout {
			return errors.New("route timeout cannot be less than read timeout")
		}
		opts.Timeout = timeout
		return nil
	}
}

// WithRatelimitAnonymous sets a specific rate limit for anonymous requests per minute.
func WithRatelimitAnonymous(limit uint32) Option {
	return func(opts *Options) error {
		if limit == 0 {
			return errors.New("rate limit cannot be 0")
		}
		opts.RatelimitAnonymous = limit
		return nil
	}
}

// WithoutRatelimitAnonymous disables rate limit for anonymous requests.
func WithoutRatelimitAnonymous() Option {
	return func(opts *Options) error {
		opts.RatelimitAnonymousDisabled = true
		return nil
	}
}

// WithRatelimitAuthenticated sets a specific rate limit for authenticated requests per minute.
// 0 disables rate limit on route.
func WithRatelimitAuthenticated(limit uint32) Option {
	return func(opts *Options) error {
		if limit == 0 {
			return errors.New("rate limit cannot be 0")
		}
		opts.RatelimitAuthenticated = limit
		return nil
	}
}

// WithoutRatelimitAuthenticated disables rate limit for authenticated requests.
func WithoutRatelimitAuthenticated() Option {
	return func(opts *Options) error {
		opts.RatelimitAuthenticatedDisabled = true
		return nil
	}
}

// WithoutIntegrationCount leaves the calls of the route out of the calls per
// minute of the integrations: those that answer what people do, which must
// not fail because the integration works a lot. The rate limit of the route
// ([WithRatelimitAuthenticated]) still applies to its bot.
func WithoutIntegrationCount() Option {
	return func(opts *Options) error {
		opts.IntegrationsUncounted = true
		return nil
	}
}
