package route

import (
	"context"
	"io"
	"net/http"
)

type ctxValueKey string

const ctxRequestValue = ctxValueKey("request")

// WithRequest returns a context with the given HTTP request set.
func WithRequest(ctx context.Context, r *http.Request) context.Context {
	return context.WithValue(ctx, ctxRequestValue, r)
}

// GetRequest returns the HTTP request stored in the context.
func GetRequest(ctx context.Context) *http.Request {
	r, _ := ctx.Value(ctxRequestValue).(*http.Request)
	return r
}

// BinaryResponse is a sentinel schema type for routes that stream raw
// bytes. Passing &BinaryResponse{} to WithResponse makes the OpenAPI
// generator emit an `application/octet-stream` body of
// `{type: string, format: binary}` instead of a JSON object schema.
type BinaryResponse struct{}

// Response is the response to send for handlers.
//
// A handler either fills Response (marshalled to JSON) or Body (streamed
// verbatim). When Body is non-nil it wins, Response is ignored and the
// output validator is skipped — there is no struct to validate. The
// server closes Body.
//
// Streaming happens after the handler has returned, so it is no longer
// covered by the route timeout that guards the handler itself: a route
// returning a Body must set a WithRouteTimeout generous enough for the
// whole transfer.
type Response struct {
	StatusCode int
	Headers    http.Header
	Response   any

	// Body, when non-nil, is streamed to the client instead of a JSON
	// payload. The server closes it.
	Body io.ReadCloser
	// ContentType is the media type sent with Body. Defaults to
	// "application/octet-stream" when empty.
	ContentType string
	// ContentLength, when positive, is sent as the Content-Length
	// header. Leave at 0 for a body of unknown length.
	ContentLength int64
}

// Handler is a handler with typed input and output.
type Handler[InputType any] func(ctx context.Context, input InputType) (Response, error)

// NoOutputHandler is handler with a typed input and no output (just headers to send along with 204).
type NoOutputHandler[InputType any] func(ctx context.Context, input InputType) (http.Header, error)
