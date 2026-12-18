package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetCollab returns the co-editing state of a document. It needs the
// view level.
func (r *Resources) HandleGetCollab(ctx context.Context, in DocumentInput) (route.Response, error) {
	if _, _, err := r.loadDocument(
		ctx,
		in.AuthenticatedWorkspaceUser,
		in.DocumentID,
		docsModule.LevelView,
	); err != nil {
		return route.Response{}, err
	}
	c, err := r.documents.Collab(ctx, in.DocumentID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read co-editing state: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: CollabOutput{
		Version: c.Version, BaseVersion: c.BaseVersion, DocumentVersion: c.DocumentVersion,
		SnapshotSteps: c.SnapshotSteps,
	}}, nil
}

// HandleGetSteps returns the steps of a document after a step version. It
// needs the view level.
func (r *Resources) HandleGetSteps(ctx context.Context, in StepsInput) (route.Response, error) {
	if _, _, err := r.loadDocument(
		ctx,
		in.AuthenticatedWorkspaceUser,
		in.DocumentID,
		docsModule.LevelView,
	); err != nil {
		return route.Response{}, err
	}
	steps, err := r.documents.Steps(ctx, in.DocumentID, in.Since)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: StepsOutput{
		Steps: slicesteroid.Map(steps, func(s docsModule.Step) StepOutput {
			return StepOutput{Version: s.Version, Step: s.Step, ClientID: s.ClientID, Author: s.Author}
		}),
	}}, nil
}

// HandlePostSteps sends co-editing steps: any step at the edit level, only
// comment marks at the comment level.
func (r *Resources) HandlePostSteps(ctx context.Context, in PostStepsInput) (route.Response, error) {
	d, level, err := r.loadDocument(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelComment)
	if err != nil {
		return route.Response{}, err
	}
	if d.TrashedAt != nil {
		return route.Response{}, documentError(ctx, docsModule.ErrTrashed)
	}
	if err = r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceCoediting); err != nil {
		return route.Response{}, err
	}
	version, err := r.documents.PushSteps(ctx, docsModule.PushStepsParams{
		Workspace: in.WorkspaceID, Document: d.ID, DocumentVersion: in.DocumentVersion, Version: in.Version,
		ClientID: in.ClientID, Steps: in.Steps, Actor: &in.Session.User, CommentOnly: level < docsModule.LevelEdit,
	})
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: PushedStepsOutput{Version: version}}, nil
}

// HandleGetEditors returns who has a document open. It needs the view
// level.
func (r *Resources) HandleGetEditors(ctx context.Context, in DocumentInput) (route.Response, error) {
	if _, _, err := r.loadDocument(
		ctx,
		in.AuthenticatedWorkspaceUser,
		in.DocumentID,
		docsModule.LevelView,
	); err != nil {
		return route.Response{}, err
	}
	editors, err := r.documents.Editors(ctx, in.DocumentID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read editors: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: EditorsOutput{Editors: nonNil(editors)}}, nil
}

// RegisterCollabRoutes registers the co-editing routes.
func (r *Resources) RegisterCollabRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/collab", r.HandleGetCollab,
		route.WithResponse(http.StatusOK, &CollabOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Co-editing state")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get the co-editing state of a document")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"To join co-editing, load document_version, then read the steps after snapshot_steps.")),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/steps", r.HandleGetSteps,
		route.WithResponse(http.StatusOK, &StepsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Steps, in order")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Some steps are gone (CollabReset): reload the document")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read co-editing steps")),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{document_id}/steps",
		r.HandlePostSteps,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&PushedStepsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Step version reached"),
		),
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"StaleSteps: read the missing steps, rebase and send again; CollabReset: reload the document")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"A commenter's step that is not a comment mark")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Send co-editing steps")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Appends ProseMirror steps after the latest step version. Editors send any step. Members who only comment send comment marks only, to anchor threads: addMark of a comment mark of a thread of the page, or removeMark of one of a thread they opened (403 otherwise).",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/editors", r.HandleGetEditors,
		route.WithResponse(http.StatusOK, &EditorsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Editors")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List who has a document open")),
	)
}

// collabError maps the co-editing errors.
func collabError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, docsModule.ErrStaleSteps):
		return resterrors.NewStaleSteps(loc.Get("fetch the missing steps and send them again"))
	case errors.Is(err, docsModule.ErrCollabReset):
		return resterrors.NewCollabReset(loc.Get("reload the document"))
	case errors.Is(err, docsModule.ErrInvalidSteps):
		return resterrors.NewInvalidRequest(loc.Get("invalid steps"))
	case errors.Is(err, docsModule.ErrCommentSteps):
		return resterrors.NewForbidden(loc.Get("with comment access, send only comment marks of this page's threads"))
	}
	return nil
}
