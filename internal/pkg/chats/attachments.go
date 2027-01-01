package chats

import (
	"context"
	"errors"
	"slices"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchFile is returned for a chat file the actor may not read,
	// whatever the reason, so its existence is not revealed.
	ErrNoSuchFile = errors.New("no such file")
	// ErrInvalidFile is returned when attaching a file that is not a ready,
	// unattached file the actor registered for the chat.
	ErrInvalidFile = errors.New("invalid attachment")
	// ErrTooManyFiles is returned for more attachments than the workspace
	// allows per message.
	ErrTooManyFiles = errors.New("too many attachments")
	// ErrFilesFixed is returned when changing the files of a voice message
	// or of an encrypted one.
	ErrFilesFixed = errors.New("the files of this message cannot be changed")
	// ErrInvalidVoice is returned for a voice message that is not exactly
	// one audio file, whose duration or waveform is out of bounds, or whose
	// file is larger than its duration allows.
	ErrInvalidVoice = errors.New("invalid voice message")
)

// Voice message bounds.
const (
	// MaxVoiceDurationMs is the longest voice message, in milliseconds.
	MaxVoiceDurationMs = 15 * 60 * 1000
	// MaxWaveformSamples is the most waveform samples a voice message
	// carries.
	MaxWaveformSamples = 256
	// MaxWaveformValue is the highest waveform sample.
	MaxWaveformValue = 255
	// MaxVoiceBitrate bounds the size of a voice message's file from its
	// declared duration, in bits per second: well above what browsers
	// record voice at (Opus, AAC), so only a duration that lies is refused.
	MaxVoiceBitrate = 192_000
	// VoiceSizeMargin is added to that bound for container headers and
	// short recordings.
	VoiceSizeMargin = 256 * 1024
	// orphanFilesBatch bounds a sweep of orphan chat files.
	orphanFilesBatch = 500
)

// InvalidFilesError is [ErrInvalidFile] with the files refused.
type InvalidFilesError struct {
	Files []types.IDV7
}

func (e *InvalidFilesError) Error() string { return ErrInvalidFile.Error() }

// Is makes the error an [ErrInvalidFile].
func (e *InvalidFilesError) Is(target error) bool { return target == ErrInvalidFile }

// TooManyFilesError is [ErrTooManyFiles] with the workspace's limit.
type TooManyFilesError struct {
	Max int64
}

func (e *TooManyFilesError) Error() string { return ErrTooManyFiles.Error() }

// Is makes the error an [ErrTooManyFiles].
func (e *TooManyFilesError) Is(target error) bool { return target == ErrTooManyFiles }

// MaxVoiceSize is the largest file a voice message of `durationMs` takes:
// [MaxVoiceBitrate] over the duration, plus [VoiceSizeMargin].
func MaxVoiceSize(durationMs int32) int64 {
	return int64(durationMs)*MaxVoiceBitrate/8/1000 + VoiceSizeMargin
}

// Attachment is a file attached to a message.
type Attachment struct {
	ID       types.IDV7 `json:"id"`
	Name     string     `json:"name"`
	MimeType string     `json:"mime_type"`
	Size     int64      `json:"size"`
	Width    *int32     `json:"width,omitempty"`
	Height   *int32     `json:"height,omitempty"`
}

// Voice describes a voice message: its audio file is the message's only
// attachment. The client measures both values; the server does not decode
// audio.
type Voice struct {
	DurationMs int32 `json:"duration_ms"`
	// Waveform is the loudness over time, from 0 to [MaxWaveformValue].
	Waveform []int `json:"waveform,omitempty"`
}

// ChatFile describes a chat file for an access check.
type ChatFile struct {
	Workspace types.IDV7
	Chat      types.IDV7
	// Message is the message the file is attached to, nil before it is
	// sent.
	Message  *types.IDV7
	Uploader *types.IDV7
	// Removed is set once an edit took the file out of its message.
	Removed bool
}

// messagePayload is the payload of a text message or a poll.
type messagePayload struct {
	Voice   *Voice   `json:"voice,omitempty"`
	Actions []Action `json:"actions,omitempty"`
	// Dimmed has a bot's message shown greyed, once it is no longer to be
	// dealt with.
	Dimmed bool `json:"dimmed,omitempty"`
}

// CheckUpload tells whether the actor may register a file of `mimeType`
// for a chat: members of a writable chat only. A private chat only takes
// files the client encrypted, declared as [EncryptedFileMIME].
func (i *Instance) CheckUpload(ctx context.Context, workspace, chat types.IDV7, mimeType string, actor Actor) error {
	if err := i.RequireEnabled(ctx, workspace); err != nil {
		return err
	}
	c, err := i.requireMember(ctx, workspace, chat, actor)
	if err != nil {
		return err
	}
	if !writable(&c.Chat) {
		return ErrReadOnly
	}
	if err = i.checkBotReads(ctx, nil, &c.Chat, actor); err != nil {
		return err
	}
	if c.Visibility == repository.ChatVisibilityPrivate && files.NormalizeMIME(mimeType) != EncryptedFileMIME {
		return ErrEncryptedOnly
	}
	return nil
}

// CheckFileAccess tells whether the actor may read a chat file. Before it
// is sent, only its uploader may; then the chat's readers (its members,
// anyone for a public channel but those banned from it); once its
// message is deleted, only workspace admins, for data governance, each
// download recorded in the admin log. A file an edit took out of its message
// is read by those who read the edit history: its uploader, while a reader of
// the chat, then the chat's admins and workspace admins, recorded too. Any
// refusal is [ErrNoSuchFile].
func (i *Instance) CheckFileAccess(ctx context.Context, f ChatFile, actor Actor) error {
	if err := i.RequireEnabled(ctx, f.Workspace); err != nil {
		return err
	}
	if f.Message == nil {
		if f.Uploader != nil && *f.Uploader == actor.User {
			return nil
		}
		return ErrNoSuchFile
	}
	c, err := i.Get(ctx, f.Workspace, f.Chat, actor)
	if errors.Is(err, ErrNoSuchChat) {
		return ErrNoSuchFile
	}
	if err != nil {
		return err
	}
	row, err := i.message(ctx, i.db.Read().GetRepository(), &c.Chat, *f.Message)
	if errors.Is(err, ErrNoSuchMessage) {
		return ErrNoSuchFile
	}
	if err != nil {
		return err
	}
	switch {
	case row.DeletedAt.Valid && !actor.WorkspaceAdmin:
		return ErrNoSuchFile
	case row.DeletedAt.Valid:
		return i.logFileRead(ctx, &c, actor, "download_deleted_file", *f.Message)
	case f.Removed:
		return i.checkRemovedFile(ctx, &c, f, actor)
	}
	return i.checkFileReader(ctx, &c, actor)
}

// checkFileReader is checkReader, whose refusals are [ErrNoSuchFile].
func (i *Instance) checkFileReader(ctx context.Context, c *ChatWithMember, actor Actor) error {
	err := i.checkReader(ctx, c, actor)
	if errors.Is(err, ErrNotMember) || errors.Is(err, ErrBanned) {
		return ErrNoSuchFile
	}
	return err
}

// checkRemovedFile tells whether the actor may read a file an edit took out of
// its message, as they would read the edit history.
func (i *Instance) checkRemovedFile(ctx context.Context, c *ChatWithMember, f ChatFile, actor Actor) error {
	if !actor.WorkspaceAdmin {
		if err := i.checkFileReader(ctx, c, actor); err != nil {
			return err
		}
	}
	if f.Uploader != nil && *f.Uploader == actor.User && c.Membership != nil {
		return nil
	}
	if !actor.WorkspaceAdmin && !isChatAdmin(c.Membership) {
		return ErrNoSuchFile
	}
	return i.logFileRead(ctx, c, actor, "download_removed_file", *f.Message)
}

// logFileRead records in the admin log that an admin read a file the members
// no longer do.
func (i *Instance) logFileRead(
	ctx context.Context,
	c *ChatWithMember,
	actor Actor,
	action string,
	message types.IDV7,
) error {
	o, err := i.begin(ctx, nil)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if err = i.logAdminAction(ctx, o, &c.Chat, c.Membership, actor, repository.AdminLogActionRead,
		action, "message", message.String()); err != nil {
		return err
	}
	return o.commit(ctx)
}

// SweepOrphanFiles deletes, with their bytes, the files of chats that no
// longer exist: those whose removal after the chat deletion failed.
// Returns how many were deleted.
func (i *Instance) SweepOrphanFiles(ctx context.Context) (int, error) {
	ids, err := i.db.Read().GetRepository().SelectOrphanChatFiles(ctx, orphanFilesBatch)
	if err != nil {
		i.logger.Warn("failed to look up orphan chat files", zap.Error(err))
		return 0, db.Error(err)
	}
	return i.deleteFiles(ctx, ids), nil
}

// checkAttachments checks the attachments of a new message against the
// workspace limit, and a voice message's shape. Returns the files without
// duplicates.
func (i *Instance) checkAttachments(ctx context.Context, workspace types.IDV7, p SendParams) ([]types.IDV7, error) {
	ids := uniqueFiles(p.Files)
	if p.Voice != nil {
		if len(ids) != 1 || p.Voice.DurationMs <= 0 || p.Voice.DurationMs > MaxVoiceDurationMs ||
			len(p.Voice.Waveform) > MaxWaveformSamples ||
			slices.ContainsFunc(p.Voice.Waveform, func(v int) bool { return v < 0 || v > MaxWaveformValue }) {
			return nil, ErrInvalidVoice
		}
	}
	if len(ids) == 0 {
		return ids, nil
	}
	if err := i.checkFilesCount(ctx, workspace, len(ids)); err != nil {
		return nil, err
	}
	return ids, nil
}

// checkFilesCount checks how many files a message has against the workspace
// limit.
func (i *Instance) checkFilesCount(ctx context.Context, workspace types.IDV7, count int) error {
	maxFiles, err := i.workspaceSettings.Int(ctx, workspace, WorkspaceMessageMaxFiles)
	if err != nil {
		return err
	}
	if int64(count) > maxFiles {
		return &TooManyFilesError{Max: maxFiles}
	}
	return nil
}

// checkFiles checks that each file is a ready file the actor registered for
// the chat, that no message has, or that an edit took out of this very one;
// the audio file of a voice message.
func (i *Instance) checkFiles(ctx context.Context, o *op, c *Chat, ids []types.IDV7, p SendParams) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := o.q.SelectChatFilesForAttach(ctx, ids)
	if err != nil {
		i.logger.Warn("failed to load attachments", zap.Error(err))
		return db.Error(err)
	}
	byID := make(map[types.IDV7]*repository.SelectChatFilesForAttachRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	var refused []types.IDV7
	for _, id := range ids {
		if r := byID[id]; r == nil || !attachable(r, c, p.ID, p.Actor) {
			refused = append(refused, id)
		}
	}
	if len(refused) > 0 {
		return &InvalidFilesError{Files: refused}
	}
	for _, r := range rows {
		if c.Visibility == repository.ChatVisibilityPrivate && r.MimeType != EncryptedFileMIME {
			return ErrEncryptedOnly
		}
		if p.Voice != nil &&
			(!strings.HasPrefix(r.MimeType, "audio/") || r.SizeBytes > MaxVoiceSize(p.Voice.DurationMs)) {
			return ErrInvalidVoice
		}
	}
	return nil
}

// replaceFiles gives a message being edited its new files, in their order:
// those it keeps (of its current ones), and others it may attach. The ones it
// no longer has are marked as removed, not deleted. It tells whether anything
// changed.
func (i *Instance) replaceFiles(
	ctx context.Context,
	o *op,
	c *Chat,
	row *repository.ChatsMessage,
	current []Attachment,
	wanted []types.IDV7,
	actor Actor,
) (bool, error) {
	had := make([]types.IDV7, len(current))
	for j, f := range current {
		had[j] = f.ID
	}
	ids := uniqueFiles(wanted)
	if slices.Equal(had, ids) {
		return false, nil
	}
	payload, err := payloadOf(row)
	if err != nil {
		return false, err
	}
	if payload.Voice != nil {
		return false, ErrFilesFixed
	}
	// A message with more files than a limit lowered since may lose some.
	if len(ids) > len(had) {
		if err = i.checkFilesCount(ctx, c.Workspace, len(ids)); err != nil {
			return false, err
		}
	}
	added := without(ids, had)
	if err = i.checkFiles(ctx, o, c, added, SendParams{ID: row.ID, Actor: actor}); err != nil {
		return false, err
	}
	if err = o.q.DeleteChatMessageFiles(ctx, &repository.DeleteChatMessageFilesParams{
		Workspace: c.Workspace, Message: row.ID,
	}); err != nil {
		i.logger.Warn("failed to unlink attachments", zap.Error(err))
		return false, db.Error(err)
	}
	if removed := without(had, ids); len(removed) > 0 {
		if err = o.q.MarkChatFilesRemoved(ctx, &repository.MarkChatFilesRemovedParams{
			Ids: removed, Message: row.ID,
		}); err != nil {
			i.logger.Warn("failed to mark removed attachments", zap.Error(err))
			return false, db.Error(err)
		}
	}
	if err = i.takeFiles(ctx, o, c, row.ID, added, actor); err != nil {
		return false, err
	}
	return true, i.linkFiles(ctx, o, c, row.ID, ids)
}

// attachFiles attaches checked files to a new message, in their order.
// Another message taking one of them meanwhile is [ErrInvalidFile].
func (i *Instance) attachFiles(
	ctx context.Context,
	o *op,
	c *Chat,
	message types.IDV7,
	ids []types.IDV7,
	actor Actor,
) error {
	if err := i.takeFiles(ctx, o, c, message, ids, actor); err != nil {
		return err
	}
	return i.linkFiles(ctx, o, c, message, ids)
}

// takeFiles makes checked files those of a message, which shows them once
// they are linked to it ([Instance.linkFiles]).
func (i *Instance) takeFiles(
	ctx context.Context,
	o *op,
	c *Chat,
	message types.IDV7,
	ids []types.IDV7,
	actor Actor,
) error {
	if len(ids) == 0 {
		return nil
	}
	attached, err := o.q.AttachChatFiles(ctx, &repository.AttachChatFilesParams{
		Message:   message,
		Workspace: c.Workspace,
		Chat:      c.ID,
		Ids:       ids,
		Uploader:  actor.User,
	})
	if err != nil {
		i.logger.Warn("failed to attach files", zap.Error(err))
		return db.Error(err)
	}
	if attached != int64(len(ids)) {
		return ErrInvalidFile
	}
	return nil
}

// linkFiles puts files in a message, in their order.
func (i *Instance) linkFiles(ctx context.Context, o *op, c *Chat, message types.IDV7, ids []types.IDV7) error {
	if len(ids) == 0 {
		return nil
	}
	if err := o.q.InsertChatMessageFiles(ctx, &repository.InsertChatMessageFilesParams{
		Workspace: c.Workspace, Message: message, Files: ids,
	}); err != nil {
		i.logger.Warn("failed to link attachments", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// withFiles gives a message with its attachments.
func (i *Instance) withFiles(ctx context.Context, o *op, workspace types.IDV7, msg Message) (Message, error) {
	msgs := []Message{msg}
	if err := i.attachAttachments(ctx, o.q, workspace, msgs, false); err != nil {
		return Message{}, err
	}
	return msgs[0], nil
}

// attachAttachments loads the attachments of messages; deleted ones keep
// theirs hidden unless `reveal`.
func (i *Instance) attachAttachments(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	msgs []Message,
	reveal bool,
) error {
	ids := make([]types.IDV7, 0, len(msgs))
	for _, m := range msgs {
		if reveal || m.DeletedAt == nil {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.SelectChatMessagesFiles(ctx, &repository.SelectChatMessagesFilesParams{
		Workspace: workspace, Messages: ids,
	})
	if err != nil {
		i.logger.Warn("failed to load attachments", zap.Error(err))
		return db.Error(err)
	}
	byMessage := make(map[types.IDV7][]Attachment, len(ids))
	for _, r := range rows {
		byMessage[r.Message] = append(byMessage[r.Message], Attachment{
			ID:       r.ID,
			Name:     r.Name,
			MimeType: r.MimeType,
			Size:     r.SizeBytes,
			Width:    db.ToInt4PTR(r.Width),
			Height:   db.ToInt4PTR(r.Height),
		})
	}
	for j := range msgs {
		msgs[j].Files = byMessage[msgs[j].ID]
	}
	return nil
}

// deleteFiles deletes files with their bytes, logging failures: the orphan
// sweep retries them. Returns how many were deleted.
func (i *Instance) deleteFiles(ctx context.Context, ids []types.IDV7) int {
	deleted := 0
	for _, id := range ids {
		if err := i.files.Delete(ctx, id); err != nil && !errors.Is(err, files.ErrNoSuchFile) {
			i.logger.Warn("failed to delete chat file", zap.String("file", id.String()), zap.Error(err))
			continue
		}
		deleted++
	}
	return deleted
}

// attachable tells whether the actor may attach a file to a message of the
// chat.
func attachable(r *repository.SelectChatFilesForAttachRow, c *Chat, message types.IDV7, actor Actor) bool {
	free := !r.ChatMessage.Valid || (r.ChatMessage.IDV7 == message && r.RemovedAt.Valid)
	return free && r.Workspace == c.Workspace && r.Chat.Valid && r.Chat.IDV7 == c.ID &&
		r.Uploader.Valid && r.Uploader.IDV7 == actor.User && r.Status == repository.FileStatusReady
}

// uniqueFiles drops the repeated files of a list, in its order.
func uniqueFiles(files []types.IDV7) []types.IDV7 {
	ids := make([]types.IDV7, 0, len(files))
	for _, f := range files {
		if !slices.Contains(ids, f) {
			ids = append(ids, f)
		}
	}
	return ids
}

// without gives the files of a list that are not in another.
func without(files, other []types.IDV7) []types.IDV7 {
	return slices.DeleteFunc(slices.Clone(files), func(f types.IDV7) bool { return slices.Contains(other, f) })
}
