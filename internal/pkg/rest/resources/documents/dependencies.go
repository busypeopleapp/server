package documents

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/customemoji"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/gotenberg"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/renders"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Apps gives the outputs of the AI apps content was written with.
type Apps interface {
	Outputs(ctx context.Context, marks ...*viaapp.Mark) []*viaapprest.ViaAppOutput
}

// CommentContents reads the bodies of comments, for [CommentOutputOf].
type CommentContents interface {
	LatestContent(ctx context.Context, id types.IDV7) (json.RawMessage, error)
}

// MarkdownLinks reads the link base of the Markdown read and written
// through the API, for [CommentMarkdownLinks].
type MarkdownLinks interface {
	MarkdownLinks(ctx context.Context, workspace types.IDV7) (docsModule.LinkBase, error)
}

// MarkdownConverter converts the Markdown of a rich text, for
// [RichText].
type MarkdownConverter interface {
	MarkdownBlocks(ctx context.Context, workspace types.IDV7, markdown string) ([]docsModule.NewBlock, error)
}

// Documents is the subset of the documents handler used by the resource.
type Documents interface {
	MarkdownConverter
	BotFolder(ctx context.Context, workspace, bot types.IDV7) (docsModule.Folder, error)
	StartHere(ctx context.Context, workspace types.IDV7, viewer docsModule.Viewer) ([]docsModule.StartHerePage, error)
	PinStartHere(ctx context.Context, workspace, document, actor types.IDV7) error
	UnpinStartHere(ctx context.Context, workspace, document types.IDV7) error
	OrderStartHere(ctx context.Context, workspace types.IDV7, documents []types.IDV7) error
	StartHereAll(ctx context.Context, workspace types.IDV7) ([]docsModule.StartHerePage, error)
	TeamStartHere(
		ctx context.Context,
		workspace types.IDV7,
		team docsModule.StartHereTeam,
		viewer docsModule.Viewer,
	) ([]docsModule.StartHerePage, error)
	TeamStartHereAll(ctx context.Context, team docsModule.StartHereTeam) ([]docsModule.StartHerePage, error)
	PinTeamStartHere(
		ctx context.Context,
		workspace types.IDV7,
		team docsModule.StartHereTeam,
		document, actor types.IDV7,
	) error
	UnpinTeamStartHere(ctx context.Context, team docsModule.StartHereTeam, document types.IDV7) error
	OrderTeamStartHere(ctx context.Context, team docsModule.StartHereTeam, documents []types.IDV7) error
	HomeStartHere(
		ctx context.Context,
		workspace types.IDV7,
		viewer docsModule.Viewer,
	) ([]docsModule.HomeStartHerePage, error)
	// LinkBase is the link base of a workspace's pages, for Markdown.
	LinkBase(ctx context.Context, workspace types.IDV7) (docsModule.LinkBase, error)
	// MarkdownLinks is the link base of the Markdown read and written
	// through the API.
	MarkdownLinks(ctx context.Context, workspace types.IDV7) (docsModule.LinkBase, error)
	SaveMarkdown(ctx context.Context, params docsModule.SaveMarkdownParams) (docsModule.Version, error)
	RequireEnabled(ctx context.Context, workspace types.IDV7) error
	Allowed(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) error
	Limit(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (int64, error)

	Collab(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (docsModule.Collab, error)
	Steps(ctx context.Context, id types.IDV7, since int32) ([]docsModule.Step, error)
	PushSteps(ctx context.Context, params docsModule.PushStepsParams) (int32, error)
	Editors(ctx context.Context, id types.IDV7) ([]types.IDV7, error)

	Threads(ctx context.Context, document types.IDV7) ([]docsModule.Thread, error)
	CreateThread(ctx context.Context, params docsModule.CreateThreadParams) (docsModule.Thread, error)
	Reply(ctx context.Context, workspace, document, thread types.IDV7, body []docsModule.NewBlock,
		actor *types.IDV7) (docsModule.Comment, error)
	Comment(ctx context.Context, workspace, document, id types.IDV7) (docsModule.Comment, error)
	EditComment(ctx context.Context, workspace types.IDV7, c docsModule.Comment, body []docsModule.NewBlock,
		actor *types.IDV7) error
	DeleteComment(ctx context.Context, workspace types.IDV7, c docsModule.Comment) error
	AddCommentReaction(ctx context.Context, workspace types.IDV7, c docsModule.Comment, reaction string,
		actor types.IDV7) error
	RemoveCommentReaction(ctx context.Context, workspace types.IDV7, c docsModule.Comment, reaction string,
		actor types.IDV7) error
	ResolveThread(ctx context.Context, workspace, document, thread types.IDV7, resolved bool,
		actor *types.IDV7) (docsModule.Thread, error)
	LatestContent(ctx context.Context, id types.IDV7) (json.RawMessage, error)

	BlockHistory(ctx context.Context, document, block types.IDV7) ([]docsModule.BlockRevision, error)
	RestoreVersion(ctx context.Context, document, version types.IDV7, actor *types.IDV7) (docsModule.Version, error)
	Approvals(ctx context.Context, document types.IDV7, version int32) ([]docsModule.Approval, error)
	Approve(ctx context.Context, params docsModule.ApproveParams) (docsModule.Approval, error)
	LatestVersionNumber(ctx context.Context, id types.IDV7) (int32, error)

	Import(ctx context.Context, params docsModule.ImportParams) (docsModule.Document, error)
	SetTemplate(ctx context.Context, workspace, id types.IDV7, template bool, actor *types.IDV7) error
	IsTemplate(ctx context.Context, id types.IDV7) (bool, error)
	Templates(ctx context.Context, workspace types.IDV7) ([]docsModule.Document, error)
	CreateFromTemplate(
		ctx context.Context,
		params docsModule.CreateParams,
		template types.IDV7,
	) (docsModule.Document, error)
	Follow(ctx context.Context, workspace, id, user types.IDV7, follow bool) error
	Following(ctx context.Context, id, user types.IDV7) (bool, error)
	Search(ctx context.Context, params docsModule.SearchParams) ([]docsModule.SearchResult, int64, error)
	ListReminders(ctx context.Context, params docsModule.ListRemindersParams) ([]docsModule.Reminder, int64, error)
	CountReminders(ctx context.Context, params docsModule.ListRemindersParams) (int64, error)
	SetReminderDisabled(ctx context.Context, workspace, user, id types.IDV7, disabled bool) (docsModule.Reminder, error)
	SetReminderDone(ctx context.Context, workspace, user, id types.IDV7, done bool) (docsModule.Reminder, error)
	CreateReminder(ctx context.Context, params docsModule.CreateReminderParams) (docsModule.Reminder, error)
	GetReminder(
		ctx context.Context,
		workspace types.IDV7,
		viewer docsModule.Viewer,
		id types.IDV7,
	) (docsModule.Reminder, error)
	UpdateReminder(ctx context.Context, params docsModule.UpdateReminderParams) (docsModule.Reminder, error)
	ListRemindersSetForOthers(
		ctx context.Context,
		workspace, creator types.IDV7,
		limit, offset int32,
	) ([]docsModule.Reminder, int64, error)
	CancelReminder(ctx context.Context, workspace, creator, id types.IDV7) error
	AddFavorite(ctx context.Context, workspace, user, id types.IDV7) error
	RemoveFavorite(ctx context.Context, user, id types.IDV7) error
	Favorites(ctx context.Context, workspace, user types.IDV7) ([]docsModule.Document, error)
	Opened(ctx context.Context, workspace, user, id types.IDV7) error
	Recents(ctx context.Context, workspace, user types.IDV7) ([]docsModule.RecentDocument, error)
	Trashed(ctx context.Context, workspace types.IDV7) (docsModule.TrashedItems, error)
	PurgeItems(
		ctx context.Context,
		workspace types.IDV7,
		documents, folders []types.IDV7,
		actor *types.IDV7,
	) (docsModule.PurgedItems, error)
	Purge(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7) error

	Properties(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (docsModule.Properties, error)
	SetProperties(ctx context.Context, workspace, id types.IDV7, params docsModule.SetPropertiesParams,
		tx ...pgx.Tx) (docsModule.Properties, error)
	LabelCategories(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) ([]labels.Category, error)
	LabelCounts(ctx context.Context, workspace types.IDV7, viewer *docsModule.Viewer) (labels.Counts, error)
	CreateLabelCategory(
		ctx context.Context,
		workspace types.IDV7,
		params labels.CategoryParams,
		tx ...pgx.Tx,
	) (labels.Category, error)
	UpdateLabelCategory(
		ctx context.Context,
		workspace, id types.IDV7,
		update labels.CategoryUpdate,
		tx ...pgx.Tx,
	) (labels.Category, error)
	DeleteLabelCategory(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) error
	CreateLabelValue(
		ctx context.Context,
		workspace, category types.IDV7,
		params labels.ValueParams,
		tx ...pgx.Tx,
	) (labels.Value, error)
	UpdateLabelValue(
		ctx context.Context,
		workspace, id types.IDV7,
		update labels.ValueUpdate,
		tx ...pgx.Tx,
	) (labels.Value, error)
	DeleteLabelValue(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) error

	Children(ctx context.Context, workspace types.IDV7, folder types.NullIDV7, tx ...pgx.Tx) (
		[]docsModule.Folder, []docsModule.TreeDocument, error)
	Path(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) ([]docsModule.Folder, error)

	CreateFolder(ctx context.Context, workspace types.IDV7, parent types.NullIDV7, name string, actor *types.IDV7,
		tx ...pgx.Tx) (docsModule.Folder, error)
	GetFolder(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (docsModule.Folder, error)
	RenameFolder(ctx context.Context, workspace, id types.IDV7, name string, tx ...pgx.Tx) (docsModule.Folder, error)
	MoveFolder(ctx context.Context, workspace, id types.IDV7, parent types.NullIDV7, position docsModule.Position,
		tx ...pgx.Tx) (docsModule.Folder, error)
	TrashFolder(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	RestoreFolder(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (docsModule.Folder, error)

	Create(ctx context.Context, params docsModule.CreateParams, tx ...pgx.Tx) (docsModule.Document, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (docsModule.Document, error)
	List(ctx context.Context, params docsModule.ListParams, tx ...pgx.Tx) ([]docsModule.Document, int64, error)
	Update(
		ctx context.Context,
		id types.IDV7,
		params docsModule.UpdateParams,
		tx ...pgx.Tx,
	) (docsModule.Document, error)
	Move(ctx context.Context, workspace, id types.IDV7, folder types.NullIDV7, position docsModule.Position,
		actor *types.IDV7, tx ...pgx.Tx) (docsModule.Document, error)
	Trash(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	Restore(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (docsModule.Document, error)

	Links(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (docsModule.DocumentLinks, error)

	Shared(ctx context.Context, params docsModule.SharedParams) (docsModule.SharedItems, error)
	WithTaskStates(ctx context.Context, workspace types.IDV7, blocks []docsModule.Block) ([]docsModule.Block, error)
	ReferencingDocuments(
		ctx context.Context,
		params docsModule.ReferencingParams,
		tx ...pgx.Tx,
	) ([]docsModule.Document, int64, error)
	FolderLevels(
		ctx context.Context,
		workspace types.IDV7,
		viewer docsModule.Viewer,
		folders []types.IDV7,
	) (map[types.IDV7]docsModule.Level, error)
	DocumentLevels(
		ctx context.Context,
		workspace types.IDV7,
		viewer docsModule.Viewer,
		docs []docsModule.Document,
	) (map[types.IDV7]docsModule.Level, error)
	CommentTargets(ctx context.Context, bodies []types.IDV7) (map[types.IDV7]docsModule.CommentTarget, error)
	DocumentAccess(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (docsModule.AccessList, error)
	FolderAccess(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (docsModule.AccessList, error)
	SetDocumentAccess(
		ctx context.Context,
		workspace, id types.IDV7,
		restricted bool,
		entries []docsModule.NewEntry,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) error
	SetFolderAccess(
		ctx context.Context,
		workspace, id types.IDV7,
		restricted bool,
		entries []docsModule.NewEntry,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) error
	Owners(ctx context.Context, id types.IDV7, tx ...pgx.Tx) ([]types.IDV7, error)
	LinkFolder(ctx context.Context, workspace, id, folder types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	UnlinkFolder(ctx context.Context, workspace, id, folder types.IDV7, tx ...pgx.Tx) error
	MoveLink(ctx context.Context, workspace, id, folder types.IDV7, position docsModule.Position, tx ...pgx.Tx) error
	LinkProject(ctx context.Context, workspace, id, project types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	UnlinkProject(ctx context.Context, workspace, id, project types.IDV7, tx ...pgx.Tx) error
	LinkTask(ctx context.Context, workspace, id, task types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	UnlinkTask(ctx context.Context, workspace, id, task types.IDV7, tx ...pgx.Tx) error
	AddOwner(ctx context.Context, workspace, id, user types.IDV7, tx ...pgx.Tx) error
	RemoveOwner(ctx context.Context, workspace, id, user types.IDV7, tx ...pgx.Tx) error

	CreateVersion(ctx context.Context, params docsModule.CreateVersionParams, tx ...pgx.Tx) (docsModule.Version, error)
	SaveLive(ctx context.Context, params docsModule.SaveLiveParams) (docsModule.Version, docsModule.LiveWriting, error)
	LiveWriting(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*docsModule.LiveWriting, error)
	GetVersion(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (docsModule.Version, error)
	GetVersionBlocks(ctx context.Context, versionID types.IDV7, tx ...pgx.Tx) ([]docsModule.Block, error)
	ListVersions(
		ctx context.Context,
		params docsModule.ListVersionsParams,
		tx ...pgx.Tx,
	) ([]docsModule.Version, int64, error)
}

// Projects reads the projects behind descriptions.
type Projects interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Project, error)
	GetTask(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Task, error)
	GetUserProjectsInWorkspace(
		ctx context.Context,
		userID types.IDV7,
		workspace types.IDV7,
		tx ...pgx.Tx,
	) ([]projects.Project, error)
}

// Members reads members of a workspace, removed ones included.
type Members interface {
	GetMembers(
		ctx context.Context,
		workspace types.IDV7,
		users []types.IDV7,
		tx ...pgx.Tx,
	) ([]workspaces.WorkspaceMember, error)
}

// Chats quotes messages and checks file access, for resolved references.
type Chats interface {
	Quote(ctx context.Context, workspace, id types.IDV7, actor chats.Actor) (chats.Message, chats.ChatWithMember, error)
	RequireReader(ctx context.Context, workspace, chat types.IDV7, actor chats.Actor) (chats.ChatWithMember, error)
	CheckFileAccess(ctx context.Context, f chats.ChatFile, actor chats.Actor) error
	CheckBackgroundFileAccess(
		ctx context.Context,
		workspace, file types.IDV7,
		uploader *types.IDV7,
		actor chats.Actor,
	) error
}

// Calendars reads event cards, for resolved references.
type Calendars interface {
	Card(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		actor calendars.Actor,
	) (calendars.Card, error)
}

// Files reads files and their renditions, for resolved references.
type Files interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*files.File, error)
	GetVariants(ctx context.Context, file types.IDV7, tx ...pgx.Tx) ([]*files.Variant, error)
	GetContent(ctx context.Context, f *files.File) (io.ReadCloser, error)
	GetVariantContent(ctx context.Context, f *files.File, v *files.Variant) (io.ReadCloser, error)
}

// CustomEmoji lists the custom emoji of a workspace, whose images exports
// draw.
type CustomEmoji interface {
	List(ctx context.Context, workspace types.IDV7) ([]customemoji.Emoji, error)
}

// Groups lists the groups of a workspace.
type Groups interface {
	List(ctx context.Context, params groups.ListParams, tx ...pgx.Tx) ([]groups.Group, int64, error)
	Get(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (groups.Group, error)
	UserGroups(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) ([]types.IDV7, error)
}

// Guests invites people from outside the workspace to pages.
type Guests interface {
	InviteToPage(
		ctx context.Context,
		workspace, document types.IDV7,
		viewer docsModule.Viewer,
		emails []string,
		canApprove bool,
	) ([]guests.Invitation, error)
	PageInvitations(
		ctx context.Context,
		workspace, document types.IDV7,
		viewer docsModule.Viewer,
	) ([]guests.Invitation, error)
	RevokePageInvitation(
		ctx context.Context,
		workspace, document types.IDV7,
		viewer docsModule.Viewer,
		id types.IDV7,
	) error
}

// Renders draws diagrams and math as PNG images.
type Renders interface {
	Available(ctx context.Context) []renders.Kind
	Render(ctx context.Context, req renders.Request) ([]byte, error)
}

// PDF converts HTML to PDF.
type PDF interface {
	Enabled(ctx context.Context) bool
	HTMLToPDF(ctx context.Context, page []byte, paper gotenberg.Paper) ([]byte, error)
}
