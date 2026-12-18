package documents

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// handlerReferences is the name of the broker handlers telling the
// documents referencing something that it changed.
const handlerReferences = "documents_references"

// Actions of a reference change.
const (
	// ReferenceChanged is a referenced item renamed or otherwise changed,
	// or whose visibility may have changed: clients resolve it again.
	ReferenceChanged = "changed"
	// ReferenceDeleted is a referenced item gone.
	ReferenceDeleted = "deleted"
)

// ReferenceChange is what a `reference.changed` live event tells: an item
// documents reference changed.
type ReferenceChange struct {
	Kind   ReferenceKind `json:"kind"`
	ID     types.IDV7    `json:"id"`
	Action string        `json:"action"`
}

// NotifyReference tells the workspaces whose documents reference an item
// that it changed, with a `reference.changed` live event in each (in
// `only`, when set). Nothing is sent when no document references it.
func (i *Instance) NotifyReference(
	ctx context.Context,
	change ReferenceChange,
	only *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		workspaces, err := q.SelectReferencingWorkspaces(ctx, &repository.SelectReferencingWorkspacesParams{
			Kind: repository.DocumentsReferenceKind(change.Kind), Target: change.ID,
		})
		if err != nil {
			i.logger.Warn("failed to read referencing workspaces", zap.Error(err))
			return db.Error(err)
		}
		for _, ws := range workspaces {
			if only != nil && ws != *only {
				continue
			}
			if err = i.live(ctx, tx, ws, EventReferenceChanged, LiveEvent{Reference: &change}); err != nil {
				return err
			}
		}
		return nil
	})
}

// referenceHandler is a broker message telling a referenced item
// changed.
type referenceHandler struct {
	msgType messages.Type
	handle  broker.MessageHandler
}

func (i *Instance) registerReferenceHandlers() error {
	for _, h := range i.referenceHandlers() {
		if err := i.broker.RegisterHandler(handlerReferences, broker.ChannelNormal, h.msgType, h.handle); err != nil {
			return fmt.Errorf("failed to register %s handler: %w", h.msgType, err)
		}
	}
	return nil
}

func (i *Instance) unregisterReferenceHandlers() {
	for _, h := range i.referenceHandlers() {
		i.broker.UnregisterHandler(handlerReferences, broker.ChannelNormal, h.msgType)
	}
}

// referenceHandlers are the changes of referenced items the documents
// learn of: projects, tasks, members and pages. Groups, messages and
// events have none yet; their own live events reach clients.
func (i *Instance) referenceHandlers() []referenceHandler {
	return []referenceHandler{
		{messages.TypeProjectUpdated, onReference(i, func(m *messages.ProjectUpdated) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferenceProject, m.ProjectID, ReferenceChanged}, &m.WorkspaceID
		})},
		{messages.TypeProjectDeleted, onReference(i, func(m *messages.ProjectDeleted) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferenceProject, m.ProjectID, ReferenceDeleted}, &m.WorkspaceID
		})},
		// A member removed from a private project no longer sees it.
		{messages.TypeProjectRemovedMember, onReference(i,
			func(m *messages.ProjectRemovedMember) (ReferenceChange, *types.IDV7) {
				return ReferenceChange{ReferenceProject, m.ProjectID, ReferenceChanged}, nil
			})},
		{messages.TypeTaskUpdated, onReference(i, func(m *messages.TaskUpdated) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferenceTask, m.TaskID, ReferenceChanged}, nil
		})},
		{messages.TypeTaskCompleted, onReference(i, func(m *messages.TaskCompleted) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferenceTask, m.TaskID, ReferenceChanged}, nil
		})},
		{messages.TypeTaskArchived, onReference(i, func(m *messages.TaskArchived) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferenceTask, m.TaskID, ReferenceChanged}, nil
		})},
		{messages.TypeTaskDeleted, onReference(i, func(m *messages.TaskDeleted) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferenceTask, m.TaskID, ReferenceDeleted}, nil
		})},
		// A user's names, in every workspace referencing them.
		{messages.TypeUserUpdated, onReference(i, func(m *messages.UserUpdated) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferenceMember, m.UserID, ReferenceChanged}, nil
		})},
		{messages.TypeWorkspaceRemovedMember, onReference(i,
			func(m *messages.WorkspaceRemovedMember) (ReferenceChange, *types.IDV7) {
				return ReferenceChange{ReferenceMember, m.UserID, ReferenceChanged}, &m.WorkspaceID
			})},
		{messages.TypeDocumentUpdated, onReference(i, func(m *messages.DocumentUpdated) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferencePage, m.DocumentID, ReferenceChanged}, &m.WorkspaceID
		})},
		{messages.TypeDocumentDeleted, onReference(i, func(m *messages.DocumentDeleted) (ReferenceChange, *types.IDV7) {
			return ReferenceChange{ReferencePage, m.DocumentID, ReferenceDeleted}, &m.WorkspaceID
		})},
	}
}

// onReference returns a broker handler decoding a message and telling
// the documents referencing its item.
func onReference[T messages.Message](
	i *Instance,
	change func(T) (ReferenceChange, *types.IDV7),
) broker.MessageHandler {
	return func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
		msg, err := messages.FromEnvelope[T](env)
		if err != nil {
			return err
		}
		c, only := change(msg)
		return i.NotifyReference(ctx, c, only, tx)
	}
}
