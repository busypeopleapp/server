package chats

import (
	"context"

	"github.com/jackc/pgx/v5"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
)

// Apps gives the outputs of the AI apps content was written with.
type Apps interface {
	Outputs(ctx context.Context, marks ...*viaapp.Mark) []*viaapprest.ViaAppOutput
}

// Guests invites people from outside the workspace to calls.
type Guests interface {
	CallInvitations(
		ctx context.Context,
		workspace, chat, call types.IDV7,
		actor module.Actor,
	) ([]guests.Invitation, error)
	InviteToCall(
		ctx context.Context,
		workspace, chat, call types.IDV7,
		actor module.Actor,
		emails []string,
	) ([]guests.Invitation, error)
	RevokeCallInvitation(
		ctx context.Context,
		workspace, chat, call types.IDV7,
		actor module.Actor,
		id types.IDV7,
	) error
}

// Chats is the subset of the chats handler used by the resource.
type Chats interface {
	RequireEnabled(ctx context.Context, workspace types.IDV7) error
	CreateChannel(ctx context.Context, p module.CreateChannelParams, tx ...pgx.Tx) (module.ChatWithMember, error)
	CreateGroup(ctx context.Context, p module.CreateGroupParams, tx ...pgx.Tx) (module.ChatWithMember, error)
	OpenDirect(
		ctx context.Context,
		workspace types.IDV7,
		actor module.Actor,
		other types.IDV7,
		tx ...pgx.Tx,
	) (module.ChatWithMember, error)
	Get(ctx context.Context, workspace, id types.IDV7, actor module.Actor, tx ...pgx.Tx) (module.ChatWithMember, error)
	ListMine(ctx context.Context, workspace, user types.IDV7, p module.ListParams) ([]module.ChatWithMember, error)
	Directory(
		ctx context.Context,
		workspace, user types.IDV7,
		name string,
		byMembers bool,
		offset, limit int32,
	) ([]module.DirectoryEntry, int64, error)
	ListMembers(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor module.Actor,
		offset, limit int32,
	) ([]module.Member, int64, error)
	Update(
		ctx context.Context,
		workspace, id types.IDV7,
		p module.UpdateParams,
		tx ...pgx.Tx,
	) (module.ChatWithMember, error)
	Delete(ctx context.Context, workspace, id types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	AddMembers(
		ctx context.Context,
		workspace, chat types.IDV7,
		users []types.IDV7,
		actor module.Actor,
		tx ...pgx.Tx,
	) ([]types.IDV7, error)
	Join(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.ChatWithMember, error)
	Leave(ctx context.Context, workspace, chat types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	RemoveMember(ctx context.Context, workspace, chat, user types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	SetRole(
		ctx context.Context,
		workspace, chat, user types.IDV7,
		role repository.ChatMemberRole,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.Member, error)
	Ban(ctx context.Context, workspace, chat, user types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	Unban(ctx context.Context, workspace, chat, user types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	ListBans(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor module.Actor,
		offset, limit int32,
	) ([]module.Ban, int64, error)
	UpdatePrefs(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor module.Actor,
		p module.PrefsParams,
		tx ...pgx.Tx,
	) (module.Member, error)
	Send(ctx context.Context, workspace, chat types.IDV7, p module.SendParams, tx ...pgx.Tx) (module.Message, error)
	EditMessage(
		ctx context.Context,
		workspace, chat, id types.IDV7,
		p module.EditParams,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.Message, error)
	EditEncrypted(
		ctx context.Context,
		workspace, chat, id types.IDV7,
		e module.EncryptedEdit,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.Message, error)
	UseAction(
		ctx context.Context,
		workspace, chat, message types.IDV7,
		key string,
		actor module.Actor,
		tx ...pgx.Tx,
	) error
	OpenForm(
		ctx context.Context,
		workspace, chat, message types.IDV7,
		key string,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.BotForm, bool, error)
	Form(ctx context.Context, workspace, id types.IDV7, actor module.Actor, tx ...pgx.Tx) (module.BotForm, error)
	SubmitForm(
		ctx context.Context,
		workspace, id types.IDV7,
		s module.FormSubmission,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.BotForm, error)
	CancelForm(ctx context.Context, workspace, id types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	AnswerForm(
		ctx context.Context,
		workspace, id types.IDV7,
		a *forms.Answer,
		actor module.Actor,
		tx ...pgx.Tx,
	) error
	DeleteMessage(ctx context.Context, workspace, chat, id types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	PostCommit(ctx context.Context, workspace, chat types.IDV7, p module.CommitParams, tx ...pgx.Tx) (int64, error)
	Commits(
		ctx context.Context,
		workspace, chat types.IDV7,
		from int64,
		limit int32,
		actor module.Actor,
	) ([]module.Commit, error)
	Welcomes(
		ctx context.Context,
		workspace, device types.IDV7,
		limit int32,
		actor module.Actor,
	) ([]module.Welcome, error)
	AckWelcome(ctx context.Context, workspace, device, id types.IDV7, actor module.Actor) error
	Messages(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor module.Actor,
		p module.MessagesParams,
	) ([]module.Message, error)
	Thread(
		ctx context.Context,
		workspace, chat, root types.IDV7,
		actor module.Actor,
		after int64,
		limit int32,
	) (module.Message, []module.Message, error)
	MessageEdits(
		ctx context.Context,
		workspace, chat, id types.IDV7,
		actor module.Actor,
	) (module.MessageHistory, error)
	AddReaction(
		ctx context.Context,
		workspace, chat, message types.IDV7,
		emoji string,
		actor module.Actor,
		tx ...pgx.Tx,
	) error
	RemoveReaction(
		ctx context.Context,
		workspace, chat, message types.IDV7,
		emoji string,
		actor module.Actor,
		tx ...pgx.Tx,
	) error
	MarkRead(
		ctx context.Context,
		workspace, chat types.IDV7,
		seq int64,
		actor module.Actor,
		tx ...pgx.Tx,
	) (int64, error)
	MarkThreadRead(
		ctx context.Context,
		workspace, chat, root types.IDV7,
		seq int64,
		actor module.Actor,
		tx ...pgx.Tx,
	) (int64, error)
	Sync(ctx context.Context, workspace, user types.IDV7) ([]module.SyncEntry, error)
	Events(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor module.Actor,
		after int64,
		limit int32,
	) ([]module.Event, bool, error)
	OpenTopic(
		ctx context.Context,
		workspace, task types.IDV7,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.ChatWithMember, error)
	Search(
		ctx context.Context,
		workspace types.IDV7,
		actor module.Actor,
		p module.SearchParams,
	) ([]module.SearchResult, bool, error)
	Backgrounds(ctx context.Context, workspace types.IDV7, actor module.Actor) ([]module.Background, error)
	AddBackground(
		ctx context.Context,
		workspace, file types.IDV7,
		shared bool,
		actor module.Actor,
	) (module.Background, error)
	SetBackgroundShared(
		ctx context.Context,
		workspace, id types.IDV7,
		shared bool,
		actor module.Actor,
	) (module.Background, error)
	DeleteBackground(ctx context.Context, workspace, id types.IDV7, actor module.Actor) error
	PinMessage(ctx context.Context, workspace, chat, message types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	UnpinMessage(ctx context.Context, workspace, chat, message types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	Pins(ctx context.Context, workspace, chat types.IDV7, actor module.Actor) ([]module.Pin, error)
	Vote(
		ctx context.Context,
		workspace, chat, message types.IDV7,
		options []int,
		actor module.Actor,
		tx ...pgx.Tx,
	) error
	ClosePoll(ctx context.Context, workspace, chat, message types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	AddPollOption(
		ctx context.Context,
		workspace, chat, message types.IDV7,
		text string,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.AddedPollOption, error)
	EmailMode(ctx context.Context, workspace, user types.IDV7) (repository.ChatEmailMode, error)
	SetEmailMode(
		ctx context.Context,
		workspace, user types.IDV7,
		mode repository.ChatEmailMode,
		tx ...pgx.Tx,
	) (repository.ChatEmailMode, error)
	StartCall(
		ctx context.Context,
		workspace, chat types.IDV7,
		kind repository.ChatCallKind,
		device string,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.CallAccess, error)
	JoinCall(
		ctx context.Context,
		workspace, chat, id types.IDV7,
		device string,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.CallAccess, error)
	LeaveCall(
		ctx context.Context,
		workspace, chat, id types.IDV7,
		device string,
		actor module.Actor,
		tx ...pgx.Tx,
	) error
	DeclineCall(ctx context.Context, workspace, chat, id types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	EndCall(ctx context.Context, workspace, chat, id types.IDV7, actor module.Actor, tx ...pgx.Tx) error
	InviteBot(
		ctx context.Context,
		workspace, chat, id types.IDV7,
		params module.InviteBotParams,
		actor module.Actor,
	) (module.BotInvitation, error)
	RemoveBot(ctx context.Context, workspace, chat, id, bot types.IDV7, actor module.Actor) error
	CallConsents(
		ctx context.Context,
		workspace, chat, id types.IDV7,
		reader module.CallReader,
	) ([]module.CallConsent, error)
	AnswerCallBot(
		ctx context.Context,
		workspace, chat, id, bot types.IDV7,
		answer repository.ChatCallBotAnswer,
		reader module.CallReader,
	) (module.CallConsent, error)
	OngoingCall(ctx context.Context, workspace, chat types.IDV7, actor module.Actor) (module.Call, error)
	Calls(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor module.Actor,
		offset, limit int32,
	) ([]module.Call, error)
}
