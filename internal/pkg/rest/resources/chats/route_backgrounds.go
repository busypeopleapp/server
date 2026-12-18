package chats

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetBackgrounds lists the call backgrounds the caller sees.
func (r *Resources) HandleGetBackgrounds(ctx context.Context, in GetBackgroundsInput) (route.Response, error) {
	list, err := r.chats.Backgrounds(ctx, in.WorkspaceID, userActor(in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list call backgrounds")
	}
	return route.Response{StatusCode: http.StatusOK, Response: BackgroundsOutput{
		List: slicesteroid.Map(list, getBackgroundOutput),
	}}, nil
}

// HandlePostBackground adds a call background.
func (r *Resources) HandlePostBackground(ctx context.Context, in PostBackgroundInput) (route.Response, error) {
	b, err := r.chats.AddBackground(ctx, in.WorkspaceID, in.File, in.Shared, userActor(in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "add call background")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getBackgroundOutput(b)}, nil
}

// HandlePatchBackground shares a call background, or stops sharing it.
func (r *Resources) HandlePatchBackground(ctx context.Context, in PatchBackgroundInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	b, err := r.chats.SetBackgroundShared(ctx, in.WorkspaceID, in.ID, *in.Shared, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "share call background")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getBackgroundOutput(b)}, nil
}

// HandleDeleteBackground deletes a call background with its image.
func (r *Resources) HandleDeleteBackground(ctx context.Context, in BackgroundInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.DeleteBackground(ctx, in.WorkspaceID, in.ID, a); err != nil {
		return nil, handleErr(ctx, err, "delete call background")
	}
	return nil, nil
}

// RegisterGetBackgroundsRoute registers GET /backgrounds.
func (r *Resources) RegisterGetBackgroundsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/backgrounds", gate(r, r.HandleGetBackgrounds),
		route.WithResponse(http.StatusOK, &BackgroundsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Call backgrounds")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List call backgrounds")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the custom call backgrounds the caller sees: the workspace's shared ones and the caller's own, newest first. 403 when the workspace does not allow custom backgrounds (workspace setting chats.call.custom_backgrounds).",
		)),
	)
}

// RegisterPostBackgroundRoute registers POST /backgrounds.
func (r *Resources) RegisterPostBackgroundRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/backgrounds",
		gate(r, r.HandlePostBackground),
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&BackgroundOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The added background"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add a call background")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes an image the caller registered with POST /files (background: true) and uploaded one of their call backgrounds, shared with the workspace or not. A JPEG, PNG or WebP image of up to 10 MB; at most 5 backgrounds per person, 3 of them shared, and 50 shared per workspace.",
		)),
	)
}

// RegisterPatchBackgroundRoute registers PATCH /backgrounds/{id}.
func (r *Resources) RegisterPatchBackgroundRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/backgrounds/{id}", gate(r, r.HandlePatchBackground),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &BackgroundOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The background")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Share a call background")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Shares a call background with the workspace (its owner, within the limits) or stops sharing it (its owner, or a workspace admin)",
		)),
	)
}

// RegisterDeleteBackgroundRoute registers DELETE /backgrounds/{id}.
func (r *Resources) RegisterDeleteBackgroundRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/backgrounds/{id}", gate(r, r.HandleDeleteBackground),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Background deleted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a call background")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Deletes a call background with its image: its owner, or a workspace admin for a shared one",
		)),
	)
}
