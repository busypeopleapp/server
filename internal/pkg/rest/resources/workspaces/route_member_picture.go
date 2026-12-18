package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// pictureUploadTimeout bounds the upload of a profile picture, 5 MB at
// most.
const pictureUploadTimeout = 2 * time.Minute

// HandlePutMyPicture sets the caller's profile picture in the session
// workspace, from the image in the body, and returns them as a member.
//
// The route is registered without WithDecodeBody: the raw image reaches
// the handler untouched.
func (r *Resources) HandlePutMyPicture(ctx context.Context, in PutMyPictureInput) (route.Response, error) {
	return r.putPicture(ctx, in.WorkspaceID, in.User.ID(), in.User.ID())
}

// HandlePutMemberPicture sets a member's profile picture, for a workspace
// admin; the member is notified.
func (r *Resources) HandlePutMemberPicture(ctx context.Context, in PutMemberPictureInput) (route.Response, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return route.Response{}, err
	}
	return r.putPicture(ctx, in.WorkspaceID, in.UserID, in.User.ID())
}

// HandleDeleteMyPicture removes the caller's profile picture in the
// session workspace.
func (r *Resources) HandleDeleteMyPicture(ctx context.Context, in DeleteMyPictureInput) (http.Header, error) {
	return nil, r.deletePicture(ctx, in.WorkspaceID, in.User.ID(), in.User.ID())
}

// HandleDeleteMemberPicture removes a member's profile picture, for a
// workspace admin; the member is notified.
func (r *Resources) HandleDeleteMemberPicture(ctx context.Context, in DeleteMemberPictureInput) (http.Header, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return nil, err
	}
	return nil, r.deletePicture(ctx, in.WorkspaceID, in.UserID, in.User.ID())
}

// RegisterMemberPictureRoutes registers PUT and DELETE /members/me/picture,
// then /members/{user_id}/picture: the literal paths first, so that they
// win.
func (r *Resources) RegisterMemberPictureRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	putDescription := loc.GetD(
		route.SPECS_DOC_DOMAIN,
		"The body is the image itself (any Content-Type): a square JPEG, PNG, WebP or non-animated GIF (sides may differ by 1 pixel), 128 to 2048 pixels, up to 5 MB. It is re-encoded (metadata dropped), kept at 512 pixels at most, with avatar renditions at 64, 128 and 256 pixels (GET /files/{id}/variants/avatar/{width}), and its dominant color is computed. The previous picture is deleted.",
	)
	rest.AddRoute(
		s, ResourceID, http.MethodPut, "/members/me/picture",
		r.HandlePutMyPicture,
		route.WithRouteTimeout(pictureUploadTimeout),
		route.WithReadTimeout(pictureUploadTimeout),
		route.WithResponse(http.StatusOK, &WorkspaceMemberOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member with their new picture")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The workspace does not use profile pictures")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid picture")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set my profile picture")),
		route.WithDescription(putDescription),
	)
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/members/me/picture",
		r.HandleDeleteMyPicture,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Picture removed")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove my profile picture")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Remove the caller's profile picture in the session workspace, even when the workspace no longer uses pictures. Idempotent.",
		)),
	)
	rest.AddRoute(
		s, ResourceID, http.MethodPut, "/members/{user_id}/picture",
		r.HandlePutMemberPicture,
		route.WithRouteTimeout(pictureUploadTimeout),
		route.WithReadTimeout(pictureUploadTimeout),
		route.WithResponse(http.StatusOK, &WorkspaceMemberOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member with their new picture")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The workspace does not use profile pictures")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a member of the workspace")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid picture")),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set a member's profile picture")),
		route.WithDescription(putDescription),
	)
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/members/{user_id}/picture",
		r.HandleDeleteMemberPicture,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Picture removed")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a member of the workspace")),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a member's profile picture")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Workspace admins: remove a member's profile picture; the member is notified. Idempotent.",
		)),
	)
}

// putPicture sets a member's picture from the request body, and returns
// the member.
func (r *Resources) putPicture(ctx context.Context, workspace, member, actor types.IDV7) (route.Response, error) {
	loc := locale.Get(ctx)
	req := route.GetRequest(ctx)
	if req == nil || req.Body == nil {
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("missing request body"))
	}
	if _, err := r.pictures.Set(ctx, workspace, member, actor, req.Body); err != nil {
		return route.Response{}, pictureError(ctx, err)
	}
	m, err := r.ws.GetMember(ctx, workspace, member)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the member: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: NewWorkspaceMemberOutput(m)}, nil
}

// deletePicture removes a member's picture.
func (r *Resources) deletePicture(ctx context.Context, workspace, member, actor types.IDV7) error {
	if err := r.pictures.Remove(ctx, workspace, member, actor); err != nil {
		return pictureError(ctx, err)
	}
	return nil
}

// pictureError translates the errors of a picture change.
func pictureError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	var picErr *files.PictureError
	switch {
	case errors.As(err, &picErr):
		e := resterrors.NewInvalidRequest()
		e.FieldError("picture", pictureProblem(loc, picErr.Problem))
		return e
	case errors.Is(err, module.ErrPicturesDisabled):
		return resterrors.NewForbidden(loc.Get("this workspace does not use profile pictures"))
	case errors.Is(err, module.ErrNotMember):
		return resterrors.NewNotFound(loc.Get("user is not a member of this workspace"))
	case errors.Is(err, files.ErrQuota):
		return resterrors.NewPlanQuota(loc.Get("workspace storage quota is reached"))
	case errors.Is(err, files.ErrNoStorage):
		return resterrors.NewNoStorage(loc.Get("no storage is available to hold this file"))
	default:
		return fmt.Errorf("failed to change the picture: %w", err)
	}
}

// pictureProblem says why a picture is refused.
func pictureProblem(loc i18n.Locale, p files.PictureProblem) string {
	switch p {
	case files.PictureAnimated:
		return loc.Get("an animated image cannot be a profile picture")
	case files.PictureNotSquare:
		return loc.Get("a profile picture is square")
	case files.PictureTooSmall:
		return loc.Get("a profile picture is at least 128 pixels wide")
	case files.PictureTooLarge:
		return loc.Get("a profile picture is at most 2048 pixels wide")
	case files.PictureTooHeavy:
		return loc.Get("a profile picture is at most 5 MB")
	case files.PictureFormat:
		return loc.Get("a profile picture is a JPEG, PNG, WebP or GIF image")
	}
	return loc.Get("invalid profile picture")
}
