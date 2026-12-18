package labels

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module of labels.
var Module = fx.Module("labels",
	fx.Provide(New),
)

// Instance manages label categories and values, the labels of tasks and
// pages, and filters. Callers check who may do what.
type Instance struct {
	db     db.Handler
	logger *zap.Logger
}

// CategoryParams are the fields of a new category. Empty Short and
// Description mean none, an empty Color [DefaultColor], a nil Priority
// [DefaultPriority].
type CategoryParams struct {
	Name        string
	Short       string
	Description string
	Color       string
	Priority    *int16
	Multiple    bool
}

// CategoryUpdate is a partial update of a category: nil fields are left
// unchanged. An empty Short or Description removes it, an empty Color
// sets [DefaultColor].
type CategoryUpdate struct {
	Name        *string
	Short       *string
	Description *string
	Color       *string
	Priority    *int16
	Multiple    *bool
}

// ValueParams are the fields of a new value, as [CategoryParams].
type ValueParams struct {
	Name        string
	Short       string
	Description string
	Color       string
}

// ValueUpdate is a partial update of a value, as [CategoryUpdate].
// Position moves it in its category, shifting the values in between.
type ValueUpdate struct {
	Name        *string
	Short       *string
	Description *string
	Color       *string
	Position    *int32
}

// New creates the labels handler.
func New(handler db.Handler, logger *zap.Logger) *Instance {
	return &Instance{db: handler, logger: log.ComponentLogger(logger, "labels")}
}

// Categories are the categories of a scope with their values, by
// priority then name, values by position.
func (i *Instance) Categories(ctx context.Context, scope Scope, tx ...pgx.Tx) ([]Category, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	project := types.NewNullIDV7FromIDV7(scope.Project)
	group := types.NewNullIDV7FromIDV7(scope.Group)
	keys, err := q.SelectLabelKeys(ctx, &repository.SelectLabelKeysParams{
		Workspace:    scope.Workspace,
		Project:      project,
		ProjectGroup: group,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list label categories")
		return nil, db.Error(err)
	}
	values, err := q.SelectLabelValuesOfScope(ctx, &repository.SelectLabelValuesOfScopeParams{
		Workspace:    scope.Workspace,
		Project:      project,
		ProjectGroup: group,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list label values")
		return nil, db.Error(err)
	}
	byCategory := map[types.IDV7][]Value{}
	for _, v := range values {
		byCategory[v.Category] = append(byCategory[v.Category], valueFromDB(v))
	}
	out := make([]Category, 0, len(keys))
	for _, k := range keys {
		c := categoryFromDB(k)
		c.Values = byCategory[c.ID]
		out = append(out, c)
	}
	return out, nil
}

// ProjectsCategories are the categories of several projects with their
// values, by project, each project's as [Instance.Categories] gives them
// (its group's included): two queries whatever the number of projects.
func (i *Instance) ProjectsCategories(
	ctx context.Context,
	projects []types.IDV7,
	tx ...pgx.Tx,
) (map[types.IDV7][]Category, error) {
	out := make(map[types.IDV7][]Category, len(projects))
	if len(projects) == 0 {
		return out, nil
	}
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	keys, err := q.SelectProjectsLabelKeys(ctx, projects)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list label categories")
		return nil, db.Error(err)
	}
	values, err := q.SelectProjectsLabelValues(ctx, projects)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list label values")
		return nil, db.Error(err)
	}
	byCategory := map[types.IDV7][]Value{}
	for _, v := range values {
		byCategory[v.Category] = append(byCategory[v.Category], valueFromDB(v))
	}
	for _, k := range keys {
		c := categoryFromDB(&k.LabelsKey)
		c.Values = byCategory[c.ID]
		out[k.Owner] = append(out[k.Owner], c)
	}
	return out, nil
}

// Category is a category the scope reads (a project's scope reads its
// group's too) with its values; [ErrNoSuchCategory] for another.
func (i *Instance) Category(ctx context.Context, scope Scope, id types.IDV7, tx ...pgx.Tx) (Category, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	row, err := q.SelectLabelKey(ctx, id)
	if err != nil {
		return Category{}, i.notFound(err, ErrNoSuchCategory, "failed to read a label category")
	}
	rel, err := i.relationTo(ctx, q, row, scope)
	if err != nil {
		return Category{}, err
	}
	if rel == relationNone {
		return Category{}, ErrNoSuchCategory
	}
	return i.withValues(ctx, q, categoryFromDB(row))
}

// CreateCategory validates and creates a category of the scope. A name or
// short name that a project's group, or for a group one of its projects,
// already uses is refused as in the scope itself.
func (i *Instance) CreateCategory(
	ctx context.Context,
	scope Scope,
	params CategoryParams,
	tx ...pgx.Tx,
) (Category, error) {
	name, err := NormalizeName(params.Name)
	if err != nil {
		return Category{}, err
	}
	fields, err := checkFields(&params.Short, &params.Description, &params.Color)
	if err != nil {
		return Category{}, err
	}
	priority := int16(DefaultPriority)
	if params.Priority != nil {
		priority = *params.Priority
	}
	if priority < TopPriority || priority > BottomPriority {
		return Category{}, ErrInvalidPriority
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Category{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	names, err := i.lockNameScope(ctx, q, scope)
	if err != nil {
		return Category{}, err
	}
	if err = i.checkNames(ctx, q, names, nil, name, fields.short); err != nil {
		return Category{}, err
	}
	row, err := q.InsertLabelKey(ctx, &repository.InsertLabelKeyParams{
		Workspace:    scope.Workspace,
		Project:      types.NewNullIDV7FromIDV7(scope.Project),
		ProjectGroup: types.NewNullIDV7FromIDV7(scope.Group),
		Name:         name,
		Short:        db.NullString(fields.short),
		Description:  db.NullString(fields.description),
		Color:        orDefault(fields.color),
		Priority:     priority,
		Multiple:     params.Multiple,
	})
	if err != nil {
		return Category{}, i.writeError(
			err,
			constraintCategoryName,
			constraintCategoryShort,
			"failed to insert a label category",
		)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Category{}, err
	}
	return categoryFromDB(row), nil
}

// UpdateCategory validates and applies a partial update to a category of
// the scope; a category of a project's group, through the project's
// scope, is a [*ManagedByGroupError]. Turning Multiple off while an item
// has several of its values is an [ErrSeveralValues]. A new name or short
// name is checked as by [Instance.CreateCategory].
func (i *Instance) UpdateCategory(
	ctx context.Context,
	scope Scope,
	id types.IDV7,
	update CategoryUpdate,
	tx ...pgx.Tx,
) (Category, error) {
	if err := normalizeCategoryUpdate(&update); err != nil {
		return Category{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Category{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	// What the names are checked against is locked before the category,
	// in the order of a group's deletion and of a move.
	renames := update.Name != nil || (update.Short != nil && *update.Short != "")
	var names *nameScope
	if renames {
		if names, err = i.lockNameScope(ctx, q, scope); err != nil {
			return Category{}, err
		}
	}
	current, err := i.lockCategory(ctx, q, scope, id)
	if err != nil {
		return Category{}, err
	}
	if renames {
		if err = i.checkNames(ctx, q, names, &id, deref(update.Name), deref(update.Short)); err != nil {
			return Category{}, err
		}
	}
	if update.Multiple != nil && !*update.Multiple && current.Multiple {
		several, errSeveral := q.HasLabelKeySeveralValues(ctx, id)
		if errSeveral != nil {
			i.logger.With(zap.Error(errSeveral)).Warn("failed to check a label category's items")
			return Category{}, db.Error(errSeveral)
		}
		if several.Bool {
			return Category{}, ErrSeveralValues
		}
	}
	row, err := q.UpdateLabelKey(ctx, &repository.UpdateLabelKeyParams{
		ID:          id,
		Name:        db.FromStringPTR(update.Name),
		Short:       db.FromStringPTR(update.Short),
		Description: db.FromStringPTR(update.Description),
		Color:       db.FromStringPTR(colorUpdate(update.Color)),
		Priority:    db.FromInt2PTR(update.Priority),
		Multiple:    db.FromBoolPTR(update.Multiple),
	})
	if err != nil {
		return Category{}, i.writeError(
			err,
			constraintCategoryName,
			constraintCategoryShort,
			"failed to update a label category",
		)
	}
	out, err := i.withValues(ctx, q, categoryFromDB(row))
	if err != nil {
		return Category{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Category{}, err
	}
	return out, nil
}

// DeleteCategory deletes a category of the scope, its values and the
// labels using them; a category of a project's group, through the
// project's scope, is a [*ManagedByGroupError].
func (i *Instance) DeleteCategory(ctx context.Context, scope Scope, id types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if _, err = i.lockCategory(ctx, q, scope, id); err != nil {
		return err
	}
	if _, err = q.DeleteLabelKey(ctx, id); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete a label category")
		return db.Error(err)
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// CreateValue validates and adds a value last in a category of the scope;
// a category of a project's group, through the project's scope, is a
// [*ManagedByGroupError].
func (i *Instance) CreateValue(
	ctx context.Context,
	scope Scope,
	category types.IDV7,
	params ValueParams,
	tx ...pgx.Tx,
) (Value, error) {
	name, err := NormalizeName(params.Name)
	if err != nil {
		return Value{}, err
	}
	fields, err := checkFields(&params.Short, &params.Description, &params.Color)
	if err != nil {
		return Value{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Value{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if _, err = i.lockCategory(ctx, q, scope, category); err != nil {
		return Value{}, err
	}
	row, err := q.InsertLabelValue(ctx, &repository.InsertLabelValueParams{
		Category:    category,
		Value:       name,
		Short:       db.NullString(fields.short),
		Description: db.NullString(fields.description),
		Color:       orDefault(fields.color),
	})
	if err != nil {
		return Value{}, i.writeError(err, constraintValueName, constraintValueShort, "failed to insert a label value")
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Value{}, err
	}
	return valueFromDB(row), nil
}

// UpdateValue validates and applies a partial update to a value of the
// scope, moving it when Position is set; a value of a project's group,
// through the project's scope, is a [*ManagedByGroupError].
func (i *Instance) UpdateValue(
	ctx context.Context,
	scope Scope,
	id types.IDV7,
	update ValueUpdate,
	tx ...pgx.Tx,
) (Value, error) {
	if update.Name != nil {
		name, err := NormalizeName(*update.Name)
		if err != nil {
			return Value{}, err
		}
		update.Name = &name
	}
	if _, err := checkFields(update.Short, update.Description, update.Color); err != nil {
		return Value{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Value{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	current, err := i.lockValue(ctx, q, scope, id)
	if err != nil {
		return Value{}, err
	}
	if update.Position != nil && *update.Position != current.Position {
		if err = i.move(ctx, q, current, *update.Position); err != nil {
			return Value{}, err
		}
	}
	row, err := q.UpdateLabelValue(ctx, &repository.UpdateLabelValueParams{
		ID:          id,
		Value:       db.FromStringPTR(update.Name),
		Short:       db.FromStringPTR(update.Short),
		Description: db.FromStringPTR(update.Description),
		Color:       db.FromStringPTR(colorUpdate(update.Color)),
	})
	if err != nil {
		return Value{}, i.writeError(err, constraintValueName, constraintValueShort, "failed to update a label value")
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Value{}, err
	}
	return valueFromDB(row), nil
}

// DeleteValue deletes a value of the scope and the labels using it; the
// values after it move up. A value of a project's group, through the
// project's scope, is a [*ManagedByGroupError].
func (i *Instance) DeleteValue(ctx context.Context, scope Scope, id types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	current, err := i.lockValue(ctx, q, scope, id)
	if err != nil {
		return err
	}
	if _, err = q.DeleteLabelValue(ctx, id); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete a label value")
		return db.Error(err)
	}
	err = q.CloseLabelValueGap(ctx, &repository.CloseLabelValueGapParams{
		Category: current.Category,
		Position: current.Position,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to close a label value gap")
		return db.Error(err)
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// Filter parses and resolves a filter against the scope's categories; nil
// for a blank one. Errors are [*SyntaxError] and [*UnknownError].
func (i *Instance) Filter(ctx context.Context, scope Scope, filter string, tx ...pgx.Tx) (*Filter, error) {
	if strings.TrimSpace(filter) == "" {
		return nil, nil //nolint:nilnil // No filter.
	}
	expr, err := Parse(filter)
	if err != nil {
		return nil, err
	}
	categories, err := i.Categories(ctx, scope, tx...)
	if err != nil {
		return nil, err
	}
	return Resolve(expr, categories)
}

// fields are the checked optional fields of a category or value.
type fields struct {
	short       string
	description string
	color       string
}

// checkFields normalizes and checks the optional fields given (nil ones
// are not), in place.
func checkFields(short, description, color *string) (fields, error) {
	var out fields
	if short != nil && strings.TrimSpace(*short) == "" {
		*short = ""
	}
	if short != nil && *short != "" {
		normalized, err := NormalizeShort(*short)
		if err != nil {
			return fields{}, err
		}
		*short, out.short = normalized, normalized
	}
	if description != nil {
		*description = strings.TrimSpace(*description)
		if utf8.RuneCountInString(*description) > MaxDescriptionLength {
			return fields{}, ErrInvalidDescription
		}
		out.description = *description
	}
	if color != nil {
		*color = strings.TrimSpace(*color)
		if *color != "" && !colorPattern.MatchString(*color) {
			return fields{}, ErrInvalidColor
		}
		out.color = strings.ToLower(*color)
		*color = out.color
	}
	return out, nil
}

// normalizeCategoryUpdate normalizes and checks the fields a category
// update sets, in place.
func normalizeCategoryUpdate(update *CategoryUpdate) error {
	if update.Name != nil {
		name, err := NormalizeName(*update.Name)
		if err != nil {
			return err
		}
		update.Name = &name
	}
	if _, err := checkFields(update.Short, update.Description, update.Color); err != nil {
		return err
	}
	if update.Priority != nil && (*update.Priority < TopPriority || *update.Priority > BottomPriority) {
		return ErrInvalidPriority
	}
	return nil
}

// colorUpdate is the color an update sets: none, or the default for an
// empty one.
func colorUpdate(color *string) *string {
	if color == nil {
		return nil
	}
	return new(orDefault(*color))
}

// orDefault is the color, or [DefaultColor] when empty.
func orDefault(color string) string {
	if color == "" {
		return DefaultColor
	}
	return color
}

// lockCategory locks a category of the scope; a [*ManagedByGroupError]
// for one of a project's group through the project's scope,
// [ErrNoSuchCategory] for another.
func (i *Instance) lockCategory(
	ctx context.Context,
	q repository.TXQuerier,
	scope Scope,
	id types.IDV7,
) (*repository.LabelsKey, error) {
	row, err := q.SelectLabelKeyForUpdate(ctx, id)
	if err != nil {
		return nil, i.notFound(err, ErrNoSuchCategory, "failed to lock a label category")
	}
	rel, err := i.relationTo(ctx, q, row, scope)
	switch {
	case err != nil:
		return nil, err
	case rel == relationOwn:
		return row, nil
	case rel == relationGroup:
		return nil, &ManagedByGroupError{Group: row.ProjectGroup.IDV7}
	}
	return nil, ErrNoSuchCategory
}

// relation is how a category relates to a scope.
type relation int

const (
	// relationNone is a category the scope does not read.
	relationNone relation = iota
	// relationOwn is a category of the scope itself.
	relationOwn
	// relationGroup is a category of the group of a project's scope:
	// read, not changed.
	relationGroup
)

// relationTo tells how a category relates to the scope, reading the
// group of a project's scope for a group's category.
func (i *Instance) relationTo(
	ctx context.Context,
	q repository.TXQuerier,
	row *repository.LabelsKey,
	scope Scope,
) (relation, error) {
	switch {
	case scope.Project != nil:
		if row.Project.Valid && row.Project.IDV7 == *scope.Project {
			return relationOwn, nil
		}
		if !row.ProjectGroup.Valid {
			return relationNone, nil
		}
		group, err := q.SelectLabelsProjectGroup(ctx, *scope.Project)
		if db.IsErrNotFound(err) {
			return relationNone, nil
		}
		if err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to read the group of a project")
			return relationNone, db.Error(err)
		}
		if group.Valid && group.IDV7 == row.ProjectGroup.IDV7 {
			return relationGroup, nil
		}
	case scope.Group != nil:
		if row.ProjectGroup.Valid && row.ProjectGroup.IDV7 == *scope.Group {
			return relationOwn, nil
		}
	case !row.Project.Valid && !row.ProjectGroup.Valid && row.Workspace == scope.Workspace:
		return relationOwn, nil
	}
	return relationNone, nil
}

// nameScope is the other side a category name of a scope is checked
// against: a project's group's categories, or a group's projects'.
type nameScope struct {
	group      types.IDV7
	ofProjects bool
}

// lockNameScope locks what a category name of the scope is checked
// against: the project (FOR KEY SHARE, against a concurrent move) and its
// group, or the group. Nil when there is nothing to check: the pages, a
// project in no group, or a project or group that does not exist (the
// write then fails on its foreign key).
func (i *Instance) lockNameScope(ctx context.Context, q repository.TXQuerier, scope Scope) (*nameScope, error) {
	var out nameScope
	switch {
	case scope.Project != nil:
		group, err := q.LockLabelsProject(ctx, *scope.Project)
		if db.IsErrNotFound(err) {
			return nil, nil //nolint:nilnil // Nothing to check.
		}
		if err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to lock the project of a label category")
			return nil, db.Error(err)
		}
		if !group.Valid {
			return nil, nil //nolint:nilnil // Nothing to check.
		}
		out.group = group.IDV7
	case scope.Group != nil:
		out = nameScope{group: *scope.Group, ofProjects: true}
	default:
		return nil, nil //nolint:nilnil // Nothing to check.
	}
	if _, err := q.LockLabelsProjectGroup(ctx, out.group); err != nil {
		if db.IsErrNotFound(err) {
			return nil, nil //nolint:nilnil // Nothing to check.
		}
		i.logger.With(zap.Error(err)).Warn("failed to lock the group of a label category")
		return nil, db.Error(err)
	}
	return &out, nil
}

// checkNames refuses a category name or short name (empty: not checked)
// that the other side of `names` (nil: nothing to check) uses, whatever
// its case: [ErrUsedName], [ErrUsedShort]. `exclude` is the category
// being renamed.
func (i *Instance) checkNames(
	ctx context.Context,
	q repository.TXQuerier,
	names *nameScope,
	exclude *types.IDV7,
	name, short string,
) error {
	if names == nil || (name == "" && short == "") {
		return nil
	}
	used, err := q.SelectLabelKeyNamesUsed(ctx, &repository.SelectLabelKeyNamesUsedParams{
		Name:         db.NullString(name),
		Short:        db.NullString(short),
		Exclude:      types.NewNullIDV7FromIDV7(exclude),
		OfProjects:   names.ofProjects,
		ProjectGroup: names.group,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to check a label category name")
		return db.Error(err)
	}
	switch {
	case used.NameUsed:
		return ErrUsedName
	case used.ShortUsed:
		return ErrUsedShort
	}
	return nil
}

// lockValue reads a value of the scope and locks its category;
// [ErrNoSuchValue] for another.
func (i *Instance) lockValue(ctx context.Context, q repository.TXQuerier, scope Scope, id types.IDV7) (Value, error) {
	row, err := q.SelectLabelValue(ctx, id)
	if err != nil {
		return Value{}, i.notFound(err, ErrNoSuchValue, "failed to read a label value")
	}
	if _, err = i.lockCategory(ctx, q, scope, row.Category); err != nil {
		if errors.Is(err, ErrNoSuchCategory) {
			return Value{}, ErrNoSuchValue
		}
		return Value{}, err
	}
	return valueFromDB(row), nil
}

// move moves a value to a position of its category.
func (i *Instance) move(ctx context.Context, q repository.TXQuerier, value Value, to int32) error {
	values, err := q.SelectLabelValuesOfCategory(ctx, value.Category)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list label values")
		return db.Error(err)
	}
	if to < 0 || int(to) >= len(values) {
		return ErrInvalidPosition
	}
	err = q.MoveLabelValue(ctx, &repository.MoveLabelValueParams{
		ID:           value.ID,
		ToPosition:   to,
		FromPosition: value.Position,
		Category:     value.Category,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to move a label value")
		return db.Error(err)
	}
	return nil
}

// withValues adds its values to a category.
func (i *Instance) withValues(ctx context.Context, q repository.TXQuerier, c Category) (Category, error) {
	values, err := q.SelectLabelValuesOfCategory(ctx, c.ID)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list label values")
		return Category{}, db.Error(err)
	}
	for _, v := range values {
		c.Values = append(c.Values, valueFromDB(v))
	}
	return c, nil
}

// notFound is notFoundErr when err is nil or a missing row, else logs err
// and is [db.Error].
func (i *Instance) notFound(err, notFoundErr error, message string) error {
	if err == nil || db.IsErrNotFound(err) {
		return notFoundErr
	}
	i.logger.With(zap.Error(err)).Warn(message)
	return db.Error(err)
}

// writeError is the error of a failed write: [ErrUsedName] or
// [ErrUsedShort] for their unique constraints, else logged [db.Error].
func (i *Instance) writeError(err error, nameConstraint, shortConstraint, message string) error {
	switch {
	case db.IsUniqueViolationOn(err, nameConstraint):
		return ErrUsedName
	case db.IsUniqueViolationOn(err, shortConstraint):
		return ErrUsedShort
	}
	i.logger.With(zap.Error(err)).Warn(message)
	return db.Error(err)
}

// deref is the string, or empty for nil.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// categoryFromDB is a category row, without its values.
func categoryFromDB(row *repository.LabelsKey) Category {
	c := Category{
		ID:          row.ID,
		Scope:       Scope{Workspace: row.Workspace},
		Name:        row.Name,
		Short:       db.ToString(row.Short),
		Description: db.ToString(row.Description),
		Color:       row.Color,
		Priority:    row.Priority,
		Multiple:    row.Multiple,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
	if row.Project.Valid {
		c.Scope.Project = new(row.Project.IDV7)
	}
	if row.ProjectGroup.Valid {
		c.Scope.Group = new(row.ProjectGroup.IDV7)
	}
	return c
}

// valueFromDB is a value row.
func valueFromDB(row *repository.LabelsValue) Value {
	return Value{
		ID:          row.ID,
		Category:    row.Category,
		Name:        row.Value,
		Short:       db.ToString(row.Short),
		Description: db.ToString(row.Description),
		Color:       row.Color,
		Position:    row.Position,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}
