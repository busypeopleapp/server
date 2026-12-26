package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// Who a [PageAccessEntry] gives access to.
const (
	// PrincipalUser is a member.
	PrincipalUser = "user"
	// PrincipalGroup is a group.
	PrincipalGroup = "group"
	// PrincipalProjectMembers are the members of a project.
	PrincipalProjectMembers = "project_members"
	// PrincipalProjectAdmins are its administrators.
	PrincipalProjectAdmins = "project_admins"
	// PrincipalChatParticipants are the members of a chat.
	PrincipalChatParticipants = "chat_participants"
	// PrincipalWorkspaceMembers are every member; without a PrincipalID.
	PrincipalWorkspaceMembers = "workspace_members"
	// PrincipalWorkspaceAdmins are the workspace's administrators;
	// without a PrincipalID.
	PrincipalWorkspaceAdmins = "workspace_admins"
)

// The levels of access, each including those before.
const (
	// LevelView reads.
	LevelView = "view"
	// LevelComment comments.
	LevelComment = "comment"
	// LevelEdit writes. Give it once the page is no longer written live:
	// a member editing it stops the live writing ([ErrPageLiveEdited]).
	LevelEdit = "edit"
	// LevelManage moves, deletes and shares.
	LevelManage = "manage"
)

// Folder is a folder of pages.
type Folder struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Parent string `json:"parent"`
	// Integration is the integration whose own folder it is.
	Integration string `json:"integration"`
	// Restricted tells it does not inherit its parent folder's access.
	Restricted bool `json:"restricted"`
	// Access is the bot's level.
	Access    string    `json:"access"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NewPage is a page to create.
type NewPage struct {
	Name string `json:"name"`
	// Folder is where to create it, such as the integration's folder
	// ([Client.IntegrationFolder]); the root when empty.
	Folder string `json:"folder,omitempty"`
	// Template is a page whose content the page starts with.
	Template string `json:"template,omitempty"`
}

// PageAccessEntry gives someone access to a page or a folder.
type PageAccessEntry struct {
	// Principal is who: [PrincipalUser], [PrincipalChatParticipants]...
	Principal string `json:"principal"`
	// PrincipalID is the user, group, project or chat; empty for the
	// workspace's members or administrators.
	PrincipalID string `json:"principal_id,omitempty"`
	// Level is [LevelView], [LevelComment], [LevelEdit] or
	// [LevelManage].
	Level string `json:"level"`
}

// NewPageAccess is the access to set on a page or a folder.
type NewPageAccess struct {
	// Restricted stops inheriting the access of the folder it is in.
	Restricted bool `json:"restricted"`
	// Entries replace those set before, 100 at most.
	Entries []PageAccessEntry `json:"entries"`
}

// PageAccess is who may read or write a page or a folder.
type PageAccess struct {
	// Restricted tells it does not inherit its folder's access.
	Restricted bool `json:"restricted"`
	// Access is the bot's level.
	Access string `json:"access"`
	// Entries are its own.
	Entries []PageAccessEntry `json:"entries"`
	// Inherited are those of its folders it inherits, nearest first.
	Inherited []PageAccessEntry `json:"inherited"`
}

// PageContent is the content of a page: one of its fields.
type PageContent struct {
	// Markdown is the whole content in Markdown, 1 MiB at most.
	Markdown string `json:"markdown,omitempty"`
	// Content is the whole content as a ProseMirror document.
	Content json.RawMessage `json:"content,omitempty"`
}

// PageVersion is a version of a page's content.
type PageVersion struct {
	ID string `json:"id"`
	// Page is the page's id.
	Page string `json:"document"`
	// Version is its number, from 1: the empty version a page is created
	// with.
	Version   int32     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	// Live is set on a version being written live.
	Live *PageLive `json:"live,omitempty"`
}

// PageLive is a page being written live.
type PageLive struct {
	Version int32 `json:"version"`
	// Writer is the integration's bot.
	Writer    string    `json:"writer"`
	StartedAt time.Time `json:"started_at"`
	// ExpiresAt is when it ends without another save: 1 minute after the
	// last.
	ExpiresAt time.Time `json:"expires_at"`
}

// PageApproval is an approval of a version of a page.
type PageApproval struct {
	Version int32 `json:"version"`
	// User is the member who approved; empty for a guest.
	User string `json:"user"`
	// Guest is who approved from outside the workspace; nil for a member.
	Guest      *PageGuest `json:"guest"`
	Note       string     `json:"note"`
	ApprovedAt time.Time  `json:"approved_at"`
}

// PageGuest is someone from outside the workspace a page is shared with.
type PageGuest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// LivePage writes a page live: it keeps the number of the version each
// save starts from. Use it from one goroutine at a time.
type LivePage struct {
	client *Client
	page   string
	// version is 0 until the latest is read.
	version int32
}

// IntegrationFolder reads the integration's own folder (pages:read):
// [ErrNotFound] when it has none.
func (c *Client) IntegrationFolder(ctx context.Context) (*Folder, error) {
	out := &Folder{}
	if err := c.Do(ctx, http.MethodGet, "/documents/integration-folder", nil, out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateFolder creates a folder in another, or at the root when parent
// is empty (pages:write).
func (c *Client) CreateFolder(ctx context.Context, parent, name string) (*Folder, error) {
	in := struct {
		Parent string `json:"parent,omitempty"`
		Name   string `json:"name"`
	}{parent, name}
	out := &Folder{}
	if err := c.Do(ctx, http.MethodPost, "/documents/folders", in, out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreatePage creates a page (pages:write).
func (c *Client) CreatePage(ctx context.Context, p NewPage) (*Page, error) {
	out := &Page{}
	if err := c.Do(ctx, http.MethodPost, "/documents", p, out); err != nil {
		return nil, err
	}
	return out, nil
}

// PageAccess reads who may read or write a page the bot manages
// (pages:write).
func (c *Client) PageAccess(ctx context.Context, page string) (*PageAccess, error) {
	return c.access(ctx, http.MethodGet, pagePath(page), nil)
}

// SetPageAccess sets who may read or write a page the bot manages, such
// as those it created (pages:write). While
// the page is written live, give [LevelView] or [LevelComment] only.
func (c *Client) SetPageAccess(ctx context.Context, page string, a NewPageAccess) (*PageAccess, error) {
	return c.access(ctx, http.MethodPut, pagePath(page), &a)
}

// FolderAccess reads who may read or write a folder the bot manages
// (pages:write).
func (c *Client) FolderAccess(ctx context.Context, folder string) (*PageAccess, error) {
	return c.access(ctx, http.MethodGet, pagePath("folders")+"/"+url.PathEscape(folder), nil)
}

// SetFolderAccess sets who may read or write a folder the bot manages
// (pages:write).
func (c *Client) SetFolderAccess(ctx context.Context, folder string, a NewPageAccess) (*PageAccess, error) {
	return c.access(ctx, http.MethodPut, pagePath("folders")+"/"+url.PathEscape(folder), &a)
}

// SavePageLive saves a page the integration updates every few seconds
// (pages:write), on top of the version base: the one the last save
// returned, or [Client.LatestPageVersion] before the first one, since a page
// just created has a version already. The first save creates a version, the
// next ones replace its content.
// The page shows as written live for 1 minute after each save, or until
// [Client.SavePage]. It is [ErrPageChanged] when someone saved another
// version since base, and [ErrPageLiveEdited] while members edit it.
// [Client.WriteLive] keeps the versions.
func (c *Client) SavePageLive(ctx context.Context, page string, content PageContent, base int32) (*PageVersion, error) {
	in := struct {
		PageContent

		BaseVersion int32 `json:"base_version"`
	}{content, base}
	out := &PageVersion{}
	if err := c.Do(ctx, http.MethodPut, pagePath(page)+"/live", in, out); err != nil {
		return nil, err
	}
	return out, nil
}

// SavePage saves a new version of a page (pages:write), and ends its
// live writing. With Markdown, base is the version it was written on:
// [ErrPageChanged] when someone saved another since; 0 for the latest.
func (c *Client) SavePage(ctx context.Context, page string, content PageContent, base int32) (*PageVersion, error) {
	in := struct {
		PageContent

		BaseVersion int32 `json:"base_version,omitempty"`
	}{PageContent: content}
	if content.Markdown != "" {
		in.BaseVersion = base
	}
	out := &PageVersion{}
	if err := c.Do(ctx, http.MethodPost, pagePath(page)+"/versions", in, out); err != nil {
		return nil, err
	}
	return out, nil
}

// LatestPageVersion reads the latest version of a page, without its content
// (pages:read).
func (c *Client) LatestPageVersion(ctx context.Context, page string) (*PageVersion, error) {
	var out struct {
		List []PageVersion `json:"list"`
	}
	// Newest first.
	header := http.Header{"Range": {"items=0-0"}}
	if err := c.do(ctx, http.MethodGet, pagePath(page)+"/versions", header, nil, &out); err != nil {
		return nil, err
	}
	if len(out.List) == 0 {
		return nil, errors.New("the page has no version")
	}
	return &out.List[0], nil
}

// WriteLive writes a page live, from the version base: 0 for the latest when
// the first save is made, as for a page just created.
func (c *Client) WriteLive(page string, base int32) *LivePage {
	return &LivePage{client: c, page: page, version: base}
}

// PageURL is a page's address in the web app, for people; empty for an
// installation set up before the SDK kept [Installation.WebURL].
func (c *Client) PageURL(page string) string {
	if c.in.WebURL == "" {
		return ""
	}
	return c.in.WebURL + "/docs/" + url.PathEscape(page)
}

// Save saves the whole content, in Markdown ([Client.SavePageLive]).
// Save again within a minute, even unchanged, for the page to keep
// showing as written live.
func (l *LivePage) Save(ctx context.Context, markdown string) error {
	if l.version == 0 {
		latest, err := l.client.LatestPageVersion(ctx, l.page)
		if err != nil {
			return err
		}
		l.version = latest.Version
	}
	v, err := l.client.SavePageLive(ctx, l.page, PageContent{Markdown: markdown}, l.version)
	if err != nil {
		return err
	}
	l.version = v.Version
	return nil
}

// Finish saves the last content and ends the live writing
// ([Client.SavePage]).
func (l *LivePage) Finish(ctx context.Context, markdown string) error {
	v, err := l.client.SavePage(ctx, l.page, PageContent{Markdown: markdown}, l.version)
	if err != nil {
		return err
	}
	l.version = v.Version
	return nil
}

// Version is the number of the last version saved, or of the one the first
// save starts from; 0 when it is not read yet.
func (l *LivePage) Version() int32 {
	return l.version
}

// access reads or sets an access.
func (c *Client) access(ctx context.Context, method, path string, in *NewPageAccess) (*PageAccess, error) {
	out := &PageAccess{}
	var body any
	if in != nil {
		if in.Entries == nil {
			in.Entries = []PageAccessEntry{}
		}
		body = in
	}
	if err := c.Do(ctx, method, path+"/access", body, out); err != nil {
		return nil, err
	}
	return out, nil
}

// pagePath is the route of a page.
func pagePath(page string) string {
	return "/documents/" + url.PathEscape(page)
}
