package chats

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// handlerTopics names the topic sync handlers. They run once per event, on
// the normal channel, in the broker's transaction.
const handlerTopics = "chats_topics"

// topicHandler is a task or project event topics follow.
type topicHandler struct {
	msgType messages.Type
	handler broker.MessageHandler
}

// topicHandlers are the task and project events topics follow.
func (i *Instance) topicHandlers() []topicHandler {
	return []topicHandler{
		{messages.TypeTaskUpdated, i.onTaskChanged},
		{messages.TypeTaskCompleted, i.onTaskChanged},
		{messages.TypeTaskArchived, i.onTaskChanged},
		{messages.TypeTaskDeleted, i.onTaskDeleted},
		{messages.TypeProjectDeleted, i.onProjectDeleted},
		{messages.TypeProjectRemovedMember, i.onProjectRemovedMember},
		{messages.TypeProjectGrantAdmin, i.onProjectGrantAdmin},
		{messages.TypeProjectRevokeAdmin, i.onProjectRevokeAdmin},
	}
}

func (i *Instance) registerTopicHandlers() error {
	for _, h := range i.topicHandlers() {
		if err := i.broker.RegisterHandler(handlerTopics, broker.ChannelNormal, h.msgType, h.handler); err != nil {
			return err
		}
	}
	return nil
}

func (i *Instance) unregisterTopicHandlers() {
	for _, h := range i.topicHandlers() {
		i.broker.UnregisterHandler(handlerTopics, broker.ChannelNormal, h.msgType)
	}
}

// onTaskChanged syncs the topic of a task that changed. Bulk updates
// complete or archive tasks with a plain TaskUpdated: the task is read
// back whatever the event.
func (i *Instance) onTaskChanged(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	id, err := taskOf(env)
	if err != nil {
		return err
	}
	return i.SyncTopic(ctx, id, tx)
}

// onTaskDeleted archives the topics of the deleted task and of its
// sub-tasks, deleted with it without events of their own.
func (i *Instance) onTaskDeleted(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.TaskDeleted](env)
	if err != nil {
		return err
	}
	p, err := i.projects.Get(ctx, msg.ProjectID, tx)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to load the project: %w", err)
	}
	return i.ArchiveOrphanTopics(ctx, p.Workspace(), tx)
}

// onProjectDeleted archives the topics of the deleted project's tasks.
func (i *Instance) onProjectDeleted(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ProjectDeleted](env)
	if err != nil {
		return err
	}
	return i.ArchiveOrphanTopics(ctx, msg.WorkspaceID, tx)
}

func (i *Instance) onProjectRemovedMember(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ProjectRemovedMember](env)
	if err != nil {
		return err
	}
	return i.RemoveFromProjectTopics(ctx, msg.ProjectID, msg.UserID, tx)
}

func (i *Instance) onProjectGrantAdmin(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ProjectGrantAdmin](env)
	if err != nil {
		return err
	}
	return i.SetProjectTopicsRole(ctx, msg.ProjectID, msg.UserID, true, tx)
}

func (i *Instance) onProjectRevokeAdmin(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ProjectRevokeAdmin](env)
	if err != nil {
		return err
	}
	return i.SetProjectTopicsRole(ctx, msg.ProjectID, msg.UserID, false, tx)
}

// taskOf reads the task of a task event.
func taskOf(env *messages.Envelope) (types.IDV7, error) {
	if env.Type == messages.TypeTaskCompleted {
		msg, err := messages.FromEnvelope[*messages.TaskCompleted](env)
		if err != nil {
			return types.IDV7{}, err
		}
		return msg.TaskID, nil
	}
	if env.Type == messages.TypeTaskArchived {
		msg, err := messages.FromEnvelope[*messages.TaskArchived](env)
		if err != nil {
			return types.IDV7{}, err
		}
		return msg.TaskID, nil
	}
	msg, err := messages.FromEnvelope[*messages.TaskUpdated](env)
	if err != nil {
		return types.IDV7{}, err
	}
	return msg.TaskID, nil
}
