package licences

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-http-utils/headers"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// RegisterGetRoute registers the GET route listing the licences.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGet,
		route.WithAnyAppVersion(),
		route.WithResponse(
			http.StatusOK,
			&ListOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Third-party packages the server ships"),
		),
		route.WithResponse(
			http.StatusNotModified,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The list is still the one of If-None-Match"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List third-party licences")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Lists the third-party packages the server, the SFU and the TURN server ship, each with the full text of its licence. The list only changes with the version of the server: the response has an ETag",
			),
		),
	)
}

// HandleGet returns the licences, compressed for the clients that take it.
func (r *Resources) HandleGet(ctx context.Context, in GetInput) (route.Response, error) {
	// Kept by browsers and proxies, but asked again each time: the list
	// changes when the server is updated.
	h := http.Header{}
	h.Set(headers.ETag, r.etag)
	h.Set(headers.CacheControl, "public, no-cache")
	// Origin: the CORS headers repeat the one of the request.
	h.Set(headers.Vary, headers.AcceptEncoding+", "+headers.Origin)
	if matches(in.IfNoneMatch, r.etag) {
		return route.Response{StatusCode: http.StatusNotModified, Headers: h}, nil
	}
	body := r.body
	if req := route.GetRequest(ctx); req != nil && acceptsGzip(req.Header.Values(headers.AcceptEncoding)) {
		body = r.compressed
		h.Set(headers.ContentEncoding, "gzip")
	}
	return route.Response{
		StatusCode:    http.StatusOK,
		Headers:       h,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentType:   "application/json; charset=utf-8",
		ContentLength: int64(len(body)),
	}, nil
}

// matches tells whether an If-None-Match header has the ETag. Both are
// compared weakly, as that header requires.
func matches(ifNoneMatch, etag string) bool {
	for tag := range strings.SplitSeq(ifNoneMatch, ",") {
		tag = strings.TrimSpace(tag)
		if tag == "*" || strings.TrimPrefix(tag, "W/") == strings.TrimPrefix(etag, "W/") {
			return true
		}
	}
	return false
}

// acceptsGzip tells whether Accept-Encoding headers take gzip: named, or by
// `*`, and not refused with a weight of 0.
func acceptsGzip(accepted []string) bool {
	wildcard := false
	for coding := range strings.SplitSeq(strings.Join(accepted, ","), ",") {
		name, params, _ := strings.Cut(coding, ";")
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "gzip" && name != "*" {
			continue
		}
		weight := 1.0
		if q, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q="); ok {
			parsed, err := strconv.ParseFloat(q, 64)
			if err != nil {
				parsed = 0
			}
			weight = parsed
		}
		if name == "gzip" {
			return weight > 0
		}
		wildcard = weight > 0
	}
	return wildcard
}
