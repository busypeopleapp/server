package projects

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// NotificationTaskAssigned is the kind of the notification of tasks
// assigned to a member by someone else, one for all the tasks of a bulk
// change. Its data is {"project", "tasks"}, the tasks by id.
const NotificationTaskAssigned = "task.assigned"

// taskAssignedData is the data of a [NotificationTaskAssigned].
type taskAssignedData struct {
	Project types.IDV7   `json:"project"`
	Tasks   []types.IDV7 `json:"tasks"`
}

// DescribeTaskAssigned reads an assignment notification in an email. The
// tasks deleted, done, archived or assigned to someone else since are left
// out, and the whole line when none remains.
func (i *Instance) DescribeTaskAssigned(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data taskAssignedData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	tasks, err := repository.New(tx).SelectTasksStillAssigned(ctx, &repository.SelectTasksStillAssignedParams{
		Ids: data.Tasks, UserID: n.User,
	})
	if err != nil {
		i.logger.Warn("failed to read the tasks of an assignment", zap.Error(err))
		return notifications.EmailLine{}, false
	}
	line := notifications.EmailLine{Kind: mailing.ItemTask, Place: l.Get("Projects")}
	switch len(tasks) {
	case 0:
		return notifications.EmailLine{}, false
	case 1:
		t := tasks[0]
		line.Subject = t.Name
		line.Text = l.Get("#%d %s was assigned to you", t.Number, t.Name)
		if actor != "" {
			line.Text = l.Get("%s assigned you #%d %s", actor, t.Number, t.Name)
		}
		return line, true
	}
	p, err := i.Get(ctx, data.Project, tx)
	if err != nil {
		return notifications.EmailLine{}, false
	}
	line.Subject = p.Name()
	line.Text = l.Get("%d tasks were assigned to you in %s", len(tasks), p.Name())
	if actor != "" {
		line.Text = l.Get("%s assigned you %d tasks in %s", actor, len(tasks), p.Name())
	}
	return line, true
}

// lockAssignees locks tasks about to be assigned and returns who each is
// assigned to until then; nil when the change assigns them to no one.
func (i *Instance) lockAssignees(
	ctx context.Context,
	q repository.TXQuerier,
	assignee types.Patch[types.IDV7],
	tasks ...types.IDV7,
) (map[types.IDV7]types.NullIDV7, error) {
	if assignee.Value == nil {
		return nil, nil
	}
	rows, err := q.SelectTasksAssigneesForUpdate(ctx, tasks)
	if err != nil {
		i.logger.Warn("failed to read the assignees of tasks", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make(map[types.IDV7]types.NullIDV7, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Assignee
	}
	return out, nil
}

// notifyAssigned notifies the member `tasks`, all of one project, were
// just assigned to, once for all of them, unless they did it themselves.
// Only the members of the project and the workspace admins are notified: an
// assignee is not checked to be one. Nothing without an assignee or tasks.
func (i *Instance) notifyAssigned(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	assignee, actor *types.IDV7,
	tasks ...Task,
) error {
	if assignee == nil || len(tasks) == 0 || (actor != nil && *actor == *assignee) {
		return nil
	}
	project := tasks[0].Project
	audience, err := repository.New(tx).SelectTaskAudienceAmong(ctx, &repository.SelectTaskAudienceAmongParams{
		Project: project, Users: []types.IDV7{*assignee},
	})
	if err != nil {
		i.logger.Warn("failed to read who an assignment may notify", zap.Error(err))
		return db.Error(err)
	}
	if len(audience) == 0 {
		return nil
	}
	data, err := json.Marshal(taskAssignedData{
		Project: project, Tasks: slicesteroid.Map(tasks, func(t Task) types.IDV7 { return t.ID }),
	})
	if err != nil {
		return fmt.Errorf("failed to encode an assignment: %w", err)
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: workspace, Users: audience, Kind: NotificationTaskAssigned, Data: data, Actor: actor,
	}); err != nil {
		return fmt.Errorf("failed to notify an assignment: %w", err)
	}
	return nil
}

// newlyAssigned returns the tasks a change assigns to `assignee` that were
// not already, from who they were assigned to `before` it
// ([Instance.lockAssignees]).
func newlyAssigned(before map[types.IDV7]types.NullIDV7, assignee *types.IDV7, tasks ...Task) []Task {
	var out []Task
	for _, t := range tasks {
		if was, ok := before[t.ID]; ok && !sameNullID(was, types.NewNullIDV7FromIDV7(assignee)) {
			out = append(out, t)
		}
	}
	return out
}
