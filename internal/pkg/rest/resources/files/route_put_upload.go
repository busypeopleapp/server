package files

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutUpload handles the PUT request streaming a pending file's bytes
// through an upload link, such as the MCP tool create_upload gives out.
// The token names the file and the size it declared, and signs them: it
// is the only credential, so the body is checked exactly as an
// authenticated upload's, and may not pass the declared size.
func (r *Resources) HandlePutUpload(ctx context.Context, in PutUploadInput) (route.Response, error) {
	req := route.GetRequest(ctx)
	if req == nil || req.Body == nil {
		return route.Response{}, resterrors.NewInvalidRequest(locale.Get(ctx).Get("missing request body"))
	}

	f, err := r.files.UploadWithToken(ctx, in.Token, req.Body)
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

// RegisterPutUploadRoute registers the PUT /uploads/{token} route.
func (r *Resources) RegisterPutUploadRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPut,
		"/uploads/{token}",
		r.HandlePutUpload,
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
			loc.GetD(route.SPECS_DOC_DOMAIN, "The upload link is invalid or expired, or its file is gone"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "File already has its content"),
		),
		route.WithResponse(
			http.StatusRequestEntityTooLarge,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Content exceeds the declared size or the maximum upload size"),
		),
		route.WithResponse(
			http.StatusUnsupportedMediaType,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Content does not match an accepted media type"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Upload a file's content through an upload link")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Streams the raw bytes of a registered file to the upload link an app was given for it (MCP tool create_upload). The link's token is the only credential: it names the file and the size it declared, works once and expires (setting files.upload_url_duration). The body is sent verbatim, not as JSON, and may not pass the declared size.",
		)),
	)
}
