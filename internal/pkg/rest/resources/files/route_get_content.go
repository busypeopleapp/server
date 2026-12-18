package files

import (
	"context"
	"net/http"
	"time"

	"github.com/go-http-utils/headers"

	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// downloadTimeout bounds a single download. Streaming happens after the
// handler returns, so this has to cover the whole transfer, not just the
// lookup that precedes it.
const downloadTimeout = 30 * time.Minute

// HandleGetContent handles the GET request streaming a file's bytes.
func (r *Resources) HandleGetContent(ctx context.Context, in GetContentInput) (route.Response, error) {
	f, err := r.getFile(ctx, in.AuthenticatedWorkspaceUser, in.ID, accessRead)
	if err != nil {
		return route.Response{}, err
	}

	etag := contentETag(f.ID().String(), f.ContentHash())
	if f.IsReady() {
		if resp, ok := cachedResponse(ctx, etag); ok {
			return resp, nil
		}
	}

	body, err := r.files.GetContent(ctx, f)
	if err != nil {
		return route.Response{}, mapFileError(ctx, err, "failed to read file content")
	}

	hdrs := cacheHeaders(http.Header{}, etag)
	hdrs.Set(headers.ContentDisposition, filesPkg.ContentDisposition(f.Name(), f.MimeType()))

	return route.Response{
		Body:          body,
		ContentType:   f.MimeType(),
		ContentLength: f.SizeBytes(),
		Headers:       hdrs,
	}, nil
}

// RegisterGetContentRoute registers the GET /{id}/content route.
func (r *Resources) RegisterGetContentRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}/content",
		r.HandleGetContent,
		route.WithRouteTimeout(downloadTimeout),
		route.WithResponse(
			http.StatusOK,
			&route.BinaryResponse{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "File content"),
		),
		route.WithResponse(
			http.StatusNotModified,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The client's copy is current (If-None-Match)"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such file"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "File has no content yet"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Download a file")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Streams a file's raw content by providing its identifier. Content never changes: it is sent with an ETag and Cache-Control: private, max-age=31536000, immutable, and If-None-Match answers 304.",
			),
		),
		route.WithAnyIntegration(),
	)
}
