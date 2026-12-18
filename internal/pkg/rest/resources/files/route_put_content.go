package files

import (
	"context"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// uploadTimeout bounds a single upload. Generous on purpose: the handler
// is what streams the body here, so the route timeout — not the read
// timeout — is what a slow client runs into.
const uploadTimeout = 30 * time.Minute

// HandlePutContent handles the PUT request streaming a pending file's bytes.
//
// The route is registered without WithDecodeBody, so the generated input
// parser leaves the body alone and it is read straight off the request.
// Nothing here caps the body size: the domain re-reads the instance
// ceiling and stops at one byte past it, which keeps the limit in a
// single place and lets an over-sized upload be refused with the right
// error rather than a truncated read.
func (r *Resources) HandlePutContent(ctx context.Context, in PutContentInput) (route.Response, error) {
	if _, err := r.getFile(ctx, in.AuthenticatedWorkspaceUser, in.ID, accessWrite); err != nil {
		return route.Response{}, err
	}

	req := route.GetRequest(ctx)
	if req == nil || req.Body == nil {
		return route.Response{}, resterrors.NewInvalidRequest(locale.Get(ctx).Get("missing request body"))
	}

	f, err := r.files.Upload(ctx, in.ID, req.Body)
	if err != nil {
		return route.Response{}, mapFileError(ctx, err, "failed to upload file content")
	}

	variants, err := r.files.GetVariants(ctx, f.ID())
	if err != nil {
		return route.Response{}, mapFileError(ctx, err, "failed to list file variants")
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   getFileOutput(f, variants),
	}, nil
}

// RegisterPutContentRoute registers the PUT /{id}/content route.
func (r *Resources) RegisterPutContentRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPut,
		"/{id}/content",
		r.HandlePutContent,
		route.WithRouteTimeout(uploadTimeout),
		route.WithReadTimeout(uploadTimeout),
		route.WithResponse(
			http.StatusOK,
			&FileOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Uploaded file"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such file"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "File already has its content"),
		),
		route.WithResponse(
			http.StatusRequestEntityTooLarge,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Content exceeds the maximum upload size"),
		),
		route.WithResponse(
			http.StatusUnsupportedMediaType,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Content does not match an accepted media type"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Upload a file's content")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Streams the raw bytes of a previously registered file; the body is sent verbatim, not as JSON",
		)),
		route.WithScope("files:write"),
	)
}
