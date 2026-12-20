package documents

import (
	"context"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetVersions lists the versions of a document, newest first.
func (r *Resources) HandleGetVersions(ctx context.Context, in VersionsInput) (route.Response, error) {
	if _, _, err := r.loadDocument(
		ctx,
		in.AuthenticatedWorkspaceUser,
		in.DocumentID,
		docsModule.LevelView,
	); err != nil {
		return route.Response{}, err
	}
	list, total, err := r.documents.ListVersions(ctx, docsModule.ListVersionsParams{
		Document: in.DocumentID, Limit: in.Limit(), Offset: in.Offset(),
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list document versions: %w", err)
	}
	out := r.versionOutputs(ctx, list...)
	resp, restErr := route.MakePaginatedResponse(ctx, VersionsOutput{List: out}, int64(len(out)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandleGetVersion returns a version of a document with its content.
func (r *Resources) HandleGetVersion(ctx context.Context, in VersionInput) (route.Response, error) {
	if _, _, err := r.loadDocument(
		ctx,
		in.AuthenticatedWorkspaceUser,
		in.DocumentID,
		docsModule.LevelView,
	); err != nil {
		return route.Response{}, err
	}
	v, err := r.documents.GetVersion(ctx, in.VersionID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	if v.Document != in.DocumentID {
		return route.Response{}, documentError(ctx, docsModule.ErrNoSuchVersion)
	}
	blocks, err := r.documents.GetVersionBlocks(ctx, v.ID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to load document version blocks: %w", err)
	}
	// Linked to-dos show their task's live state.
	if blocks, err = r.documents.WithTaskStates(ctx, in.WorkspaceID, blocks); err != nil {
		return route.Response{}, fmt.Errorf("failed to read the state of linked to-dos: %w", err)
	}
	content, err := docsModule.BuildProseMirror(blocks)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to assemble document content: %w", err)
	}
	out := VersionOutput{VersionMetaOutput: r.versionOutputs(ctx, v)[0], Content: content}
	if in.Markdown {
		links, errLinks := r.documents.MarkdownLinks(ctx, in.WorkspaceID)
		if errLinks != nil {
			return route.Response{}, fmt.Errorf("failed to read the link base: %w", errLinks)
		}
		out.Markdown = new(docsModule.ContentMarkdown(blocks, links))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostVersion saves a new version of a document from its full
// ProseMirror doc, or from Markdown.
func (r *Resources) HandlePostVersion(ctx context.Context, in PostVersionInput) (route.Response, error) {
	d, _, err := r.loadDocument(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelEdit)
	if err != nil {
		return route.Response{}, err
	}
	if d.TrashedAt != nil {
		return route.Response{}, documentError(ctx, docsModule.ErrTrashed)
	}
	if in.StepsVersion != nil {
		if err = r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceCoediting); err != nil {
			return route.Response{}, err
		}
	}
	var v docsModule.Version
	if in.Markdown != "" {
		v, err = r.documents.SaveMarkdown(ctx, docsModule.SaveMarkdownParams{
			Workspace: in.WorkspaceID, Document: d.ID, Version: in.BaseVersion, Markdown: in.Markdown,
			Actor: &in.Session.User,
		})
	} else {
		var blocks []docsModule.NewBlock
		if blocks, err = docsModule.ParseProseMirror(in.Content); err != nil {
			return route.Response{}, documentError(ctx, err)
		}
		v, err = r.documents.CreateVersion(ctx, docsModule.CreateVersionParams{
			Document: d.ID, Blocks: blocks, Actor: &in.Session.User, StepsVersion: in.StepsVersion,
		})
	}
	if err != nil {
		return route.Response{}, markdownError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: r.versionOutputs(ctx, v)[0]}, nil
}

// RegisterVersionRoutes registers the versions routes.
func (r *Resources) RegisterVersionRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/versions", r.HandleGetVersions,
		route.WithPagination(),
		route.WithPaginatedResponse(&VersionsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Versions, newest first")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List document versions")),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{document_id}/versions/{version_id}",
		r.HandleGetVersion,
		route.WithResponse(http.StatusOK, &VersionOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The version with its content")),
		route.WithSummary(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Get a document version (ProseMirror JSON, and Markdown on demand)"),
		),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{document_id}/versions",
		r.HandlePostVersion,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &VersionMetaOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The new version")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The document is in the trash, or its project is archived; with markdown, it changed since base_version (PageChanged), or members edit it live (PageLiveEdited)",
			),
		),
		route.WithSummary(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Save a new version of a document (ProseMirror JSON or Markdown)"),
		),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Save the full ProseMirror doc of a page or a description, or its Markdown, as a new immutable version. A description follows its project's access, and cannot change while the project is archived.",
		)),
		route.WithScope("pages:write"),
	)
}
