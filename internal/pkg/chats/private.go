package chats

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrEncryptedOnly is returned for plaintext content in a private chat:
	// a message body, a voice message's metadata, a poll, a reaction, or a
	// file not declared as encrypted. Private chats only take encrypted
	// messages, with encrypted files.
	ErrEncryptedOnly = errors.New("private chats only take encrypted content")
	// ErrNotPrivate is returned for encrypted content or MLS data outside a
	// private chat.
	ErrNotPrivate = errors.New("not a private chat")
	// ErrInvalidCiphertext is returned for an encrypted message without
	// ciphertext, epoch or generation, or with a too large ciphertext.
	ErrInvalidCiphertext = errors.New("invalid encrypted message")
	// ErrInvalidEpoch is returned for an encrypted message whose epoch is
	// ahead of the chat's MLS group, in its current generation.
	ErrInvalidEpoch = errors.New("invalid MLS epoch")
	// ErrNoIdentity is returned when creating a private chat without an
	// end-to-end encryption identity.
	ErrNoIdentity = errors.New("no end-to-end encryption identity")
)

const (
	// MaxCiphertextSize is the largest encrypted message, in bytes.
	MaxCiphertextSize = 64 << 10
	// EncryptedFileMIME is the media type of every file of a private chat:
	// clients encrypt files before upload, their real type and name going
	// inside the message's ciphertext.
	EncryptedFileMIME = "application/octet-stream"
)

// EncryptedEdit is the new content of an encrypted message: its
// ciphertext, and the MLS epoch and generation whose keys encrypted it,
// the chat's current generation.
type EncryptedEdit struct {
	Ciphertext []byte
	Epoch      int64
	Generation *int64
}

// EditEncrypted replaces the ciphertext of the actor's own encrypted
// message. The previous ciphertext goes to the edit history.
func (i *Instance) EditEncrypted(
	ctx context.Context,
	workspace, chat, id types.IDV7,
	e EncryptedEdit,
	actor Actor,
	tx ...pgx.Tx,
) (Message, error) {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return Message{}, err
	}
	if len(e.Ciphertext) == 0 || len(e.Ciphertext) > MaxCiphertextSize || e.Epoch < 0 ||
		e.Generation == nil || *e.Generation < 0 {
		return Message{}, ErrInvalidCiphertext
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return Message{}, err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return Message{}, err
	}
	if !active(m) {
		return Message{}, ErrNotMember
	}
	if !writable(c) {
		return Message{}, ErrReadOnly
	}
	if err = checkEncryption(c, true, &e.Epoch, e.Generation); err != nil {
		return Message{}, err
	}
	row, err := i.lockMessage(ctx, o, c, id)
	if err != nil {
		return Message{}, err
	}
	if row.Kind != repository.ChatMessageKindEncrypted || !isAuthor(row, actor.User) {
		return Message{}, ErrForbidden
	}
	if row.DeletedAt.Valid {
		return Message{}, ErrMessageDeleted
	}
	if err = o.q.InsertEncryptedChatMessageEdit(ctx, &repository.InsertEncryptedChatMessageEditParams{
		Workspace:  workspace,
		Message:    id,
		Ciphertext: row.Ciphertext,
		Epoch:      row.Epoch,
		Generation: row.MlsGeneration,
		EditedBy:   types.NewNullIDV7FromIDV7(&actor.User),
	}); err != nil {
		i.logger.Warn("failed to store encrypted message version", zap.Error(err))
		return Message{}, db.Error(err)
	}
	updated, err := o.q.UpdateChatMessageCiphertext(ctx, &repository.UpdateChatMessageCiphertextParams{
		Ciphertext: e.Ciphertext,
		Epoch:      e.Epoch,
		Generation: *e.Generation,
		Workspace:  workspace,
		ID:         id,
	})
	if err != nil {
		i.logger.Warn("failed to edit encrypted message", zap.Error(err))
		return Message{}, db.Error(err)
	}
	msg, err := i.withFiles(ctx, o, workspace, messageFromDB(updated, false))
	if err != nil {
		return Message{}, err
	}
	if err = o.appendEvent(ctx, workspace, chat, EventMessageUpdated, msg, nil, nil); err != nil {
		return Message{}, err
	}
	if err = o.commit(ctx); err != nil {
		return Message{}, err
	}
	MessagesEditedTotal.Inc()
	return msg, nil
}

// RecoveryEnabled tells whether a workspace lets its members restore its
// private chats from their key backup when every device is lost.
func (i *Instance) RecoveryEnabled(ctx context.Context, workspace types.IDV7) (bool, error) {
	enabled, err := i.workspaceSettings.Bool(ctx, workspace, WorkspacePrivateRecoveryEnabled)
	if err != nil {
		return false, fmt.Errorf("failed to read the private chats recovery setting: %w", err)
	}
	return enabled, nil
}

// MasterPasswordMinEntropy is a workspace's minimum entropy, in bits, of
// the master password protecting key backups.
func (i *Instance) MasterPasswordMinEntropy(ctx context.Context, workspace types.IDV7) (int64, error) {
	bits, err := i.workspaceSettings.Int(ctx, workspace, WorkspaceMasterPasswordMinEntropy)
	if err != nil {
		return 0, fmt.Errorf("failed to read the master password strength: %w", err)
	}
	return bits, nil
}

// checkPrivateAllowed checks that a user may create a private chat in a
// workspace: the workspace allows them and the user has an identity.
func (i *Instance) checkPrivateAllowed(ctx context.Context, workspace, user types.IDV7) error {
	enabled, err := i.privateEnabled(ctx, workspace)
	if err != nil {
		return err
	}
	if !enabled {
		return ErrPrivateUnavailable
	}
	_, err = i.db.Read().GetRepository().SelectE2EEIdentity(ctx, user)
	if db.IsErrNotFound(err) {
		return ErrNoIdentity
	}
	if err != nil {
		i.logger.Warn("failed to load e2ee identity", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

func (i *Instance) privateEnabled(ctx context.Context, workspace types.IDV7) (bool, error) {
	enabled, err := i.workspaceSettings.Bool(ctx, workspace, WorkspacePrivateEnabled)
	if err != nil {
		return false, fmt.Errorf("failed to read the private chats setting: %w", err)
	}
	return enabled, nil
}

// checkAvailable refuses a private chat of a workspace that turned private
// chats off: it is kept, untouched, until they are turned back on.
func (i *Instance) checkAvailable(ctx context.Context, c *Chat) error {
	if c.Visibility != repository.ChatVisibilityPrivate {
		return nil
	}
	enabled, err := i.privateEnabled(ctx, c.Workspace)
	if err != nil {
		return err
	}
	if !enabled {
		return ErrPrivateUnavailable
	}
	return nil
}

// addPending adds members to a private chat, pending until their devices
// join its MLS group.
func (i *Instance) addPending(ctx context.Context, o *op, workspace, chat types.IDV7, users []types.IDV7) error {
	if len(users) == 0 {
		return nil
	}
	if _, err := o.q.InsertPendingChatMembers(ctx, &repository.InsertPendingChatMembersParams{
		Workspace: workspace,
		Chat:      chat,
		Role:      repository.ChatMemberRoleMember,
		Users:     users,
	}); err != nil {
		i.logger.Warn("failed to add pending chat members", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// showDirect loads an existing direct chat by its key and shows it again
// to the actor, who may have hidden it.
func (i *Instance) showDirect(ctx context.Context, o *op, workspace types.IDV7, key string, actor types.IDV7) (
	*repository.Chat,
	error,
) {
	row, err := o.q.SelectChatByDirectKey(
		ctx,
		&repository.SelectChatByDirectKeyParams{Workspace: workspace, DirectKey: key},
	)
	if err != nil {
		i.logger.Warn("failed to load direct chat", zap.Error(err))
		return nil, db.Error(err)
	}
	if _, err = o.q.UpdateChatMemberPrefs(ctx, &repository.UpdateChatMemberPrefsParams{
		Hidden: db.FromBool(false), Workspace: workspace, Chat: row.ID, UserID: actor,
	}); err != nil && !db.IsErrNotFound(err) {
		i.logger.Warn("failed to show direct chat again", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}

// insertEncrypted stores a checked encrypted message with its seq and
// attaches its encrypted files. It has no mentions: the server cannot read
// it.
func (i *Instance) insertEncrypted(
	ctx context.Context,
	o *op,
	c *Chat,
	p SendParams,
	d *draft,
	seq int64,
) (Message, error) {
	row, err := o.q.InsertEncryptedChatMessage(ctx, &repository.InsertEncryptedChatMessageParams{
		Workspace:  c.Workspace,
		ID:         p.ID,
		Chat:       c.ID,
		Seq:        seq,
		Author:     types.NewNullIDV7FromIDV7(&p.Actor.User),
		Ciphertext: p.Ciphertext,
		Epoch:      *p.Epoch,
		Generation: *p.Generation,
		ThreadRoot: types.NewNullIDV7FromIDV7(p.ThreadRoot),
		ReplyTo:    types.NewNullIDV7FromIDV7(p.ReplyTo),
	})
	if db.IsUniqueViolation(err) {
		return Message{}, ErrMessageIDUsed
	}
	if err != nil {
		i.logger.Warn("failed to insert encrypted message", zap.Error(err))
		return Message{}, db.Error(err)
	}
	if err = i.attachFiles(ctx, o, c, p.ID, d.files, p.Actor); err != nil {
		return Message{}, err
	}
	if err = i.countMessage(ctx, o, c, d.root, seq, p.Actor.User, nil); err != nil {
		return Message{}, err
	}
	msgs := []Message{messageFromDB(row, false)}
	if len(d.files) > 0 {
		if err = i.attachAttachments(ctx, o.q, c.Workspace, msgs, false); err != nil {
			return Message{}, err
		}
	}
	return msgs[0], nil
}

// prepareEncrypted checks a new encrypted message: ciphertext, epoch and
// generation, and its encrypted files against the workspace limit; nothing
// in plaintext (a voice message's metadata goes inside the ciphertext).
func (i *Instance) prepareEncrypted(ctx context.Context, workspace types.IDV7, p SendParams) (draft, error) {
	if len(p.Ciphertext) == 0 || len(p.Ciphertext) > MaxCiphertextSize || p.Epoch == nil || *p.Epoch < 0 ||
		p.Generation == nil || *p.Generation < 0 {
		return draft{}, ErrInvalidCiphertext
	}
	if p.Body != "" || p.Voice != nil || p.Poll != nil {
		return draft{}, ErrEncryptedOnly
	}
	ids, err := i.checkAttachments(ctx, workspace, p)
	if err != nil {
		return draft{}, err
	}
	return draft{kind: repository.ChatMessageKindEncrypted, files: ids}, nil
}

// checkEncryption checks that content suits the chat: encrypted content
// in private chats only, in their group's current generation, at an epoch
// it reached.
func checkEncryption(c *Chat, encrypted bool, epoch, generation *int64) error {
	private := c.Visibility == repository.ChatVisibilityPrivate
	switch {
	case private && !encrypted:
		return ErrEncryptedOnly
	case !private && encrypted:
		return ErrNotPrivate
	case !encrypted:
		return nil
	case c.MLSGeneration == nil || generation == nil || *generation != *c.MLSGeneration:
		return ErrGenerationConflict
	case c.MLSEpoch == nil || epoch == nil || *epoch > *c.MLSEpoch:
		return ErrInvalidEpoch
	}
	return nil
}
