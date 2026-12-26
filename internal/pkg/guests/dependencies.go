package guests

import (
	"context"
	"io"
	"net"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Chats runs the calls guests join.
type Chats interface {
	GuestCall(ctx context.Context, workspace, id types.IDV7) (chats.Call, error)
	HostedCall(ctx context.Context, workspace, chat, id types.IDV7, actor chats.Actor) (chats.Call, error)
	JoinCallAsGuest(
		ctx context.Context,
		workspace, id types.IDV7,
		guest chats.CallGuest,
		device string,
	) (chats.CallAccess, error)
	LeaveCallAsGuest(ctx context.Context, workspace, id, guest types.IDV7, device string, tx ...pgx.Tx) error
	RemoveCallGuest(ctx context.Context, workspace, id, guest types.IDV7, tx ...pgx.Tx) error
	GuestCallConsents(
		ctx context.Context,
		workspace, id types.IDV7,
		reader chats.CallReader,
	) ([]chats.CallConsent, error)
	AnswerGuestCallBot(
		ctx context.Context,
		workspace, id, bot types.IDV7,
		answer repository.ChatCallBotAnswer,
		reader chats.CallReader,
	) (chats.CallConsent, error)
}

// Documents tells what a member may do with a page, and reads pages for
// guests.
type Documents interface {
	AccessDocument(
		ctx context.Context,
		workspace types.IDV7,
		viewer documents.Viewer,
		id types.IDV7,
		minLevel documents.Level,
	) (documents.Document, documents.Level, error)
	AccessDocumentInTx(
		ctx context.Context,
		tx pgx.Tx,
		workspace types.IDV7,
		viewer documents.Viewer,
		id types.IDV7,
		minLevel documents.Level,
	) (documents.Document, documents.Level, error)
	ApproveAsGuest(ctx context.Context, params documents.ApproveAsGuestParams) (documents.Approval, error)
	GuestApproval(
		ctx context.Context,
		workspace, document types.IDV7,
		version int32,
		guest types.IDV7,
	) (*documents.Approval, bool, error)
	GuestPage(ctx context.Context, workspace, id types.IDV7) (documents.GuestPage, error)
	GuestPageHasFile(ctx context.Context, workspace, id, file types.IDV7) (bool, error)
	GuestPageVersion(ctx context.Context, workspace, id types.IDV7) (int32, error)
}

// Files reads the files of the pages.
type Files interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*files.File, error)
	GetContent(ctx context.Context, f *files.File) (io.ReadCloser, error)
}

// GeoIP tells where an IP is, for the location of a guest's session.
type GeoIP interface {
	Lookup(ip net.IP) (geoip.Location, bool)
}

// Mailing sends the invitations.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, message *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Plans reads what a workspace's plan includes.
type Plans interface {
	Entitlements(ctx context.Context, workspace types.IDV7) (plans.Entitlements, error)
}

// Settings reads the instance settings.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
	GetUint32(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint32, error)
}

// Users reads who invites.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// WorkHours gives the time zone of a workspace, else of who invites.
type WorkHours interface {
	LocationOr(ctx context.Context, workspace types.IDV7, zone, fallback *string) (*time.Location, error)
}

// Workspaces reads the workspaces and their members.
type Workspaces interface {
	ActiveMembersByEmail(
		ctx context.Context,
		workspace types.IDV7,
		emails []string,
		tx ...pgx.Tx,
	) (map[string]types.IDV7, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	IsAdmin(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
}

// WorkspaceSettings reads the workspace settings.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	Int(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (int64, error)
}
