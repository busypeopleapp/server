package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleSearch finds the pages the caller can view whose name or text
// holds the words looked for, best first.
func (r *Resources) HandleSearch(ctx context.Context, in SearchInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	filter, err := labelsrest.Filter(in.Labels, in.HasLabel, in.HasLabelValue, r.categoriesOf(ctx, in.WorkspaceID))
	if err != nil {
		return route.Response{}, labelsrest.Error(ctx, err)
	}
	results, total, err := r.documents.Search(ctx, docsModule.SearchParams{
		Workspace: in.WorkspaceID, Query: in.Query, Viewer: &viewer, Labels: filter,
		Limit: in.Limit(), Offset: in.Offset(),
	})
	if errors.Is(err, docsModule.ErrInvalidSearch) {
		return route.Response{}, resterrors.NewInvalidRequest(locale.Get(ctx).Get("search for at least one word"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search documents: %w", err)
	}
	docs := make([]docsModule.Document, len(results))
	for idx, res := range results {
		docs[idx] = res.Document
	}
	levels, err := r.documents.DocumentLevels(ctx, in.WorkspaceID, viewer, docs)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to resolve document access: %w", err)
	}
	out := SearchOutput{List: make([]SearchResultOutput, 0, len(results))}
	for _, res := range results {
		out.List = append(out.List, SearchResultOutput{
			DocumentOutput: r.documentOutput(ctx, res.Document, levels[res.ID]), Score: res.Score, Excerpt: res.Excerpt,
		})
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterSearchRoutes registers the search route.
func (r *Resources) RegisterSearchRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/search", r.HandleSearch,
		route.WithPagination(),
		route.WithPaginatedResponse(&SearchOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Pages, best first")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Search pages")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Finds the pages the caller can view whose name or latest text holds words starting with each word looked for, best first, with an excerpt.",
		)),
		route.WithScope("pages:read"),
	)
}
