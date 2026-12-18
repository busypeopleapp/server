package projects

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/slugs"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchBoard is returned when a requested board does not exist.
	ErrNoSuchBoard = errors.New("no such board")
	// ErrInvalidBoardName is returned when a board name is empty or
	// exceeds [MaxBoardNameLength].
	ErrInvalidBoardName = errors.New("invalid board name")
	// ErrInvalidBoardStatus is returned when a board's `Statuses` names
	// an id that is not a status of the board's project.
	ErrInvalidBoardStatus = errors.New("board statuses contain an id that is not a status of this project")
	// ErrInvalidBoardAssignee is returned when a board's `Assignees`
	// names a user who is not a member of the board's project.
	ErrInvalidBoardAssignee = errors.New("board assignees contain a user who is not a member of this project")
	// ErrInvalidBoardSlug is returned when a new slug is not a valid slug
	// (lowercase letters, digits and single hyphens) or exceeds
	// [MaxBoardSlugLength].
	ErrInvalidBoardSlug = errors.New("invalid board slug")
	// ErrUsedBoardSlug is returned when a new slug is already used by
	// another board of the project.
	ErrUsedBoardSlug = errors.New("board slug already used in this project")
	// ErrInvalidBoardMilestone is returned when a board's `Milestones`
	// names an id that is not a milestone of the board's project.
	ErrInvalidBoardMilestone = errors.New("board milestones contain an id that is not a milestone of this project")
)

const (
	// MaxBoardNameLength is the application-level limit for a board name.
	MaxBoardNameLength = 128
	// MaxBoardSlugLength is the limit for a board slug, shared by every
	// slug (see [slugs.MaxLength]).
	MaxBoardSlugLength = slugs.MaxLength
	// defaultBoardSlug is the slug base of a board whose name yields no
	// slug characters (e.g. only emoji).
	defaultBoardSlug = "board"
)

// Board is a custom kanban board of a project: a saved view over its
// tasks. It does not own tasks nor change their order (see
// [Instance.MoveTask]).
//
// `Slug` is a URL-friendly identifier unique among the project's boards:
// generated from the name on creation, editable afterwards.
// `Owner` is the user who created it; it is invalid once the owner left
// the project or was deleted, and the board is then managed by admins.
// `Statuses` are the active status columns in display order, empty
// meaning every status of the project; the implicit todo column (tasks
// with no status) comes first, and is shown only when `IncludeTodo`. `Assignees` restricts the board to tasks assigned
// to one of these users, empty meaning no filter; `Milestones` to tasks
// of one of these milestones, empty meaning no filter (ignored while the
// project has milestones disabled). `Sprints` restricts it to tasks of
// these sprints and `CurrentSprint` to tasks of the current sprint
// (followed as sprints get closed); both are ignored while sprints are
// disabled. `Labels` restricts it to tasks matching a label filter of
// the project's categories, nil meaning no filter. Archived and
// completed tasks are hidden unless `IncludeArchived` /
// `IncludeCompleted` are set.
type Board struct {
	ID               types.IDV7
	Project          types.IDV7
	Owner            types.NullIDV7
	Name             string
	Slug             string
	Shared           bool
	Statuses         []types.IDV7
	Assignees        []types.IDV7
	Milestones       []types.IDV7
	Sprints          []int32
	CurrentSprint    bool
	Labels           *labels.Filter
	IncludeArchived  bool
	IncludeCompleted bool
	IncludeTodo      bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// CreateBoardParams carries the fields of a new board. `Owner` is the
// creating user. Who may set `Shared` is decided by the caller.
type CreateBoardParams struct {
	Project          types.IDV7
	Owner            types.IDV7
	Name             string
	Shared           bool
	Statuses         []types.IDV7
	Assignees        []types.IDV7
	Milestones       []types.IDV7
	Sprints          []int32
	CurrentSprint    bool
	Labels           *labels.Filter
	IncludeArchived  bool
	IncludeCompleted bool
	IncludeTodo      bool
}

// UpdateBoardParams is a partial update: a nil field means "no change".
// For `Statuses` and `Assignees`, a pointer to an empty slice clears
// the list; a set `Labels` with a nil value clears the label filter.
type UpdateBoardParams struct {
	Name             *string
	Slug             *string
	Shared           *bool
	Statuses         *[]types.IDV7
	Assignees        *[]types.IDV7
	Milestones       *[]types.IDV7
	Sprints          *[]int32
	CurrentSprint    *bool
	Labels           types.Patch[labels.Filter]
	IncludeArchived  *bool
	IncludeCompleted *bool
	IncludeTodo      *bool
}

// ListBoardsParams selects the boards of `Project` visible in
// `Viewer`'s list: their own plus the shared ones.
type ListBoardsParams struct {
	Project types.IDV7
	Viewer  types.IDV7
	Limit   int32
	Offset  int32
}

// CreateBoard validates and inserts a board. Statuses must belong to
// the project and assignees must be project members; duplicates are
// dropped, keeping the first occurrence. The slug is generated from the
// name, with a -2, -3, ... suffix when it is already used in the project.
func (i *Instance) CreateBoard(ctx context.Context, params CreateBoardParams, tx ...pgx.Tx) (Board, error) {
	if err := validateBoardName(params.Name); err != nil {
		return Board{}, err
	}
	statuses := nonNilIDs(dedupeIDs(params.Statuses))
	assignees := nonNilIDs(dedupeIDs(params.Assignees))
	milestones := nonNilIDs(dedupeIDs(params.Milestones))
	sprints := dedupeSprints(params.Sprints)
	boardFilter, err := marshalLabels(params.Labels)
	if err != nil {
		return Board{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Board{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if err = i.validateBoardStatuses(ctx, q, params.Project, statuses); err != nil {
		return Board{}, err
	}
	if err = i.validateBoardAssignees(ctx, q, params.Project, assignees); err != nil {
		return Board{}, err
	}
	if err = i.validateBoardMilestones(ctx, q, params.Project, milestones, tx...); err != nil {
		return Board{}, err
	}
	if err = i.validateBoardSprints(ctx, params.Project, sprints, params.CurrentSprint, tx...); err != nil {
		return Board{}, err
	}
	// The project lock serializes slug picks, so two boards created at
	// once can't take the same free slug.
	if err = i.lockProjectTasks(ctx, q, params.Project); err != nil {
		return Board{}, err
	}
	boardSlug, err := i.freeBoardSlug(ctx, q, params.Project, params.Name)
	if err != nil {
		return Board{}, err
	}

	row, err := q.InsertProjectBoard(ctx, &repository.InsertProjectBoardParams{
		Slug:             boardSlug,
		Project:          params.Project,
		Owner:            params.Owner,
		Name:             params.Name,
		Shared:           params.Shared,
		Statuses:         statuses,
		Assignees:        assignees,
		Milestones:       milestones,
		Sprints:          sprints,
		CurrentSprint:    params.CurrentSprint,
		Labels:           boardFilter,
		IncludeArchived:  params.IncludeArchived,
		IncludeCompleted: params.IncludeCompleted,
		IncludeTodo:      params.IncludeTodo,
	})
	if db.IsUniqueViolation(err) {
		return Board{}, ErrUsedBoardSlug
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to insert project board")
		return Board{}, db.Error(err)
	}
	b := boardFromDB(row)
	if err = i.publishBoardEvent(ctx, tx[0], b, false, EventBoardCreated); err != nil {
		return Board{}, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Board{}, err
	}
	return b, nil
}

// GetBoard retrieves a board by id. Cross-project access must be
// enforced by the caller (compare `Board.Project` against the request).
func (i *Instance) GetBoard(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (Board, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectBoardByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Board{}, ErrNoSuchBoard
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get project board")
		return Board{}, db.Error(err)
	}
	return boardFromDB(row), nil
}

// GetBoardBySlug retrieves a board of `project` by its slug. Returns
// [ErrNoSuchBoard] when no board of the project has it.
func (i *Instance) GetBoardBySlug(ctx context.Context, project types.IDV7, slug string, tx ...pgx.Tx) (Board, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectBoardBySlug(ctx, &repository.SelectProjectBoardBySlugParams{Project: project, Slug: slug})
	if db.IsErrNotFound(err) {
		return Board{}, ErrNoSuchBoard
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get project board by slug")
		return Board{}, db.Error(err)
	}
	return boardFromDB(row), nil
}

// ListBoards returns the boards of a project visible in the viewer's
// list (their own plus shared ones), sorted by name, and the total
// count for pagination.
func (i *Instance) ListBoards(ctx context.Context, params ListBoardsParams, tx ...pgx.Tx) ([]Board, int64, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectBoards(ctx, &repository.SelectProjectBoardsParams{
			Project: params.Project,
			Viewer:  params.Viewer,
			Lim:     params.Limit,
			Off:     params.Offset,
		})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list project boards")
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectProjectBoardsRow) Board {
		return Board{
			ID:               r.ID,
			Project:          r.Project,
			Owner:            r.Owner,
			Name:             r.Name,
			Slug:             r.Slug,
			Shared:           r.Shared,
			Statuses:         r.Statuses,
			Assignees:        r.Assignees,
			Milestones:       r.Milestones,
			Sprints:          r.Sprints,
			CurrentSprint:    r.CurrentSprint,
			Labels:           storedLabels(r.Labels),
			IncludeArchived:  r.IncludeArchived,
			IncludeCompleted: r.IncludeCompleted,
			IncludeTodo:      r.IncludeTodo,
			CreatedAt:        r.CreatedAt,
			UpdatedAt:        r.UpdatedAt,
		}
	}), total, nil
}

// UpdateBoard partially updates a board, with the same validation as
// [Instance.CreateBoard] on the supplied fields. Who may change what is
// decided by the caller.
func (i *Instance) UpdateBoard(
	ctx context.Context,
	id types.IDV7,
	params UpdateBoardParams,
	tx ...pgx.Tx,
) (Board, error) {
	if err := validateBoardUpdate(params); err != nil {
		return Board{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Board{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	current, err := q.SelectProjectBoardByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Board{}, ErrNoSuchBoard
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load project board before update")
		return Board{}, db.Error(err)
	}

	if params.Slug != nil {
		// Same lock as CreateBoard, so a new slug can't race a slug pick.
		if err = i.lockProjectTasks(ctx, q, current.Project); err != nil {
			return Board{}, err
		}
	}
	dbParams, err := i.buildUpdateBoardParams(ctx, q, current.Project, id, params)
	if err != nil {
		return Board{}, err
	}
	row, err := q.UpdateProjectBoard(ctx, dbParams)
	if db.IsErrNotFound(err) {
		return Board{}, ErrNoSuchBoard
	}
	if db.IsUniqueViolation(err) {
		return Board{}, ErrUsedBoardSlug
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to update project board")
		return Board{}, db.Error(err)
	}
	b := boardFromDB(row)
	if err = i.publishBoardEvent(ctx, tx[0], b, current.Shared, EventBoardUpdated); err != nil {
		return Board{}, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Board{}, err
	}
	return b, nil
}

// DeleteBoard deletes a board. Who may delete is decided by the caller.
func (i *Instance) DeleteBoard(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	current, err := q.SelectProjectBoardByID(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchBoard
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load project board before delete")
		return db.Error(err)
	}
	n, err := q.DeleteProjectBoard(ctx, id)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete project board")
		return db.Error(err)
	}
	if n == 0 {
		return ErrNoSuchBoard
	}
	if err = i.publishBoardEvent(ctx, tx[0], boardFromDB(current), false, EventBoardDeleted); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// publishBoardEvent publishes a live board event: to the project's
// audience for a shared board (or one that just stopped being shared),
// to its owner alone otherwise.
func (i *Instance) publishBoardEvent(ctx context.Context, tx pgx.Tx, b Board, wasShared bool, eventType string) error {
	data := eventData{ID: new(b.ID)}
	if b.Shared || wasShared || !b.Owner.Valid {
		return i.publishEvent(ctx, tx, b.Project, eventType, data)
	}
	return i.publishEvent(ctx, tx, b.Project, eventType, data, b.Owner.IDV7)
}

// buildUpdateBoardParams validates the supplied fields of a board
// update and maps them onto the sqlc arguments.
func (i *Instance) buildUpdateBoardParams(
	ctx context.Context,
	q repository.TXQuerier,
	project, id types.IDV7,
	params UpdateBoardParams,
) (*repository.UpdateProjectBoardParams, error) {
	out := &repository.UpdateProjectBoardParams{
		ID:               id,
		Shared:           db.FromBoolPTR(params.Shared),
		IncludeArchived:  db.FromBoolPTR(params.IncludeArchived),
		IncludeCompleted: db.FromBoolPTR(params.IncludeCompleted),
		IncludeTodo:      db.FromBoolPTR(params.IncludeTodo),
	}
	if params.Name != nil {
		out.Name = db.FromString(*params.Name)
	}
	if params.Slug != nil {
		out.Slug = db.FromString(*params.Slug)
	}
	if params.Statuses != nil {
		out.Statuses = nonNilIDs(dedupeIDs(*params.Statuses))
		if err := i.validateBoardStatuses(ctx, q, project, out.Statuses); err != nil {
			return nil, err
		}
	}
	if params.Assignees != nil {
		out.Assignees = nonNilIDs(dedupeIDs(*params.Assignees))
		if err := i.validateBoardAssignees(ctx, q, project, out.Assignees); err != nil {
			return nil, err
		}
	}
	if params.Milestones != nil {
		out.Milestones = nonNilIDs(dedupeIDs(*params.Milestones))
		if err := i.validateBoardMilestones(ctx, q, project, out.Milestones); err != nil {
			return nil, err
		}
	}
	if params.Sprints != nil || params.CurrentSprint != nil {
		if err := i.validateBoardSprintsUpdate(ctx, project, params, out); err != nil {
			return nil, err
		}
	}
	if params.Labels.Set {
		raw, err := marshalLabels(params.Labels.Value)
		if err != nil {
			return nil, err
		}
		out.SetLabels, out.Labels = true, raw
	}
	return out, nil
}

// validateBoardStatuses checks that every id is a status of `project`.
func (i *Instance) validateBoardStatuses(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	statuses []types.IDV7,
) error {
	if len(statuses) == 0 {
		return nil
	}
	rows, err := q.SelectTaskStatuses(ctx, project)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list project task statuses for board validation")
		return db.Error(err)
	}
	known := make(map[types.IDV7]struct{}, len(rows))
	for _, r := range rows {
		known[r.ID] = struct{}{}
	}
	for _, id := range statuses {
		if _, ok := known[id]; !ok {
			return ErrInvalidBoardStatus
		}
	}
	return nil
}

// validateBoardAssignees checks that every user is a member of
// `project`. `assignees` must already be deduplicated.
func (i *Instance) validateBoardAssignees(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	assignees []types.IDV7,
) error {
	if len(assignees) == 0 {
		return nil
	}
	n, err := q.CountProjectMembersAmong(ctx, &repository.CountProjectMembersAmongParams{
		Project: project,
		Users:   assignees,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count project members for board validation")
		return db.Error(err)
	}
	if n != int64(len(assignees)) {
		return ErrInvalidBoardAssignee
	}
	return nil
}

// validateBoardMilestones checks that every id is a milestone of
// `project`, and that the project has milestones enabled when the list
// is not empty. `milestones` must already be deduplicated.
func (i *Instance) validateBoardMilestones(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	milestones []types.IDV7,
	tx ...pgx.Tx,
) error {
	if len(milestones) == 0 {
		return nil
	}
	if err := i.requireMilestonesEnabled(ctx, project, tx...); err != nil {
		return err
	}
	n, err := q.CountProjectMilestonesAmong(ctx, &repository.CountProjectMilestonesAmongParams{
		Project: project,
		Ids:     milestones,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count project milestones for board validation")
		return db.Error(err)
	}
	if n != int64(len(milestones)) {
		return ErrInvalidBoardMilestone
	}
	return nil
}

// releaseMemberBoards runs when `user` leaves `project`: their private
// boards are deleted and their shared boards lose their owner.
func (i *Instance) releaseMemberBoards(ctx context.Context, q repository.TXQuerier, project, user types.IDV7) error {
	if err := q.DeleteMemberPrivateProjectBoards(ctx, &repository.DeleteMemberPrivateProjectBoardsParams{
		Project: project,
		Owner:   user,
	}); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete boards of a leaving member")
		return db.Error(err)
	}
	if err := q.OrphanMemberSharedProjectBoards(ctx, &repository.OrphanMemberSharedProjectBoardsParams{
		Project: project,
		Owner:   user,
	}); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to orphan shared boards of a leaving member")
		return db.Error(err)
	}
	return nil
}

// freeBoardSlug returns the slug of `name` (see [slugs.Base]), or its
// first free "-N" variant among the project's boards.
func (i *Instance) freeBoardSlug(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	name string,
) (string, error) {
	base := slugs.Base(name, defaultBoardSlug)
	taken, err := q.SelectProjectBoardSlugsLike(ctx, &repository.SelectProjectBoardSlugsLikeParams{
		Project: project,
		Base:    base,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list board slugs")
		return "", db.Error(err)
	}
	return slugs.FirstFree(base, taken), nil
}

// validateBoardUpdate checks the fields of an update that need no
// database access.
func validateBoardUpdate(params UpdateBoardParams) error {
	if params.Name != nil {
		if err := validateBoardName(*params.Name); err != nil {
			return err
		}
	}
	if params.Slug != nil && !slugs.Valid(*params.Slug) {
		return ErrInvalidBoardSlug
	}
	return nil
}

func validateBoardName(name string) error {
	if name == "" || len(name) > MaxBoardNameLength {
		return ErrInvalidBoardName
	}
	return nil
}

// nonNilIDs returns `ids`, or an empty slice when it is nil, so the
// value is stored as an empty array rather than NULL.
func nonNilIDs(ids []types.IDV7) []types.IDV7 {
	if ids == nil {
		return []types.IDV7{}
	}
	return ids
}

func boardFromDB(r *repository.ProjectsBoard) Board {
	return Board{
		ID:               r.ID,
		Project:          r.Project,
		Owner:            r.Owner,
		Name:             r.Name,
		Slug:             r.Slug,
		Shared:           r.Shared,
		Statuses:         r.Statuses,
		Assignees:        r.Assignees,
		Milestones:       r.Milestones,
		Sprints:          r.Sprints,
		CurrentSprint:    r.CurrentSprint,
		Labels:           storedLabels(r.Labels),
		IncludeArchived:  r.IncludeArchived,
		IncludeCompleted: r.IncludeCompleted,
		IncludeTodo:      r.IncludeTodo,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

// validateBoardSprintsUpdate checks the sprint filter of a board update
// (only the supplied fields) and stores the new values in `out`.
func (i *Instance) validateBoardSprintsUpdate(
	ctx context.Context,
	project types.IDV7,
	params UpdateBoardParams,
	out *repository.UpdateProjectBoardParams,
) error {
	var sprints []int32
	if params.Sprints != nil {
		sprints = dedupeSprints(*params.Sprints)
		out.Sprints = sprints
	}
	current := false
	if params.CurrentSprint != nil {
		current = *params.CurrentSprint
		out.CurrentSprint = db.FromBool(current)
	}
	return i.validateBoardSprints(ctx, project, sprints, current)
}

// dedupeSprints removes duplicate sprint numbers, keeping the first
// occurrence, and never returns nil (stored as an empty array).
func dedupeSprints(sprints []int32) []int32 {
	seen := make(map[int32]struct{}, len(sprints))
	out := make([]int32, 0, len(sprints))
	for _, n := range sprints {
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	return out
}

// storedLabels is a board's stored label filter; nil for none, or for one
// that cannot be read (it is written by this package only).
func storedLabels(raw []byte) *labels.Filter {
	f, err := boardLabels(raw)
	if err != nil {
		return nil
	}
	return f
}
