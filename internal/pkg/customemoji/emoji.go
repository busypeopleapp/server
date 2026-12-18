package customemoji

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/emoji"
	"busypeople.tech/server/pkg/types"
)

const (
	// NotificationDeleted notifies a member a workspace admin deleted an
	// emoji they added. Its data is {"shortcode"}.
	NotificationDeleted = "emoji.deleted"
	// ActionAdded is the action of a [messages.WorkspaceEmojiChanged]
	// telling an emoji was added.
	ActionAdded = "added"
	// ActionDeleted is the action of a [messages.WorkspaceEmojiChanged]
	// telling an emoji was deleted.
	ActionDeleted = "deleted"
)

var (
	// ErrInvalidShortcode is a shortcode that is not 2 to 32 lowercase
	// letters, digits, `_` or `-`.
	ErrInvalidShortcode = errors.New("invalid emoji shortcode")
	// ErrStandardShortcode is the shortcode of a standard emoji
	// ([StandardShortcode]), which no custom emoji can take.
	ErrStandardShortcode = errors.New("standard emoji shortcode")
	// ErrShortcodeTaken is a shortcode an emoji of the workspace has, or
	// had: a deleted emoji's shortcode is never used again.
	ErrShortcodeTaken = errors.New("emoji shortcode already used")
	// ErrNotAllowed is a member adding an emoji while the workspace keeps
	// that to its admins, or deleting one they did not add.
	ErrNotAllowed = errors.New("not allowed to manage this emoji")
	// ErrNoSuchEmoji is a shortcode no emoji of the workspace has.
	ErrNoSuchEmoji = errors.New("no such emoji")
)

// Emoji is a custom emoji of a workspace.
type Emoji struct {
	ID        types.IDV7
	Shortcode string
	// File is its image, read through the files routes.
	File types.IDV7
	// CreatedBy is who added it, null once they are gone.
	CreatedBy types.NullIDV7
	CreatedAt time.Time
}

// ValidShortcode tells whether a shortcode, without its colons, has the
// form of one: 2 to 32 lowercase letters, digits, `_` or `-`.
func ValidShortcode(shortcode string) bool {
	return emoji.ValidShortcode(shortcode)
}

// List returns the emoji of a workspace, by shortcode; deleted ones are
// left out.
func (i *Instance) List(ctx context.Context, workspace types.IDV7) ([]Emoji, error) {
	rows, err := i.db.Read().GetRepository().SelectWorkspaceEmojis(ctx, workspace)
	if err != nil {
		return nil, db.Error(err)
	}
	out := make([]Emoji, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

// Add stores an image as a new emoji of a workspace under a shortcode. The
// actor is a workspace admin, or a member when the workspace lets members
// add emoji ([MembersManage]).
//
// [ErrInvalidShortcode], [ErrStandardShortcode], [ErrShortcodeTaken] (by
// an emoji, or a deleted one), [ErrNotAllowed], a [*files.PictureError]
// for a refused image, and the files errors of storing it
// ([files.ErrQuota], [files.ErrNoStorage]).
func (i *Instance) Add(
	ctx context.Context,
	workspace, actor types.IDV7,
	shortcode string,
	body io.Reader,
) (Emoji, error) {
	if !ValidShortcode(shortcode) {
		return Emoji{}, ErrInvalidShortcode
	}
	if StandardShortcode(shortcode) {
		return Emoji{}, ErrStandardShortcode
	}
	admin, err := i.workspaces.IsAdmin(ctx, workspace, actor)
	if err != nil {
		return Emoji{}, err
	}
	if !admin {
		allowed, setErr := i.settings.Bool(ctx, workspace, MembersManage)
		if setErr != nil {
			return Emoji{}, setErr
		}
		if !allowed {
			return Emoji{}, ErrNotAllowed
		}
	}
	// Checked before storing the image, and again by the insert.
	if _, err = i.db.Read().GetRepository().SelectWorkspaceEmojiByShortcode(ctx,
		&repository.SelectWorkspaceEmojiByShortcodeParams{Workspace: workspace, Shortcode: shortcode},
	); err == nil {
		return Emoji{}, ErrShortcodeTaken
	} else if !db.IsErrNotFound(err) {
		return Emoji{}, db.Error(err)
	}

	f, err := i.files.CreateEmoji(ctx, workspace, actor, body)
	if err != nil {
		return Emoji{}, err
	}
	e, err := i.insert(ctx, workspace, actor, shortcode, f.ID())
	if err != nil {
		i.files.DeleteFiles(ctx, f.ID())
		return Emoji{}, err
	}
	return e, nil
}

// Delete deletes an emoji of a workspace: its shortcode stays retired, its
// image goes. The actor is a workspace admin, who may delete any, or the
// member who added it, while the workspace lets members manage emoji. The
// reactions with it go too, on chat messages and comments. A member whose
// emoji an admin deleted is notified.
//
// [ErrInvalidShortcode], [ErrNoSuchEmoji], [ErrNotAllowed].
func (i *Instance) Delete(ctx context.Context, workspace, actor types.IDV7, shortcode string) error {
	if !ValidShortcode(shortcode) {
		return ErrInvalidShortcode
	}
	ownTx, txs, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	tx := txs[0]
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx)

	row, err := q.SelectWorkspaceEmojiForUpdate(ctx, &repository.SelectWorkspaceEmojiForUpdateParams{
		Workspace: workspace, Shortcode: shortcode,
	})
	if db.IsErrNotFound(err) {
		return ErrNoSuchEmoji
	}
	if err != nil {
		return db.Error(err)
	}
	if err = i.checkDelete(ctx, workspace, actor, row, tx); err != nil {
		return err
	}

	if err = q.MarkWorkspaceEmojiDeleted(ctx, &repository.MarkWorkspaceEmojiDeletedParams{
		ID: row.ID, DeletedBy: types.NewNullIDV7FromIDV7(&actor),
	}); err != nil {
		return db.Error(err)
	}
	reaction := emoji.CustomReaction(shortcode)
	if err = i.chats.RemoveEmojiReactions(ctx, tx, workspace, reaction); err != nil {
		return err
	}
	if err = i.comments.RemoveEmojiReactions(ctx, tx, workspace, reaction); err != nil {
		return err
	}
	if creator := row.CreatedBy; creator.Valid && creator.IDV7 != actor {
		data, jsonErr := json.Marshal(deletedData{Shortcode: shortcode})
		if jsonErr != nil {
			return jsonErr
		}
		if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
			Workspace: workspace,
			Users:     []types.IDV7{creator.IDV7},
			Kind:      NotificationDeleted,
			Data:      data,
			Actor:     &actor,
		}); err != nil {
			return fmt.Errorf("failed to notify an emoji deletion: %w", err)
		}
	}
	if err = i.publish(ctx, tx, &messages.WorkspaceEmojiChanged{
		WorkspaceID: workspace, Action: ActionDeleted, Shortcode: shortcode,
	}); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	if row.File.Valid {
		i.files.DeleteFiles(ctx, row.File.IDV7)
	}
	return nil
}

// deletedData is the data of an [NotificationDeleted] notification.
type deletedData struct {
	Shortcode string `json:"shortcode"`
}

// checkDelete tells whether the actor may delete an emoji: an admin always,
// its creator while members manage emoji.
func (i *Instance) checkDelete(
	ctx context.Context,
	workspace, actor types.IDV7,
	row *repository.WorkspacesEmoji,
	tx pgx.Tx,
) error {
	admin, err := i.workspaces.IsAdmin(ctx, workspace, actor, tx)
	if err != nil {
		return err
	}
	if admin {
		return nil
	}
	if !row.CreatedBy.Valid || row.CreatedBy.IDV7 != actor {
		return ErrNotAllowed
	}
	allowed, err := i.settings.Bool(ctx, workspace, MembersManage)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrNotAllowed
	}
	return nil
}

// insert records a new emoji and tells the workspace's sockets, in one
// transaction.
func (i *Instance) insert(
	ctx context.Context,
	workspace, actor types.IDV7,
	shortcode string,
	file types.IDV7,
) (Emoji, error) {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return Emoji{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	rows, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), txs...).InsertWorkspaceEmoji(ctx,
		&repository.InsertWorkspaceEmojiParams{
			Workspace: workspace,
			Shortcode: shortcode,
			File:      file,
			CreatedBy: types.NewNullIDV7FromIDV7(&actor),
		})
	if err != nil {
		i.logger.Warn("failed to insert an emoji", zap.Error(err))
		return Emoji{}, db.Error(err)
	}
	if len(rows) == 0 {
		return Emoji{}, ErrShortcodeTaken
	}
	e := fromRow(rows[0])
	if err = i.publish(ctx, txs[0], &messages.WorkspaceEmojiChanged{
		WorkspaceID: workspace,
		Action:      ActionAdded,
		Shortcode:   e.Shortcode,
		File:        types.NewNullIDV7FromIDV7(&e.File),
		CreatedBy:   e.CreatedBy,
		CreatedAt:   e.CreatedAt,
	}); err != nil {
		return Emoji{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Emoji{}, err
	}
	return e, nil
}

// publish writes an emoji change to the outbox, routed by workspace.
func (i *Instance) publish(ctx context.Context, tx pgx.Tx, msg *messages.WorkspaceEmojiChanged) error {
	if _, err := i.broker.Publish(ctx, broker.ChannelChat, msg,
		broker.WithTX(tx), broker.WithRoutingKey(msg.WorkspaceID.String()),
	); err != nil {
		return fmt.Errorf("failed to publish an emoji change: %w", err)
	}
	return nil
}

// describe reads an emoji deletion notification in an email.
func describe(
	_ context.Context,
	_ pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	if n.Kind != NotificationDeleted {
		return notifications.EmailLine{}, false
	}
	var data deletedData
	if err := json.Unmarshal(n.Data, &data); err != nil || data.Shortcode == "" {
		return notifications.EmailLine{}, false
	}
	text := l.Get("Your emoji :%s: was deleted", data.Shortcode)
	if actor != "" {
		text = l.Get("%s deleted your emoji :%s:", actor, data.Shortcode)
	}
	return notifications.EmailLine{Kind: mailing.ItemOther, Text: text}, true
}

// fromRow reads an emoji from its row.
func fromRow(r *repository.WorkspacesEmoji) Emoji {
	return Emoji{
		ID:        r.ID,
		Shortcode: r.Shortcode,
		File:      r.File.IDV7,
		CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt,
	}
}
