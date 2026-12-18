package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/text/unicode/norm"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// CreateLabelInput is a new label category, maybe with its values, or a
// new value of a category.
type CreateLabelInput struct {
	Project     string   `json:"project,omitempty"     jsonschema:"the project's id; or group"`
	Group       string   `json:"group,omitempty"       jsonschema:"for the labels of a project group, shared by its projects: the group's id or slug, instead of project"`
	Label       string   `json:"label"                 jsonschema:"what to create: a category (priority), or a value of an existing category (priority::high), added last; names are 1 to 16 letters, digits, -, _ or ., starting with a letter or a digit"`
	Short       string   `json:"short,omitempty"       jsonschema:"a short name, 5 characters at most, shown where space is short"`
	Description string   `json:"description,omitempty" jsonschema:"a plain-text description, 1024 characters at most"`
	Color       string   `json:"color,omitempty"       jsonschema:"a color as #rrggbb; grey by default"`
	Priority    *int16   `json:"priority,omitempty"    jsonschema:"category only: 0 (shown first) to 5 (shown last), 3 by default"`
	Multiple    bool     `json:"multiple,omitempty"    jsonschema:"category only: whether a task may have several of its values"`
	Values      []string `json:"values,omitempty"      jsonschema:"category only: names of values to create in it, in order"`
}

// UpdateLabelInput changes a label category or value: only the fields
// given.
type UpdateLabelInput struct {
	Project     string  `json:"project,omitempty"     jsonschema:"the project's id; or group"`
	Group       string  `json:"group,omitempty"       jsonschema:"for the labels of a project group, shared by its projects: the group's id or slug, instead of project"`
	Label       string  `json:"label"                 jsonschema:"what to change: a category (priority) or a value (priority::high) (see list_labels)"`
	Name        *string `json:"name,omitempty"        jsonschema:"the new name; for a value, the part after ::"`
	Short       *string `json:"short,omitempty"       jsonschema:"the new short name, or an empty string to remove it"`
	Description *string `json:"description,omitempty" jsonschema:"the new description, or an empty string to remove it"`
	Color       *string `json:"color,omitempty"       jsonschema:"the new color as #rrggbb, or an empty string for grey"`
	Priority    *int16  `json:"priority,omitempty"    jsonschema:"category only: 0 (shown first) to 5 (shown last)"`
	Multiple    *bool   `json:"multiple,omitempty"    jsonschema:"category only: whether a task may have several of its values; it cannot be turned off while a task has several"`
	Position    *int32  `json:"position,omitempty"    jsonschema:"value only: its new place in its category, from 0; the values in between shift"`
}

// DeleteLabelInput designates a label category or value to delete.
type DeleteLabelInput struct {
	Project string `json:"project,omitempty" jsonschema:"the project's id; or group"`
	Group   string `json:"group,omitempty"   jsonschema:"for the labels of a project group, shared by its projects: the group's id or slug, instead of project"`
	Label   string `json:"label"             jsonschema:"what to delete: a category (priority), with all its values, or a value (priority::high) (see list_labels)"`
}

// DeleteLabelOutput tells a label category or value was deleted.
type DeleteLabelOutput struct {
	Deleted bool   `json:"deleted"`
	Label   string `json:"label"   jsonschema:"what was deleted: category or category::value"`
}

// Scopes of a label category (LabelCategory.Scope).
const (
	labelScopeProject = "project"
	labelScopeGroup   = "group"
)

// registerLabelTools adds the tools that change the labels of a project.
func (h *Handler) registerLabelTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "create_label",
		title: "Create a label",
		description: "Creates a label category of a project (label: priority), maybe with its values, or a value " +
			"of an existing category (label: priority::high), added last. Tasks then take it as " +
			"category::value. With group instead of project, a category of a project group, which its " +
			"projects share. Project admins (group admins for a group) and workspace admins only. Returns the " +
			"category with its values.",
		write: true,
	}, h.createLabel)
	addTool(h, full, read, toolSpec{
		name:  "update_label",
		title: "Update a label",
		description: "Changes a label category (label: priority) or value (label: priority::high): name, short " +
			"name, description, color; a category's priority or multiple; a value's position in its category. " +
			"Only the fields given change. A renamed label stays on its tasks. A project group's labels change " +
			"with group instead of project, by its admins. Project and workspace admins only. Returns the " +
			"category with its values.",
		write:       true,
		destructive: true,
	}, h.updateLabel)
	addTool(h, full, read, toolSpec{
		name:  "delete_label",
		title: "Delete a label",
		description: "Deletes a label category (label: priority) with all its values, or one value (label: " +
			"priority::high): tasks lose it, and boards filtering on it stop. It cannot be undone. Project " +
			"and workspace admins only; a project group's, with group instead of project, by its admins.",
		write:       true,
		destructive: true,
	}, h.deleteLabel)
}

func (h *Handler) createLabel(
	ctx context.Context,
	c *Caller,
	in CreateLabelInput,
) (LabelCategory, *oauth.Target, error) {
	pl, err := h.labelPlace(ctx, c, in.Project, in.Group)
	if err != nil {
		return LabelCategory{}, nil, err
	}
	var id types.IDV7
	if _, _, isValue := splitLabel(in.Label); isValue {
		id, err = h.createLabelValue(ctx, c, pl, in)
	} else {
		id, err = h.saveLabelCategory(ctx, c, pl, in)
	}
	if err != nil {
		return LabelCategory{}, nil, err
	}
	out, err := h.labelCategoryByID(ctx, pl, id)
	if err != nil {
		return LabelCategory{}, nil, err
	}
	return out, pl.target(), nil
}

func (h *Handler) updateLabel(
	ctx context.Context,
	c *Caller,
	in UpdateLabelInput,
) (LabelCategory, *oauth.Target, error) {
	if in.Name == nil && in.Short == nil && in.Description == nil && in.Color == nil && in.Priority == nil &&
		in.Multiple == nil && in.Position == nil {
		return LabelCategory{}, nil, Invalid(
			"nothing to change: give name, short, description, color, priority, multiple or position",
		)
	}
	pl, err := h.labelPlace(ctx, c, in.Project, in.Group)
	if err != nil {
		return LabelCategory{}, nil, err
	}
	cat, value, err := h.findLabel(ctx, pl, "label", in.Label)
	if err != nil {
		return LabelCategory{}, nil, err
	}
	actor := new(c.User.ID())
	if value != nil {
		if in.Priority != nil || in.Multiple != nil {
			return LabelCategory{}, nil, Invalid("priority and multiple are for a category, not a value")
		}
		err = h.updateLabelValue(ctx, pl, value.ID, labels.ValueUpdate{
			Name: in.Name, Short: in.Short, Description: in.Description, Color: in.Color, Position: in.Position,
		}, actor)
	} else {
		if in.Position != nil {
			return LabelCategory{}, nil, Invalid("position is for a value, not a category")
		}
		err = h.updateLabelCategory(ctx, pl, cat.ID, labels.CategoryUpdate{
			Name: in.Name, Short: in.Short, Description: in.Description, Color: in.Color,
			Priority: in.Priority, Multiple: in.Multiple,
		}, actor)
	}
	if err != nil {
		return LabelCategory{}, nil, labelWriteError(err)
	}
	out, err := h.labelCategoryByID(ctx, pl, cat.ID)
	if err != nil {
		return LabelCategory{}, nil, err
	}
	return out, pl.target(), nil
}

func (h *Handler) deleteLabel(
	ctx context.Context,
	c *Caller,
	in DeleteLabelInput,
) (DeleteLabelOutput, *oauth.Target, error) {
	pl, err := h.labelPlace(ctx, c, in.Project, in.Group)
	if err != nil {
		return DeleteLabelOutput{}, nil, err
	}
	cat, value, err := h.findLabel(ctx, pl, "label", in.Label)
	if err != nil {
		return DeleteLabelOutput{}, nil, err
	}
	name, actor := cat.Name, new(c.User.ID())
	switch {
	case value != nil && pl.group != nil:
		name += "::" + value.Name
		err = h.projects.DeleteGroupLabelValue(ctx, pl.group.ID, value.ID)
	case value != nil:
		name += "::" + value.Name
		err = h.projects.DeleteLabelValue(ctx, pl.project.ID(), value.ID, actor)
	case pl.group != nil:
		err = h.projects.DeleteGroupLabelCategory(ctx, pl.group.ID, cat.ID)
	default:
		err = h.projects.DeleteLabelCategory(ctx, pl.project.ID(), cat.ID, actor)
	}
	if err != nil {
		return DeleteLabelOutput{}, nil, labelWriteError(err)
	}
	return DeleteLabelOutput{Deleted: true, Label: name}, pl.target(), nil
}

// labelPlace is where the label tools change labels: a project, or a
// project group, whose categories its projects share.
type labelPlace struct {
	project projects.Project
	group   *projects.ProjectGroup
}

// scope is the label scope of the place: a project's reads its group's
// categories too.
func (pl labelPlace) scope() labels.Scope {
	if pl.group != nil {
		return labels.GroupScope(pl.group.ID)
	}
	return labels.ProjectScope(pl.project.ID())
}

// name is how messages name the place.
func (pl labelPlace) name() string {
	if pl.group != nil {
		return "this project group"
	}
	return "this project"
}

// target is the place, for the call history.
func (pl labelPlace) target() *oauth.Target {
	if pl.group != nil {
		return groupTarget(*pl.group)
	}
	return projectTarget(pl.project)
}

// labelPlace finds where labels change: a project the caller administers,
// or a project group they manage; exactly one of them.
func (h *Handler) labelPlace(ctx context.Context, c *Caller, project, group string) (labelPlace, error) {
	project, group = strings.TrimSpace(project), strings.TrimSpace(group)
	switch {
	case (project == "") == (group == ""):
		return labelPlace{}, Invalid("give project, or group for the labels of a project group: one of them")
	case group != "":
		g, err := h.managedGroup(ctx, c, group)
		if err != nil {
			return labelPlace{}, err
		}
		return labelPlace{group: &g}, nil
	default:
		p, err := h.adminProject(ctx, c, project)
		if err != nil {
			return labelPlace{}, err
		}
		return labelPlace{project: p}, nil
	}
}

// findLabel finds what a label names in the place: a category, or a value
// of one (category::value), names compared whatever their case.
func (h *Handler) findLabel(
	ctx context.Context,
	pl labelPlace,
	field, raw string,
) (labels.Category, *labels.Value, error) {
	categoryName, valueName, isValue := splitLabel(raw)
	if categoryName == "" || (isValue && valueName == "") {
		return labels.Category{}, nil, Invalid("%s is a category or category::value: %q", field, raw)
	}
	list, err := h.labels.Categories(ctx, pl.scope())
	if err != nil {
		return labels.Category{}, nil, fmt.Errorf("failed to list label categories: %w", err)
	}
	for _, cat := range list {
		if !strings.EqualFold(cat.Name, categoryName) {
			continue
		}
		if !isValue {
			return cat, nil, nil
		}
		for _, v := range cat.Values {
			if strings.EqualFold(v.Name, valueName) {
				return cat, &v, nil
			}
		}
		return labels.Category{}, nil, Invalid("%s: no value %q in category %q: see list_labels", field, valueName,
			cat.Name)
	}
	return labels.Category{}, nil, Invalid("%s: no category %q in %s: see list_labels", field, categoryName,
		pl.name())
}

// createLabelValue adds a value last in a category that exists, and
// returns the category's id.
func (h *Handler) createLabelValue(
	ctx context.Context,
	c *Caller,
	pl labelPlace,
	in CreateLabelInput,
) (types.IDV7, error) {
	if in.Priority != nil || in.Multiple || len(in.Values) > 0 {
		return types.IDV7{}, Invalid("priority, multiple and values are for a category, not a value")
	}
	categoryName, valueName, _ := splitLabel(in.Label)
	cat, _, err := h.findLabel(ctx, pl, "label", categoryName)
	if te := new(ToolError); errors.As(err, &te) {
		return types.IDV7{}, Invalid(
			"label: no category %q in %s: create it first with create_label and label %q",
			categoryName, pl.name(), categoryName,
		)
	}
	if err != nil {
		return types.IDV7{}, err
	}
	params := labels.ValueParams{Name: valueName, Short: in.Short, Description: in.Description, Color: in.Color}
	if err = h.createValue(ctx, pl, cat.ID, params, new(c.User.ID())); err != nil {
		return types.IDV7{}, labelWriteError(err)
	}
	return cat.ID, nil
}

// saveLabelCategory creates a category and its values in one transaction,
// and returns its id.
func (h *Handler) saveLabelCategory(
	ctx context.Context,
	c *Caller,
	pl labelPlace,
	in CreateLabelInput,
) (types.IDV7, error) {
	ownTx, tx, err := db.EnsureTx(ctx, h.db, nil)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("failed to begin a transaction: %w", err)
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, h.logger)
	actor := new(c.User.ID())
	params := labels.CategoryParams{
		Name:        strings.TrimSpace(in.Label),
		Short:       in.Short,
		Description: in.Description,
		Color:       in.Color,
		Priority:    in.Priority,
		Multiple:    in.Multiple,
	}
	var cat labels.Category
	if pl.group != nil {
		cat, err = h.projects.CreateGroupLabelCategory(ctx, pl.group.ID, params, tx...)
	} else {
		cat, err = h.projects.CreateLabelCategory(ctx, pl.project.ID(), params, actor, tx...)
	}
	if err != nil {
		return types.IDV7{}, labelWriteError(err)
	}
	for _, v := range in.Values {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if err = h.createValue(ctx, pl, cat.ID, labels.ValueParams{Name: v}, actor, tx...); err != nil {
			return types.IDV7{}, Invalid("values: %q: %s", v, labelWriteError(err).Error())
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return types.IDV7{}, fmt.Errorf("failed to commit the label category: %w", err)
	}
	return cat.ID, nil
}

// createValue adds a value to a category of the place.
func (h *Handler) createValue(
	ctx context.Context,
	pl labelPlace,
	category types.IDV7,
	params labels.ValueParams,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	var err error
	if pl.group != nil {
		_, err = h.projects.CreateGroupLabelValue(ctx, pl.group.ID, category, params, tx...)
	} else {
		_, err = h.projects.CreateLabelValue(ctx, pl.project.ID(), category, params, actor, tx...)
	}
	return err
}

// updateLabelCategory changes a category of the place.
func (h *Handler) updateLabelCategory(
	ctx context.Context,
	pl labelPlace,
	id types.IDV7,
	update labels.CategoryUpdate,
	actor *types.IDV7,
) error {
	var err error
	if pl.group != nil {
		_, err = h.projects.UpdateGroupLabelCategory(ctx, pl.group.ID, id, update)
	} else {
		_, err = h.projects.UpdateLabelCategory(ctx, pl.project.ID(), id, update, actor)
	}
	return err
}

// updateLabelValue changes a value of the place.
func (h *Handler) updateLabelValue(
	ctx context.Context,
	pl labelPlace,
	id types.IDV7,
	update labels.ValueUpdate,
	actor *types.IDV7,
) error {
	var err error
	if pl.group != nil {
		_, err = h.projects.UpdateGroupLabelValue(ctx, pl.group.ID, id, update)
	} else {
		_, err = h.projects.UpdateLabelValue(ctx, pl.project.ID(), id, update, actor)
	}
	return err
}

// labelCategoryByID reads a label category of the place after a change.
func (h *Handler) labelCategoryByID(ctx context.Context, pl labelPlace, id types.IDV7) (LabelCategory, error) {
	list, err := h.labels.Categories(ctx, pl.scope())
	if err != nil {
		return LabelCategory{}, fmt.Errorf("failed to list label categories: %w", err)
	}
	for _, cat := range list {
		if cat.ID == id {
			return labelCategoryOut(cat), nil
		}
	}
	return LabelCategory{}, fmt.Errorf("label category %s not found after its change", id)
}

// splitLabel splits category::value, trimmed and normalized; isValue
// tells a value was named.
func splitLabel(raw string) (string, string, bool) {
	category, value, isValue := strings.Cut(norm.NFC.String(strings.TrimSpace(raw)), "::")
	return strings.TrimSpace(category), strings.TrimSpace(value), isValue
}

// labelCategoryOut writes a label category and its values.
func labelCategoryOut(cat labels.Category) LabelCategory {
	out := LabelCategory{
		Name:        cat.Name,
		Scope:       labelScopeProject,
		Short:       cat.Short,
		Description: cat.Description,
		Color:       cat.Color,
		Priority:    cat.Priority,
		Multiple:    cat.Multiple,
		Values:      make([]LabelValue, 0, len(cat.Values)),
	}
	if cat.Scope.Group != nil {
		out.Scope = labelScopeGroup
	}
	for _, v := range cat.Values {
		out.Values = append(out.Values, LabelValue{
			Name:        v.Name,
			Label:       cat.Name + "::" + v.Name,
			Short:       v.Short,
			Description: v.Description,
			Color:       v.Color,
		})
	}
	return out
}

// labelWriteError tells the app why a label change was refused, or keeps
// an unexpected error to log.
func labelWriteError(err error) error {
	switch {
	case errors.Is(err, labels.ErrNoSuchCategory), errors.Is(err, labels.ErrNoSuchValue):
		return Invalid("no such label in this project: see list_labels")
	case errors.Is(err, labels.ErrInvalidName):
		return Invalid("invalid label name: 1 to %d letters, digits, -, _ or ., starting with a letter or a digit",
			labels.MaxNameLength)
	case errors.Is(err, labels.ErrInvalidShort):
		return Invalid("invalid short name: 1 to %d letters, digits, -, _ or ., starting with a letter or a digit",
			labels.MaxShortLength)
	case errors.Is(err, labels.ErrInvalidDescription):
		return Invalid("the description is too long: %d characters at most", labels.MaxDescriptionLength)
	case errors.Is(err, labels.ErrInvalidColor):
		return Invalid("invalid color: #rrggbb expected")
	case errors.Is(err, labels.ErrInvalidPriority):
		return Invalid("invalid priority: %d to %d expected", labels.TopPriority, labels.BottomPriority)
	case errors.Is(err, labels.ErrInvalidPosition):
		return Invalid("invalid position: from 0 to the number of values of the category minus one")
	case errors.Is(err, labels.ErrUsedName):
		return Invalid("this name is already used (whatever its case) by another category, or value of the category")
	case errors.Is(err, labels.ErrUsedShort):
		return Invalid("this short name is already used, the same way as names")
	case errors.Is(err, labels.ErrSeveralValues):
		return Invalid("a task has several values of this category: remove them before turning multiple off")
	case errors.As(err, new(*projects.InheritedError)):
		return inheritedError(err)
	case errors.Is(err, labels.ErrCategoryManagedByGroup):
		return Invalid("this label category belongs to the project's group: change it there, " +
			"with the label tools' group instead of project")
	default:
		return projectError(err)
	}
}
