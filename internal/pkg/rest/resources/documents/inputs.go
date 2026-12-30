package documents

import (
	"encoding/json"
	"time"

	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// TreeInput reads one level of the tree.
type TreeInput struct {
	workspace.AuthenticatedWorkspaceUser

	Folder types.NullIDV7 `query:"folder" description:"Folder to list; omitted for the root"`
}

// IntegrationFolderInput asks for the folder of the integration calling.
type IntegrationFolderInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// FolderInput names a folder.
type FolderInput struct {
	workspace.AuthenticatedWorkspaceUser

	FolderID types.IDV7 `path:"folder_id" description:"Identifier of the folder"`
}

// PostFolderInput creates a folder.
type PostFolderInput struct {
	workspace.AuthenticatedWorkspaceUser

	Parent types.NullIDV7 `json:"parent,omitzero" description:"Parent folder; omitted for the root"`
	Name   string         `json:"name"            description:"Folder name, unique among its siblings whatever its case" validate:"required,max=256" transform:"trimSpaces"`
}

// PatchFolderInput renames a folder.
type PatchFolderInput struct {
	workspace.AuthenticatedWorkspaceUser

	FolderID types.IDV7 `path:"folder_id" description:"Identifier of the folder"`
	Name     string     `                 description:"New folder name"          json:"name" validate:"required,max=256" transform:"trimSpaces"`
}

// MoveFolderInput moves a folder.
type MoveFolderInput struct {
	workspace.AuthenticatedWorkspaceUser

	FolderID types.IDV7     `path:"folder_id" description:"Identifier of the folder"`
	Parent   types.NullIDV7 `                 description:"New parent folder; omitted for the root"                      json:"parent,omitzero"`
	After    types.NullIDV7 `                 description:"Sibling to place it right after"                              json:"after,omitzero"`
	Before   types.NullIDV7 `                 description:"Sibling to place it right before; with neither, it goes last" json:"before,omitzero"`
}

// ListInput lists pages.
type ListInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Project       types.NullIDV7 `query:"project"         description:"Pages linked to this project"`
	Task          types.NullIDV7 `query:"task"            description:"Pages linked to this task"`
	Name          string         `query:"name"            description:"Partial, case-insensitive match on the name"                            transform:"trimSpaces"`
	Status        string         `query:"status"          description:"Pages with this status"                                                                        validate:"omitempty,oneof=draft in_progress in_review published archived"`
	Labels        string         `query:"labels"          description:"Label filter, e.g. status::draft and not team::[ops, web]"                                     validate:"max=1000"`
	HasLabel      []string       `query:"has_label"       description:"Pages with a value of this label category (repeat the param, up to 50)"                        validate:"max=50"`
	HasLabelValue []string       `query:"has_label_value" description:"Pages with this label, category::value (repeat the param, up to 50)"                           validate:"max=50"`
	Reviewer      types.NullIDV7 `query:"reviewer"        description:"Pages this member reviews"`
}

// PostDocumentInput creates a page.
type PostDocumentInput struct {
	workspace.AuthenticatedWorkspaceUser

	Folder   types.NullIDV7 `json:"folder,omitzero"   description:"Home folder; omitted for the root"`
	Name     string         `json:"name"              description:"Page name"                                                                        validate:"required,max=256" transform:"trimSpaces"`
	Template types.NullIDV7 `json:"template,omitzero" description:"A template (or any page) whose content the page starts with; the caller views it"`
}

// DocumentInput names a document.
type DocumentInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the document"`
}

// PostGuestsInput invites people from outside the workspace to a page.
type PostGuestsInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	Emails     []string   `                   description:"Email addresses of people who are not members of the workspace, ignoring case; 20 at most" json:"emails"                validate:"required,min=1,max=20"`
	CanApprove *bool      `                   description:"Lets them approve the page; true by default"                                               json:"can_approve,omitempty"`
}

// GuestInput names an invitation to a page.
type GuestInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	ID         types.IDV7 `path:"id"          description:"Identifier of the invitation"`
}

// PatchDocumentInput renames a page.
type PatchDocumentInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the document"`
	Name       *string    `                   description:"New name"                   json:"name,omitzero" validate:"omitempty,max=256"`
}

// MoveDocumentInput moves a page to another home folder.
type MoveDocumentInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7     `path:"document_id" description:"Identifier of the page"`
	Folder     types.NullIDV7 `                   description:"New home folder; omitted for the root"                        json:"folder,omitzero"`
	After      types.NullIDV7 `                   description:"Sibling to place it right after"                              json:"after,omitzero"`
	Before     types.NullIDV7 `                   description:"Sibling to place it right before; with neither, it goes last" json:"before,omitzero"`
}

// DocumentFolderInput names a folder a page is linked into.
type DocumentFolderInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	FolderID   types.IDV7 `path:"folder_id"   description:"Identifier of the folder"`
}

// MoveLinkInput moves where a linked page shows in a folder.
type MoveLinkInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7     `path:"document_id" description:"Identifier of the page"`
	FolderID   types.IDV7     `path:"folder_id"   description:"Identifier of the folder it is linked into"`
	After      types.NullIDV7 `                   description:"Sibling to place it right after"                              json:"after,omitzero"`
	Before     types.NullIDV7 `                   description:"Sibling to place it right before; with neither, it goes last" json:"before,omitzero"`
}

// DocumentProjectInput names a project a page is linked to.
type DocumentProjectInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	ProjectID  types.IDV7 `path:"project"     description:"Identifier of the project"`
}

// DocumentTaskInput names a task a page is linked to.
type DocumentTaskInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	TaskID     types.IDV7 `path:"task_id"     description:"Identifier of the task"`
}

// DocumentOwnerInput names an owner of a page.
type DocumentOwnerInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	UserID     types.IDV7 `path:"user_id"     description:"Identifier of the user"`
}

// VersionsInput lists the versions of a document.
type VersionsInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the document"`
}

// VersionInput reads a version of a document.
type VersionInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the document"`
	VersionID  types.IDV7 `path:"version_id"  description:"Identifier of the version"`
	Markdown   bool       `                   description:"Also return the content in Markdown, as markdown writes take it back" query:"markdown"`
}

// PostVersionInput saves a new version of a document.
type PostVersionInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID   types.IDV7      `path:"document_id" description:"Identifier of the document"`
	Content      json.RawMessage `                   description:"ProseMirror doc JSON: { type: \"doc\", content: [...] }. Each top-level node MAY carry attrs.busypeople.id (UUIDv7); when omitted the server assigns one. image and attachment nodes MUST carry attrs.busypeople.file, the id of a ready file of the workspace; the server overwrites width/height (image) or name/mimeType/size (attachment) from the file. image nodes MAY carry attrs.displayWidth, the display width in pixels (a positive integer no larger than the file's width; absent or null for the original size), kept as sent." json:"content,omitempty"       validate:"required_without=Markdown,excluded_with=Markdown"`
	Markdown     string          `                   description:"Instead of content: the new content in Markdown, as GET /documents/{document_id}/versions/{version_id}?markdown=true reads it. A block it writes as it was is kept as it was, with its id and the comment threads on it; the threads whose block or commented text it no longer holds become threads on the whole page. 1 MiB at most"                                                                                                                                                                                                        json:"markdown,omitempty"      validate:"required_without=Content,max=1048576"`
	BaseVersion  int32           `                   description:"With markdown: the number of the version the Markdown was written on, 409 (PageChanged) when the document changed since; the latest when absent"                                                                                                                                                                                                                                                                                                                                                                                              json:"base_version,omitempty"  validate:"omitempty,min=1,excluded_without=Markdown"`
	StepsVersion *int32          `                   description:"For a co-editing snapshot: the step version the content holds"                                                                                                                                                                                                                                                                                                                                                                                                                                                                                json:"steps_version,omitempty" validate:"omitempty,min=0,excluded_with=Markdown"`
}

// PutLiveInput saves the content of a page written live.
type PutLiveInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID  types.IDV7      `path:"document_id" description:"Identifier of the page"`
	Content     json.RawMessage `                   description:"The whole content, as a ProseMirror doc, like the one POST /documents/{document_id}/versions takes"                                                                                                                                           json:"content,omitempty"  validate:"required_without=Markdown,excluded_with=Markdown"`
	Markdown    string          `                   description:"Instead of content: the whole content in Markdown. 1 MiB at most"                                                                                                                                                                             json:"markdown,omitempty" validate:"required_without=Content,max=1048576"`
	BaseVersion *int32          `                   description:"The number of the version the content was written on, which the last save returned; before the first one, the latest of GET /documents/{document_id}/versions (a new page has version 1). 409 (PageChanged) when someone saved another since" json:"base_version"       validate:"required,min=0"`
}

// AccessEntryInput is an access entry to set.
type AccessEntryInput struct {
	Principal string         `json:"principal"             validate:"required,oneof=user group project_members project_admins chat_participants workspace_members workspace_admins" description:"user, group, project_members, project_admins, chat_participants, workspace_members or workspace_admins"`
	ID        types.NullIDV7 `json:"principal_id,omitzero"                                                                                                                          description:"The user, group, project or chat; none for the workspace members or admins"`
	Level     string         `json:"level"                 validate:"required,oneof=view comment edit manage"                                                                       description:"view, comment, edit or manage"`
}

// PutDocumentAccessInput replaces the access set by users on a page.
type PutDocumentAccessInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7         `path:"document_id" description:"Identifier of the page"`
	Restricted bool               `                   description:"Whether it stops inheriting its home folder's access"                  json:"restricted"`
	Entries    []AccessEntryInput `                   description:"Entries set by users, up to 100; system and project link entries stay" json:"entries"    validate:"max=100,dive"`
}

// PutFolderAccessInput replaces the access set by users on a folder.
type PutFolderAccessInput struct {
	workspace.AuthenticatedWorkspaceUser

	FolderID   types.IDV7         `path:"folder_id" description:"Identifier of the folder"`
	Restricted bool               `                 description:"Whether it stops inheriting its parent folder's access; a project's folder stays restricted" json:"restricted"`
	Entries    []AccessEntryInput `                 description:"Entries set by users, up to 100; system and project link entries stay"                       json:"entries"    validate:"max=100,dive"`
}

// ReferenceInput is a reference to resolve.
type ReferenceInput struct {
	Kind       string     `json:"kind"                 validate:"required,oneof=document folder task project member group message event file" description:"document, folder, task, project, member, group, message, event or file"`
	ID         types.IDV7 `json:"id"                   validate:"required"                                                                    description:"The referenced item"`
	Occurrence *time.Time `json:"occurrence,omitempty"                                                                                        description:"For an event: the original start of one occurrence of a repeating event"`
}

// ResolveInput is a batch of references to resolve.
type ResolveInput struct {
	workspace.AuthenticatedWorkspaceUser

	References []ReferenceInput `json:"references" validate:"required,min=1,max=100,dive" description:"Up to 100 references, all kinds mixed"`
}

// SharedInput pages what is shared with the caller.
type SharedInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput
}

// BacklinksInput pages the documents referencing a page.
type BacklinksInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
}

// PutPropertiesInput replaces the properties of a page.
type PutPropertiesInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7   `path:"document_id" description:"Identifier of the page"`
	Status     *string      `                   description:"Status; omitted or null for none"                                                           json:"status,omitempty"      validate:"omitempty,oneof=draft in_progress in_review published archived"`
	ReviewDate *string      `                   description:"Review date (YYYY-MM-DD): the page is verified until then; omitted or null for none"        json:"review_date,omitempty" validate:"omitempty,datetime=2006-01-02"`
	Reviewers  []types.IDV7 `                   description:"Reviewers, active members (20 at most)"                                                     json:"reviewers"             validate:"max=20"`
	Labels     []string     `                   description:"Labels: category::value, or value ids, of the workspace's page label categories (up to 50)" json:"labels"                validate:"max=50"`
}

// LabelsInput lists the page label categories of a workspace.
type LabelsInput struct {
	workspace.AuthenticatedWorkspaceUser

	Counts bool `query:"counts" description:"Add, for facets, how many pages the caller sees have each value and leave each category unset"`
}

// PostLabelCategoryInput creates a page label category. Workspace admins
// only.
type PostLabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.CategoryBody
}

// PatchLabelCategoryInput partially updates a page label category.
// Workspace admins only.
type PatchLabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.CategoryPatchBody

	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// LabelCategoryInput targets a page label category.
type LabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser

	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// PostLabelValueInput adds a value last in a page label category.
// Workspace admins only.
type PostLabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.ValueBody

	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// PatchLabelValueInput partially updates or moves a page label value.
// Workspace admins only.
type PatchLabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.ValuePatchBody

	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
	ValueID    types.IDV7 `path:"value_id"    description:"Identifier of the value"`
}

// LabelValueInput targets a page label value.
type LabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser

	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
	ValueID    types.IDV7 `path:"value_id"    description:"Identifier of the value"`
}

// PostStepsInput sends co-editing steps.
type PostStepsInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID      types.IDV7        `path:"document_id" description:"Identifier of the document"`
	DocumentVersion int32             `                   description:"Document version co-editing started from (GET /collab)" json:"document_version" validate:"min=0"`
	Version         int32             `                   description:"Step version the steps follow"                          json:"version"          validate:"min=0"`
	ClientID        string            `                   description:"Identifier of the editor (one per tab)"                 json:"client_id"        validate:"required,max=64"`
	Steps           []json.RawMessage `                   description:"ProseMirror steps, as JSON (200 at most, 32 KiB each)"  json:"steps"            validate:"required,min=1,max=200"`
}

// StepsInput reads co-editing steps.
type StepsInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the document"`
	Since      int32      `                   description:"Step version to read after" query:"since" validate:"min=0"`
}

// ThreadsInput lists the comment threads of a page.
type ThreadsInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	Markdown   bool       `                   description:"Also return the content in Markdown, as markdown writes take it back" query:"markdown"`
}

// PostThreadInput opens a comment thread on a page.
type PostThreadInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7      `path:"document_id" description:"Identifier of the page"`
	Block      types.NullIDV7  `                   description:"Top-level block (busypeople.id) the thread is opened on; without a quote, the thread is on that whole block (404 when the page does not hold it)" json:"block,omitzero"`
	Quote      *string         `                   description:"Commented text (its first 1000 characters are kept): the thread is on text, then marked by the client"                                            json:"quote,omitempty"    validate:"omitempty,max=4000"`
	Content    json.RawMessage `                   description:"First comment, a ProseMirror doc of the comment profile"                                                                                          json:"content,omitempty"  validate:"required_without=Markdown,excluded_with=Markdown"`
	Markdown   string          `                   description:"Instead of content: the first comment in Markdown (no headings or tables), 1 MiB at most"                                                         json:"markdown,omitempty" validate:"required_without=Content,max=1048576"`
}

// PostCommentInput replies in a comment thread.
type PostCommentInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7      `path:"document_id" description:"Identifier of the page"`
	ThreadID   types.IDV7      `path:"thread_id"   description:"Identifier of the thread"`
	Content    json.RawMessage `                   description:"Comment, a ProseMirror doc of the comment profile"                                  json:"content,omitempty"  validate:"required_without=Markdown,excluded_with=Markdown"`
	Markdown   string          `                   description:"Instead of content: the comment in Markdown (no headings or tables), 1 MiB at most" json:"markdown,omitempty" validate:"required_without=Content,max=1048576"`
}

// ThreadInput targets a comment thread.
type ThreadInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	ThreadID   types.IDV7 `path:"thread_id"   description:"Identifier of the thread"`
}

// PatchCommentInput edits a comment.
type PatchCommentInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7      `path:"document_id" description:"Identifier of the page"`
	CommentID  types.IDV7      `path:"comment_id"  description:"Identifier of the comment"`
	Content    json.RawMessage `                   description:"New body, a ProseMirror doc of the comment profile"                                  json:"content,omitempty"  validate:"required_without=Markdown,excluded_with=Markdown"`
	Markdown   string          `                   description:"Instead of content: the new body in Markdown (no headings or tables), 1 MiB at most" json:"markdown,omitempty" validate:"required_without=Content,max=1048576"`
}

// CommentInput targets a comment.
type CommentInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	CommentID  types.IDV7 `path:"comment_id"  description:"Identifier of the comment"`
}

// CommentReactionInput targets a member's reaction to a comment.
type CommentReactionInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	CommentID  types.IDV7 `path:"comment_id"  description:"Identifier of the comment"`
	Emoji      string     `path:"emoji"       description:"One Unicode emoji, or :shortcode: of a custom emoji of the workspace, URL-encoded"`
}

// BlockHistoryInput reads a block's history.
type BlockHistoryInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the document"`
	BlockID    types.IDV7 `path:"block_id"    description:"Identifier of the block (busypeople.id)"`
}

// ApprovalsInput lists the decisions on a page version.
type ApprovalsInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	Version    int32      `                   description:"Version number; the latest when omitted" query:"version" validate:"min=0"`
}

// PutApprovalInput records the caller's decision on a page version.
type PutApprovalInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	Version    int32      `                   description:"Version number: the latest"     json:"version"        validate:"min=1"`
	Decision   string     `                   description:"approved or changes_requested"  json:"decision"       validate:"required,oneof=approved changes_requested"`
	Note       *string    `                   description:"Note (1000 characters at most)" json:"note,omitempty" validate:"omitempty,max=1000"`
}

// WorkspaceDocumentsInput targets the caller's pages of the session
// workspace.
type WorkspaceDocumentsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// SearchInput searches pages.
type SearchInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Query         string   `query:"q"               description:"Words to look for: pages whose name or text holds words starting with each" validate:"required,max=200" transform:"trimSpaces"`
	Labels        string   `query:"labels"          description:"Label filter, e.g. status::draft and not team::[ops, web]"                  validate:"max=1000"`
	HasLabel      []string `query:"has_label"       description:"Pages with a value of this label category (repeat the param, up to 50)"     validate:"max=50"`
	HasLabelValue []string `query:"has_label_value" description:"Pages with this label, category::value (repeat the param, up to 50)"        validate:"max=50"`
}

// PutTemplateInput flags a page as a template.
type PutTemplateInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
	Template   bool       `                   description:"Whether the page is a template" json:"template"`
}

// ImportInput creates a page from Markdown or HTML.
type ImportInput struct {
	workspace.AuthenticatedWorkspaceUser

	Folder  types.NullIDV7 `json:"folder,omitzero" description:"Home folder; omitted for the root"`
	Name    string         `json:"name,omitempty"  description:"Page name; the first heading (or the HTML title) when omitted" validate:"max=256"                      transform:"trimSpaces"`
	Format  string         `json:"format"          description:"markdown or html"                                              validate:"required,oneof=markdown html"`
	Content string         `json:"content"         description:"Content to import (1 MiB at most)"                             validate:"required,max=1048576"`
}

// ExportInput exports a document.
type ExportInput struct {
	workspace.AuthenticatedWorkspaceUser

	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the document"`
	Format     string     `                   description:"markdown, html, docx or pdf"                                                                                                  query:"format"   validate:"required,oneof=markdown html docx pdf"`
	Comments   bool       `                   description:"Append the comment threads as endnotes (html, docx, pdf)"                                                                     query:"comments"`
	TOC        bool       `                   description:"Start with a table of contents (html, docx, pdf)"                                                                             query:"toc"`
	Paper      string     `                   description:"Paper size of a PDF: a4 (default) or letter"                                                                                  query:"paper"    validate:"omitempty,oneof=a4 letter"`
	Inline     bool       `                   description:"Serve it for display in the browser rather than as a download (markdown as plain text, html, pdf; docx is always a download)" query:"inline"`
}

// RemindersInput lists the caller's reminders.
type RemindersInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	State string `query:"state" description:"overdue: due, neither done nor turned off, sent or not, oldest first; upcoming: not due yet, neither done nor turned off, soonest first; done: latest done first; sent and disabled (turned off before sent) are kept for older clients; all without it, by due time" validate:"omitempty,oneof=overdue upcoming done sent disabled"`
}

// CountRemindersInput counts the caller's reminders in a state.
type CountRemindersInput struct {
	workspace.AuthenticatedWorkspaceUser

	State string `query:"state" description:"As for the list: overdue, upcoming, done, sent or disabled; all without it" validate:"omitempty,oneof=overdue upcoming done sent disabled"`
}

// PatchReminderInput changes a reminder of the caller, marks it done or not,
// or turns it off or back on.
type PatchReminderInput struct {
	workspace.AuthenticatedWorkspaceUser

	ReminderID  types.IDV7 `path:"reminder_id" description:"Identifier of the reminder"`
	Done        *bool      `                   description:"Whether the reminder is done, sent or not: done, it is not sent; undone once due, it is overdue, not sent late. Not for a to-do's, done as its to-do is" json:"done,omitzero"`
	Disabled    *bool      `                   description:"Whether the reminder is turned off, before it is sent: it is then not sent"                                                                              json:"disabled,omitzero"`
	Note        *string    `                   description:"Its new title, on one line (140 characters at most); empty clears a chat's reminder's, without a description"                                            json:"note,omitzero"        validate:"omitempty,max=1000"`
	Description *string    `                   description:"Its new description, on several lines if needed (4000 characters at most); empty clears it"                                                              json:"description,omitzero" validate:"omitempty,max=4000"`
	Date        *string    `                   description:"Its new day, YYYY-MM-DD"                                                                                                                                 json:"date,omitzero"        validate:"omitempty,datetime=2006-01-02"`
	Time        *string    `                   description:"Its new time of day, HH:MM; empty for 9:00 in the caller's time zone"                                                                                    json:"time,omitzero"        validate:"omitempty,max=5"`
	Zone        *string    `                   description:"Its new time zone (IANA); empty for the caller's"                                                                                                        json:"zone,omitzero"        validate:"omitempty,max=64"`
}

// PostReminderInput sets a reminder from a chat, for the caller
// (/remindme) or another member (/remind @paul).
type PostReminderInput struct {
	workspace.AuthenticatedWorkspaceUser

	For         types.NullIDV7 `description:"Another active member to remind (/remind @paul), who reads the chat too when there is one; the caller without it"                                                                                                                                                                                   json:"for,omitzero"`
	Chat        types.NullIDV7 `description:"The chat it is set from, which the caller reads; without it, the reminder stands alone and needs a note"                                                                                                                                                                                            json:"chat,omitzero"`
	Message     types.NullIDV7 `description:"A message of the chat it is about (with chat only)"                                                                                                                                                                                                                                                 json:"message,omitzero"`
	Note        string         `description:"What to remind of: its title, on one line (140 characters at most), required without chat and with a description; never in a private chat, whose content stays encrypted. Without description, for older clients, up to 1000 characters: a longer note is split, the rest becoming the description" json:"note,omitzero"        transform:"trimSpaces" validate:"max=1000"`
	Description *string        `description:"More about it, plain text on several lines if needed (4000 characters at most); clients make its links clickable. Never in a private chat"                                                                                                                                                          json:"description,omitzero"                        validate:"omitempty,max=4000"`
	Date        string         `description:"Its day, YYYY-MM-DD"                                                                                                                                                                                                                                                                                json:"date"                                        validate:"required,datetime=2006-01-02"`
	Time        string         `description:"Its time of day, HH:MM; without it, 9:00 in the caller's time zone"                                                                                                                                                                                                                                 json:"time,omitzero"                               validate:"omitempty,datetime=15:04"`
	Zone        string         `description:"Its time zone (IANA); without it, the caller's"                                                                                                                                                                                                                                                     json:"zone,omitzero"                               validate:"omitempty,max=64"`
}

// RemindersSetForOthersInput lists the reminders the caller set for
// others.
type RemindersSetForOthersInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput
}

// ReminderInput targets a reminder.
type ReminderInput struct {
	workspace.AuthenticatedWorkspaceUser

	ReminderID types.IDV7 `path:"reminder_id" description:"Identifier of the reminder"`
}

// PurgeTrashInput deletes trashed items for good.
type PurgeTrashInput struct {
	workspace.AuthenticatedWorkspaceUser

	Documents []types.IDV7 `description:"Trashed pages to delete for good"                                                                  json:"documents,omitzero" validate:"max=100"`
	Folders   []types.IDV7 `description:"Trashed folders to delete for good, with their subfolders and the pages in them"                   json:"folders,omitzero"   validate:"max=100"`
	All       bool         `description:"Delete every trashed page and folder the caller manages (what GET /documents/trash lists) instead" json:"all,omitzero"`
}

// StartHereInput lists the pages pinned for newcomers.
type StartHereInput struct {
	workspace.AuthenticatedWorkspaceUser

	All bool `description:"Workspace admins: every pinned page, trashed or not visible to them included" query:"all"`
}

// StartHereOrderInput orders the pages pinned for newcomers.
type StartHereOrderInput struct {
	workspace.AuthenticatedWorkspaceUser

	IDs []types.IDV7 `json:"ids" description:"Pinned pages, trashed ones included, to put first in this order; the others keep their order after them" validate:"required,max=50"`
}

// GroupStartHereInput lists the pages a group's members read first.
type GroupStartHereInput struct {
	workspace.AuthenticatedWorkspaceUser

	GroupID types.IDV7 `path:"group_id" description:"Identifier of the group"`
	All     bool       `                description:"Workspace admins: every pinned page, trashed or not visible to them included" query:"all"`
}

// GroupStartHereDocumentInput pins or unpins a page for a group.
type GroupStartHereDocumentInput struct {
	workspace.AuthenticatedWorkspaceUser

	GroupID    types.IDV7 `path:"group_id"    description:"Identifier of the group"`
	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
}

// GroupStartHereOrderInput orders the pages pinned for a group.
type GroupStartHereOrderInput struct {
	workspace.AuthenticatedWorkspaceUser

	GroupID types.IDV7   `path:"group_id" description:"Identifier of the group"`
	IDs     []types.IDV7 `                description:"Pinned pages, trashed ones included, to put first in this order; the others keep their order after them" json:"ids" validate:"required,max=50"`
}

// ProjectStartHereInput lists the pages a project's members read first.
type ProjectStartHereInput struct {
	workspace.AuthenticatedWorkspaceUser

	ProjectID types.IDV7 `path:"id" description:"Identifier of the project"`
	All       bool       `          description:"Project and workspace admins: every pinned page, trashed or not visible to them included" query:"all"`
}

// ProjectStartHereDocumentInput pins or unpins a page for a project.
type ProjectStartHereDocumentInput struct {
	workspace.AuthenticatedWorkspaceUser

	ProjectID  types.IDV7 `path:"id"          description:"Identifier of the project"`
	DocumentID types.IDV7 `path:"document_id" description:"Identifier of the page"`
}

// ProjectStartHereOrderInput orders the pages pinned for a project.
type ProjectStartHereOrderInput struct {
	workspace.AuthenticatedWorkspaceUser

	ProjectID types.IDV7   `path:"id" description:"Identifier of the project"`
	IDs       []types.IDV7 `          description:"Pinned pages, trashed ones included, to put first in this order; the others keep their order after them" json:"ids" validate:"required,max=50"`
}

// HomeStartHereInput lists what the caller reads first.
type HomeStartHereInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// RenderKindsInput lists the kinds of content drawn.
type RenderKindsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// RenderInput draws content as an image.
type RenderInput struct {
	workspace.AuthenticatedWorkspaceUser

	Kind        string `json:"kind"                  validate:"required,oneof=mermaid math math_inline" description:"What the source is: mermaid (a diagram block of kind mermaid), math (a mathBlock's LaTeX) or math_inline (a mathInline's LaTeX)"`
	Source      string `json:"source"                validate:"required,max=20000"                      description:"The diagram's source or the formula's LaTeX, as the block holds it"`
	Theme       string `json:"theme,omitempty"       validate:"omitempty,oneof=light dark"              description:"light (dark ink, the default) or dark (light ink)"`
	Width       int    `json:"width,omitempty"       validate:"omitempty,min=100,max=4000"              description:"In CSS pixels: a diagram's longest side (its natural size by default), or the width a formula is laid out in (800 by default; the image is cropped to the formula). The image is twice as large"`
	Transparent bool   `json:"transparent,omitempty"                                                    description:"Leave the background transparent instead of the theme's"`
}
