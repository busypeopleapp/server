package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetBlockHistory returns the states of a block, newest first. It
// needs the view level.
func (r *Resources) HandleGetBlockHistory(ctx context.Context, in BlockHistoryInput) (route.Response, error) {
	if _, _, err := r.loadDocument(
		ctx,
		in.AuthenticatedWorkspaceUser,
		in.DocumentID,
		docsModule.LevelView,
	); err != nil {
		return route.Response{}, err
	}
	revisions, err := r.documents.BlockHistory(ctx, in.DocumentID, in.BlockID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: BlockHistoryOutput{
		List: r.revisionOutputs(ctx, revisions),
	}}, nil
}

// revisionOutputs are the states of a block, with the AI apps they were
// written with.
func (r *Resources) revisionOutputs(ctx context.Context, revisions []docsModule.BlockRevision) []BlockRevisionOutput {
	apps := r.apps.Outputs(ctx,
		slicesteroid.Map(revisions, func(b docsModule.BlockRevision) *viaapp.Mark { return b.ViaApp })...)
	out := make([]BlockRevisionOutput, 0, len(revisions))
	for k, b := range revisions {
		out = append(out, BlockRevisionOutput{
			ID: b.ID, BlockType: string(b.BlockType), Content: b.Content, Markdown: b.Markdown,
			CreatedBy: b.CreatedBy, ViaApp: apps[k], CreatedAt: b.CreatedAt,
		})
	}
	return out
}

// HandleRestoreVersion saves an earlier version's content as the new
// version. It needs the edit level.
func (r *Resources) HandleRestoreVersion(ctx context.Context, in VersionInput) (route.Response, error) {
	d, _, err := r.loadDocument(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelEdit)
	if err != nil {
		return route.Response{}, err
	}
	if d.TrashedAt != nil {
		return route.Response{}, documentError(ctx, docsModule.ErrTrashed)
	}
	v, err := r.documents.RestoreVersion(ctx, d.ID, in.VersionID, &in.Session.User)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: r.versionOutputs(ctx, v)[0]}, nil
}

// HandleGetApprovals lists the decisions on a page version. It needs the
// view level.
func (r *Resources) HandleGetApprovals(ctx context.Context, in ApprovalsInput) (route.Response, error) {
	d, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView)
	if err != nil {
		return route.Response{}, err
	}
	version := in.Version
	if version == 0 {
		if version, err = r.documents.LatestVersionNumber(ctx, d.ID); err != nil {
			return route.Response{}, fmt.Errorf("failed to read the latest version: %w", err)
		}
	}
	approvals, err := r.documents.Approvals(ctx, d.ID, version)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list approvals: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: ApprovalsOutput{
		Version: version, List: slicesteroid.Map(approvals, getApprovalOutput),
	}}, nil
}

// HandlePutApproval records the caller's decision on the latest version of
// a page. Its reviewers decide when it has some; otherwise any member
// with the comment level.
func (r *Resources) HandlePutApproval(ctx context.Context, in PutApprovalInput) (route.Response, error) {
	d, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelComment)
	if err != nil {
		return route.Response{}, err
	}
	if err = r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceApprovals); err != nil {
		return route.Response{}, err
	}
	p, err := r.documents.Properties(ctx, d.ID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read page properties: %w", err)
	}
	if len(p.Reviewers) > 0 && !slices.Contains(p.Reviewers, in.Session.User) {
		return route.Response{}, resterrors.NewForbidden(
			locale.Get(ctx).Get("only its reviewers can approve this page"),
		)
	}
	a, err := r.documents.Approve(ctx, docsModule.ApproveParams{
		Workspace: in.WorkspaceID, Document: d.ID, Version: in.Version, User: in.Session.User,
		Decision: docsModule.Decision(in.Decision), Note: in.Note,
	})
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getApprovalOutput(a)}, nil
}

// RegisterHistoryRoutes registers the history, restore and approval routes.
func (r *Resources) RegisterHistoryRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{document_id}/blocks/{block_id}/history",
		r.HandleGetBlockHistory,
		route.WithResponse(
			http.StatusOK,
			&BlockHistoryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "States, newest first"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a block's history")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Returns the block and the states it replaced, newest first: who wrote each and when.")),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{document_id}/versions/{version_id}/restore",
		r.HandleRestoreVersion,
		route.WithResponse(
			http.StatusCreated,
			&VersionMetaOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The new version"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Restore a version")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Saves an earlier version's content as the new version. Needs the edit level.")),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/approvals", r.HandleGetApprovals,
		route.WithResponse(http.StatusOK, &ApprovalsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Decisions")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the decisions on a page version")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{document_id}/approvals", r.HandlePutApproval,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ApprovalOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The decision")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Approve a page version, or ask for changes")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Records the caller's decision on the latest version. Its reviewers decide when the page has some; otherwise members with the comment level.",
		)),
	)
}

// historyError maps the history and approval errors.
func historyError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, docsModule.ErrNoSuchBlock):
		return resterrors.NewNotFound(loc.Get("block does not exist"))
	case errors.Is(err, docsModule.ErrNotLatestVersion):
		return resterrors.NewConflict(loc.Get("only the latest version can be approved"))
	case errors.Is(err, docsModule.ErrInvalidDecision):
		return resterrors.NewInvalidRequest(loc.Get("invalid approval"))
	}
	return nil
}

func getApprovalOutput(a docsModule.Approval) ApprovalOutput {
	out := ApprovalOutput{Version: a.Version, Decision: string(a.Decision), Note: a.Note, CreatedAt: a.CreatedAt}
	if a.Guest != nil {
		out.Guest = &ApprovalGuestOutput{ID: a.Guest.ID, Name: a.Guest.Name, Email: a.Guest.Email}
	} else {
		out.User = &a.User
	}
	return out
}
