package labels

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Conflict codes of a project's move to another group ([Conflict.Code]).
const (
	// ConflictCategoryName is a category of the project whose name the
	// target group uses; Names are the categories.
	ConflictCategoryName = "category_name_used"
	// ConflictShortName is a category of the project, or one the move
	// would copy into it, whose short name the target group uses; Names
	// are the categories.
	ConflictShortName = "short_name_used"
	// ConflictValueMissing is a value the project uses that the target
	// group's category of the same name lacks; Names are `category::value`.
	ConflictValueMissing = "value_missing"
	// ConflictSingleValue is a category of which a task has several values
	// while the target group's category of the same name takes one; Names
	// are the categories.
	ConflictSingleValue = "single_value"
)

// Conflict is a reason a project cannot move to another group, with the
// names it is about.
type Conflict struct {
	Code  string
	Names []string
}

// CategoryMove is what a project's move does with a category of the group
// it leaves that its tasks or boards use: the tasks and boards go to the
// target group's category of the same name (Target set), or to a copy of
// the category in the project (Target nil).
type CategoryMove struct {
	Category Category
	Target   *Category
	// Tasks are the project's tasks (archived and completed included)
	// having one of its values, Boards its boards filtering on it.
	Tasks  int64
	Boards int64
	// used are the values its tasks and boards use; several tells a task
	// has several of them.
	used    []types.IDV7
	several bool
}

// GroupMove is what moving a project from a group (From, nil for none) to
// another (To, nil for none) does to its labels; see [Instance.PlanGroupMove].
type GroupMove struct {
	Project types.IDV7
	From    *types.IDV7
	To      *types.IDV7
	// Categories are the categories of From the project uses, by priority
	// then name.
	Categories []CategoryMove
	// Conflicts stop the move; empty when it can go.
	Conflicts []Conflict
}

// PlanGroupMove reads what moving a project from a group to another does
// to its labels. Each category of the group left that the project's tasks
// or boards use (`boards`: the ids each of its boards' filters names, see
// [Filter.IDs]) either matches the target group's category of the same
// name, whatever its case, or is copied into the project. A match needs
// every used value in the target's category (by name) and, when a task
// has several values, a target that takes several; the project's own
// categories need names and short names the target group does not use.
// Anything else is a [Conflict].
//
// The caller locks the project and both groups first.
func (i *Instance) PlanGroupMove(
	ctx context.Context,
	project types.IDV7,
	from, to *types.IDV7,
	boards [][]types.IDV7,
	tx ...pgx.Tx,
) (*GroupMove, error) {
	out := &GroupMove{Project: project, From: from, To: to}
	var target []Category
	if to != nil {
		var err error
		if target, err = i.Categories(ctx, GroupScope(*to), tx...); err != nil {
			return nil, err
		}
	}
	own, err := i.Categories(ctx, ProjectScope(project), tx...)
	if err != nil {
		return nil, err
	}
	conflicts := conflictSet{}
	for _, c := range own {
		if c.Scope.Project == nil {
			continue
		}
		switch {
		case findByName(target, c.Name) != nil:
			conflicts.add(ConflictCategoryName, c.Name)
		case c.Short != "" && findByShort(target, c.Short) != nil:
			conflicts.add(ConflictShortName, c.Name)
		}
	}
	if from != nil {
		if out.Categories, err = i.usedCategories(ctx, project, *from, boards, tx...); err != nil {
			return nil, err
		}
	}
	for k := range out.Categories {
		planCategory(&out.Categories[k], target, conflicts)
	}
	out.Conflicts = conflicts.list()
	return out, nil
}

// ApplyGroupMove relabels a project's tasks as a planned move without
// conflicts says, in the caller's transaction: the categories to copy are
// copied into the project with all their values, and the tasks' labels go
// to the matched or copied values. It returns the ids replaced (category
// and value ids of the group left, to their match or copy), for the
// caller to rewrite what else names them (board filters, activities).
func (i *Instance) ApplyGroupMove(ctx context.Context, move *GroupMove, tx pgx.Tx) (map[types.IDV7]types.IDV7, error) {
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx)
	ids := map[types.IDV7]types.IDV7{}
	var params repository.RemapProjectTasksLabelsParams
	for _, cm := range move.Categories {
		target := cm.Target
		if target == nil {
			copied, err := i.copyCategory(ctx, q, move.Project, cm.Category)
			if err != nil {
				return nil, err
			}
			target = &copied
		}
		ids[cm.Category.ID] = target.ID
		for _, v := range cm.Category.Values {
			tv := valueNamed(target.Values, v.Name)
			if tv == nil {
				continue
			}
			ids[v.ID] = tv.ID
			params.OldValues = append(params.OldValues, v.ID)
			params.NewCategories = append(params.NewCategories, target.ID)
			params.NewValues = append(params.NewValues, tv.ID)
		}
	}
	if len(params.OldValues) > 0 {
		params.Project = move.Project
		if _, err := q.RemapProjectTasksLabels(ctx, &params); err != nil {
			if db.IsUniqueViolationOn(err, constraintSingleValue) {
				return nil, ErrSingleValue
			}
			i.logger.With(zap.Error(err)).Warn("failed to move the labels of a project's tasks")
			return nil, db.Error(err)
		}
	}
	if move.From != nil {
		if _, err := q.DeleteProjectTasksLabelsOfGroup(ctx, &repository.DeleteProjectTasksLabelsOfGroupParams{
			Project: move.Project, ProjectGroup: *move.From,
		}); err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to drop the labels a project left")
			return nil, db.Error(err)
		}
	}
	return ids, nil
}

// usedCategories are the categories of a group a project's tasks or
// boards use, with how much.
func (i *Instance) usedCategories(
	ctx context.Context,
	project, group types.IDV7,
	boards [][]types.IDV7,
	tx ...pgx.Tx,
) ([]CategoryMove, error) {
	categories, err := i.Categories(ctx, GroupScope(group), tx...)
	if err != nil {
		return nil, err
	}
	rows, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).SelectProjectLabelsUsageInGroup(
		ctx,
		&repository.SelectProjectLabelsUsageInGroupParams{Project: project, ProjectGroup: group},
	)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read how a project uses its group's labels")
		return nil, db.Error(err)
	}
	usage := make(map[types.IDV7]*repository.SelectProjectLabelsUsageInGroupRow, len(rows))
	for _, r := range rows {
		usage[r.Category] = r
	}
	var out []CategoryMove
	for _, c := range categories {
		cm := CategoryMove{Category: c}
		if u, ok := usage[c.ID]; ok {
			cm.Tasks, cm.used, cm.several = u.Tasks, slices.Clone(u.UsedValues), u.Several
		}
		cm.addBoards(boards)
		if cm.Tasks == 0 && cm.Boards == 0 {
			continue
		}
		out = append(out, cm)
	}
	return out, nil
}

// addBoards counts the boards filtering on the category, adding the
// values they name to the used ones.
func (cm *CategoryMove) addBoards(boards [][]types.IDV7) {
	for _, board := range boards {
		if !usesCategory(board, cm.Category) {
			continue
		}
		cm.Boards++
		for _, v := range cm.Category.Values {
			if slices.Contains(board, v.ID) && !slices.Contains(cm.used, v.ID) {
				cm.used = append(cm.used, v.ID)
			}
		}
	}
}

// copyCategory copies a category, with its values in order, into a
// project.
func (i *Instance) copyCategory(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	c Category,
) (Category, error) {
	row, err := q.InsertLabelKey(ctx, &repository.InsertLabelKeyParams{
		Project:     types.NewNullIDV7FromIDV7(&project),
		Name:        c.Name,
		Short:       db.NullString(c.Short),
		Description: db.NullString(c.Description),
		Color:       c.Color,
		Priority:    c.Priority,
		Multiple:    c.Multiple,
	})
	if err != nil {
		return Category{}, i.writeError(err, constraintCategoryName, constraintCategoryShort,
			"failed to copy a label category")
	}
	out := categoryFromDB(row)
	for _, v := range c.Values {
		value, valueErr := q.InsertLabelValue(ctx, &repository.InsertLabelValueParams{
			Category:    out.ID,
			Value:       v.Name,
			Short:       db.NullString(v.Short),
			Description: db.NullString(v.Description),
			Color:       v.Color,
		})
		if valueErr != nil {
			return Category{}, i.writeError(valueErr, constraintValueName, constraintValueShort,
				"failed to copy a label value")
		}
		out.Values = append(out.Values, valueFromDB(value))
	}
	return out, nil
}

// planCategory matches a used category of the group left with the target
// group's of the same name, or leaves it to copy, adding the conflicts.
func planCategory(cm *CategoryMove, target []Category, conflicts conflictSet) {
	match := findByName(target, cm.Category.Name)
	if match == nil {
		if cm.Category.Short != "" && findByShort(target, cm.Category.Short) != nil {
			conflicts.add(ConflictShortName, cm.Category.Name)
		}
		return
	}
	cm.Target = match
	for _, v := range cm.Category.Values {
		if slices.Contains(cm.used, v.ID) && valueNamed(match.Values, v.Name) == nil {
			conflicts.add(ConflictValueMissing, cm.Category.Name+"::"+v.Name)
		}
	}
	if cm.several && !match.Multiple {
		conflicts.add(ConflictSingleValue, cm.Category.Name)
	}
}

// usesCategory tells whether ids name a category or one of its values.
func usesCategory(ids []types.IDV7, c Category) bool {
	return slices.Contains(ids, c.ID) ||
		slices.ContainsFunc(c.Values, func(v Value) bool { return slices.Contains(ids, v.ID) })
}

// findByName is the category of this name, whatever its case; nil for
// none.
func findByName(categories []Category, name string) *Category {
	for k := range categories {
		if strings.EqualFold(categories[k].Name, name) {
			return &categories[k]
		}
	}
	return nil
}

// findByShort is the category of this short name, whatever its case; nil
// for none.
func findByShort(categories []Category, short string) *Category {
	for k := range categories {
		if categories[k].Short != "" && strings.EqualFold(categories[k].Short, short) {
			return &categories[k]
		}
	}
	return nil
}

// valueNamed is the value of this name, whatever its case; nil for none.
func valueNamed(values []Value, name string) *Value {
	for k := range values {
		if strings.EqualFold(values[k].Name, name) {
			return &values[k]
		}
	}
	return nil
}

// conflictSet gathers conflicts by code, in the order met.
type conflictSet map[string]*Conflict

// add adds a name to the conflict of a code.
func (s conflictSet) add(code, name string) {
	c, ok := s[code]
	if !ok {
		c = &Conflict{Code: code}
		s[code] = c
	}
	if !slices.Contains(c.Names, name) {
		c.Names = append(c.Names, name)
	}
}

// list is the conflicts, in a fixed order of codes.
func (s conflictSet) list() []Conflict {
	var out []Conflict
	for _, code := range []string{ConflictCategoryName, ConflictShortName, ConflictValueMissing, ConflictSingleValue} {
		if c, ok := s[code]; ok {
			out = append(out, *c)
		}
	}
	return out
}
