package files

import (
	"context"
	"fmt"
	"net/http"

	"github.com/go-http-utils/headers"

	"busypeople.tech/server/internal/pkg/db/repository"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetVariant handles the GET request streaming a derived rendition.
func (r *Resources) HandleGetVariant(ctx context.Context, in GetVariantInput) (route.Response, error) {
	f, err := r.getFile(ctx, in.AuthenticatedWorkspaceUser, in.ID, accessRead)
	if err != nil {
		return route.Response{}, err
	}

	v, err := r.files.GetVariant(ctx, f.ID(), repository.FileVariantKind(in.Kind), in.Width)
	if err != nil {
		return route.Response{}, mapFileError(ctx, err, "failed to get file rendition")
	}

	etag := `"` + v.ID().String() + `"`
	if resp, ok := cachedResponse(ctx, etag); ok {
		return resp, nil
	}

	body, err := r.files.GetVariantContent(ctx, f, v)
	if err != nil {
		return route.Response{}, mapFileError(ctx, err, "failed to read file rendition")
	}

	// Renditions are always images this server generated, so they are
	// safe to render inline and carry a generated name rather than the
	// original one.
	hdrs := cacheHeaders(http.Header{}, etag)
	hdrs.Set(headers.ContentDisposition, filesPkg.ContentDisposition(
		fmt.Sprintf("%s-%s-%d", f.ID(), v.Kind(), v.Width()),
		v.MimeType(),
	))

	return route.Response{
		Body:          body,
		ContentType:   v.MimeType(),
		ContentLength: v.SizeBytes(),
		Headers:       hdrs,
	}, nil
}

// RegisterGetVariantRoute registers the GET /{id}/variants/{kind}/{width} route.
func (r *Resources) RegisterGetVariantRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}/variants/{kind}/{width}",
		r.HandleGetVariant,
		route.WithRouteTimeout(downloadTimeout),
		route.WithResponse(
			http.StatusOK,
			&route.BinaryResponse{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Rendition content"),
		),
		route.WithResponse(
			http.StatusNotModified,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The client's copy is current (If-None-Match)"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such file or rendition"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Download a file rendition")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Streams a generated rendition of a file: a thumbnail, or a profile picture's avatar (64, 128 or 256 pixels). Renditions never change: they are sent with an ETag and Cache-Control: private, max-age=31536000, immutable, and If-None-Match answers 304.",
			),
		),
		route.WithAnyIntegration(),
	)
}
