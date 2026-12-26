package chats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// ErrNoSuchTask is returned for a task that does not exist in the
// workspace, or that the actor cannot see.
var ErrNoSuchTask = errors.New("no such task")

// SubjectTask is the subject type of task topics.
const SubjectTask = "task"

// System message events of topics.
const (
	SystemTopicClosed   = "topic_closed"
	SystemTopicReopened = "topic_reopened"
)

// topicSync is what a topic last synced from its task.
type topicSync struct {
	Assignee *types.IDV7 `json:"assignee,omitempty"`
}

// OpenTopic returns the topic of a task, creating it the first time, and
// makes the actor a member. Anyone who can see the task may: members of
// its project, workspace admins, and anyone in the workspace for a public
// project. A new topic also gets the task's creator and assignee.
func (i *Instance) OpenTopic(
	ctx context.Context,
	workspace, task types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) (ChatWithMember, error) {
	t, p, err := i.visibleTask(ctx, workspace, task, actor)
	if err != nil {
		return ChatWithMember{}, err
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return ChatWithMember{}, err
	}
	defer o.rollback(ctx)

	sync := topicSync{Assignee: idPTR(t.Assignee)}
	syncJSON, err := json.Marshal(sync)
	if err != nil {
		return ChatWithMember{}, err
	}
	row, err := o.q.InsertTopic(ctx, &repository.InsertTopicParams{
		Workspace:   workspace,
		State:       topicState(&t),
		Name:        topicName(&t),
		CreatedBy:   types.NewNullIDV7FromIDV7(&actor.User),
		SubjectType: SubjectTask,
		SubjectID:   t.ID,
		SubjectSync: syncJSON,
		// The number of a task never changes.
		SubjectNumber: db.FromInt8(t.Number),
	})
	var id types.IDV7
	created := false
	switch {
	case db.IsErrNotFound(err):
		if id, err = i.joinTopic(ctx, o, p, workspace, t.ID, actor); err != nil {
			return ChatWithMember{}, err
		}
	case err != nil:
		i.logger.Warn("failed to create topic", zap.Error(err))
		return ChatWithMember{}, db.Error(err)
	default:
		created = true
		c := chatFromDB(row)
		id = c.ID
		members := []types.IDV7{actor.User}
		for _, u := range []types.NullIDV7{t.CreatedBy, t.Assignee} {
			if u.Valid && !slices.Contains(members, u.IDV7) {
				members = append(members, u.IDV7)
			}
		}
		if _, err = i.insertTopicMembers(ctx, o, p, &c, members); err != nil {
			return ChatWithMember{}, err
		}
		if err = o.appendEvent(ctx, workspace, c.ID, EventChatCreated,
			chatCreatedData{chatSnapshot: snapshot(&c), Members: members}, nil, nil); err != nil {
			return ChatWithMember{}, err
		}
	}
	if err = o.commit(ctx); err != nil {
		return ChatWithMember{}, err
	}
	if created {
		ChatsCreatedTotal.Inc("topic")
	}
	return i.Get(ctx, workspace, id, actor)
}

// SyncTopic brings the topic of a task in line with it: its name
// (`#<number> <name>`), its state (closed while the task is completed or
// archived) and a new assignee as a member. Nothing happens for a task
// without topic, or that no longer exists.
func (i *Instance) SyncTopic(ctx context.Context, task types.IDV7, tx ...pgx.Tx) error {
	t, err := i.projects.GetTask(ctx, task, tx...)
	if errors.Is(err, projects.ErrNoSuchTask) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to load the task: %w", err)
	}
	p, err := i.projects.Get(ctx, t.Project, tx...)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to load the project: %w", err)
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	row, err := o.q.SelectTopicForUpdate(ctx, &repository.SelectTopicForUpdateParams{
		Workspace: p.Workspace(), SubjectType: SubjectTask, SubjectID: t.ID,
	})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to lock topic", zap.Error(err))
		return db.Error(err)
	}
	if row.State == repository.ChatStateArchived {
		return nil
	}
	if err = i.syncTopic(ctx, o, p, row, &t); err != nil {
		return err
	}
	return o.commit(ctx)
}

// ArchiveOrphanTopics archives the topics of a workspace whose task no
// longer exists, telling their members.
func (i *Instance) ArchiveOrphanTopics(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	rows, err := o.q.ArchiveOrphanTopics(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to archive orphan topics", zap.Error(err))
		return db.Error(err)
	}
	for _, r := range rows {
		c := chatFromDB(r)
		if err = o.appendEvent(ctx, workspace, c.ID, EventChatUpdated, snapshot(&c), nil, nil); err != nil {
			return err
		}
		if err = o.systemMessage(ctx, &c, SystemData{Event: SystemChatArchived}); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// RemoveFromProjectTopics removes a user from the topics of a project's
// tasks: they left the project.
func (i *Instance) RemoveFromProjectTopics(ctx context.Context, project, user types.IDV7, tx ...pgx.Tx) error {
	p, err := i.projects.Get(ctx, project, tx...)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to load the project: %w", err)
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	ids, err := o.q.SelectProjectTopicsOfMember(ctx, &repository.SelectProjectTopicsOfMemberParams{
		UserID: user, Workspace: p.Workspace(), Project: project,
	})
	if err != nil {
		i.logger.Warn("failed to list project topics", zap.Error(err))
		return db.Error(err)
	}
	users := []types.IDV7{user}
	for _, id := range ids {
		c, lockErr := i.lockByID(ctx, o, p.Workspace(), id)
		if lockErr != nil {
			return lockErr
		}
		if _, err = o.q.DeleteChatMember(ctx, &repository.DeleteChatMemberParams{
			Workspace: c.Workspace, Chat: c.ID, UserID: user,
		}); err != nil {
			i.logger.Warn("failed to remove topic member", zap.Error(err))
			return db.Error(err)
		}
		if err = o.appendEvent(ctx, c.Workspace, c.ID, EventMemberLeft,
			memberEventData{Users: users}, nil, users); err != nil {
			return err
		}
		if err = o.systemMessage(ctx, c, SystemData{Event: SystemMemberRemoved, Users: users}); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// SetProjectTopicsRole makes a user an admin of the topics of a project's
// tasks they are a member of (`admin`), or a plain member: project admins
// act as topic admins.
func (i *Instance) SetProjectTopicsRole(
	ctx context.Context,
	project, user types.IDV7,
	admin bool,
	tx ...pgx.Tx,
) error {
	p, err := i.projects.Get(ctx, project, tx...)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to load the project: %w", err)
	}
	role := repository.ChatMemberRoleMember
	if admin {
		role = repository.ChatMemberRoleAdmin
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	ids, err := o.q.UpdateProjectTopicsRole(ctx, &repository.UpdateProjectTopicsRoleParams{
		Role: role, UserID: user, Workspace: p.Workspace(), Project: project,
	})
	if err != nil {
		i.logger.Warn("failed to change project topics role", zap.Error(err))
		return db.Error(err)
	}
	for _, id := range ids {
		if err = o.appendEvent(ctx, p.Workspace(), id, EventMemberUpdated,
			memberEventData{Users: []types.IDV7{user}, Role: string(role)}, nil, nil); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// syncTopic applies a task to its locked topic.
func (i *Instance) syncTopic(
	ctx context.Context,
	o *op,
	p projects.Project,
	row *repository.Chat,
	t *projects.Task,
) error {
	before := chatFromDB(row)
	var prev topicSync
	if len(row.SubjectSync) > 0 {
		_ = json.Unmarshal(row.SubjectSync, &prev)
	}
	next := topicSync{Assignee: idPTR(t.Assignee)}
	name, state := topicName(t), topicState(t)
	newAssignee := next.Assignee != nil && (prev.Assignee == nil || *prev.Assignee != *next.Assignee)
	if name == before.Name && state == before.State && !newAssignee &&
		(prev.Assignee == nil) == (next.Assignee == nil) {
		return nil
	}
	syncJSON, err := json.Marshal(next)
	if err != nil {
		return err
	}
	updated, err := o.q.UpdateTopicSync(ctx, &repository.UpdateTopicSyncParams{
		Name: name, State: state, SubjectSync: syncJSON, Workspace: before.Workspace, ID: before.ID,
	})
	if err != nil {
		i.logger.Warn("failed to sync topic", zap.Error(err))
		return db.Error(err)
	}
	after := chatFromDB(updated)
	if err = o.announceTopicChanges(ctx, &before, &after); err != nil {
		return err
	}
	if !newAssignee {
		return nil
	}
	return i.addAssignee(ctx, o, p, &after, *next.Assignee)
}

// announceTopicChanges tells the members that a topic was renamed, closed
// or reopened.
func (o *op) announceTopicChanges(ctx context.Context, before, after *Chat) error {
	if after.Name == before.Name && after.State == before.State {
		return nil
	}
	if err := o.appendEvent(ctx, after.Workspace, after.ID, EventChatUpdated, snapshot(after), nil, nil); err != nil {
		return err
	}
	if after.Name != before.Name {
		if err := o.systemMessage(ctx, after, SystemData{Event: SystemChatRenamed, Name: after.Name}); err != nil {
			return err
		}
	}
	if after.State == before.State {
		return nil
	}
	event := SystemTopicReopened
	if after.State == repository.ChatStateClosed {
		event = SystemTopicClosed
	}
	return o.systemMessage(ctx, after, SystemData{Event: event})
}

// addAssignee makes a task's new assignee a member of its topic.
func (i *Instance) addAssignee(ctx context.Context, o *op, p projects.Project, c *Chat, assignee types.IDV7) error {
	added, err := i.insertTopicMembers(ctx, o, p, c, []types.IDV7{assignee})
	if err != nil || len(added) == 0 {
		return err
	}
	if err = o.appendEvent(
		ctx,
		c.Workspace,
		c.ID,
		EventMemberJoined,
		memberEventData{Users: added},
		nil,
		nil,
	); err != nil {
		return err
	}
	return o.systemMessage(ctx, c, SystemData{Event: SystemMembersAdded, Users: added})
}

// joinTopic makes the actor a member of the existing topic of a task.
// Returns the topic.
func (i *Instance) joinTopic(
	ctx context.Context,
	o *op,
	p projects.Project,
	workspace, task types.IDV7,
	actor Actor,
) (types.IDV7, error) {
	row, err := o.q.SelectTopicForUpdate(ctx, &repository.SelectTopicForUpdateParams{
		Workspace: workspace, SubjectType: SubjectTask, SubjectID: task,
	})
	if err != nil {
		i.logger.Warn("failed to lock topic", zap.Error(err))
		return types.IDV7{}, db.Error(err)
	}
	c := chatFromDB(row)
	added, err := i.insertTopicMembers(ctx, o, p, &c, []types.IDV7{actor.User})
	if err != nil || len(added) == 0 {
		return c.ID, err
	}
	if err = o.appendEvent(
		ctx,
		workspace,
		c.ID,
		EventMemberJoined,
		memberEventData{Users: added},
		nil,
		nil,
	); err != nil {
		return types.IDV7{}, err
	}
	return c.ID, o.systemMessage(ctx, &c, SystemData{Event: SystemMemberJoined, Users: added})
}

// insertTopicMembers adds users to a topic, project admins as its admins.
// Returns the users actually added.
func (i *Instance) insertTopicMembers(
	ctx context.Context,
	o *op,
	p projects.Project,
	c *Chat,
	users []types.IDV7,
) ([]types.IDV7, error) {
	var admins, members []types.IDV7
	for _, u := range users {
		isAdmin, err := p.IsAdmin(ctx, u, o.tx)
		if err != nil {
			return nil, fmt.Errorf("failed to check project admin: %w", err)
		}
		if isAdmin {
			admins = append(admins, u)
		} else {
			members = append(members, u)
		}
	}
	var added []types.IDV7
	for _, g := range []struct {
		role  repository.ChatMemberRole
		users []types.IDV7
	}{{repository.ChatMemberRoleAdmin, admins}, {repository.ChatMemberRoleMember, members}} {
		role, group := g.role, g.users
		if len(group) == 0 {
			continue
		}
		rows, err := o.q.InsertChatMembers(ctx, &repository.InsertChatMembersParams{
			Workspace: c.Workspace, Chat: c.ID, Role: role, Users: group,
		})
		if err != nil {
			i.logger.Warn("failed to add topic members", zap.Error(err))
			return nil, db.Error(err)
		}
		added = append(added, rows...)
	}
	return added, nil
}

// visibleTask loads a task of the workspace the actor can see, with its
// project.
func (i *Instance) visibleTask(
	ctx context.Context,
	workspace, task types.IDV7,
	actor Actor,
) (projects.Task, projects.Project, error) {
	t, err := i.projects.GetTask(ctx, task)
	if errors.Is(err, projects.ErrNoSuchTask) {
		return projects.Task{}, nil, ErrNoSuchTask
	}
	if err != nil {
		return projects.Task{}, nil, fmt.Errorf("failed to load the task: %w", err)
	}
	p, err := i.visibleProject(ctx, workspace, t.Project, actor)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return projects.Task{}, nil, ErrNoSuchTask
	}
	if err != nil {
		return projects.Task{}, nil, err
	}
	return t, p, nil
}

// visibleProject loads a project of the workspace the actor can see:
// [projects.ErrNoSuchProject] otherwise.
func (i *Instance) visibleProject(
	ctx context.Context,
	workspace, id types.IDV7,
	actor Actor,
) (projects.Project, error) {
	p, err := i.projects.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to load the project: %w", err)
	}
	if p.Workspace() != workspace {
		return nil, projects.ErrNoSuchProject
	}
	if p.Private() && !actor.WorkspaceAdmin {
		member, memberErr := p.IsMember(ctx, actor.User)
		if memberErr != nil {
			return nil, fmt.Errorf("failed to check project membership: %w", memberErr)
		}
		if !member {
			return nil, projects.ErrNoSuchProject
		}
	}
	return p, nil
}

// lockByID loads and locks a chat by id, without an actor.
func (i *Instance) lockByID(ctx context.Context, o *op, workspace, id types.IDV7) (*Chat, error) {
	row, err := o.q.SelectChatForUpdate(ctx, &repository.SelectChatForUpdateParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchChat
	}
	if err != nil {
		i.logger.Warn("failed to lock chat", zap.Error(err))
		return nil, db.Error(err)
	}
	c := chatFromDB(row)
	return &c, nil
}

// topicName is the name of a task's topic: `#<number> <name>`.
func topicName(t *projects.Task) string {
	return fmt.Sprintf("#%d %s", t.Number, t.Name)
}

// topicState is the state of a task's topic: closed, so read-only, while
// the task is completed or archived.
func topicState(t *projects.Task) repository.ChatState {
	if t.CompletedAt != nil || t.ArchivedAt != nil {
		return repository.ChatStateClosed
	}
	return repository.ChatStateOpen
}
