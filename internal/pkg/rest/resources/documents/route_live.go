package documents

import (
	"context"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutLive saves the content of a page an integration writes live. It
// needs the edit level.
func (r *Resources) HandlePutLive(ctx context.Context, in PutLiveInput) (route.Response, error) {
	if !auth.IsIntegration(ctx) {
		return route.Response{}, resterrors.NewForbidden(locale.Get(ctx).Get("only integrations write pages live"))
	}
	d, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelEdit)
	if err != nil {
		return route.Response{}, err
	}
	if d.TrashedAt != nil {
		return route.Response{}, documentError(ctx, docsModule.ErrTrashed)
	}
	params := docsModule.SaveLiveParams{
		Workspace: in.WorkspaceID, Document: d.ID, Version: *in.BaseVersion, Markdown: in.Markdown,
		Writer: in.Session.User,
	}
	if in.Markdown == "" {
		if params.Blocks, err = docsModule.ParseProseMirror(in.Content); err != nil {
			return route.Response{}, documentError(ctx, err)
		}
	}
	v, live, err := r.documents.SaveLive(ctx, params)
	if err != nil {
		return route.Response{}, markdownError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: LiveVersionOutput{
		VersionMetaOutput: r.versionOutputs(ctx, v)[0], Live: *getLiveOutput(&live),
	}}, nil
}

// RegisterLiveRoutes registers the route of the pages written live.
func (r *Resources) RegisterLiveRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{document_id}/live", r.HandlePutLive,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &LiveVersionOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The version being written")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The page is in the trash; it changed since base_version (PageChanged); or members edit it, or another integration writes it live (PageLiveEdited)",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Save a page written live")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"For integrations that update a page every few seconds, such as a live transcript. The first save creates a version; the next ones replace its content, so that the history stays readable, until someone saves another version. The page shows as written live for one minute after each save: send the same content again to keep it so. End with a plain save (POST /documents/{document_id}/versions).",
		)),
		route.WithScope("pages:write"),
	)
}
