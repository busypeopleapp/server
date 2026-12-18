package files

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/chats"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePost handles the POST request registering a file before upload.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	// An integration uploads no call background, and a chat file only
	// with chats:write too.
	if in.Background {
		if err := auth.RefuseIntegration(ctx); err != nil {
			return route.Response{}, err
		}
	}
	if in.Chat != nil {
		if err := auth.RequireScope(ctx, "chats:write"); err != nil {
			return route.Response{}, err
		}
	}
	if in.Background {
		if err := r.checkBackgroundUpload(ctx, in); err != nil {
			return route.Response{}, err
		}
	}
	if in.Chat != nil {
		if err := r.chats.CheckUpload(
			ctx,
			in.WorkspaceID,
			*in.Chat,
			in.MimeType,
			chats.Actor{User: in.User.ID(), Bot: auth.IsIntegration(ctx)},
		); err != nil {
			return route.Response{}, mapChatError(ctx, err)
		}
	}
	f, err := r.files.Create(ctx, filesPkg.CreateParams{
		Workspace:     in.WorkspaceID,
		Uploader:      in.User.ID(),
		Name:          in.Name,
		MimeType:      in.MimeType,
		DeclaredBytes: in.Size,
		Chat:          in.Chat,
		Background:    in.Background,
	})
	if err != nil {
		return route.Response{}, mapFileError(ctx, err, "failed to create file")
	}

	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   getFileOutput(f, nil),
	}, nil
}

// RegisterPostRoute registers the POST route for registering a file.
func (r *Resources) RegisterPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"",
		r.HandlePost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&FileOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Registered file, awaiting its content"),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace storage quota is reached"),
		),
		route.WithResponse(
			http.StatusRequestEntityTooLarge,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "File exceeds the maximum upload size"),
		),
		route.WithResponse(
			http.StatusUnsupportedMediaType,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Media type is not accepted"),
		),
		route.WithResponse(
			http.StatusServiceUnavailable,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No storage is available to hold the file"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Register a file")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Registers a file and reserves its announced size; upload the content with PUT /files/{id}/content",
		)),
		route.WithScope("files:write"),
	)
}
