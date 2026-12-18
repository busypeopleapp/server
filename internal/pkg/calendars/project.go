package calendars

import (
	"context"
	"errors"
	"slices"
	"time"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// ProjectItemKind is what a project calendar item comes from.
type ProjectItemKind string

const (
	// ProjectItemMilestone is a milestone's due date.
	ProjectItemMilestone ProjectItemKind = "milestone"
	// ProjectItemSprint is a sprint, all-day from its first to its last
	// day.
	ProjectItemSprint ProjectItemKind = "sprint"
	// ProjectItemTask is a task's due date.
	ProjectItemTask ProjectItemKind = "task"
)

// projectTasksPage is how many tasks a project calendar reads at once.
const projectTasksPage = 500

// ProjectItem is an item of a project calendar, built from the project:
// read-only, it changes with the project.
type ProjectItem struct {
	Kind ProjectItemKind
	// ID is the milestone's or the task's; nil for a sprint.
	ID *types.IDV7
	// Number is the task's or the sprint's number.
	Number int64
	Title  string
	Start  time.Time
	// End is the start for a due date; the day after its last for a
	// sprint (all-day).
	End    time.Time
	AllDay bool
	// Done tells a milestone or task is completed, a sprint closed.
	Done bool
}

// ProjectEvents returns the items of a project's calendar in [from, to),
// by start: its milestones' and tasks' due dates and its sprints, those it
// has enabled. Any member of the workspace reads a public project's; its
// members and the workspace admins a private one's.
func (i *Instance) ProjectEvents(
	ctx context.Context,
	workspace, project types.IDV7,
	from, to time.Time,
	actor Actor,
) ([]ProjectItem, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return nil, err
	}
	if err := checkRange(from, to); err != nil {
		return nil, err
	}
	p, err := i.readableProject(ctx, workspace, project, actor)
	if err != nil {
		return nil, err
	}
	return i.projectItems(ctx, p, from, to)
}

// projectItems are the items of a project's calendar in [from, to), by
// start, at most [MaxOccurrences].
func (i *Instance) projectItems(ctx context.Context, p projects.Project, from, to time.Time) ([]ProjectItem, error) {
	project := p.ID()
	var items []ProjectItem
	if p.MilestonesEnabled() {
		milestones, listErr := i.projects.ListMilestones(ctx, project)
		if listErr != nil {
			return nil, listErr
		}
		for _, m := range milestones {
			if m.DueDate != nil && overlaps(*m.DueDate, *m.DueDate, false, from, to) {
				items = append(items, ProjectItem{
					Kind: ProjectItemMilestone, ID: new(m.ID), Title: m.Name, Start: *m.DueDate, End: *m.DueDate,
					Done: m.CompletedAt != nil,
				})
			}
		}
	}
	items = append(items, sprintItems(p.Sprints(), from, to)...)
	tasks, err := i.projectTasks(ctx, project, from, to)
	if err != nil {
		return nil, err
	}
	items = append(items, tasks...)
	slices.SortStableFunc(items, func(a, b ProjectItem) int { return a.Start.Compare(b.Start) })
	if len(items) > MaxOccurrences {
		items = items[:MaxOccurrences]
	}
	return items, nil
}

// readableProject loads a project of the workspace the actor may read.
func (i *Instance) readableProject(
	ctx context.Context,
	workspace, project types.IDV7,
	actor Actor,
) (projects.Project, error) {
	p, err := i.projects.Get(ctx, project)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return nil, ErrNoSuchProject
	}
	if err != nil {
		return nil, err
	}
	if p.Workspace() != workspace {
		return nil, ErrNoSuchProject
	}
	if p.Private() && !actor.WorkspaceAdmin {
		member, memberErr := p.IsMember(ctx, actor.User)
		if memberErr != nil {
			return nil, memberErr
		}
		if !member {
			return nil, ErrNoSuchProject
		}
	}
	return p, nil
}

// projectTasks are the due dates of a project's tasks in [from, to),
// archived ones left out, at most [MaxOccurrences].
func (i *Instance) projectTasks(ctx context.Context, project types.IDV7, from, to time.Time) ([]ProjectItem, error) {
	var items []ProjectItem
	before := to.Add(-time.Nanosecond)
	for offset := int32(0); len(items) < MaxOccurrences; offset += projectTasksPage {
		tasks, _, err := i.projects.ListTasks(ctx, projects.ListTasksParams{
			Project: project, DueAfter: &from, DueBefore: &before, Limit: projectTasksPage, Offset: offset,
		})
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			if t.DueDate == nil || t.ArchivedAt != nil {
				continue
			}
			items = append(items, ProjectItem{
				Kind: ProjectItemTask, ID: new(t.ID), Number: t.Number, Title: t.Name, Start: *t.DueDate,
				End: *t.DueDate, Done: t.CompletedAt != nil,
			})
		}
		if len(tasks) < projectTasksPage {
			break
		}
	}
	return items, nil
}

// sprintItems are the sprints of a project overlapping [from, to), as
// all-day items.
func sprintItems(s projects.SprintSettings, from, to time.Time) []ProjectItem {
	if !s.Enabled || s.BeginDate == nil || s.LengthDays == nil || *s.LengthDays < 1 {
		return nil
	}
	length := time.Duration(*s.LengthDays) * 24 * time.Hour
	first := int32(1)
	if since := from.Add(-allDaySlack).Sub(*s.BeginDate); since > 0 {
		first = int32(since/length) + 1
	}
	var items []ProjectItem
	for n := first; ; n++ {
		sprint := s.Sprint(n)
		end := sprint.EndDate.AddDate(0, 0, 1)
		if !overlaps(sprint.StartDate, end, true, from, to) {
			if sprint.StartDate.After(to) {
				break
			}
			continue
		}
		items = append(items, ProjectItem{
			Kind: ProjectItemSprint, Number: int64(n), Start: sprint.StartDate, End: end, AllDay: true,
			Done: sprint.Closed,
		})
	}
	return items
}
