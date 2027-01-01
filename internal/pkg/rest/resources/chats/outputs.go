package chats

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/guestsrest"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// MemberOutput is a member of a chat.
type MemberOutput struct {
	User        types.IDV7 `json:"user"                  description:"Identifier of the member"                                                                validate:"required"`
	Role        string     `json:"role"                  description:"admin or member"                                                                         validate:"required,oneof=admin member"`
	JoinedAt    time.Time  `json:"joined_at"             description:"When the member joined"                                                                  validate:"required"`
	LastReadSeq uint64     `json:"last_read_seq"         description:"Last change of the chat the member has read"`
	Notify      string     `json:"notify"                description:"Notifications: all, mentions or none"                                                    validate:"required,oneof=all mentions none"`
	Muted       bool       `json:"muted"                 description:"Notifications are muted"`
	MutedUntil  *time.Time `json:"muted_until,omitempty" description:"End of the mute; absent while muted, the mute lasts until turned back on"`
	Hidden      bool       `json:"hidden"                description:"The member hid the chat from their list"`
	Pending     bool       `json:"pending,omitempty"     description:"In a private chat, the member's devices are not in its MLS group yet: they read nothing"`
}

// ChatOutput is a chat.
type ChatOutput struct {
	ID               types.IDV7    `json:"id"                        validate:"required"`
	Kind             string        `json:"kind"                      validate:"required,oneof=direct group channel topic" description:"direct, group, channel or topic"`
	Visibility       string        `json:"visibility"                validate:"required,oneof=public closed private"      description:"public, closed or private"`
	State            string        `json:"state"                     validate:"required,oneof=open closed archived"       description:"open, closed (read-only) or archived"`
	Name             string        `json:"name,omitempty"                                                                 description:"Name; empty for direct chats and unnamed groups"`
	Description      string        `json:"description,omitempty"                                                          description:"Description"`
	CreatedBy        *types.IDV7   `json:"created_by,omitempty"                                                           description:"Who created the chat"`
	SubjectType      string        `json:"subject_type,omitempty"                                                         description:"Kind of subject of a topic (task)"`
	SubjectID        *types.IDV7   `json:"subject_id,omitempty"                                                           description:"Subject of a topic"`
	SubjectNumber    *uint64       `json:"subject_number,omitempty"                                                       description:"Number of a task topic's task, for links to it"`
	MembersCanInvite bool          `json:"members_can_invite"                                                             description:"Whether channel members can invite others"`
	IsDefault        bool          `json:"is_default"                                                                     description:"The workspace's default channel (General, renamable): every member is in it, first in lists; it cannot be left, hidden, archived, made closed or private, nor deleted"`
	LastSeq          uint64        `json:"last_seq"                                                                       description:"Number of the chat's last change"`
	LastMessageAt    *time.Time    `json:"last_message_at,omitempty"                                                      description:"When the last message was posted"`
	MessagesCount    uint64        `json:"messages_count"                                                                 description:"Number of messages"`
	MembersCount     uint64        `json:"members_count"                                                                  description:"Number of members"`
	MLSEpoch         *uint64       `json:"mls_epoch,omitempty"                                                            description:"Epoch of a private chat's MLS group"`
	MLSGeneration    *uint64       `json:"mls_generation,omitempty"                                                       description:"Generation of a private chat's MLS group: it restarts, at epoch 0, when no active member is left to add devices"`
	Peer             *types.IDV7   `json:"peer,omitempty"                                                                 description:"In a direct chat, the other member (who it is with), also once they left the workspace; the reader in a chat with oneself; null once the other member's data was erased; absent for other kinds and for workspace admins who are not members"`
	Members          []types.IDV7  `json:"members,omitempty"                                                              description:"In a direct chat read by a workspace admin who is not a member, both members; absent otherwise"`
	CreatedAt        time.Time     `json:"created_at"                validate:"required"`
	UpdatedAt        time.Time     `json:"updated_at"                validate:"required"`
	Membership       *MemberOutput `json:"membership,omitempty"                                                           description:"The caller's membership; absent when not a member"`
}

// ListOutput lists chats.
type ListOutput struct {
	List []ChatOutput `json:"list" description:"Chats, most recently active first" validate:"required"`
}

// DirectoryEntryOutput is a public channel of the directory.
type DirectoryEntryOutput struct {
	ChatOutput

	IsMember bool `json:"is_member" description:"Whether the caller is a member"`
}

// DirectoryOutput lists public channels.
type DirectoryOutput struct {
	List []DirectoryEntryOutput `json:"list" description:"Public channels, in the requested order" validate:"required"`
}

// MembersOutput lists members.
type MembersOutput struct {
	List []MemberOutput `json:"list" description:"Members, admins first" validate:"required"`
}

// BanOutput is a user banned from a channel.
type BanOutput struct {
	User      types.IDV7  `json:"user"                description:"Identifier of the banned user" validate:"required"`
	BannedBy  *types.IDV7 `json:"banned_by,omitempty" description:"Who banned them"`
	CreatedAt time.Time   `json:"created_at"          description:"When they were banned"         validate:"required"`
}

// BansOutput is a page of a channel's bans.
type BansOutput struct {
	List []BanOutput `json:"list" description:"Bans, most recent first" validate:"required"`
}

// AddedMembersOutput tells who was added.
type AddedMembersOutput struct {
	Added []types.IDV7 `json:"added" description:"People actually added; members already present are left out" validate:"required"`
}

func getMemberOutput(m module.Member) MemberOutput {
	return MemberOutput{
		User:        m.User,
		Role:        string(m.Role),
		JoinedAt:    m.JoinedAt,
		LastReadSeq: numbers.Unsigned[uint64](m.LastReadSeq),
		Notify:      string(m.Notify),
		Muted:       m.Muted,
		MutedUntil:  m.MutedUntil,
		Hidden:      m.Hidden,
		Pending:     m.Pending,
	}
}

func getChatOutput(c module.ChatWithMember) ChatOutput {
	out := ChatOutput{
		ID:               c.ID,
		Kind:             string(c.Kind),
		Visibility:       string(c.Visibility),
		State:            string(c.State),
		Name:             c.Name,
		Description:      c.Description,
		CreatedBy:        c.CreatedBy,
		SubjectType:      c.SubjectType,
		SubjectID:        c.SubjectID,
		SubjectNumber:    numbers.UnsignedPTR[uint64](c.SubjectNumber),
		MembersCanInvite: c.MembersCanInvite,
		IsDefault:        c.IsDefault,
		LastSeq:          numbers.Unsigned[uint64](c.LastSeq),
		LastMessageAt:    c.LastMessageAt,
		MessagesCount:    numbers.Unsigned[uint64](c.MessagesCount),
		MembersCount:     numbers.Unsigned[uint64](c.MembersCount),
		MLSEpoch:         numbers.UnsignedPTR[uint64](c.MLSEpoch),
		MLSGeneration:    numbers.UnsignedPTR[uint64](c.MLSGeneration),
		Peer:             c.Peer,
		Members:          c.Members,
		CreatedAt:        c.CreatedAt,
		UpdatedAt:        c.UpdatedAt,
	}
	if c.Membership != nil {
		m := getMemberOutput(*c.Membership)
		out.Membership = &m
	}
	return out
}

// MessageOutput is a chat message. A deleted message is a tombstone,
// without content.
type MessageOutput struct {
	ID                 types.IDV7               `json:"id"                             validate:"required"`
	Chat               types.IDV7               `json:"chat"                           validate:"required"                                           description:"The chat of the message"`
	Seq                uint64                   `json:"seq"                                                                                          description:"Number of the change that created the message"`
	Author             *types.IDV7              `json:"author,omitempty"                                                                             description:"Author; absent for system messages"`
	Kind               string                   `json:"kind"                           validate:"required,oneof=text system encrypted call poll gif" description:"text, system, encrypted, call or poll (gif is reserved)"`
	Body               string                   `json:"body,omitempty"                                                                               description:"Text in light Markdown"`
	Mentions           []types.IDV7             `json:"mentions,omitempty"                                                                           description:"Members mentioned"`
	MentionChannel     bool                     `json:"mention_channel,omitempty"                                                                    description:"Mentions every member (@channel)"`
	MentionHere        bool                     `json:"mention_here,omitempty"                                                                       description:"Mentions the members online (@here)"`
	Payload            json.RawMessage          `json:"payload,omitempty"                                                                            description:"System messages: event, users, by and name. Voice messages: voice.duration_ms and voice.waveform. Messages of bots: actions, their buttons, each with name (by locale), style, icon (name of Lucide, and position when it is right), target (as posted, with the number of a task, the calendar of an event, and the form of a button that opens one; none for a disabled button), disabled, expires_at, once, and used (by, at) for a callback or a form that worked once; and dimmed (true) for one to show greyed, as no longer to be dealt with"`
	ThreadRoot         *types.IDV7              `json:"thread_root,omitempty"                                                                        description:"Thread the message replies in"`
	ReplyTo            *types.IDV7              `json:"reply_to,omitempty"                                                                           description:"Message quoted"`
	ThreadRepliesCount uint32                   `json:"thread_replies_count,omitempty"                                                               description:"Replies in the message's thread"`
	UnreadReplies      uint32                   `json:"unread_replies,omitempty"                                                                     description:"For a thread the caller follows: the replies by others they have not read, up to 100"`
	ThreadLastReplyAt  *time.Time               `json:"thread_last_reply_at,omitempty"                                                               description:"When the last thread reply was posted"`
	EditedAt           *time.Time               `json:"edited_at,omitempty"                                                                          description:"When the message was last edited"`
	DeletedAt          *time.Time               `json:"deleted_at,omitempty"                                                                         description:"When the message was deleted"`
	DeletedBy          *types.IDV7              `json:"deleted_by,omitempty"                                                                         description:"Who deleted it; only in the edit history, for workspace admins"`
	CreatedAt          time.Time                `json:"created_at"                     validate:"required"`
	Files              []AttachmentOutput       `json:"files,omitzero"                                                                               description:"Attachments, in order; read them through the file routes. The answer of an edit always has them, even none"`
	Pinned             bool                     `json:"pinned,omitempty"                                                                             description:"Whether the message is pinned"`
	Poll               *PollOutput              `json:"poll,omitempty"                                                                               description:"A poll's options and results"`
	Reactions          []ReactionOutput         `json:"reactions,omitempty"                                                                          description:"Reactions, in the order the emoji were first used"`
	Ciphertext         []byte                   `json:"ciphertext,omitempty"                                                                         description:"Encrypted message (base64), in private chats"`
	Epoch              *uint64                  `json:"epoch,omitempty"                                                                              description:"MLS epoch whose keys open the ciphertext"`
	Generation         *uint64                  `json:"generation,omitempty"                                                                         description:"MLS group generation whose keys open the ciphertext, with the epoch"`
	ViaApp             *viaapprest.ViaAppOutput `json:"via_app"                                                                                      description:"The AI app the message was written with, through MCP, acting as its author; null when the author wrote it in BusyPeople, and always in private chats"`
}

// AttachmentOutput is a file attached to a message.
type AttachmentOutput struct {
	ID       types.IDV7 `json:"id"               description:"Identifier of the file" validate:"required"`
	Name     string     `json:"name"             description:"File name"              validate:"required"`
	MimeType string     `json:"mime_type"        description:"Media type"             validate:"required"`
	Size     uint64     `json:"size"             description:"Size in bytes"`
	Width    *uint32    `json:"width,omitempty"  description:"Image width in pixels"`
	Height   *uint32    `json:"height,omitempty" description:"Image height in pixels"`
}

// PollOptionOutput is an option of a poll.
type PollOptionOutput struct {
	Text   string       `json:"text"             description:"The option"                                               validate:"required"`
	Votes  uint         `json:"votes"            description:"Number of votes"`
	Voters []types.IDV7 `json:"voters,omitempty" description:"Who chose it, earliest first; absent for anonymous polls"`
}

// PollOptionAddedOutput is an option added to a poll.
type PollOptionAddedOutput struct {
	Index uint   `json:"index" description:"Index of the option, to vote for it"`
	Text  string `json:"text"  description:"The option, trimmed"                 validate:"required"`
}

// PollOutput is a poll with its results.
type PollOutput struct {
	Options     []PollOptionOutput `json:"options"             description:"Options, in order"                        validate:"required"`
	Multiple    bool               `json:"multiple"            description:"Whether several options can be chosen"`
	Anonymous   bool               `json:"anonymous"           description:"Whether voters are hidden"`
	OpenOptions bool               `json:"open_options"        description:"Whether those who answer can add options"`
	ClosesAt    *time.Time         `json:"closes_at,omitempty" description:"When the poll closes"`
	ClosedAt    *time.Time         `json:"closed_at,omitempty" description:"When the poll was closed early"`
	Closed      bool               `json:"closed"              description:"Whether votes are over"`
	MyVotes     []uint             `json:"my_votes,omitempty"  description:"Indexes of the options the caller chose"`
}

// PinOutput is a pinned message.
type PinOutput struct {
	Message  MessageOutput `json:"message"             description:"The pinned message" validate:"required"`
	PinnedBy *types.IDV7   `json:"pinned_by,omitempty" description:"Who pinned it"`
	PinnedAt time.Time     `json:"pinned_at"           description:"When it was pinned" validate:"required"`
}

// PinsOutput lists pinned messages.
type PinsOutput struct {
	List []PinOutput `json:"list" description:"Pinned messages, most recently pinned first" validate:"required"`
}

// ReactionOutput is an emoji on a message.
type ReactionOutput struct {
	Emoji string       `json:"emoji" description:"One Unicode emoji, or :shortcode: of a custom emoji" validate:"required"`
	Users []types.IDV7 `json:"users" description:"Who reacted with it, earliest first"                 validate:"required"`
}

// ReadOutput is a read position.
type ReadOutput struct {
	LastReadSeq uint64 `json:"last_read_seq" description:"The caller's read position after the change"`
}

// EventOutput is a change of a chat.
type EventOutput struct {
	Seq  uint64          `json:"seq"            description:"Number of the change"                                    validate:"required"`
	Type string          `json:"type"           description:"Kind of change: chat.*, member.*, message.*, reaction.*" validate:"required"`
	Data json.RawMessage `json:"data,omitempty" description:"The change, as the realtime chat.event frame carries it"`
}

// EventsOutput lists changes.
type EventsOutput struct {
	List []EventOutput `json:"list" description:"Changes, oldest first; changes for other users only are left out" validate:"required"`
	More bool          `json:"more" description:"Whether more changes follow the last one"`
}

// SyncEntryOutput is the state of one chat of the caller.
type SyncEntryOutput struct {
	Chat         types.IDV7  `json:"chat"              description:"Identifier of the chat"                                                                                                                                                                                                                                                                   validate:"required"`
	LastSeq      uint64      `json:"last_seq"          description:"Number of the chat's last change"`
	LastReadSeq  uint64      `json:"last_read_seq"     description:"The caller's read position"`
	Unread       uint32      `json:"unread"            description:"Unread messages by others on the main timeline, up to 100 (show 99+)"`
	Mentions     uint32      `json:"mentions"          description:"Unread messages mentioning the caller, @channel or @here, up to 100"`
	Threads      uint32      `json:"threads"           description:"Followed threads with unread replies, up to 100"`
	UnreadThread *types.IDV7 `json:"unread_thread"     description:"Root message of the followed thread with the most recent unread reply; null when threads is 0"`
	Devices      string      `json:"devices,omitempty" description:"Private chats: a digest of the members and their active encryption devices, which changes when a member joins or leaves, or adds or revokes a device. Compare it with the one of the last reconciliation of the chat's MLS group: reconcile only when it differs. Absent for other chats"`
}

// SyncOutput is the state of the caller's chats.
type SyncOutput struct {
	List []SyncEntryOutput `json:"list" description:"The caller's chats, most recently active first" validate:"required"`
}

// NotificationsOutput is the caller's chat notification preferences.
type NotificationsOutput struct {
	Email string `json:"email" description:"Emails about unread messages: batched, daily or off" validate:"required,oneof=batched daily off"`
}

// CallsOutput lists calls.
type CallsOutput struct {
	List []callsrest.CallOutput `json:"list" description:"Calls, most recent first" validate:"required"`
}

// CallGuestsOutput lists the people from outside the workspace invited to a
// call.
type CallGuestsOutput struct {
	List []guestsrest.InvitationOutput `json:"list" description:"Invitations, the last first" validate:"required"`
}

// SearchResultOutput is a message a search found, with its chat's name
// and kind.
type SearchResultOutput struct {
	MessageOutput

	ChatName string `json:"chat_name,omitempty" description:"Name of the message's chat"`
	ChatKind string `json:"chat_kind"           description:"Kind of the message's chat: channel or topic (others are never searched)" validate:"required,oneof=direct group channel topic"`
}

// SearchOutput lists the messages a search found.
type SearchOutput struct {
	List []SearchResultOutput `json:"list" description:"Messages found, newest or most relevant first" validate:"required"`
	More bool                 `json:"more" description:"Whether more results follow"`
}

// MessagesOutput lists messages.
type MessagesOutput struct {
	List []MessageOutput `json:"list" description:"Messages, oldest first" validate:"required"`
}

// ThreadOutput is a thread.
type ThreadOutput struct {
	Root    MessageOutput   `json:"root"    description:"The message the thread replies to" validate:"required"`
	Replies []MessageOutput `json:"replies" description:"Replies, oldest first"             validate:"required"`
}

// MessageEditOutput is a previous version of a message.
type MessageEditOutput struct {
	Version    uint32             `json:"version"              description:"Version number, from 1"                                                                                                                                                     validate:"required"`
	Body       string             `json:"body,omitempty"       description:"Text of this version"`
	Mentions   []types.IDV7       `json:"mentions,omitempty"   description:"Members mentioned"`
	Payload    json.RawMessage    `json:"payload,omitempty"    description:"What this version carried besides its text, as the payload of a message"`
	Files      []AttachmentOutput `json:"files,omitzero"       description:"The attachments this version had, in order, whether they still exist or not; absent when they were not kept (versions replaced before the server kept them, private chats)"`
	Ciphertext []byte             `json:"ciphertext,omitempty" description:"Encrypted version (base64), in private chats"`
	Epoch      *uint64            `json:"epoch,omitempty"      description:"MLS epoch whose keys open the ciphertext"`
	Generation *uint64            `json:"generation,omitempty" description:"MLS group generation whose keys open the ciphertext, with the epoch"`
	EditedBy   *types.IDV7        `json:"edited_by,omitempty"  description:"Who replaced this version"`
	EditedAt   time.Time          `json:"edited_at"            description:"When it was replaced"                                                                                                                                                       validate:"required"`
}

// MessageHistoryOutput is a message with its previous versions.
type MessageHistoryOutput struct {
	Message MessageOutput       `json:"message" description:"The message; a deleted one with its content" validate:"required"`
	Edits   []MessageEditOutput `json:"edits"   description:"Previous versions, oldest first"             validate:"required"`
}

func (r *Resources) searchResultOutput(ctx context.Context, res module.SearchResult) SearchResultOutput {
	return SearchResultOutput{
		MessageOutput: r.messageOutput(ctx, res.Message),
		ChatName:      res.ChatName,
		ChatKind:      string(res.ChatKind),
	}
}

// messageOutput is a message, with the AI app it was written with.
func (r *Resources) messageOutput(ctx context.Context, m module.Message) MessageOutput {
	out := getMessageOutput(m)
	out.ViaApp = r.apps.Outputs(ctx, m.ViaApp)[0]
	return out
}

// messageOutputs are messages, with the AI apps they were written with.
func (r *Resources) messageOutputs(ctx context.Context, list []module.Message) []MessageOutput {
	return slicesteroid.Map(list, func(m module.Message) MessageOutput { return r.messageOutput(ctx, m) })
}

func getMessageOutput(m module.Message) MessageOutput {
	return MessageOutput{
		ID:                 m.ID,
		Chat:               m.Chat,
		Seq:                numbers.Unsigned[uint64](m.Seq),
		Author:             m.Author,
		Kind:               string(m.Kind),
		Body:               m.Body,
		Mentions:           m.Mentions,
		MentionChannel:     m.MentionChannel,
		MentionHere:        m.MentionHere,
		Payload:            m.Payload,
		ThreadRoot:         m.ThreadRoot,
		ReplyTo:            m.ReplyTo,
		ThreadRepliesCount: numbers.Unsigned[uint32](m.ThreadRepliesCount),
		UnreadReplies:      numbers.Unsigned[uint32](m.UnreadReplies),
		ThreadLastReplyAt:  m.ThreadLastReplyAt,
		EditedAt:           m.EditedAt,
		DeletedAt:          m.DeletedAt,
		DeletedBy:          m.DeletedBy,
		CreatedAt:          m.CreatedAt,
		Files:              getAttachmentOutputs(m.Files),
		Reactions:          slicesteroid.Map(m.Reactions, getReactionOutput),
		Pinned:             m.Pinned,
		Poll:               getPollOutput(m.Poll),
		Ciphertext:         m.Ciphertext,
		Epoch:              numbers.UnsignedPTR[uint64](m.Epoch),
		Generation:         numbers.UnsignedPTR[uint64](m.Generation),
	}
}

// getAttachmentOutputs is nil without files, which leaves them out.
func getAttachmentOutputs(files []module.Attachment) []AttachmentOutput {
	if len(files) == 0 {
		return nil
	}
	return slicesteroid.Map(files, getAttachmentOutput)
}

func getAttachmentOutput(a module.Attachment) AttachmentOutput {
	return AttachmentOutput{
		ID:       a.ID,
		Name:     a.Name,
		MimeType: a.MimeType,
		Size:     numbers.Unsigned[uint64](a.Size),
		Width:    numbers.UnsignedPTR[uint32](a.Width),
		Height:   numbers.UnsignedPTR[uint32](a.Height),
	}
}

func getPollOutput(p *module.Poll) *PollOutput {
	if p == nil {
		return nil
	}
	out := &PollOutput{
		Multiple:    p.Multiple,
		Anonymous:   p.Anonymous,
		OpenOptions: p.OpenOptions,
		ClosesAt:    p.ClosesAt,
		ClosedAt:    p.ClosedAt,
		Closed:      p.Closed,
		MyVotes:     slicesteroid.Map(p.MyVotes, numbers.Unsigned[uint, int]),
	}
	for _, o := range p.Options {
		out.Options = append(
			out.Options,
			PollOptionOutput{Text: o.Text, Votes: numbers.Unsigned[uint](o.Votes), Voters: o.Voters},
		)
	}
	return out
}

func (r *Resources) pinOutput(ctx context.Context, p module.Pin) PinOutput {
	return PinOutput{Message: r.messageOutput(ctx, p.Message), PinnedBy: p.PinnedBy, PinnedAt: p.PinnedAt}
}

func getReactionOutput(r module.Reaction) ReactionOutput {
	return ReactionOutput{Emoji: r.Emoji, Users: r.Users}
}

func getEventOutput(e module.Event) EventOutput {
	return EventOutput{Seq: numbers.Unsigned[uint64](e.Seq), Type: e.Type, Data: e.Data}
}

func getSyncEntryOutput(e module.SyncEntry) SyncEntryOutput {
	return SyncEntryOutput{
		Chat:         e.Chat,
		LastSeq:      numbers.Unsigned[uint64](e.LastSeq),
		LastReadSeq:  numbers.Unsigned[uint64](e.LastReadSeq),
		Unread:       numbers.Unsigned[uint32](e.Unread),
		Mentions:     numbers.Unsigned[uint32](e.Mentions),
		Threads:      numbers.Unsigned[uint32](e.Threads),
		UnreadThread: e.UnreadThread,
		Devices:      e.Devices,
	}
}

func getMessageEditOutput(e module.MessageEdit) MessageEditOutput {
	out := MessageEditOutput{
		Version:    numbers.Unsigned[uint32](e.Version),
		Body:       e.Body,
		Mentions:   e.Mentions,
		Payload:    e.Payload,
		Ciphertext: e.Ciphertext,
		Epoch:      numbers.UnsignedPTR[uint64](e.Epoch),
		Generation: numbers.UnsignedPTR[uint64](e.Generation),
		EditedBy:   e.EditedBy,
		EditedAt:   e.EditedAt,
	}
	// None is told apart from not kept.
	if e.Files != nil {
		out.Files = slicesteroid.Map(e.Files, getAttachmentOutput)
	}
	return out
}

// CommitOutput is an MLS commit of a private chat.
type CommitOutput struct {
	Generation   uint64      `json:"generation"              description:"Generation of the group the commit belongs to"`
	Epoch        uint64      `json:"epoch"                   description:"Epoch the commit moved the group from"`
	Commit       []byte      `json:"commit"                  description:"MLS commit (base64)"                           validate:"required"`
	Sender       *types.IDV7 `json:"sender,omitempty"        description:"Who posted it"`
	SenderDevice *types.IDV7 `json:"sender_device,omitempty" description:"The device that made it"`
	CreatedAt    time.Time   `json:"created_at"                                                                          validate:"required"`
}

// CommitsOutput lists MLS commits.
type CommitsOutput struct {
	List []CommitOutput `json:"list" description:"Commits, oldest first" validate:"required"`
}

// EpochOutput is a private chat's MLS epoch after a commit.
type EpochOutput struct {
	Generation uint64 `json:"generation" description:"The group's generation"`
	Epoch      uint64 `json:"epoch"      description:"The group's new epoch"`
}

// WelcomeOutput is an MLS welcome waiting for a device.
type WelcomeOutput struct {
	ID         types.IDV7 `json:"id"         description:"Identifier of the welcome"                validate:"required"`
	Chat       types.IDV7 `json:"chat"       description:"The private chat it joins"                validate:"required"`
	Device     types.IDV7 `json:"device"     description:"The device"                               validate:"required"`
	Generation uint64     `json:"generation" description:"Generation of the group the device joins"`
	Epoch      uint64     `json:"epoch"      description:"Epoch the device joins the group at"`
	Welcome    []byte     `json:"welcome"    description:"MLS welcome (base64)"                     validate:"required"`
	CreatedAt  time.Time  `json:"created_at"                                                        validate:"required"`
}

// WelcomesOutput lists MLS welcomes.
type WelcomesOutput struct {
	List []WelcomeOutput `json:"list" description:"Welcomes, oldest first" validate:"required"`
}

func getCommitOutput(c module.Commit) CommitOutput {
	return CommitOutput{
		Generation:   numbers.Unsigned[uint64](c.Generation),
		Epoch:        numbers.Unsigned[uint64](c.Epoch),
		Commit:       c.Commit,
		Sender:       c.Sender,
		SenderDevice: c.SenderDevice,
		CreatedAt:    c.CreatedAt,
	}
}

func getWelcomeOutput(w module.Welcome) WelcomeOutput {
	return WelcomeOutput{
		ID:         w.ID,
		Chat:       w.Chat,
		Device:     w.Device,
		Generation: numbers.Unsigned[uint64](w.Generation),
		Epoch:      numbers.Unsigned[uint64](w.Epoch),
		Welcome:    w.Welcome,
		CreatedAt:  w.CreatedAt,
	}
}

func getBanOutput(b module.Ban) BanOutput {
	return BanOutput{User: b.User, BannedBy: b.BannedBy, CreatedAt: b.CreatedAt}
}

// BackgroundOutput is a custom call background.
type BackgroundOutput struct {
	ID        types.IDV7 `json:"id"               description:"Identifier of the background, its image file's: read it at /files/{id}/content" validate:"required"`
	Name      string     `json:"name"             description:"Name of the image file"                                                         validate:"required"`
	MimeType  string     `json:"mime_type"        description:"Media type of the image"                                                        validate:"required"`
	Size      uint64     `json:"size"             description:"Size of the image, in bytes"`
	Width     *uint32    `json:"width,omitempty"  description:"Width of the image, in pixels"`
	Height    *uint32    `json:"height,omitempty" description:"Height of the image, in pixels"`
	Owner     types.IDV7 `json:"owner"            description:"Who added it"                                                                   validate:"required"`
	Shared    bool       `json:"shared"           description:"Whether the whole workspace sees it"`
	CreatedAt time.Time  `json:"created_at"       description:"When it was added"                                                              validate:"required"`
}

// BackgroundsOutput lists call backgrounds.
type BackgroundsOutput struct {
	List []BackgroundOutput `json:"list" description:"The workspace's shared backgrounds and the caller's own, newest first" validate:"required"`
}

func getBackgroundOutput(b module.Background) BackgroundOutput {
	return BackgroundOutput{
		ID:        b.ID,
		Name:      b.Name,
		MimeType:  b.MimeType,
		Size:      numbers.Unsigned[uint64](b.Size),
		Width:     numbers.UnsignedPTR[uint32](b.Width),
		Height:    numbers.UnsignedPTR[uint32](b.Height),
		Owner:     b.Owner,
		Shared:    b.Shared,
		CreatedAt: b.CreatedAt,
	}
}

// FormOutput is a form of an integration that the caller opened.
type FormOutput struct {
	ID          types.IDV7                 `json:"id"          validate:"required" description:"Identifier of the form"`
	State       string                     `json:"state"       validate:"required" description:"waiting (for the integration), open (to fill in), done, canceled or failed (the integration gave no form)"`
	Submission  int32                      `json:"submission"                      description:"The last submission, 0 at first: the next one is this plus one"`
	Integration FormIntegrationOutput      `json:"integration" validate:"required" description:"Who asks"`
	Form        json.RawMessage            `json:"form"                            description:"The form to fill in, as described by the JSON Schema of the bot forms (pkg/integration/forms/protocol); null before the first one and at the end"`
	Values      json.RawMessage            `json:"values"                          description:"The last values submitted, by input id; null when there are none"`
	Errors      map[string]FormErrorOutput `json:"errors"                          description:"What the integration says is wrong, by input id; null when nothing is"`
	Message     map[string]string          `json:"message"                         description:"What the integration says, by locale; null when it says nothing"`
	Failure     *string                    `json:"failure"                         description:"timeout when the integration did not answer in time; null otherwise"`
	Open        json.RawMessage            `json:"open"                            description:"What to open once done, as the target of a button (type, id or url, number, calendar); null when there is nothing"`
	TimeZone    string                     `json:"time_zone"   validate:"required" description:"The time zone (IANA name) that today and now follow in the form: the caller's, else the workspace's, else UTC"`
	ExpiresAt   time.Time                  `json:"expires_at"  validate:"required" description:"When the form is deleted, unless it changes"`
}

// FormIntegrationOutput is the integration of a form.
type FormIntegrationOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required" description:"Identifier of the integration"`
	Name string     `json:"name"                     description:"Its name"`
}

// FormErrorOutput is what is wrong with an input.
type FormErrorOutput struct {
	Text map[string]string `json:"text" validate:"required" description:"What the integration says, by locale"`
}

// newFormOutput builds the output of a form.
func newFormOutput(f module.BotForm) (FormOutput, error) {
	out := FormOutput{
		ID: f.ID, State: string(f.State), Submission: f.Submission,
		Integration: FormIntegrationOutput{ID: f.Integration, Name: f.Name},
		Values:      f.Values, Message: f.Message, TimeZone: f.TimeZone, ExpiresAt: f.ExpiresAt,
	}
	if f.Failure != "" {
		out.Failure = &f.Failure
	}
	if len(f.Errors) > 0 {
		out.Errors = make(map[string]FormErrorOutput, len(f.Errors))
		for id, text := range f.Errors {
			out.Errors[id] = FormErrorOutput{Text: text}
		}
	}
	var err error
	if f.Form != nil {
		if out.Form, err = json.Marshal(f.Form); err != nil {
			return FormOutput{}, fmt.Errorf("failed to encode a form: %w", err)
		}
	}
	if f.Open != nil {
		if out.Open, err = json.Marshal(f.Open); err != nil {
			return FormOutput{}, fmt.Errorf("failed to encode what a form opens: %w", err)
		}
	}
	return out, nil
}
