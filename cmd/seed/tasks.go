package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Per-task probabilities. Pulled out as named constants so the
// distribution can be tweaked in one place and the call sites read
// without magic numbers.
const (
	probSubTask   = 0.10 // sub-task of a sibling already inserted in the same project
	probAssignee  = 0.40 // assignee picked from project members
	probCreatedBy = 0.80 // creator picked from project members
	probStatus    = 0.30 // status picked from the project's task statuses
	probDueDate   = 0.35 // random due_date in [-30d, +120d]
	probCompleted = 0.10 // completed_at within the last 30 days
	probArchived  = 0.05 // archived_at within the last 30 days
)

// seedTasks inserts `count` tasks distributed round-robin across every
// project in the database. Each task receives randomized optional
// fields drawn from the project's members and statuses:
//
//   - ~10% become sub-tasks of an already-inserted sibling
//   - ~40% are assigned (assignee from project members)
//   - ~80% have a creator (created_by from project members)
//   - ~30% have a status (from the project's task_statuses)
//   - ~35% have a due_date in [-30 days, +120 days] from now
//   - ~70% have a 1–3 sentence description
//   - ~10% are completed (completed_at in [-30 days, now])
//   - ~5%  are archived  (archived_at  in [-30 days, now])
//
// Projects with no members still receive tasks — assignee / created_by
// fall back to NULL in that case. Projects with no statuses always get
// status=NULL.
//
// completed_at / archived_at aren't fields on InsertTaskParams, so the
// "done" flips run as raw UPDATEs after the row lands.
func (s *seeder) seedTasks(ctx context.Context, count int) error {
	projectIDs, err := s.loadProjectIDs(ctx)
	if err != nil {
		return err
	}
	if len(projectIDs) == 0 {
		return errors.New("no projects found; seed projects first (-t projects)")
	}

	// Per-project member + status caches keep the inner loop free of
	// queries. Projects with zero members still appear in the maps as
	// empty slices, which produces NULL assignee / created_by.
	membersByProject := make(map[types.IDV7][]types.IDV7, len(projectIDs))
	statusesByProject := make(map[types.IDV7][]types.IDV7, len(projectIDs))
	for _, pid := range projectIDs {
		members, errMembers := s.loadProjectMemberIDs(ctx, pid)
		if errMembers != nil {
			return errMembers
		}
		membersByProject[pid] = members

		statuses, errStatuses := s.loadProjectStatusIDs(ctx, pid)
		if errStatuses != nil {
			return errStatuses
		}
		statusesByProject[pid] = statuses
	}

	// Top-level task ids per project, populated as we go so sub-tasks
	// can attach to a sibling. Empty until the project sees its first
	// task, which means the first task in every project is always
	// top-level — fine, the 10% probability still bites from task #2.
	topLevelByProject := make(map[types.IDV7][]types.IDV7, len(projectIDs))

	gofakeit.ShuffleAnySlice(projectIDs)

	repo := s.db.Write().GetRepository()
	s.logger.Info("seeding tasks",
		zap.Int("count", count),
		zap.Int("projects", len(projectIDs)),
	)

	for i := range count {
		pid := projectIDs[i%len(projectIDs)]
		taskID, isSubTask, errInsert := s.insertSeedTask(ctx, repo, pid, i,
			membersByProject[pid], statusesByProject[pid], topLevelByProject[pid])
		if errInsert != nil {
			return fmt.Errorf("failed to insert task %d: %w", i, errInsert)
		}
		// Track only top-level tasks — the app contract is single-
		// level nesting, so a future sub-task must attach to a
		// top-level sibling, never to another sub-task.
		if !isSubTask {
			topLevelByProject[pid] = append(topLevelByProject[pid], taskID)
		}

		if errMark := s.maybeMarkDone(ctx, taskID); errMark != nil {
			return fmt.Errorf("failed to mark task %d as done: %w", i, errMark)
		}

		if (i+1)%500 == 0 {
			s.logger.Info("progress", zap.Int("seeded", i+1), zap.Int("total", count))
		}
	}

	s.logger.Info("tasks seeded", zap.Int("count", count))
	return nil
}

// insertSeedTask builds the InsertTaskParams from the randomized
// probabilities and persists the row. Returns (taskID, isSubTask): the
// caller uses `isSubTask` to decide whether the new row may serve as a
// parent for future sub-tasks — only top-level tasks should, since the
// app contract is single-level nesting.
func (s *seeder) insertSeedTask(
	ctx context.Context,
	repo repository.Querier,
	project types.IDV7,
	idx int,
	members, statuses, topLevel []types.IDV7,
) (types.IDV7, bool, error) {
	// Tasks carry their workspace and a number claimed in it, like the
	// app numbers them.
	var workspace types.IDV7
	if err := s.db.Read().GetConn().QueryRow(ctx, `SELECT workspace FROM projects WHERE id = $1`, project).
		Scan(&workspace); err != nil {
		return types.IDV7{}, false, fmt.Errorf("failed to load the project workspace: %w", err)
	}
	number, err := repo.ClaimTaskNumber(ctx, workspace)
	if err != nil {
		return types.IDV7{}, false, fmt.Errorf("failed to claim a task number: %w", err)
	}
	params := &repository.InsertTaskParams{
		Project:   project,
		Name:      fmt.Sprintf("%s %s %d", gofakeit.AdjectiveDescriptive(), gofakeit.Noun(), idx),
		Workspace: workspace,
		Number:    number,
	}

	isSubTask := false
	if len(topLevel) > 0 && gofakeit.Float32Range(0, 1) < probSubTask {
		parent := pickOne(topLevel)
		params.ParentTask = types.NewNullIDV7FromIDV7(&parent)
		isSubTask = true
	}
	if len(members) > 0 && gofakeit.Float32Range(0, 1) < probAssignee {
		a := pickOne(members)
		params.Assignee = types.NewNullIDV7FromIDV7(&a)
	}
	if len(members) > 0 && gofakeit.Float32Range(0, 1) < probCreatedBy {
		c := pickOne(members)
		params.CreatedBy = types.NewNullIDV7FromIDV7(&c)
	}
	if len(statuses) > 0 && gofakeit.Float32Range(0, 1) < probStatus {
		st := pickOne(statuses)
		params.Status = types.NewNullIDV7FromIDV7(&st)
	}
	if gofakeit.Float32Range(0, 1) < probDueDate {
		offset := time.Duration(gofakeit.IntRange(-30*24, 120*24)) * time.Hour
		params.DueDate = db.FromTime(time.Now().UTC().Add(offset))
	}
	// Every task has a description document, as the server creates
	// one with each task; seeded ones are empty (no version).
	description, err := repo.InsertDocument(ctx, &repository.InsertDocumentParams{
		Workspace: workspace,
		Profile:   repository.DocumentProfileTaskDescription,
		Name:      string(repository.DocumentProfileTaskDescription),
		Project:   types.NewNullIDV7FromIDV7(&project),
		CreatedBy: params.CreatedBy,
	})
	if err != nil {
		return types.IDV7{}, false, fmt.Errorf("failed to insert description: %w", err)
	}
	params.DescriptionDocument = types.NewNullIDV7FromIDV7(&description.ID)

	row, err := repo.InsertTask(ctx, params)
	if err != nil {
		return types.IDV7{}, false, err
	}
	return row.ID, isSubTask, nil
}

// maybeMarkDone flips completed_at and/or archived_at on a freshly-
// inserted task according to the configured probabilities. Both flags
// are independent — a task can end up both completed AND archived,
// which mirrors how the app exposes them as two orthogonal state bits.
//
// The timestamps are written via raw UPDATE because InsertTaskParams
// doesn't carry them; this keeps the sqlc surface focused on the
// real domain mutations (PutTaskCompleted / PutTaskArchived).
func (s *seeder) maybeMarkDone(ctx context.Context, taskID types.IDV7) error {
	if gofakeit.Float32Range(0, 1) < probCompleted {
		ts := randomRecentPast()
		if _, err := s.db.Write().GetConn().Exec(ctx,
			`UPDATE tasks SET completed_at = $1 WHERE id = $2`, ts, taskID,
		); err != nil {
			return fmt.Errorf("UPDATE completed_at: %w", err)
		}
	}
	if gofakeit.Float32Range(0, 1) < probArchived {
		ts := randomRecentPast()
		if _, err := s.db.Write().GetConn().Exec(ctx,
			`UPDATE tasks SET archived_at = $1 WHERE id = $2`, ts, taskID,
		); err != nil {
			return fmt.Errorf("UPDATE archived_at: %w", err)
		}
	}
	return nil
}

// loadProjectIDs returns every project id in the database, across all
// workspaces. Order is arbitrary; the caller shuffles.
func (s *seeder) loadProjectIDs(ctx context.Context) ([]types.IDV7, error) {
	return s.scanIDs(ctx, `SELECT id FROM projects`)
}

// loadProjectMemberIDs returns the user ids that are members of the
// project. Used to pick a plausible assignee / created_by for seeded
// tasks. Returns an empty slice (not nil) when the project has no
// members so the caller can rely on `len()`.
func (s *seeder) loadProjectMemberIDs(ctx context.Context, project types.IDV7) ([]types.IDV7, error) {
	return s.scanIDs(ctx,
		`SELECT "user" FROM users_projects WHERE project = $1`, project)
}

// loadProjectStatusIDs returns the task-status ids defined on the
// project. Used to optionally pin a status on a seeded task. Returns
// an empty slice when the project has none.
func (s *seeder) loadProjectStatusIDs(ctx context.Context, project types.IDV7) ([]types.IDV7, error) {
	return s.scanIDs(ctx,
		`SELECT id FROM tasks_statuses WHERE project = $1`, project)
}

// scanIDs runs a single-column id query and collects every row.
// Shared helper so the three loaders above don't re-implement the
// rows/scan dance.
func (s *seeder) scanIDs(ctx context.Context, query string, args ...any) ([]types.IDV7, error) {
	rows, err := s.db.Read().GetConn().Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query %q: %w", query, err)
	}
	defer rows.Close()

	ids := []types.IDV7{}
	for rows.Next() {
		var id types.IDV7
		if err = rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// pickOne returns a uniformly-chosen element. Caller must ensure
// `len(ids) > 0`.
func pickOne(ids []types.IDV7) types.IDV7 {
	return ids[gofakeit.IntRange(0, len(ids)-1)]
}

// randomRecentPast returns a timestamp uniformly in the last 30 days,
// used as completed_at / archived_at for the "done" flip. Hour
// granularity is plenty for visual variety in the UI.
func randomRecentPast() time.Time {
	offset := time.Duration(gofakeit.IntRange(0, 30*24)) * time.Hour
	return time.Now().UTC().Add(-offset)
}
