package chats

import (
	"context"
	"encoding/json"
	"fmt"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Events of system messages, in their `payload.event`.
const (
	SystemMembersAdded  = "members_added"
	SystemMemberJoined  = "member_joined"
	SystemMemberLeft    = "member_left"
	SystemMemberRemoved = "member_removed"
	SystemChatRenamed   = "chat_renamed"
	SystemChatArchived  = "chat_archived"
	SystemChatReopened  = "chat_unarchived"
	// SystemSecurityKeyChanged is the security notice of a private chat,
	// direct ones too, when a member's identity (signing key) changed.
	SystemSecurityKeyChanged = "security_key_changed"
	// SystemDeviceAdded is the security notice of a member's new device.
	SystemDeviceAdded = "device_added"
	// SystemDeviceRemoved is the security notice of a member's revoked
	// device.
	SystemDeviceRemoved = "device_removed"
	// SystemAccountRestored is the security notice of a member who
	// restored their account from their key backup.
	SystemAccountRestored = "account_restored"
	// SystemEncryptionRestarted is the notice of a private chat whose MLS
	// group restarted in a new generation, nobody being left to add
	// devices: `users` are the members who found it again, if any.
	SystemEncryptionRestarted = "encryption_restarted"
)

// SystemData is the payload of a system message: what happened, to whom,
// and who did it.
type SystemData struct {
	Event string       `json:"event"`
	Users []types.IDV7 `json:"users,omitempty"`
	By    *types.IDV7  `json:"by,omitempty"`
	Name  string       `json:"name,omitempty"`
	// Message is the message a pin or a closed poll is about.
	Message *types.IDV7 `json:"message,omitempty"`
}

// systemMessage posts a message telling the members what changed in the
// chat. It does not count as activity: the chat keeps its place in lists.
// Direct chats have none.
func (o *op) systemMessage(ctx context.Context, c *Chat, data SystemData) error {
	if c.Kind == repository.ChatKindDirect {
		return nil
	}
	return o.postSystem(ctx, c, data)
}

// postSystem posts a system message in any chat, direct ones included:
// security notices of private chats.
func (o *op) postSystem(ctx context.Context, c *Chat, data SystemData) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to encode system message: %w", err)
	}
	seq, err := o.nextSeq(ctx, c.Workspace, c.ID)
	if err != nil {
		return err
	}
	row, err := o.q.InsertChatMessage(ctx, &repository.InsertChatMessageParams{
		Workspace: c.Workspace,
		ID:        types.NewIDV7Random(),
		Chat:      c.ID,
		Seq:       seq,
		Kind:      repository.ChatMessageKindSystem,
		Mentions:  []types.IDV7{},
		Payload:   payload,
	})
	if err != nil {
		o.i.logger.Warn("failed to insert system message", zap.Error(err))
		return db.Error(err)
	}
	return o.writeEvent(ctx, c.Workspace, c.ID, seq, EventMessageCreated, messageFromDB(row, false), nil, nil)
}

// updateSystemMessages posts the system messages of a chat update: a
// rename, archiving or unarchiving.
func (o *op) updateSystemMessages(ctx context.Context, before, after *Chat, by types.IDV7) error {
	if after.Name != before.Name {
		if err := o.systemMessage(
			ctx,
			after,
			SystemData{Event: SystemChatRenamed, Name: after.Name, By: &by},
		); err != nil {
			return err
		}
	}
	if after.State == before.State {
		return nil
	}
	event := SystemChatReopened
	if after.State == repository.ChatStateArchived {
		event = SystemChatArchived
	}
	return o.systemMessage(ctx, after, SystemData{Event: event, By: &by})
}
