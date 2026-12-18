package projectgroups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/labels"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetLabels lists the label categories of a project group with
// their values. Its members, workspace admins and anyone who sees one of
// its projects may read them; counts are over the group's projects the
// caller sees.
func (r *Resources) HandleGetLabels(ctx context.Context, in GetLabelsInput) (route.Response, error) {
	projects, err := r.projects.GroupLabelsReadable(ctx, in.WorkspaceID, in.ID, actor(in.Workspace, in.User.ID()))
	if err != nil {
		return route.Response{}, r.groupError(ctx, err)
	}
	categories, err := r.projects.GroupLabelCategories(ctx, in.ID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list label categories: %w", err)
	}
	out := labelsrest.LabelCategoriesOutput{List: slicesteroid.Map(categories, labelsrest.CategoryWithValues)}
	if in.Counts {
		counts, errCounts := r.projects.GroupLabelCounts(ctx, in.ID, projects)
		if errCounts != nil {
			return route.Response{}, fmt.Errorf("failed to count labels: %w", errCounts)
		}
		out = labelsrest.WithCounts(out, counts)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostLabelCategory creates a label category of a project group.
// Group / workspace admins only.
func (r *Resources) HandlePostLabelCategory(ctx context.Context, in PostLabelCategoryInput) (route.Response, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	c, err := r.projects.CreateGroupLabelCategory(ctx, in.ID, labels.CategoryParams{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Priority:    in.Priority,
		Multiple:    in.Multiple,
	})
	if err != nil {
		return route.Response{}, r.labelError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: labelsrest.CategoryWithValues(c)}, nil
}

// HandlePatchLabelCategory partially updates a label category of a project
// group. Group / workspace admins only.
func (r *Resources) HandlePatchLabelCategory(ctx context.Context, in PatchLabelCategoryInput) (route.Response, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	c, err := r.projects.UpdateGroupLabelCategory(ctx, in.ID, in.CategoryID, labels.CategoryUpdate{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Priority:    in.Priority,
		Multiple:    in.Multiple,
	})
	if err != nil {
		return route.Response{}, r.labelError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: labelsrest.CategoryWithValues(c)}, nil
}

// HandleDeleteLabelCategory deletes a label category of a project group.
// Group / workspace admins only.
func (r *Resources) HandleDeleteLabelCategory(ctx context.Context, in LabelCategoryInput) (http.Header, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return nil, restErr
	}
	if err := r.projects.DeleteGroupLabelCategory(ctx, in.ID, in.CategoryID); err != nil {
		return nil, r.labelError(ctx, err)
	}
	return nil, nil
}

// HandlePostLabelValue adds a value last in a label category of a project
// group. Group / workspace admins only.
func (r *Resources) HandlePostLabelValue(ctx context.Context, in PostLabelValueInput) (route.Response, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	v, err := r.projects.CreateGroupLabelValue(ctx, in.ID, in.CategoryID, labels.ValueParams{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
	})
	if err != nil {
		return route.Response{}, r.labelError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: labelsrest.Value(v)}, nil
}

// HandlePatchLabelValue partially updates or moves a label value of a
// project group. Group / workspace admins only.
func (r *Resources) HandlePatchLabelValue(ctx context.Context, in PatchLabelValueInput) (route.Response, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	if restErr := r.requireValueOf(ctx, in.ID, in.CategoryID, in.ValueID); restErr != nil {
		return route.Response{}, restErr
	}
	v, err := r.projects.UpdateGroupLabelValue(ctx, in.ID, in.ValueID, labels.ValueUpdate{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Position:    in.Position,
	})
	if err != nil {
		return route.Response{}, r.labelError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: labelsrest.Value(v)}, nil
}

// HandleDeleteLabelValue deletes a label value of a project group. Group /
// workspace admins only.
func (r *Resources) HandleDeleteLabelValue(ctx context.Context, in LabelValueInput) (http.Header, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return nil, restErr
	}
	if restErr := r.requireValueOf(ctx, in.ID, in.CategoryID, in.ValueID); restErr != nil {
		return nil, restErr
	}
	if err := r.projects.DeleteGroupLabelValue(ctx, in.ID, in.ValueID); err != nil {
		return nil, r.labelError(ctx, err)
	}
	return nil, nil
}

// RegisterLabelsRoutes registers the label category and value routes of
// project groups.
func (r *Resources) RegisterLabelsRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/labels", r.HandleGetLabels,
		route.WithResponse(http.StatusOK, &labelsrest.LabelCategoriesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Label categories of the project group, with their values")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List project group label categories")),
		route.WithScope("tasks:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/labels", r.HandlePostLabelCategory,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &labelsrest.LabelCategoryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created label category")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN,
				"The name or short name is already used, by the group or one of its projects")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a project group label category")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/labels/{category_id}", r.HandlePatchLabelCategory,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &labelsrest.LabelCategoryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated label category")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a project group label category")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/labels/{category_id}", r.HandleDeleteLabelCategory,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a project group label category")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/labels/{category_id}/values", r.HandlePostLabelValue,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &labelsrest.LabelValueOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created label value")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a project group label value")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/labels/{category_id}/values/{value_id}",
		r.HandlePatchLabelValue,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &labelsrest.LabelValueOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated label value")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update or move a project group label value")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/labels/{category_id}/values/{value_id}",
		r.HandleDeleteLabelValue,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a project group label value")),
	)
}

// requireValueOf requires a value of a category of the group.
func (r *Resources) requireValueOf(ctx context.Context, group, category, value types.IDV7) *resterrors.Error {
	categories, err := r.projects.GroupLabelCategories(ctx, group)
	if err != nil {
		r.logger.Warn("failed to list label categories", zap.Error(err))
		return resterrors.NewServer()
	}
	i := slices.IndexFunc(categories, func(c labels.Category) bool { return c.ID == category })
	if i < 0 || !slices.ContainsFunc(categories[i].Values, func(v labels.Value) bool { return v.ID == value }) {
		return resterrors.NewNotFound(locale.Get(ctx).Get("label value does not exist in this category"))
	}
	return nil
}

// labelError is the REST error of a change of a group's labels.
func (r *Resources) labelError(ctx context.Context, err error) error {
	if errors.Is(err, module.ErrNoSuchGroup) {
		return r.groupError(ctx, err)
	}
	return labelsrest.Error(ctx, err)
}
