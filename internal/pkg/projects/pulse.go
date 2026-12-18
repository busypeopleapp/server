package projects

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// PulseProject is a project as Pulse shows it.
type PulseProject struct {
	ID   types.IDV7
	Name string
	Slug string
	// Sprint is its current sprint with its tasks counted; nil while
	// sprints are off.
	Sprint *Sprint
	// OpenTasks are neither completed nor archived, sub-tasks included.
	OpenTasks int64
}

// PulseFigures are the figures of a member's projects, for Pulse.
type PulseFigures struct {
	// OpenTasks and DoneThisWeek are over all their projects not archived.
	OpenTasks    int64
	DoneThisWeek int64
	// Projects are the most recently active first, at most the max asked.
	Projects []PulseProject
}

// Pulse counts a member's projects of a workspace, not archived: their open
// tasks, the tasks completed in [weekStart, weekEnd), and the `max` most
// recently active (their latest activity, else their last change) with
// their current sprint. One query.
func (i *Instance) Pulse(
	ctx context.Context,
	workspace, user types.IDV7,
	weekStart, weekEnd time.Time,
	maxProjects int,
	tx ...pgx.Tx,
) (PulseFigures, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectsPulse(ctx, &repository.SelectProjectsPulseParams{
			Workspace: workspace, Member: user, WeekStart: weekStart, WeekEnd: weekEnd,
		})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read the projects pulse")
		return PulseFigures{}, db.Error(err)
	}
	out := PulseFigures{Projects: make([]PulseProject, 0, min(len(rows), maxProjects))}
	for _, r := range rows {
		out.OpenTasks += r.OpenTasks
		out.DoneThisWeek += r.DoneThisWeek
		if len(out.Projects) == maxProjects {
			continue
		}
		p := PulseProject{ID: r.Project.ID, Name: r.Project.Name, Slug: r.Project.Slug, OpenTasks: r.OpenTasks}
		settings := sprintSettingsFromDB(&r.Project)
		if settings.Enabled && settings.BeginDate != nil && settings.LengthDays != nil {
			sprint := settings.Sprint(settings.Current)
			sprint.TasksCount, sprint.DoneTasksCount = r.SprintTasks, r.SprintDoneTasks
			p.Sprint = &sprint
		}
		out.Projects = append(out.Projects, p)
	}
	return out, nil
}
