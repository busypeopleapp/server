package documents

import (
	"context"
	"encoding/json"
	"time"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/guestsrest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	workspacesResource "busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// FolderOutput is a folder of the documents tree.
type FolderOutput struct {
	ID          types.IDV7     `json:"id"                     validate:"required"`
	Name        string         `json:"name"                   validate:"required"                                description:"Folder name; for the projects and integrations folders, translate it on display"`
	Parent      types.NullIDV7 `json:"parent"                                                                    description:"Parent folder, null at the root"`
	System      string         `json:"system,omitempty"                                                          description:"projects for /projects, project for a project's folder, integrations for /integrations (workspace admins only), integration for an integration's folder: they cannot be renamed, moved or trashed"`
	Project     types.NullIDV7 `json:"project,omitzero"                                                          description:"The project of a project's folder"`
	Integration types.NullIDV7 `json:"integration,omitzero"                                                      description:"The integration of an integration's folder, which stays when it is removed"`
	ReadOnly    bool           `json:"read_only"                                                                 description:"In an archived project's folder: nothing in it can change"`
	Restricted  bool           `json:"restricted"                                                                description:"It does not inherit its parent folder's access"`
	Access      string         `json:"access"                 validate:"required,oneof=view comment edit manage" description:"The caller's level: view, comment, edit (rename, add pages and folders) or manage (move, trash, restore, share)"`
	HasChildren bool           `json:"has_children,omitempty"                                                    description:"In tree listings: whether it holds folders or pages"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	TrashedAt   *time.Time     `json:"trashed_at,omitempty"                                                      description:"When it went to the trash"`
}

// DocumentOutput is a document: a page of the tree, or a task or milestone
// description.
type DocumentOutput struct {
	ID            types.IDV7               `json:"id"                   validate:"required"`
	Name          string                   `json:"name"                                                                                               description:"A page's name; empty for descriptions and comments"`
	Profile       string                   `json:"profile"              validate:"required,oneof=page task_description milestone_description comment" description:"page, task_description, milestone_description or comment: what the content may hold"`
	Folder        types.NullIDV7           `json:"folder"                                                                                             description:"A page's home folder, null at the root (and for descriptions)"`
	Project       types.NullIDV7           `json:"project,omitzero"                                                                                   description:"The project of a description"`
	Restricted    bool                     `json:"restricted"                                                                                         description:"A page that does not inherit its home folder's access"`
	Access        string                   `json:"access"               validate:"required,oneof=view comment edit manage"                            description:"The caller's level: view, comment, edit (content and name) or manage (move, trash, restore, links, owners, share)"`
	CreatedBy     types.NullIDV7           `json:"created_by,omitzero"`
	CreatedAt     time.Time                `json:"created_at"`
	UpdatedAt     time.Time                `json:"updated_at"`
	TrashedAt     *time.Time               `json:"trashed_at,omitempty"                                                                               description:"When it went to the trash"`
	CreatedViaApp *viaapprest.ViaAppOutput `json:"created_via_app"                                                                                    description:"The AI app the document was created with, through MCP; null when a member created it in BusyPeople"`
	UpdatedViaApp *viaapprest.ViaAppOutput `json:"updated_via_app"                                                                                    description:"The AI app its latest version was written with, through MCP; null when a member saved it in BusyPeople"`
}

// DocumentDetailsOutput is a document with its owners and links.
type DocumentDetailsOutput struct {
	DocumentOutput

	Owners   []types.IDV7 `json:"owners"   validate:"required" description:"Owners of a page, oldest first"`
	Folders  []types.IDV7 `json:"folders"  validate:"required" description:"Folders a page is linked into, besides its home"`
	Projects []types.IDV7 `json:"projects" validate:"required" description:"Projects a page is linked to"`
	Tasks    []types.IDV7 `json:"tasks"    validate:"required" description:"Tasks a page is linked to"`
	Live     *LiveOutput  `json:"live"                         description:"Set while an integration writes the page live: its latest version changes, under the same number, at each live.saved event, until live.ended"`
}

// LiveOutput tells that an integration writes a page live.
type LiveOutput struct {
	Version   int32      `json:"version"    description:"The number of the version being written"`
	Writer    types.IDV7 `json:"writer"     description:"The integration's bot"`
	StartedAt time.Time  `json:"started_at"`
	ExpiresAt time.Time  `json:"expires_at" description:"When it ends without another save"`
}

// LiveVersionOutput is the version an integration writes live.
type LiveVersionOutput struct {
	VersionMetaOutput

	Live LiveOutput `json:"live"`
}

// ListOutput is a page of documents.
type ListOutput struct {
	List []DocumentOutput `json:"list" validate:"required"`
}

// TreeDocumentOutput is a page in a folder.
type TreeDocumentOutput struct {
	DocumentOutput

	IsLink bool `json:"is_link" description:"The page is linked into this folder; its home is elsewhere (folder)"`
}

// TreeOutput is one level of the tree.
type TreeOutput struct {
	Folders   []FolderOutput       `json:"folders"   validate:"required" description:"Subfolders, in order"`
	Documents []TreeDocumentOutput `json:"documents" validate:"required" description:"Pages homed in or linked into the folder, in order"`
}

// SharedOutput is what the caller reaches outside their tree.
type SharedOutput struct {
	Folders   []FolderOutput   `json:"folders"   validate:"required" description:"Folders seen while their parent is not, by name"`
	Documents []DocumentOutput `json:"documents" validate:"required" description:"Pages seen while their home folder is not, by name"`
}

// PathOutput is a folder's ancestors, from the root.
type PathOutput struct {
	List []FolderOutput `json:"list" validate:"required" description:"Folders from the root down"`
}

// VersionMetaOutput is a document version without its content. `Diff`
// is the per-block diff written at save time (UX metadata, not
// authoritative).
type VersionMetaOutput struct {
	ID        types.IDV7               `json:"id"`
	Document  types.IDV7               `json:"document"`
	Version   uint32                   `json:"version"`
	Diff      json.RawMessage          `json:"diff"`
	ViaApp    *viaapprest.ViaAppOutput `json:"via_app"    description:"The AI app the version was written with, through MCP; null when a member saved it in BusyPeople"`
	CreatedBy types.NullIDV7           `json:"created_by" description:"The member who saved it, themselves or through the AI app; null for versions saved before it was recorded, and once they are deleted or erased"`
	CreatedAt time.Time                `json:"created_at"`
}

// VersionsOutput is a page of versions, newest first.
type VersionsOutput struct {
	List []VersionMetaOutput `json:"list" validate:"required"`
}

// VersionOutput is a document version with its content: the ProseMirror
// doc reassembled from its blocks, each top-level node carrying
// attrs.busypeople.id.
type VersionOutput struct {
	VersionMetaOutput

	Content  json.RawMessage `json:"content"            description:"ProseMirror doc JSON ({ type: 'doc', content: [...] }). Every top-level node carries attrs.busypeople.id as a UUIDv7."`
	Markdown *string         `json:"markdown,omitempty" description:"With markdown=true: the content in Markdown, BusyPeople's links as x-busypeople: URIs, as the markdown of POST /documents/{document_id}/versions takes it back"`
}

// AccessEntryOutput is an access entry of a folder or a page.
type AccessEntryOutput struct {
	ID          types.IDV7     `json:"id"                    validate:"required"`
	Principal   string         `json:"principal"             validate:"required" description:"user, group, project_members, project_admins, chat_participants, workspace_members or workspace_admins"`
	PrincipalID types.NullIDV7 `json:"principal_id,omitzero"                     description:"The user, group, project or chat; none for the workspace members or admins"`
	Level       string         `json:"level"                 validate:"required" description:"view, comment, edit or manage"`
	Source      string         `json:"source"                validate:"required" description:"direct (set by users), system (a project folder's; it stays) or project_link (from a link to the project; it goes with it)"`
	Folder      types.NullIDV7 `json:"folder,omitzero"                           description:"For an inherited entry: the folder it is set on"`
	CreatedAt   time.Time      `json:"created_at"`
}

// AccessOutput is the access of a folder or a page.
type AccessOutput struct {
	Restricted bool                `json:"restricted" description:"It does not inherit its parent folder's access"`
	Access     string              `json:"access"     description:"The caller's level"                                    validate:"required"`
	Entries    []AccessEntryOutput `json:"entries"    description:"Its own entries"                                       validate:"required"`
	Inherited  []AccessEntryOutput `json:"inherited"  description:"The entries of its folders it inherits, nearest first" validate:"required"`
}

func getFolderOutput(f docsModule.Folder, level docsModule.Level) FolderOutput {
	return FolderOutput{
		ID:          f.ID,
		Name:        f.Name,
		Parent:      f.Parent,
		System:      string(f.System),
		Project:     f.Project,
		Integration: f.Integration,
		ReadOnly:    f.ProjectArchived,
		Restricted:  f.Restricted,
		Access:      level.String(),
		HasChildren: f.HasChildren,
		CreatedAt:   f.CreatedAt,
		UpdatedAt:   f.UpdatedAt,
		TrashedAt:   f.TrashedAt,
	}
}

// documentOutput is a document, with the AI apps it was created and last
// saved with.
func (r *Resources) documentOutput(ctx context.Context, d docsModule.Document, level docsModule.Level) DocumentOutput {
	out := getDocumentOutput(d, level)
	apps := r.apps.Outputs(ctx, d.CreatedViaApp, d.UpdatedViaApp)
	out.CreatedViaApp, out.UpdatedViaApp = apps[0], apps[1]
	return out
}

// versionOutputs are versions, with the AI apps they were written with.
func (r *Resources) versionOutputs(ctx context.Context, versions ...docsModule.Version) []VersionMetaOutput {
	out := slicesteroid.Map(versions, getVersionMetaOutput)
	apps := r.apps.Outputs(
		ctx,
		slicesteroid.Map(versions, func(v docsModule.Version) *viaapp.Mark { return v.ViaApp })...)
	for k := range out {
		out[k].ViaApp = apps[k]
	}
	return out
}

func getLiveOutput(l *docsModule.LiveWriting) *LiveOutput {
	if l == nil {
		return nil
	}
	return &LiveOutput{Version: l.Version, Writer: l.Writer, StartedAt: l.StartedAt, ExpiresAt: l.ExpiresAt}
}

func getDocumentOutput(d docsModule.Document, level docsModule.Level) DocumentOutput {
	return DocumentOutput{
		ID:         d.ID,
		Name:       d.Name,
		Profile:    string(d.Profile),
		Folder:     d.Folder,
		Project:    d.Project,
		Restricted: d.Restricted,
		Access:     level.String(),
		CreatedBy:  d.CreatedBy,
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
		TrashedAt:  d.TrashedAt,
	}
}

func getAccessEntryOutput(e docsModule.Entry) AccessEntryOutput {
	return AccessEntryOutput{
		ID:          e.EntryID,
		Principal:   string(e.Principal),
		PrincipalID: e.ID,
		Level:       e.Level.String(),
		Source:      string(e.Source),
		Folder:      e.Folder,
		CreatedAt:   e.CreatedAt,
	}
}

func getAccessOutput(a docsModule.AccessList, level docsModule.Level) AccessOutput {
	return AccessOutput{
		Restricted: a.Restricted,
		Access:     level.String(),
		Entries:    slicesteroid.Map(a.Entries, getAccessEntryOutput),
		Inherited:  slicesteroid.Map(a.Inherited, getAccessEntryOutput),
	}
}

func getVersionMetaOutput(v docsModule.Version) VersionMetaOutput {
	return VersionMetaOutput{
		ID:        v.ID,
		Document:  v.Document,
		Version:   numbers.Unsigned[uint32](v.Version),
		Diff:      v.Diff,
		CreatedBy: v.CreatedBy,
		CreatedAt: v.CreatedAt,
	}
}

// ResolvedDocument is a referenced document.
type ResolvedDocument struct {
	Restricted bool           `json:"restricted,omitempty" description:"The caller cannot see it"`
	Deleted    bool           `json:"deleted,omitempty"    description:"It is gone, or of another workspace"`
	Name       string         `json:"name,omitempty"`
	Profile    string         `json:"profile,omitempty"    description:"page, task_description, milestone_description or comment"`
	Folder     types.NullIDV7 `json:"folder,omitzero"      description:"A page's home folder"`
	Project    types.NullIDV7 `json:"project,omitzero"     description:"A description's project"`
	Access     string         `json:"access,omitempty"     description:"The caller's level"`
	Trashed    bool           `json:"trashed,omitempty"    description:"It is in the trash"`
	// Comment is where a comment is; nil for the other profiles.
	Comment *ResolvedComment `json:"comment,omitempty" description:"Where a comment is; left out for the other profiles"`
}

// ResolvedComment is where a comment is: on a page or on a task.
type ResolvedComment struct {
	Thread   types.IDV7     `json:"thread"            validate:"required" description:"Its thread"`
	Document types.NullIDV7 `json:"document,omitzero"                     description:"The page it is on"`
	Task     types.NullIDV7 `json:"task,omitzero"                         description:"The task it is on"`
}

// ResolvedFolder is a referenced folder.
type ResolvedFolder struct {
	Restricted bool           `json:"restricted,omitempty" description:"The caller cannot see it"`
	Deleted    bool           `json:"deleted,omitempty"    description:"It is gone, or of another workspace"`
	Name       string         `json:"name,omitempty"`
	Parent     types.NullIDV7 `json:"parent,omitzero"`
	System     string         `json:"system,omitempty"     description:"projects or project for the system folders"`
	Project    types.NullIDV7 `json:"project,omitzero"`
	Access     string         `json:"access,omitempty"     description:"The caller's level"`
	Trashed    bool           `json:"trashed,omitempty"    description:"It is in the trash"`
}

// ResolvedTask is a referenced task.
type ResolvedTask struct {
	Restricted bool           `json:"restricted,omitempty" description:"The caller cannot see its project"`
	Deleted    bool           `json:"deleted,omitempty"    description:"It is gone, or of another workspace"`
	Number     int64          `json:"number,omitempty"     description:"Its number (#123)"`
	Name       string         `json:"name,omitempty"`
	Project    types.NullIDV7 `json:"project,omitzero"`
	Status     types.NullIDV7 `json:"status,omitzero"`
	Assignee   types.NullIDV7 `json:"assignee,omitzero"`
	DueDate    *time.Time     `json:"due_date,omitempty"`
	Completed  bool           `json:"completed,omitempty"`
	Archived   bool           `json:"archived,omitempty"`
}

// ResolvedProject is a referenced project.
type ResolvedProject struct {
	Restricted bool   `json:"restricted,omitempty"  description:"A private project the caller is not in"`
	Deleted    bool   `json:"deleted,omitempty"     description:"It is gone, or of another workspace"`
	Name       string `json:"name,omitempty"`
	Slug       string `json:"slug,omitempty"`
	LucideIcon string `json:"lucide_icon,omitempty"`
	Private    bool   `json:"private,omitempty"`
	Archived   bool   `json:"archived,omitempty"`
}

// ResolvedMember is a referenced member of the workspace.
type ResolvedMember struct {
	Deleted    bool                                    `json:"deleted,omitempty"     description:"Never a member of the workspace"`
	Title      string                                  `json:"title,omitempty"`
	FirstName  string                                  `json:"first_name,omitempty"`
	MiddleName string                                  `json:"middle_name,omitempty"`
	LastName   string                                  `json:"last_name,omitempty"`
	Nickname   string                                  `json:"nickname,omitempty"`
	Position   *string                                 `json:"position,omitempty"    description:"Position in the workspace"`
	Picture    *workspacesResource.MemberPictureOutput `json:"picture,omitempty"     description:"Profile picture in the workspace, left out without one or when the workspace does not use them"`
	Active     bool                                    `json:"active,omitempty"      description:"An active member"`
	Removed    bool                                    `json:"removed,omitempty"     description:"Removed from the workspace; the names stay"`
}

// ResolvedGroup is a referenced group.
type ResolvedGroup struct {
	Deleted      bool   `json:"deleted,omitempty"       description:"It is gone, or of another workspace"`
	Name         string `json:"name,omitempty"`
	MembersCount int64  `json:"members_count,omitempty" description:"Its active members"`
}

// ResolvedChat is the chat of a quoted message.
type ResolvedChat struct {
	ID         types.IDV7     `json:"id"`
	Kind       string         `json:"kind"           description:"direct, group, channel or topic"`
	Visibility string         `json:"visibility"     description:"public, closed or private"`
	Name       string         `json:"name,omitempty" description:"Empty for a direct chat, or a group chat without a name"`
	Peer       types.NullIDV7 `json:"peer,omitzero"  description:"In a direct chat, the other member"`
}

// ResolvedMessage is a quoted message.
type ResolvedMessage struct {
	Restricted bool           `json:"restricted,omitempty" description:"The caller does not read its chat"`
	Deleted    bool           `json:"deleted,omitempty"    description:"It is gone, deleted, or of another workspace"`
	Private    bool           `json:"private,omitempty"    description:"Of a private (end-to-end encrypted) chat: documents never quote those, so nothing of it is given"`
	Chat       ResolvedChat   `json:"chat,omitzero"`
	Author     types.NullIDV7 `json:"author,omitzero"`
	Kind       string         `json:"kind,omitempty"       description:"The message's kind (text, poll, voice, files, system...)"`
	Body       string         `json:"body,omitempty"       description:"Its text"`
	ThreadRoot types.NullIDV7 `json:"thread_root,omitzero" description:"For a thread reply, its root message"`
	CreatedAt  time.Time      `json:"created_at,omitzero"`
	EditedAt   *time.Time     `json:"edited_at,omitempty"`
}

// ResolvedEvent is an event card, or an occurrence of a repeating event.
type ResolvedEvent struct {
	Restricted bool           `json:"restricted,omitempty" description:"The caller sees nothing of it, or calendars are off"`
	Deleted    bool           `json:"deleted,omitempty"    description:"It is gone, or the series has no such occurrence"`
	Busy       bool           `json:"busy,omitempty"       description:"The caller sees the busy slot only: times, no title or place"`
	Cancelled  bool           `json:"cancelled,omitempty"  description:"The event or the occurrence is cancelled"`
	Calendar   types.NullIDV7 `json:"calendar,omitzero"`
	Title      string         `json:"title,omitempty"`
	Location   string         `json:"location,omitempty"`
	Start      time.Time      `json:"start,omitzero"`
	End        time.Time      `json:"end,omitzero"`
	TimeZone   string         `json:"time_zone,omitempty"`
	AllDay     bool           `json:"all_day,omitempty"    description:"Dates at UTC midnight, end excluded"`
	Organizer  types.NullIDV7 `json:"organizer,omitzero"`
	Recurring  bool           `json:"recurring,omitempty"  description:"A repeating event, or one of its occurrences"`
}

// ResolvedVariant is a rendition of a file.
type ResolvedVariant struct {
	Kind     string `json:"kind"`
	Width    uint32 `json:"width"`
	Height   uint32 `json:"height"`
	MimeType string `json:"mime_type"`
}

// ResolvedFile is a referenced file.
type ResolvedFile struct {
	Restricted bool              `json:"restricted,omitempty" description:"The caller no longer reads it (a chat file, a call background)"`
	Deleted    bool              `json:"deleted,omitempty"    description:"It is gone, or of another workspace"`
	Name       string            `json:"name,omitempty"`
	MimeType   string            `json:"mime_type,omitempty"`
	Status     string            `json:"status,omitempty"     description:"pending until uploaded, then ready"`
	Size       uint64            `json:"size,omitempty"`
	Width      *uint32           `json:"width,omitempty"`
	Height     *uint32           `json:"height,omitempty"`
	Variants   []ResolvedVariant `json:"variants,omitempty"   description:"Its renditions, fetched with GET /files/{id}/variants/{kind}/{width}"`
}

// ResolveOutput is the display data of references, by kind and id.
type ResolveOutput struct {
	Documents map[string]ResolvedDocument `json:"documents" validate:"required"`
	Folders   map[string]ResolvedFolder   `json:"folders"   validate:"required"`
	Tasks     map[string]ResolvedTask     `json:"tasks"     validate:"required"`
	Projects  map[string]ResolvedProject  `json:"projects"  validate:"required"`
	Members   map[string]ResolvedMember   `json:"members"   validate:"required"`
	Groups    map[string]ResolvedGroup    `json:"groups"    validate:"required"`
	Messages  map[string]ResolvedMessage  `json:"messages"  validate:"required"`
	Events    map[string]ResolvedEvent    `json:"events"    validate:"required" description:"By id, or id/occurrence for an occurrence"`
	Files     map[string]ResolvedFile     `json:"files"     validate:"required"`
}

// PropertiesOutput is the properties of a page.
type PropertiesOutput struct {
	Status     *string                  `json:"status"      description:"Status: draft, in_progress, in_review, published or archived; null for none"`
	ReviewDate *string                  `json:"review_date" description:"Review date (YYYY-MM-DD): the page is verified until then; null for none"`
	Reviewers  []types.IDV7             `json:"reviewers"   description:"Reviewers"`
	Labels     []labelsrest.LabelOutput `json:"labels"      description:"Labels, by category priority then value position"`
	UpdatedAt  *time.Time               `json:"updated_at"  description:"When they last changed; null when never set"`
	UpdatedBy  types.NullIDV7           `json:"updated_by"  description:"Who last changed them"`
	Template   bool                     `json:"template"    description:"Whether the page is a template"`
}

// CollabOutput is the co-editing state of a document.
type CollabOutput struct {
	Version         int32 `json:"version"          description:"Step version reached"`
	BaseVersion     int32 `json:"base_version"     description:"Oldest step kept: steps up to it are gone"`
	DocumentVersion int32 `json:"document_version" description:"Document version to load: it holds the content at snapshot_steps"`
	SnapshotSteps   int32 `json:"snapshot_steps"   description:"Step version the document version holds: read the steps after it"`
}

// StepOutput is a co-editing step.
type StepOutput struct {
	Version  int32           `json:"version"   description:"Step version"`
	Step     json.RawMessage `json:"step"      description:"ProseMirror step"`
	ClientID string          `json:"client_id" description:"Editor that sent it"`
	Author   types.NullIDV7  `json:"author"    description:"Member who sent it"`
}

// StepsOutput is co-editing steps.
type StepsOutput struct {
	Steps []StepOutput `json:"steps" description:"Steps, in order (1000 at most: read again after the last)"`
}

// PushedStepsOutput is the step version after a push.
type PushedStepsOutput struct {
	Version int32 `json:"version" description:"Step version reached"`
}

// EditorsOutput is who has a document open.
type EditorsOutput struct {
	Editors []types.IDV7 `json:"editors" description:"Members with the document open"`
}

// CommentOutput is a comment of a page or of a task.
type CommentOutput struct {
	ID           types.IDV7               `json:"id"             description:"Identifier"`
	Body         types.IDV7               `json:"body"           description:"Document holding the body; it keeps no history: an edit replaces it"`
	Author       types.NullIDV7           `json:"author"         description:"Author"`
	ViaApp       *viaapprest.ViaAppOutput `json:"via_app"        description:"The AI app the comment was written with, through MCP; null when the author wrote it in BusyPeople, and when deleted"`
	EditedViaApp *viaapprest.ViaAppOutput `json:"edited_via_app" description:"The AI app of the comment's latest edit, through MCP; null when never edited, when the latest edit was made in BusyPeople, and when deleted"`
	Content      json.RawMessage          `json:"content"        description:"Body, as ProseMirror JSON; null when deleted"`
	Markdown     *string                  `json:"markdown"       description:"With markdown=true on a thread list: the body in Markdown, mentions and BusyPeople's links as x-busypeople: URIs, as the markdown of POST .../threads and PATCH .../comments/{comment_id} takes it back; null otherwise, and when deleted"`
	CreatedAt    time.Time                `json:"created_at"     description:"When it was written"`
	EditedAt     *time.Time               `json:"edited_at"      description:"When it was last edited"`
	DeletedAt    *time.Time               `json:"deleted_at"     description:"When it was deleted"`
	Reactions    []ReactionOutput         `json:"reactions"      description:"Emoji reactions, in the order the emoji were first used; empty when deleted"                                                                                                                                                               validate:"required"`
}

// ReactionOutput is an emoji reaction to a comment.
type ReactionOutput struct {
	Emoji string       `json:"emoji" description:"One Unicode emoji, or :shortcode: of a custom emoji" validate:"required"`
	Users []types.IDV7 `json:"users" description:"Who reacted with it, earliest first"                 validate:"required"`
}

// ThreadOutput is a comment thread.
type ThreadOutput struct {
	ID         types.IDV7      `json:"id"          description:"Identifier: the thread attribute of its comment marks"`
	Anchor     string          `json:"anchor"      description:"What it is on: text (a quote, marked by comment marks), block (a whole top-level block) or page"`
	Block      types.NullIDV7  `json:"block"       description:"Its block's current busypeople.id: saves replacing the block move the thread"`
	BlockIDs   []types.IDV7    `json:"block_ids"   description:"Its block's current id, then the ids it had before (100 at most): match whichever the editor holds"`
	Quote      *string         `json:"quote"       description:"Text it was opened on"`
	CreatedBy  types.NullIDV7  `json:"created_by"  description:"Who opened it"`
	CreatedAt  time.Time       `json:"created_at"  description:"When it was opened"`
	ResolvedAt *time.Time      `json:"resolved_at" description:"When it was resolved; null while open"`
	ResolvedBy types.NullIDV7  `json:"resolved_by" description:"Who resolved it"`
	Orphaned   bool            `json:"orphaned"    description:"A version saved after it lost what it is on: its marked text, or its block; never for a page thread"`
	Comments   []CommentOutput `json:"comments"    description:"Comments, oldest first"`
}

// ThreadsOutput is the comment threads of a page.
type ThreadsOutput struct {
	List []ThreadOutput `json:"list" description:"Threads, oldest first"`
}

// BlockRevisionOutput is a state of a block.
type BlockRevisionOutput struct {
	ID        types.IDV7               `json:"id"         description:"Identifier of the row holding it"`
	BlockType string                   `json:"block_type" description:"Block type"`
	Content   json.RawMessage          `json:"content"    description:"ProseMirror node"`
	Markdown  *string                  `json:"markdown"   description:"Markdown rendition"`
	CreatedBy types.NullIDV7           `json:"created_by" description:"Who wrote this state"`
	ViaApp    *viaapprest.ViaAppOutput `json:"via_app"    description:"The AI app this state was written with, through MCP; null when a member wrote it in BusyPeople"`
	CreatedAt time.Time                `json:"created_at" description:"When"`
}

// BlockHistoryOutput is a block's history.
type BlockHistoryOutput struct {
	List []BlockRevisionOutput `json:"list" description:"States, newest first (100 at most)"`
}

// ApprovalOutput is a decision on a page version.
type ApprovalOutput struct {
	Version   int32                `json:"version"    description:"Version number"`
	User      *types.IDV7          `json:"user"       description:"Member who decided; null for a guest"`
	Guest     *ApprovalGuestOutput `json:"guest"      description:"Who decided from outside the workspace; null for a member"`
	Decision  string               `json:"decision"   description:"approved or changes_requested"`
	Note      *string              `json:"note"       description:"Note"`
	CreatedAt time.Time            `json:"created_at" description:"When"`
}

// ApprovalGuestOutput is someone from outside the workspace who decided on a
// page version, named as they were then.
type ApprovalGuestOutput struct {
	ID    types.IDV7 `json:"id"    validate:"required"`
	Name  string     `json:"name"  validate:"required"`
	Email string     `json:"email" validate:"required"`
}

// ApprovalsOutput is the decisions on a page version.
type ApprovalsOutput struct {
	Version int32            `json:"version" description:"Version number"`
	List    []ApprovalOutput `json:"list"    description:"Decisions"`
}

// RecentDocumentOutput is a page the caller opened lately.
type RecentDocumentOutput struct {
	DocumentOutput

	OpenedAt time.Time `json:"opened_at" description:"When the caller last opened it"`
}

// RecentsOutput is the pages the caller opened lately.
type RecentsOutput struct {
	List []RecentDocumentOutput `json:"list" description:"Pages, latest opened first (50 at most)"`
}

// TrashOutput is the trash the caller manages.
type TrashOutput struct {
	Documents []DocumentOutput `json:"documents" description:"Trashed pages, latest first"`
	Folders   []FolderOutput   `json:"folders"   description:"Folders trashed themselves (not with a parent), latest first"`
}

// SearchResultOutput is a page a search found.
type SearchResultOutput struct {
	DocumentOutput

	Score   float32 `json:"score"   description:"Relevance, higher first"`
	Excerpt string  `json:"excerpt" description:"Best matching text of the page, matches between U+0002 and U+0003; empty when only the name matches"`
}

// SearchOutput is a page of search results.
type SearchOutput struct {
	List []SearchResultOutput `json:"list" description:"Pages, best first"`
}

// FollowOutput tells whether the caller follows a page.
type FollowOutput struct {
	Following bool `json:"following" description:"Whether the caller follows the page"`
}

// ReminderOutput is a reminder of the caller.
type ReminderOutput struct {
	ID           types.IDV7     `json:"id"            description:"Identifier"`
	User         types.IDV7     `json:"user"          description:"Who it reminds: the caller, or the member they set it for"`
	CreatedBy    types.NullIDV7 `json:"created_by"    description:"Who set it, from a chat or alone: the reminded member, or another member (/remind @paul); null for a page reminder"`
	Document     types.NullIDV7 `json:"document"      description:"Its page; null for a reminder set from a chat or alone"`
	DocumentName *string        `json:"document_name" description:"Its page's name"`
	Chat         types.NullIDV7 `json:"chat"          description:"The chat it was set from (/remindme); null for a page's, or one set alone"`
	ChatName     *string        `json:"chat_name"     description:"The chat's name; null for a direct chat or a page's reminder"`
	Message      types.NullIDV7 `json:"message"       description:"The message of the chat it is about; null when none, or deleted since"`
	Note         *string        `json:"note"          description:"What it reminds of: its title, on one line, set from a chat (never for a private chat) or alone (always)"`
	Description  *string        `json:"description"   description:"More about it, plain text maybe on several lines; null for none. Always with a note"`
	Block        types.NullIDV7 `json:"block"         description:"The busypeople.id of the page's top-level block holding the date; null for reminders recorded before blocks were"`
	Date         string         `json:"date"          description:"Its day, YYYY-MM-DD"`
	Time         *string        `json:"time"          description:"Its time of day, HH:MM; null for a whole day (reminded at 9:00 in the caller's time zone)"`
	Zone         *string        `json:"zone"          description:"Its time zone (IANA); null for the caller's"`
	Source       string         `json:"source"        description:"What it came from: a date asking to be reminded (mention), the first date of a to-do (todo), a chat's /remindme (chat), or set alone (note)"`
	Done         bool           `json:"done"          description:"Whether it is done: marked done, or, for a to-do's, its to-do checked in its page or its linked task completed"`
	DoneAt       *time.Time     `json:"done_at"       description:"When it was done"`
	DueAt        time.Time      `json:"due_at"        description:"When it is, or was, sent"`
	Sent         bool           `json:"sent"          description:"Whether it was sent"`
	SentAt       *time.Time     `json:"sent_at"       description:"When it was sent"`
	Disabled     bool           `json:"disabled"      description:"Whether the caller turned it off"`
	DisabledAt   *time.Time     `json:"disabled_at"   description:"When the caller turned it off"`
}

// RemindersCountOutput is how many reminders the caller has in a state.
type RemindersCountOutput struct {
	Count int64 `json:"count" description:"How many reminders"`
}

// RemindersOutput is the caller's reminders, by date.
type RemindersOutput struct {
	List []ReminderOutput `json:"list" description:"Reminders, by date and time"`
}

// SkippedItemOutput is a trashed item a purge left, and why.
type SkippedItemOutput struct {
	ID     types.IDV7 `json:"id"     description:"Identifier"`
	Kind   string     `json:"kind"   description:"page or folder"`
	Reason string     `json:"reason" description:"not_trashed (not in the trash), not_allowed (the caller does not manage it) or gone (already deleted)"`
}

// PurgedTrashOutput is what a purge deleted for good, and left.
type PurgedTrashOutput struct {
	Documents []types.IDV7        `json:"documents" description:"Pages deleted for good"`
	Folders   []types.IDV7        `json:"folders"   description:"Folders deleted for good, with their subfolders and the pages in them"`
	Skipped   []SkippedItemOutput `json:"skipped"   description:"Items left, and why"`
	More      bool                `json:"more"      description:"With all: the trash held more than one call deletes (500 pages and 500 folders); call again"`
}

// StartHerePageOutput is a page pinned for newcomers.
type StartHerePageOutput struct {
	DocumentOutput

	Labels  []labelsrest.LabelOutput `json:"labels"  description:"Labels, by category priority then value position"                     validate:"required"`
	Trashed bool                     `json:"trashed" description:"The page is in the trash (only with all=true): hidden until restored"`
}

// StartHereOutput lists the pages pinned for newcomers that the caller can
// open, in pin order.
type StartHereOutput struct {
	List []StartHerePageOutput `json:"list" description:"Pinned pages, in pin order" validate:"required"`
}

// StartHereFromOutput is a list a page to read first comes from.
type StartHereFromOutput struct {
	Kind string      `json:"kind"           description:"workspace (for everyone), group or project (for its members)" validate:"required,oneof=workspace group project"`
	ID   *types.IDV7 `json:"id,omitempty"   description:"The group or the project"`
	Name string      `json:"name,omitempty" description:"Name of the group or the project"`
	Slug string      `json:"slug,omitempty" description:"Slug of the project"`
}

// HomeStartHerePageOutput is a page the caller reads first.
type HomeStartHerePageOutput struct {
	StartHerePageOutput

	From []StartHereFromOutput `json:"from" description:"The lists the page comes from, in list order" validate:"required"`
}

// HomeStartHereOutput is what the caller reads first.
type HomeStartHereOutput struct {
	List []HomeStartHerePageOutput `json:"list" description:"The workspace's pages, then each group's (by name), then each project's (by name), each in its order; a page once, at its first place; at most 100" validate:"required"`
}

// GuestsOutput lists the people from outside the workspace invited to a
// page.
type GuestsOutput struct {
	List []guestsrest.InvitationOutput `json:"list" validate:"required" description:"Invitations, the last first"`
}

func getGuestsOutput(list []guests.Invitation) GuestsOutput {
	return GuestsOutput{List: slicesteroid.Map(list, guestsrest.NewInvitationOutput)}
}

// RenderKindsOutput lists the kinds of content POST /documents/render
// draws.
type RenderKindsOutput struct {
	Kinds []RenderKindOutput `json:"kinds" validate:"required"`
}

// RenderKindOutput is a kind of content drawn.
type RenderKindOutput struct {
	Kind      string `json:"kind"      description:"mermaid, math or math_inline"                             validate:"required"`
	Available bool   `json:"available" description:"Whether this instance draws it; 501 NoRenderer otherwise"`
}
