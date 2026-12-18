package documents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// A to-do (`taskItem`) can be linked to a task (`attrs.task`): its checked
// state then follows the task, completed or not, whatever the client
// sends. A page is linked to the tasks of its to-dos ([Instance.Links]).
// A save unlinks a to-do whose task was deleted: it stays, as a plain
// to-do; a reader still sees the link, the task reading as deleted.

// WithTaskStates sets the checked state of the linked to-dos of blocks from
// their tasks, completed or not, for a reader. A to-do whose task is gone
// keeps what it stored. The blocks are copied when they change.
func (i *Instance) WithTaskStates(ctx context.Context, workspace types.IDV7, blocks []Block) ([]Block, error) {
	states := i.newTaskStates(workspace, false, nil)
	out := slices.Clone(blocks)
	for idx := range out {
		content, _, err := states.apply(ctx, out[idx].Content)
		if err != nil {
			return nil, err
		}
		out[idx].Content = content
	}
	return out, nil
}

// resolveTodos checks the linked to-dos of a version's blocks: their tasks
// are of the workspace (refused otherwise, as [ErrInvalidBlock]), and their
// checked state follows them; a to-do whose task was deleted is unlinked. Returns the blocks, the tasks, once each, and
// the due dates their date mentions set on their tasks.
func (i *Instance) resolveTodos(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	blocks []NewBlock,
) ([]NewBlock, []types.IDV7, map[types.IDV7]*time.Time, error) {
	states := i.newTaskStates(workspace, true, tx)
	out := slices.Clone(blocks)
	var tasks []types.IDV7
	for idx := range out {
		content, ids, err := states.apply(ctx, out[idx].Content)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("block %d: %w", idx, err)
		}
		out[idx].Content = content
		for _, id := range ids {
			if !slices.Contains(tasks, id) {
				tasks = append(tasks, id)
			}
		}
	}
	return out, tasks, states.dueDates, nil
}

// syncTodoDueDates sets the due dates linked to-dos give their tasks.
func (i *Instance) syncTodoDueDates(
	ctx context.Context,
	tx pgx.Tx,
	dueDates map[types.IDV7]*time.Time,
	actor *types.IDV7,
) error {
	tasks := make([]types.IDV7, 0, len(dueDates))
	for id := range dueDates {
		tasks = append(tasks, id)
	}
	slices.SortFunc(tasks, func(a, b types.IDV7) int { return strings.Compare(a.String(), b.String()) })
	for _, id := range tasks {
		if _, err := i.projects.UpdateTask(ctx, id, projects.UpdateTaskParams{
			DueDate: types.Patch[time.Time]{Set: true, Value: dueDates[id]},
			Actor:   actor,
		}, tx); errors.Is(err, projects.ErrProjectArchived) {
			continue // An archived project's tasks keep their due dates.
		} else if err != nil {
			return fmt.Errorf("failed to set the due date of a to-do's task: %w", err)
		}
	}
	return nil
}

// syncTodoLinks links a page to the tasks of its to-dos, and drops the
// links of to-dos it no longer has. Links made by hand stay.
func (i *Instance) syncTodoLinks(
	ctx context.Context,
	q repository.TXQuerier,
	document types.IDV7,
	tasks []types.IDV7,
	actor *types.IDV7,
) error {
	if err := q.DeleteStaleTodoTaskLinks(ctx, &repository.DeleteStaleTodoTaskLinksParams{
		Document: document, Tasks: tasks,
	}); err != nil {
		i.logger.Warn("failed to drop the links of removed to-dos", zap.Error(err))
		return db.Error(err)
	}
	if len(tasks) == 0 {
		return nil
	}
	if err := q.InsertTodoTaskLinks(ctx, &repository.InsertTodoTaskLinksParams{
		Document: document, Tasks: tasks, CreatedBy: types.NewNullIDV7FromIDV7(actor),
	}); err != nil {
		i.logger.Warn("failed to link a page to the tasks of its to-dos", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// taskStates reads whether tasks are completed, once each.
type taskStates struct {
	i         *Instance
	workspace types.IDV7
	// strict unlinks a to-do whose task is gone and refuses a task of
	// another workspace; a reader keeps the stored state instead.
	strict    bool
	tx        []pgx.Tx
	completed map[types.IDV7]*bool
	due       map[types.IDV7]*time.Time
	projects  map[types.IDV7]types.IDV7
	// gone are the tasks that were deleted (their project too, maybe).
	gone map[types.IDV7]bool
	// dueDates are the due dates linked to-dos set on their tasks, on save.
	dueDates map[types.IDV7]*time.Time
}

func (i *Instance) newTaskStates(workspace types.IDV7, strict bool, tx pgx.Tx) *taskStates {
	s := &taskStates{
		i: i, workspace: workspace, strict: strict,
		completed: map[types.IDV7]*bool{}, due: map[types.IDV7]*time.Time{}, projects: map[types.IDV7]types.IDV7{},
		gone: map[types.IDV7]bool{}, dueDates: map[types.IDV7]*time.Time{},
	}
	if tx != nil {
		s.tx = []pgx.Tx{tx}
	}
	return s
}

// apply sets the checked state of the linked to-dos of a block's content;
// returns the content (rewritten when it changed) and their tasks.
func (s *taskStates) apply(ctx context.Context, content []byte) ([]byte, []types.IDV7, error) {
	if !bytes.Contains(content, []byte(`"`+nodeTaskItem+`"`)) {
		return content, nil, nil
	}
	node, err := decodeNode(content)
	if err != nil {
		return content, nil, nil //nolint:nilerr // Not a node: nothing to set.
	}
	changed := false
	tasks, err := s.walk(ctx, node, &changed)
	if err != nil || !changed {
		return content, tasks, err
	}
	out, err := json.Marshal(node)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to encode a block: %w", err)
	}
	return out, tasks, nil
}

// walk sets the checked state of the linked to-dos of a node and what it
// holds.
func (s *taskStates) walk(ctx context.Context, node map[string]any, changed *bool) ([]types.IDV7, error) {
	var tasks []types.IDV7
	if typ, _ := node["type"].(string); typ == nodeTaskItem {
		id, err := s.item(ctx, node, changed)
		if err != nil {
			return nil, err
		}
		if id != nil {
			tasks = append(tasks, *id)
		}
	}
	children, _ := node["content"].([]any)
	for _, raw := range children {
		child, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		childTasks, err := s.walk(ctx, child, changed)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, childTasks...)
	}
	return tasks, nil
}

// item sets the checked state of a to-do from its task; returns the task,
// nil for a to-do without one (or whose task is gone, which a save
// unlinks).
func (s *taskStates) item(ctx context.Context, node map[string]any, changed *bool) (*types.IDV7, error) {
	attrs, _ := node["attrs"].(map[string]any)
	raw, _ := attrs["task"].(string)
	id, err := types.NewIDV7(raw)
	if err != nil {
		return nil, nil //nolint:nilerr // Not linked to a task.
	}
	completed, err := s.state(ctx, id)
	if err != nil {
		return nil, err
	}
	if completed == nil {
		if s.strict && s.gone[id] {
			delete(attrs, "task")
			*changed = true
		}
		return nil, nil
	}
	if checked, _ := attrs["checked"].(bool); checked != *completed {
		attrs["checked"] = *completed
		*changed = true
	}
	s.syncDueDate(node, id, changed)
	return &id, nil
}

// state returns whether a task of the workspace is completed; nil when it
// is gone (an error when strict).
func (s *taskStates) state(ctx context.Context, id types.IDV7) (*bool, error) {
	if completed, ok := s.completed[id]; ok {
		return completed, nil
	}
	completed, err := s.read(ctx, id)
	if err != nil {
		return nil, err
	}
	s.completed[id] = completed
	if completed == nil && s.strict && !s.gone[id] {
		return nil, fmt.Errorf("%w: task %s is not of the workspace", ErrInvalidBlock, id)
	}
	return completed, nil
}

// read reads whether a task of the workspace is completed; nil when it is
// gone (marked in `gone`) or of another workspace.
func (s *taskStates) read(ctx context.Context, id types.IDV7) (*bool, error) {
	t, err := s.i.projects.GetTask(ctx, id, s.tx...)
	if errors.Is(err, projects.ErrNoSuchTask) {
		s.gone[id] = true
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get task: %w", err)
	}
	workspace, ok := s.projects[t.Project]
	if !ok {
		p, errProject := s.i.projects.Get(ctx, t.Project, s.tx...)
		if errors.Is(errProject, projects.ErrNoSuchProject) {
			s.gone[id] = true
			return nil, nil
		}
		if errProject != nil {
			return nil, fmt.Errorf("failed to get project: %w", errProject)
		}
		workspace = p.Workspace()
		s.projects[t.Project] = workspace
	}
	if workspace != s.workspace {
		return nil, nil
	}
	s.due[id] = t.DueDate
	return new(t.CompletedAt != nil), nil
}

// syncDueDate syncs the first date mention of a linked to-do with its
// task's due date: on save, the mention sets the due date; for a reader,
// the due date sets the mention. A to-do without one leaves the due date.
func (s *taskStates) syncDueDate(node map[string]any, task types.IDV7, changed *bool) {
	mention := firstDateMention(node)
	if mention == nil {
		return
	}
	attrs, _ := mention["attrs"].(map[string]any)
	at, ok := mentionInstant(attrs)
	if !ok {
		return
	}
	due := s.due[task]
	if due != nil && due.Equal(at) {
		return
	}
	if s.strict {
		s.dueDates[task] = &at
		return
	}
	if due == nil {
		return
	}
	setMentionInstant(attrs, *due)
	*changed = true
}

// firstDateMention returns the first date mention of a to-do's own
// content, not of the to-dos it holds.
func firstDateMention(node map[string]any) map[string]any {
	children, _ := node["content"].([]any)
	for _, raw := range children {
		child, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch typ, _ := child["type"].(string); typ {
		case nodeDateMention:
			return child
		case nodeTaskItem:
			continue
		}
		if found := firstDateMention(child); found != nil {
			return found
		}
	}
	return nil
}

// mentionInstant is the instant of a date mention: its date at its time
// in its zone, midnight and UTC when they are not given.
func mentionInstant(attrs map[string]any) (time.Time, bool) {
	raw, _ := attrs["date"].(string)
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return time.Time{}, false
	}
	zone := time.UTC
	if name, _ := attrs["zone"].(string); name != "" {
		if loc, errZone := time.LoadLocation(name); errZone == nil {
			zone = loc
		}
	}
	hour, minute := 0, 0
	if clock, _ := attrs["time"].(string); clock != "" {
		if t, errClock := time.Parse("15:04", clock); errClock == nil {
			hour, minute = t.Hour(), t.Minute()
		}
	}
	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, zone), true
}

// setMentionInstant sets a date mention to an instant, in its zone (UTC
// without one), keeping a time only when it had one.
func setMentionInstant(attrs map[string]any, at time.Time) {
	zone := time.UTC
	if name, _ := attrs["zone"].(string); name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			zone = loc
		}
	}
	local := at.In(zone)
	attrs["date"] = local.Format(time.DateOnly)
	if clock, _ := attrs["time"].(string); clock != "" || local.Hour() != 0 || local.Minute() != 0 {
		attrs["time"] = local.Format("15:04")
	}
}
