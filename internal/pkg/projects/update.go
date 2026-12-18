package projects

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slugs"
	"busypeople.tech/server/pkg/types"
)

// UpdateParams holds the parameters for updating a project.
type UpdateParams struct {
	Name *string
	// Description is the project description to assign. Same nil-vs-
	// empty semantics as `LucideIcon` — nil leaves it alone, empty
	// string is forwarded and stored as "".
	Description *string
	// LucideIcon is the lucide icon name to assign. nil leaves the
	// existing value untouched; an empty string is forwarded as-is and
	// stored as an empty string in the column.
	LucideIcon *string
	// MilestonesEnabled turns milestones on or off; nil leaves it
	// unchanged. Turning them off hides them without deleting anything.
	MilestonesEnabled *bool
	// Sprints changes sprint settings; nil fields are left unchanged.
	// The merged settings are validated. Changing the length or the begin
	// date moves the dates of every sprint, past ones included.
	Sprints SprintSettingsParams
	// Slug is the new project slug (see [slugs.Valid]); nil leaves it
	// unchanged. It must be free among the workspace's projects.
	Slug *string
	// Private toggles the visibility flag — `true` hides the project
	// from non-members, `false` reverts to the default public mode.
	// nil leaves the current value unchanged. The REST layer admits
	// only project/workspace admins on this path so the toggle is
	// implicitly gated.
	Private *bool
	// Admin is the acting admin recorded on the audit log entry.
	// nil records a system-initiated event. The REST layer typically sets this
	// from the authenticated context (`authctx.GetUserID(ctx)`).
	Admin *types.IDV7
}

// Update updates a project, publishes a ProjectUpdated broker message
// and records an admin log entry — all within a single transaction. On
// success, the project cache is invalidated. If the caller passes an
// existing tx, it is reused (the caller owns commit).
func (i *Instance) Update(ctx context.Context, id types.IDV7, params UpdateParams, tx ...pgx.Tx) (Project, error) {
	if params.Slug != nil && !slugs.Valid(*params.Slug) {
		return nil, ErrInvalidSlug
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	ownsTx := ownTx != nil
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	sprintDay, sprintLength, sprintBegin, err := i.mergeSprintSettings(ctx, q, id, params.Sprints)
	if err != nil {
		return nil, err
	}

	if params.Slug != nil {
		// Same workspace lock as Create, so a new slug can't race a slug pick.
		if err = i.lockProjectWorkspace(ctx, q, id); err != nil {
			return nil, err
		}
	}

	updated, err := q.UpdateProject(ctx, &repository.UpdateProjectParams{
		ID:                id,
		Name:              db.FromStringPTR(params.Name),
		Description:       db.FromStringPTR(params.Description),
		LucideIcon:        db.FromStringPTR(params.LucideIcon),
		Private:           db.FromBoolPTR(params.Private),
		Slug:              db.FromStringPTR(params.Slug),
		MilestonesEnabled: db.FromBoolPTR(params.MilestonesEnabled),
		SprintsEnabled:    db.FromBoolPTR(params.Sprints.Enabled),
		SprintStartDay:    sprintDay,
		SprintLengthDays:  sprintLength,
		SprintBeginDate:   sprintBegin,
	})
	if uniqueErr := projectUniqueViolation(err); uniqueErr != nil {
		return nil, uniqueErr
	}
	if err != nil {
		i.logger.Warn("failed to update project", zap.String("id", id.String()), zap.Error(err))
		return nil, fmt.Errorf("failed to update project: %w", err)
	}

	if err = i.publishProjectUpdated(ctx, tx[0], updated.ID, updated.Workspace); err != nil {
		return nil, err
	}

	if err = i.logProjectUpdated(ctx, tx[0], updated.ID, params.Admin); err != nil {
		return nil, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}

	i.cache.Delete(ctx, getProjectIDCacheKey(updated.ID))

	getTx := tx
	if ownsTx {
		getTx = nil
	}
	p, err := i.Get(ctx, id, getTx...)
	if err != nil {
		return nil, fmt.Errorf("failed to get project after update: %w", err)
	}

	return p, nil
}

func (i *Instance) publishProjectUpdated(ctx context.Context, tx pgx.Tx, project, workspace types.IDV7) error {
	if err := i.publishProjectUpdatedMessage(ctx, tx, project, workspace); err != nil {
		return err
	}
	return i.publishFreshEvent(ctx, tx, project, EventProjectUpdated, eventData{})
}

// publishProjectUpdatedMessage publishes ProjectUpdated, for the other
// packages.
func (i *Instance) publishProjectUpdatedMessage(ctx context.Context, tx pgx.Tx, project, workspace types.IDV7) error {
	if _, err := i.broker.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewProjectUpdated(project, workspace),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to publish project updated message: %w", err)
	}
	return nil
}

func (i *Instance) logProjectUpdated(
	ctx context.Context,
	tx pgx.Tx,
	id types.IDV7,
	admin *types.IDV7,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       admin,
		Action:      repository.AdminLogActionUpdate,
		SubjectType: repository.AdminLogSubjectTypeProject,
		SubjectID:   id.String(),
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}

// lockProjectWorkspace locks the workspace owning project `id`; see
// [Instance.lockWorkspaceProjects].
func (i *Instance) lockProjectWorkspace(ctx context.Context, q repository.TXQuerier, id types.IDV7) error {
	row, err := q.SelectProjectByID(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchProject
	}
	if err != nil {
		i.logger.Warn("failed to read project before locking its workspace", zap.Error(err))
		return db.Error(err)
	}
	return i.lockWorkspaceProjects(ctx, q, row.Project.Workspace)
}

// mergeSprintSettings validates the sprint settings of project `id` once
// `params` are applied, and returns the values to write (NULL where a
// setting is left unchanged).
func (i *Instance) mergeSprintSettings(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	params SprintSettingsParams,
) (pgtype.Int2, pgtype.Int4, pgtype.Date, error) {
	if params == (SprintSettingsParams{}) {
		return pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, nil
	}
	row, err := q.SelectProjectByID(ctx, id)
	if db.IsErrNotFound(err) {
		return pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, ErrNoSuchProject
	}
	if err != nil {
		i.logger.Warn("failed to read project sprint settings", zap.Error(err))
		return pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, db.Error(err)
	}
	merged := sprintSettingsFromDB(&row.Project).Merge(params)
	if err = merged.Validate(); err != nil {
		return pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, err
	}
	changes := SprintSettings{StartDay: params.StartDay, LengthDays: params.LengthDays}
	if params.BeginDate != nil {
		changes.BeginDate = merged.BeginDate
	}
	day, length, begin := sprintSettingsToDB(changes)
	return day, length, begin, nil
}
