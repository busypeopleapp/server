package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/labels"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/viaapp"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetLabels lists the label categories of a project with their
// values. Same visibility as the project's tasks.
func (r *Resources) HandleGetLabels(ctx context.Context, in GetLabelsInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, restErr
	}
	categories, err := r.projects.LabelCategories(ctx, in.ID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list label categories: %w", err)
	}
	out := labelsrest.LabelCategoriesOutput{List: slicesteroid.Map(categories, labelsrest.CategoryWithValues)}
	if in.Counts {
		counts, errCounts := r.projects.LabelCounts(ctx, in.ID)
		if errCounts != nil {
			return route.Response{}, fmt.Errorf("failed to count labels: %w", errCounts)
		}
		out = labelsrest.WithCounts(out, counts)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostLabelCategory creates a label category. Project / workspace
// admins only.
func (r *Resources) HandlePostLabelCategory(ctx context.Context, in PostLabelCategoryInput) (route.Response, error) {
	if restErr := r.requireLabelsAdmin(ctx, in.ID, in.WorkspaceID, in.Workspace, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	c, err := r.projects.CreateLabelCategory(ctx, in.ID, labels.CategoryParams{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Priority:    in.Priority,
		Multiple:    in.Multiple,
	}, new(in.User.ID()))
	if err != nil {
		return route.Response{}, r.labelError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: labelsrest.CategoryWithValues(c)}, nil
}

// HandlePatchLabelCategory partially updates a label category. Project /
// workspace admins only.
func (r *Resources) HandlePatchLabelCategory(ctx context.Context, in PatchLabelCategoryInput) (route.Response, error) {
	if restErr := r.requireLabelsAdmin(ctx, in.ID, in.WorkspaceID, in.Workspace, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	c, err := r.projects.UpdateLabelCategory(ctx, in.ID, in.CategoryID, labels.CategoryUpdate{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Priority:    in.Priority,
		Multiple:    in.Multiple,
	}, new(in.User.ID()))
	if err != nil {
		return route.Response{}, r.labelError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: labelsrest.CategoryWithValues(c)}, nil
}

// HandleDeleteLabelCategory deletes a label category. Project / workspace
// admins only.
func (r *Resources) HandleDeleteLabelCategory(ctx context.Context, in DeleteLabelCategoryInput) (http.Header, error) {
	if restErr := r.requireLabelsAdmin(ctx, in.ID, in.WorkspaceID, in.Workspace, in.User.ID()); restErr != nil {
		return nil, restErr
	}
	if err := r.projects.DeleteLabelCategory(ctx, in.ID, in.CategoryID, new(in.User.ID())); err != nil {
		return nil, r.labelError(ctx, err)
	}
	return nil, nil
}

// HandlePostLabelValue adds a value last in a label category. Project /
// workspace admins only.
func (r *Resources) HandlePostLabelValue(ctx context.Context, in PostLabelValueInput) (route.Response, error) {
	if restErr := r.requireLabelsAdmin(ctx, in.ID, in.WorkspaceID, in.Workspace, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	v, err := r.projects.CreateLabelValue(ctx, in.ID, in.CategoryID, labels.ValueParams{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
	}, new(in.User.ID()))
	if err != nil {
		return route.Response{}, r.labelError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: labelsrest.Value(v)}, nil
}

// HandlePatchLabelValue partially updates or moves a label value. Project
// / workspace admins only.
func (r *Resources) HandlePatchLabelValue(ctx context.Context, in PatchLabelValueInput) (route.Response, error) {
	if restErr := r.requireLabelsAdmin(ctx, in.ID, in.WorkspaceID, in.Workspace, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	if restErr := r.requireValueOf(ctx, in.ID, in.CategoryID, in.ValueID); restErr != nil {
		return route.Response{}, restErr
	}
	v, err := r.projects.UpdateLabelValue(ctx, in.ID, in.ValueID, labels.ValueUpdate{
		Name:        in.Name,
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Position:    in.Position,
	}, new(in.User.ID()))
	if err != nil {
		return route.Response{}, r.labelError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: labelsrest.Value(v)}, nil
}

// HandleDeleteLabelValue deletes a label value. Project / workspace
// admins only.
func (r *Resources) HandleDeleteLabelValue(ctx context.Context, in DeleteLabelValueInput) (http.Header, error) {
	if restErr := r.requireLabelsAdmin(ctx, in.ID, in.WorkspaceID, in.Workspace, in.User.ID()); restErr != nil {
		return nil, restErr
	}
	if restErr := r.requireValueOf(ctx, in.ID, in.CategoryID, in.ValueID); restErr != nil {
		return nil, restErr
	}
	if err := r.projects.DeleteLabelValue(ctx, in.ID, in.ValueID, new(in.User.ID())); err != nil {
		return nil, r.labelError(ctx, err)
	}
	return nil, nil
}

// RegisterLabelsRoutes registers the label category and value routes.
func (r *Resources) RegisterLabelsRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/labels", r.HandleGetLabels,
		route.WithResponse(http.StatusOK, &labelsrest.LabelCategoriesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Label categories of the project, with their values")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List project label categories")),
		route.WithScope("tasks:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/labels", r.HandlePostLabelCategory,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &labelsrest.LabelCategoryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created label category")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The name or short name is already used")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a label category")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/labels/{category_id}", r.HandlePatchLabelCategory,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &labelsrest.LabelCategoryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated label category")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN,
				"Not a project admin, or the category belongs to the project's group (LabelCategoryManagedByGroup)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a label category")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/labels/{category_id}", r.HandleDeleteLabelCategory,
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN,
				"Not a project admin, or the category belongs to the project's group (LabelCategoryManagedByGroup)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a label category")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/labels/{category_id}/values", r.HandlePostLabelValue,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &labelsrest.LabelValueOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created label value")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN,
				"Not a project admin, or the category belongs to the project's group (LabelCategoryManagedByGroup)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a label value")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/labels/{category_id}/values/{value_id}",
		r.HandlePatchLabelValue,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &labelsrest.LabelValueOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated label value")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN,
				"Not a project admin, or the category belongs to the project's group (LabelCategoryManagedByGroup)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update or move a label value")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/labels/{category_id}/values/{value_id}",
		r.HandleDeleteLabelValue,
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN,
				"Not a project admin, or the category belongs to the project's group (LabelCategoryManagedByGroup)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a label value")),
	)
}

// requireLabelsAdmin loads a project of the workspace and requires a
// project or workspace admin.
func (r *Resources) requireLabelsAdmin(
	ctx context.Context,
	project types.IDV7,
	workspaceID types.IDV7,
	ws wsPkg.Workspace,
	user types.IDV7,
) *resterrors.Error {
	p, restErr := r.loadProjectInWorkspace(ctx, project, workspaceID)
	if restErr != nil {
		return restErr
	}
	return r.requireProjectOrWorkspaceAdmin(ctx, ws, p, user)
}

// requireValueOf requires a value of a category of the project.
func (r *Resources) requireValueOf(ctx context.Context, project, category, value types.IDV7) *resterrors.Error {
	categories, err := r.projects.LabelCategories(ctx, project)
	if err != nil {
		return resterrors.NewServer()
	}
	i := slices.IndexFunc(categories, func(c labels.Category) bool { return c.ID == category })
	if i < 0 || !slices.ContainsFunc(categories[i].Values, func(v labels.Value) bool { return v.ID == value }) {
		return resterrors.NewNotFound(locale.Get(ctx).Get("label value does not exist in this category"))
	}
	return nil
}

// labelError is the REST error of a change of a project's labels: a
// category of the project's group answers 403 LabelCategoryManagedByGroup
// naming the group.
func (r *Resources) labelError(ctx context.Context, err error) error {
	inherited, ok := errors.AsType[*module.InheritedError](err)
	if ok && errors.Is(err, labels.ErrCategoryManagedByGroup) {
		return resterrors.New(resterrors.LabelCategoryManagedByGroup).
			WithGroup(inherited.Group.ID.String(), inherited.Group.Name)
	}
	return labelsrest.Error(ctx, err)
}

// labelCategoriesFor are the project's label categories when one of the
// tasks has labels, to render them; nil otherwise.
func (r *Resources) labelCategoriesFor(
	ctx context.Context,
	project types.IDV7,
	tasks ...module.Task,
) ([]labels.Category, error) {
	if !slices.ContainsFunc(tasks, func(t module.Task) bool { return len(t.Labels) > 0 }) {
		return nil, nil
	}
	return r.projects.LabelCategories(ctx, project)
}

// taskOutputs renders tasks of a project with their labels.
func (r *Resources) taskOutputs(ctx context.Context, p module.Project, tasks ...module.Task) ([]TaskOutput, error) {
	categories, err := r.labelCategoriesFor(ctx, p.ID(), tasks...)
	if err != nil {
		return nil, fmt.Errorf("failed to list label categories: %w", err)
	}
	out := slicesteroid.Map(tasks, func(t module.Task) TaskOutput { return getTaskOutput(t, p, categories) })
	r.withApps(ctx, out, tasks)
	return out, nil
}

// taskFamilyOutput renders one task of a project, as the routes about one
// task answer: with its sub-task counts and its parent, read now (see
// [module.Instance.TaskFamily]).
func (r *Resources) taskFamilyOutput(ctx context.Context, p module.Project, t module.Task) (TaskOutput, error) {
	t, parent, err := r.projects.TaskFamily(ctx, t)
	if err != nil {
		return TaskOutput{}, fmt.Errorf("failed to read the family of a task: %w", err)
	}
	out, err := r.taskOutputs(ctx, p, t)
	if err != nil {
		return TaskOutput{}, err
	}
	out[0].Parent = taskParentOutput(parent)
	return out[0], nil
}

// withApps sets the AI apps tasks were created and last changed with on
// their outputs, in the same order.
func (r *Resources) withApps(ctx context.Context, out []TaskOutput, tasks []module.Task) {
	marks := make([]*viaapp.Mark, 0, 2*len(tasks))
	for _, t := range tasks {
		marks = append(marks, t.CreatedViaApp, t.UpdatedViaApp)
	}
	apps := r.apps.Outputs(ctx, marks...)
	for k := range out {
		out[k].CreatedViaApp, out[k].UpdatedViaApp = apps[2*k], apps[2*k+1]
	}
}

// boardOutputs renders boards of a project with their label filters.
func (r *Resources) boardOutputs(ctx context.Context, p module.Project, boards ...module.Board) ([]BoardOutput, error) {
	var categories []labels.Category
	if slices.ContainsFunc(boards, func(b module.Board) bool { return b.Labels != nil }) {
		var err error
		if categories, err = r.projects.LabelCategories(ctx, p.ID()); err != nil {
			return nil, fmt.Errorf("failed to list label categories: %w", err)
		}
	}
	return slicesteroid.Map(boards, func(b module.Board) BoardOutput { return getBoardOutput(b, p, categories) }), nil
}

// categoriesOf loads the label categories of a project, when called.
func (r *Resources) categoriesOf(ctx context.Context, project types.IDV7) func() ([]labels.Category, error) {
	return func() ([]labels.Category, error) { return r.projects.LabelCategories(ctx, project) }
}
