package chats

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchChat is returned for a chat that does not exist, or that the
	// actor cannot see.
	ErrNoSuchChat = errors.New("no such chat")
	// ErrNotMember is returned when the actor must be a member of the chat.
	ErrNotMember = errors.New("not a member of this chat")
	// ErrForbidden is returned when the actor's role does not allow the
	// action.
	ErrForbidden = errors.New("not allowed in this chat")
	// ErrInvalidName is returned for a missing or too long chat name.
	ErrInvalidName = errors.New("invalid chat name")
	// ErrInvalidDescription is returned for a too long description.
	ErrInvalidDescription = errors.New("invalid chat description")
	// ErrNameUsed is returned when another channel of the workspace has the
	// name, case-insensitively.
	ErrNameUsed = errors.New("channel name already used")
	// ErrNotWorkspaceMember is returned when adding someone who is not a
	// member of the workspace.
	ErrNotWorkspaceMember = errors.New("user is not a member of the workspace")
	// ErrBotInPrivate is returned when adding an integration's bot to a
	// private (end-to-end encrypted) chat, or opening a direct chat with
	// one: a bot holds no encryption keys.
	ErrBotInPrivate = errors.New("a bot cannot be in a private chat")
	// ErrGroupSize is returned when a group would have fewer than 3 people,
	// or more than the workspace allows.
	ErrGroupSize = errors.New("invalid group size")
	// ErrBanned is returned when a banned user joins or is added.
	ErrBanned = errors.New("user is banned from this chat")
	// ErrLastAdmin is returned when the last admin of a channel with other
	// members leaves or loses the role.
	ErrLastAdmin = errors.New("last admin of the channel")
	// ErrDefaultChannel is returned for what the workspace's default
	// channel refuses: leaving it, removing or banning a member, hiding,
	// archiving or deleting it, making it closed or private.
	ErrDefaultChannel = errors.New("the default channel cannot be left, hidden, archived, restricted nor deleted")
	// ErrReadOnly is returned when changing a closed or archived chat.
	ErrReadOnly = errors.New("chat is read-only")
	// ErrNotEditable is returned when changing what a kind of chat does not
	// allow (a direct chat's members, a topic's name).
	ErrNotEditable = errors.New("not editable for this kind of chat")
	// ErrPrivateUnavailable is returned when creating a private chat in a
	// workspace that does not allow them.
	ErrPrivateUnavailable = errors.New("private chats are not available")
	// ErrInvalidVisibility is returned for a visibility the chat kind does
	// not allow, or a change to or from private.
	ErrInvalidVisibility = errors.New("invalid chat visibility")
)

const (
	// MaxNameLength is the maximum length of a chat name, in characters.
	MaxNameLength = 80
	// MaxDescriptionLength is the maximum length of a chat description.
	MaxDescriptionLength = 1024
	// MinGroupMembers is the smallest group, the creator included.
	MinGroupMembers = 3
)

// Actor is who performs an action.
type Actor struct {
	User types.IDV7
	// WorkspaceAdmin is true when the actor administers the workspace.
	WorkspaceAdmin bool
	// Bot is true when the actor is an integration's bot, which never
	// sees a private (end-to-end encrypted) chat: it holds no keys.
	Bot bool
}

// Chat is a chat of a workspace.
type Chat struct {
	Workspace   types.IDV7
	ID          types.IDV7
	Kind        repository.ChatKind
	Visibility  repository.ChatVisibility
	State       repository.ChatState
	Name        string
	Description string
	CreatedBy   *types.IDV7
	SubjectType string
	SubjectID   *types.IDV7
	// SubjectNumber is the number of a task topic's task ("#123").
	SubjectNumber    *int64
	MembersCanInvite bool
	LastSeq          int64
	LastMessageAt    *time.Time
	MessagesCount    int64
	MembersCount     int64
	// MLSEpoch is the epoch of a private chat's MLS group; nil otherwise.
	MLSEpoch *int64
	// MLSGeneration is the generation of a private chat's MLS group: it
	// restarts when no active member is left; nil for other chats.
	MLSGeneration *int64
	// IsDefault tells the workspace's default channel, "General": every
	// member is in it, and it is never left, hidden, archived, made closed
	// or private, nor deleted.
	IsDefault bool
	// Peer is, in a direct chat, the member who is not the reader, also
	// once they left the workspace; the reader in a chat with oneself. Members holds both instead for a reader
	// who is not a member (a workspace admin). Both nil for other kinds.
	Peer      *types.IDV7
	Members   []types.IDV7
	CreatedAt time.Time
	UpdatedAt time.Time
	// withSelf tells a direct chat with oneself (notes to self), from its
	// key: not one whose other person's membership is gone (erased).
	withSelf bool
	// directKey is a direct chat's pair of members.
	directKey string
}

// Member is a member of a chat.
type Member struct {
	Workspace   types.IDV7                `json:"-"`
	Chat        types.IDV7                `json:"chat"`
	User        types.IDV7                `json:"user"`
	Role        repository.ChatMemberRole `json:"role"`
	JoinedAt    time.Time                 `json:"joined_at"`
	LastReadSeq int64                     `json:"last_read_seq"`
	Notify      repository.ChatNotify     `json:"notify"`
	// Muted tells a mute still in force; MutedUntil is its end, nil for a
	// mute until the member turns it back on.
	Muted      bool       `json:"muted"`
	MutedUntil *time.Time `json:"muted_until,omitempty"`
	Hidden     bool       `json:"hidden"`
	// Pending tells a member of a private chat whose devices are not in its
	// MLS group yet: they read nothing until an admin's client adds them.
	Pending bool `json:"pending,omitempty"`
}

// ChatWithMember is a chat with the actor's membership, nil when the actor
// is not a member.
type ChatWithMember struct {
	Chat

	Membership *Member
}

func chatFromDB(r *repository.Chat) Chat {
	c := Chat{
		Workspace:        r.Workspace,
		ID:               r.ID,
		Kind:             r.Kind,
		Visibility:       r.Visibility,
		State:            r.State,
		Name:             db.ToString(r.Name),
		Description:      db.ToString(r.Description),
		SubjectType:      db.ToString(r.SubjectType),
		MembersCanInvite: r.MembersCanInvite,
		LastSeq:          r.LastSeq,
		LastMessageAt:    db.ToTimePTR(r.LastMessageAt),
		MessagesCount:    r.MessagesCount,
		MLSEpoch:         db.ToInt8PTR(r.MlsEpoch),
		IsDefault:        r.IsDefault,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
	if r.MlsEpoch.Valid {
		c.MLSGeneration = new(r.MlsGeneration)
	}
	c.CreatedBy = idPTR(r.CreatedBy)
	c.SubjectID = idPTR(r.SubjectID)
	c.SubjectNumber = db.ToInt8PTR(r.SubjectNumber)
	c.directKey = db.ToString(r.DirectKey)
	c.withSelf = isSelfKey(c.directKey)
	return c
}

func memberFromDB(r *repository.ChatsMember) Member {
	until := db.ToTimePTR(r.MutedUntil)
	muted := r.Muted && (until == nil || until.After(time.Now()))
	if !muted {
		until = nil
	}
	return Member{
		Workspace:   r.Workspace,
		Chat:        r.Chat,
		User:        r.User,
		Role:        r.Role,
		JoinedAt:    r.JoinedAt,
		LastReadSeq: r.LastReadSeq,
		Notify:      r.Notify,
		Muted:       muted,
		MutedUntil:  until,
		Hidden:      r.Hidden,
		Pending:     r.MlsPending,
	}
}

// cleanName trims a name and checks its length; `required` refuses an
// empty one.
func cleanName(name string, required bool) (string, error) {
	name = strings.TrimSpace(name)
	if (required && name == "") || utf8.RuneCountInString(name) > MaxNameLength {
		return "", ErrInvalidName
	}
	return name, nil
}

func checkDescription(description string) error {
	if utf8.RuneCountInString(description) > MaxDescriptionLength {
		return ErrInvalidDescription
	}
	return nil
}

// directKey identifies the direct chat of a pair, whatever the order.
func directKey(a, b types.IDV7) string {
	sa, sb := a.String(), b.String()
	if sa > sb {
		sa, sb = sb, sa
	}
	return sa + ":" + sb
}

// otherOf is the member of a direct chat who is not user: nil for other
// kinds and a chat with oneself.
func otherOf(c *Chat, user types.IDV7) *types.IDV7 {
	a, b, ok := strings.Cut(c.directKey, ":")
	if c.Kind != repository.ChatKindDirect || !ok || a == b {
		return nil
	}
	other := a
	if a == user.String() {
		other = b
	}
	id, err := types.NewIDV7(other)
	if err != nil || id == user {
		return nil
	}
	return &id
}

// isSelfKey tells whether a direct chat's key pairs a user with
// themself: a chat with oneself.
func isSelfKey(key string) bool {
	a, b, ok := strings.Cut(key, ":")
	return ok && a == b
}

// active tells whether a membership gives access to the chat's content:
// a member, not pending.
func active(m *Member) bool {
	return m != nil && !m.Pending
}

// isChatAdmin tells whether a membership administers a channel.
func isChatAdmin(m *Member) bool {
	return m != nil && m.Role == repository.ChatMemberRoleAdmin
}

// canManage tells whether the actor can manage a chat: rename, archive,
// delete, change roles, remove or ban members, delete any message. Channel
// and topic admins (project admins) and workspace admins can; in a group,
// any member renames, only workspace admins remove; direct chats are not
// managed. Each action still checks what the chat kind allows.
func canManage(c *Chat, m *Member, a Actor) bool {
	switch c.Kind {
	case repository.ChatKindChannel, repository.ChatKindTopic:
		return a.WorkspaceAdmin || isChatAdmin(m)
	case repository.ChatKindGroup:
		return a.WorkspaceAdmin
	case repository.ChatKindDirect:
		return false
	}
	return false
}

// canSee tells whether the actor can see a chat's details: members, a
// public channel's directory entry, and workspace admins. A bot never sees
// a private chat.
func canSee(c *Chat, m *Member, a Actor) bool {
	if a.Bot && c.Visibility == repository.ChatVisibilityPrivate {
		return false
	}
	return m != nil || a.WorkspaceAdmin || isPublicChannel(c)
}

// isPublicChannel tells whether a chat is a public channel: anyone in the
// workspace sees and reads it.
func isPublicChannel(c *Chat) bool {
	return c.Kind == repository.ChatKindChannel && c.Visibility == repository.ChatVisibilityPublic
}

// writable tells whether a chat accepts changes.
func writable(c *Chat) bool {
	return c.State == repository.ChatStateOpen
}
