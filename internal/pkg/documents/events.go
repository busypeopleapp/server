package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Live event types: what changed, delivered as `document.event` frames.
const (
	EventFolderCreated     = "folder.created"
	EventFolderRenamed     = "folder.renamed"
	EventFolderMoved       = "folder.moved"
	EventFolderTrashed     = "folder.trashed"
	EventFolderRestored    = "folder.restored"
	EventFolderDeleted     = "folder.deleted"
	EventDocumentCreated   = "document.created"
	EventDocumentRenamed   = "document.renamed"
	EventDocumentMoved     = "document.moved"
	EventDocumentTrashed   = "document.trashed"
	EventDocumentRestored  = "document.restored"
	EventDocumentDeleted   = "document.deleted"
	EventLinkAdded         = "link.added"
	EventLinkRemoved       = "link.removed"
	EventLinkMoved         = "link.moved"
	EventLinksChanged      = "links.changed"
	EventOwnersChanged     = "owners.changed"
	EventAccessChanged     = "access.changed"
	EventVersionCreated    = "version.created"
	EventReferenceChanged  = "reference.changed"
	EventPropertiesChanged = "properties.changed"
	EventLabelsChanged     = "labels.changed"
	EventCommentsChanged   = "comments.changed"
	EventApprovalsChanged  = "approvals.changed"
	EventTemplatesChanged  = "templates.changed"
	// EventLiveSaved is told at each live save of a page (see
	// [Instance.SaveLive]): its latest version may have the same number, with
	// new content. EventLiveEnded once it is no longer written live.
	EventLiveSaved = "live.saved"
	EventLiveEnded = "live.ended"
	// EventRemindersChanged is told only to the members whose reminders
	// changed state (set, sent, turned off, their to-do done or not).
	EventRemindersChanged = "reminders.changed"
)

// LiveEvent is the data of a live event: the folder or document that
// changed, and the tree levels whose content changed (folders, and the
// root), so clients reload them. Identifiers only: clients read the change
// back through REST, which shows each reader what they may see.
type LiveEvent struct {
	Document *types.IDV7  `json:"document,omitempty"`
	Folder   *types.IDV7  `json:"folder,omitempty"`
	Folders  []types.IDV7 `json:"folders,omitempty"`
	Root     bool         `json:"root,omitempty"`
	// Reference is the change of an item documents reference.
	Reference *ReferenceChange `json:"reference,omitempty"`
}

// documentEvent returns the live event of a document, shown in levels
// (null: the root).
func documentEvent(id types.IDV7, levels ...types.NullIDV7) LiveEvent {
	return withLevels(LiveEvent{Document: &id}, levels)
}

// folderEvent returns the live event of a folder, shown in levels (null:
// the root).
func folderEvent(id types.IDV7, levels ...types.NullIDV7) LiveEvent {
	return withLevels(LiveEvent{Folder: &id}, levels)
}

// withLevels adds the tree levels an event changes, once each.
func withLevels(e LiveEvent, levels []types.NullIDV7) LiveEvent {
	for _, l := range levels {
		switch {
		case !l.Valid:
			e.Root = true
		case !slices.Contains(e.Folders, l.IDV7):
			e.Folders = append(e.Folders, l.IDV7)
		}
	}
	return e
}

// live writes a live event to the outbox in the transaction of the change,
// routed by workspace: it goes out once that commits.
func (i *Instance) live(ctx context.Context, tx pgx.Tx, workspace types.IDV7, eventType string, e LiveEvent) error {
	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("failed to encode a live document event: %w", err)
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelDocuments,
		messages.NewDocumentEvent(workspace, eventType, data),
		broker.WithTX(tx),
		broker.WithRoutingKey(workspace.String()),
	); err != nil {
		return fmt.Errorf("failed to publish a live document event: %w", err)
	}
	return nil
}

// liveReminders tells members, and only them, that their reminders
// changed, once each, within the transaction.
func (i *Instance) liveReminders(ctx context.Context, tx pgx.Tx, workspace types.IDV7, users []types.IDV7) error {
	seen := map[types.IDV7]bool{}
	users = slices.DeleteFunc(slices.Clone(users), func(u types.IDV7) bool {
		if seen[u] {
			return true
		}
		seen[u] = true
		return false
	})
	if len(users) == 0 {
		return nil
	}
	if _, err := i.broker.Publish(ctx, broker.ChannelDocuments,
		messages.NewUsersDocumentEvent(workspace, users, EventRemindersChanged, json.RawMessage(`{}`)),
		broker.WithTX(tx),
		broker.WithRoutingKey(workspace.String()),
	); err != nil {
		return fmt.Errorf("failed to publish a live reminders event: %w", err)
	}
	return nil
}

// write runs a change in the caller's transaction, or in its own, which it
// commits.
func (i *Instance) write(
	ctx context.Context,
	tx []pgx.Tx,
	change func(q repository.TXQuerier, tx pgx.Tx) error,
) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	if err = change(repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...), tx[0]); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}
