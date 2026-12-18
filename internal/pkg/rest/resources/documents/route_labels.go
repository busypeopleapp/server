package documents

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetLabels lists the page label categories of the workspace with
// their values. Any member reaching the documents base can.
func (r *Resources) HandleGetLabels(ctx context.Context, in LabelsInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	categories, err := r.documents.LabelCategories(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list label categories: %w", err)
	}
	out := labelsrest.LabelCategoriesOutput{List: slicesteroid.Map(categories, labelsrest.CategoryWithValues)}
	if in.Counts {
		viewer, errViewer := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
		if errViewer != nil {
			return route.Response{}, errViewer
		}
		counts, errCounts := r.documents.LabelCounts(ctx, in.WorkspaceID, &viewer)
		if errCounts != nil {
			return route.Response{}, fmt.Errorf("failed to count labels: %w", errCounts)
		}
		out = labelsrest.WithCounts(out, counts)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostLabelCategory creates a page label category. Workspace admins
// only.
func (r *Resources) HandlePostLabelCategory(ctx context.Context, in PostLabelCategoryInput) (route.Response, error) {
	if err := r.requireLabelsAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	c, err := r.documents.CreateLabelCategory(ctx, in.WorkspaceID, labels.CategoryParams{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Priority:    in.Priority,
		Multiple:    in.Multiple,
	})
	if err != nil {
		return route.Response{}, labelsrest.Error(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: labelsrest.CategoryWithValues(c)}, nil
}

// HandlePatchLabelCategory partially updates a page label category.
// Workspace admins only.
func (r *Resources) HandlePatchLabelCategory(ctx context.Context, in PatchLabelCategoryInput) (route.Response, error) {
	if err := r.requireLabelsAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	c, err := r.documents.UpdateLabelCategory(ctx, in.WorkspaceID, in.CategoryID, labels.CategoryUpdate{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Priority:    in.Priority,
		Multiple:    in.Multiple,
	})
	if err != nil {
		return route.Response{}, labelsrest.Error(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: labelsrest.CategoryWithValues(c)}, nil
}

// HandleDeleteLabelCategory deletes a page label category; its pages lose
// its values. Workspace admins only.
func (r *Resources) HandleDeleteLabelCategory(ctx context.Context, in LabelCategoryInput) (http.Header, error) {
	if err := r.requireLabelsAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return nil, err
	}
	if err := r.documents.DeleteLabelCategory(ctx, in.WorkspaceID, in.CategoryID); err != nil {
		return nil, labelsrest.Error(ctx, err)
	}
	return nil, nil
}

// HandlePostLabelValue adds a value last in a page label category.
// Workspace admins only.
func (r *Resources) HandlePostLabelValue(ctx context.Context, in PostLabelValueInput) (route.Response, error) {
	if err := r.requireLabelsAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	v, err := r.documents.CreateLabelValue(ctx, in.WorkspaceID, in.CategoryID, labels.ValueParams{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
	})
	if err != nil {
		return route.Response{}, labelsrest.Error(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: labelsrest.Value(v)}, nil
}

// HandlePatchLabelValue partially updates or moves a page label value.
// Workspace admins only.
func (r *Resources) HandlePatchLabelValue(ctx context.Context, in PatchLabelValueInput) (route.Response, error) {
	if err := r.requireLabelsAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	if err := r.requireValueOf(ctx, in.WorkspaceID, in.CategoryID, in.ValueID); err != nil {
		return route.Response{}, err
	}
	v, err := r.documents.UpdateLabelValue(ctx, in.WorkspaceID, in.ValueID, labels.ValueUpdate{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Position:    in.Position,
	})
	if err != nil {
		return route.Response{}, labelsrest.Error(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: labelsrest.Value(v)}, nil
}

// HandleDeleteLabelValue deletes a page label value; its pages lose it.
// Workspace admins only.
func (r *Resources) HandleDeleteLabelValue(ctx context.Context, in LabelValueInput) (http.Header, error) {
	if err := r.requireLabelsAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return nil, err
	}
	if err := r.requireValueOf(ctx, in.WorkspaceID, in.CategoryID, in.ValueID); err != nil {
		return nil, err
	}
	if err := r.documents.DeleteLabelValue(ctx, in.WorkspaceID, in.ValueID); err != nil {
		return nil, labelsrest.Error(ctx, err)
	}
	return nil, nil
}

// RegisterLabelRoutes registers the page label category and value routes.
func (r *Resources) RegisterLabelRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/labels", r.HandleGetLabels,
		route.WithResponse(http.StatusOK, &labelsrest.LabelCategoriesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Page label categories, with their values")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List page label categories")),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/labels", r.HandlePostLabelCategory,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &labelsrest.LabelCategoryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created label category")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The name or short name is already used")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a page label category")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/labels/{category_id}", r.HandlePatchLabelCategory,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &labelsrest.LabelCategoryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated label category")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a page label category")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/labels/{category_id}", r.HandleDeleteLabelCategory,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a page label category")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/labels/{category_id}/values", r.HandlePostLabelValue,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &labelsrest.LabelValueOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created label value")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a page label value")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/labels/{category_id}/values/{value_id}", r.HandlePatchLabelValue,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &labelsrest.LabelValueOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated label value")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update or move a page label value")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/labels/{category_id}/values/{value_id}",
		r.HandleDeleteLabelValue,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a page label value")),
	)
}

// requireLabelsAdmin requires a workspace admin reaching the documents
// base.
func (r *Resources) requireLabelsAdmin(ctx context.Context, in workspace.AuthenticatedWorkspaceUser) error {
	if err := r.requireBase(ctx, in); err != nil {
		return err
	}
	admin, err := in.Workspace.IsAdmin(ctx, in.Session.User)
	if err != nil {
		return fmt.Errorf("failed to check workspace admin: %w", err)
	}
	if !admin {
		return resterrors.NewForbidden(locale.Get(ctx).Get("only a workspace admin can manage page labels"))
	}
	return nil
}

// requireValueOf requires a value of a page label category.
func (r *Resources) requireValueOf(ctx context.Context, ws, category, value types.IDV7) error {
	categories, err := r.documents.LabelCategories(ctx, ws)
	if err != nil {
		return fmt.Errorf("failed to list label categories: %w", err)
	}
	i := slices.IndexFunc(categories, func(c labels.Category) bool { return c.ID == category })
	if i < 0 || !slices.ContainsFunc(categories[i].Values, func(v labels.Value) bool { return v.ID == value }) {
		return resterrors.NewNotFound(locale.Get(ctx).Get("label value does not exist in this category"))
	}
	return nil
}

// labelCategoriesFor are the workspace's page label categories when there
// are labels to render; nil otherwise.
func (r *Resources) labelCategoriesFor(
	ctx context.Context,
	ws types.IDV7,
	items []labels.Label,
) ([]labels.Category, error) {
	if len(items) == 0 {
		return nil, nil
	}
	categories, err := r.documents.LabelCategories(ctx, ws)
	if err != nil {
		return nil, fmt.Errorf("failed to list label categories: %w", err)
	}
	return categories, nil
}

// categoriesOf loads the page label categories of a workspace, when
// called.
func (r *Resources) categoriesOf(ctx context.Context, ws types.IDV7) func() ([]labels.Category, error) {
	return func() ([]labels.Category, error) { return r.documents.LabelCategories(ctx, ws) }
}
