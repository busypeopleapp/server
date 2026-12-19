package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// SearchDocumentsInput searches the pages.
type SearchDocumentsInput struct {
	Query  string `json:"query"            jsonschema:"words to find in the pages' names and contents"`
	Limit  int    `json:"limit,omitempty"  jsonschema:"how many pages to return, 20 by default, 100 at most"`
	Offset int    `json:"offset,omitempty" jsonschema:"how many pages to skip, for the next page"`
}

// SearchDocumentsOutput is a page of search results, best first.
type SearchDocumentsOutput struct {
	Documents []Document `json:"documents"`
	Total     int64      `json:"total"     jsonschema:"how many pages match, all pages included"`
}

// ListDocumentsInput designates a folder, or a project.
type ListDocumentsInput struct {
	Folder  string `json:"folder,omitempty"  jsonschema:"a folder id; the root folder when empty"`
	Project string `json:"project,omitempty" jsonschema:"a project id: list the pages linked to it instead of a folder"`
	Limit   int    `json:"limit,omitempty"   jsonschema:"with project: how many pages to return, 20 by default, 100 at most"`
	Offset  int    `json:"offset,omitempty"  jsonschema:"with project: how many pages to skip, for the next page"`
}

// ListDocumentsOutput is what a folder holds, or the pages of a project.
type ListDocumentsOutput struct {
	Folders   []Folder   `json:"folders,omitempty"`
	Documents []Document `json:"documents"`
	Total     int64      `json:"total,omitempty"   jsonschema:"with project: how many pages are linked, all pages included"`
}

// GetDocumentInput designates a page.
type GetDocumentInput struct {
	Document string `json:"document" jsonschema:"the page's id"`
}

// CreateDocumentInput describes a new page.
type CreateDocumentInput struct {
	Name     string `json:"name,omitempty"   jsonschema:"the page's name; the Markdown's first heading when empty"`
	Folder   string `json:"folder,omitempty" jsonschema:"the id of the folder to create it in; the root folder when empty"`
	Markdown string `json:"markdown"         jsonschema:"the page's content, in rich Markdown (headings, checklists and their {task=...} links, tables, Mermaid diagrams, callouts...: see the server instructions), 1 MiB at most"`
}

// UpdateDocumentInput changes a page, on the version the app read.
type UpdateDocumentInput struct {
	Document string         `json:"document"           jsonschema:"the page's id"`
	Version  int            `json:"version"            jsonschema:"the page's version, as get_document returned it: refused when the page changed since"`
	Name     string         `json:"name,omitempty"     jsonschema:"a new name for the page"`
	Markdown string         `json:"markdown,omitempty" jsonschema:"the page's whole new content, in rich Markdown (as create_document), 1 MiB at most; not with edits"`
	Edits    []DocumentEdit `json:"edits,omitempty"    jsonschema:"changes of parts of the page, applied in order, all or none; not with markdown"`
}

// DocumentEdit is a change of a part of a page.
type DocumentEdit struct {
	Action   string `json:"action"             jsonschema:"replace_section, insert_section, remove_section or replace_text"`
	Heading  string `json:"heading,omitempty"  jsonschema:"the section's heading, its exact text as get_document writes it without the #s, unique in the page; write its level too (## Plans) to tell apart headings of the same text. insert_section inserts after that section, or at the end of the page without a heading"`
	Markdown string `json:"markdown,omitempty" jsonschema:"replace_section and insert_section: the section's Markdown, its heading included (empty with replace_section removes it); replace_text: the Markdown replacing find"`
	Find     string `json:"find,omitempty"     jsonschema:"replace_text: the exact Markdown to replace, as get_document writes it; it must occur once in the page"`
}

// MoveDocumentInput moves a page to another folder.
type MoveDocumentInput struct {
	Document string `json:"document"         jsonschema:"the page's id"`
	Folder   string `json:"folder,omitempty" jsonschema:"the id of the folder to move it to; the root folder when empty"`
}

// DeleteDocumentInput designates a page to move to the trash.
type DeleteDocumentInput struct {
	Document string `json:"document" jsonschema:"the page's id"`
}

// DeleteDocumentOutput tells a page went to the trash.
type DeleteDocumentOutput struct {
	Trashed  bool   `json:"trashed"`
	Document string `json:"document" jsonschema:"the page moved to the trash, which a member who manages it can restore in BusyPeople"`
}

// Folder is a folder of pages.
type Folder struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Project string `json:"project,omitempty" jsonschema:"the project whose pages this folder holds"`
}

// Document is a page.
type Document struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Folder        string    `json:"folder,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
	CreatedViaApp string    `json:"created_via_app,omitempty" jsonschema:"the AI app the page was created with, through MCP; absent when created in BusyPeople"`
	UpdatedViaApp string    `json:"updated_via_app,omitempty" jsonschema:"the AI app its latest version was written with, through MCP; absent when a member saved it in BusyPeople"`
	// Excerpt is only given by search_documents.
	Excerpt string `json:"excerpt,omitempty" jsonschema:"where the words were found, matches in **bold**"`
	// Version is only given by get_document and update_document.
	Version int32 `json:"version,omitempty" jsonschema:"the page's version, to give update_document"`
	// CanEdit and Markdown are only given by get_document.
	CanEdit  bool   `json:"can_edit,omitempty"`
	Markdown string `json:"markdown,omitempty" jsonschema:"the page's content, in Markdown"`
}

// registerDocumentTools adds the tools on pages.
func (h *Handler) registerDocumentTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:        "search_documents",
		title:       "Search documents",
		description: "Searches the pages (documents) the user can read, by words of their names and contents.",
	}, h.searchDocuments)
	addTool(h, full, read, toolSpec{
		name:  "list_documents",
		title: "List documents",
		description: "Lists the folders and pages of a folder (the root by default) the user can read, or the " +
			"pages linked to a project.",
	}, h.listDocuments)
	addTool(h, full, read, toolSpec{
		name:  "get_document",
		title: "Get a document",
		description: "Gets a page (document) with its content in Markdown, and its version, which " +
			"update_document takes.",
	}, h.getDocument)
	addTool(h, full, read, toolSpec{
		name:  "create_document",
		title: "Create a document",
		description: "Creates a page (document) from Markdown, in a folder the user can edit (the root by " +
			"default). Without a name, the Markdown's first heading names it.",
		write: true,
	}, h.createDocument)
	addTool(h, full, read, toolSpec{
		name:        "update_document",
		title:       "Update a document",
		description: updateDocumentDescription,
		write:       true,
		destructive: true,
	}, h.updateDocument)
	addTool(h, full, read, toolSpec{
		name:  "move_document",
		title: "Move a document",
		description: "Moves a page (document) the user manages to another folder they can edit (the root " +
			"by default), last of it.",
		write: true,
	}, h.moveDocument)
	addTool(h, full, read, toolSpec{
		name:  "delete_document",
		title: "Delete a document",
		description: "Moves a page (document) the user manages to the trash, from which it can be " +
			"restored in BusyPeople.",
		write:       true,
		destructive: true,
	}, h.deleteDocument)
}

// updateDocumentDescription describes update_document.
const updateDocumentDescription = "Changes a page (document) the user can edit, as a new version marked as " +
	"written with this app: renames it (name), replaces its whole content (markdown), or changes parts " +
	"of it (edits), on the version get_document returned. Refused when the page changed since (read it " +
	"again), or while members edit it live and their latest changes are not saved yet (try again in a " +
	"minute).\n" +
	"Edits, applied in order, all or none: replace_section, insert_section and remove_section act on a " +
	"section, a heading and what follows it up to the next heading of the same or a higher level; " +
	"replace_text replaces an exact piece of the page's Markdown that occurs once. Nothing outside what " +
	"an edit replaces changes: the other blocks keep their comments, mentions, files and properties, and " +
	"so does a block written back exactly as get_document read it. Comments anchored in replaced content " +
	"become comments on the whole page, keeping their quote.\n" +
	"Members editing the page live get the new version. One typing at the very moment of the update may " +
	"lose those last keystrokes, as when a version is restored: if a member reports missing words right " +
	"after an update, that is why."

func (h *Handler) searchDocuments(
	ctx context.Context,
	c *Caller,
	in SearchDocumentsInput,
) (SearchDocumentsOutput, *oauth.Target, error) {
	if err := h.documents.RequireEnabled(ctx, c.Workspace.ID()); err != nil {
		return SearchDocumentsOutput{}, nil, documentError(err)
	}
	params := documents.SearchParams{Workspace: c.Workspace.ID(), Query: in.Query, Viewer: new(viewer(c))}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	results, total, err := h.documents.Search(ctx, params)
	if err != nil {
		return SearchDocumentsOutput{}, nil, documentError(err)
	}
	out := SearchDocumentsOutput{Documents: make([]Document, 0, len(results)), Total: total}
	bold := strings.NewReplacer("\x02", "**", "\x03", "**")
	for _, r := range results {
		d := documentOut(r.Document)
		d.Excerpt = bold.Replace(r.Excerpt)
		out.Documents = append(out.Documents, d)
	}
	return out, nil, nil
}

func (h *Handler) listDocuments(
	ctx context.Context,
	c *Caller,
	in ListDocumentsInput,
) (ListDocumentsOutput, *oauth.Target, error) {
	if err := h.documents.RequireEnabled(ctx, c.Workspace.ID()); err != nil {
		return ListDocumentsOutput{}, nil, documentError(err)
	}
	if in.Project != "" {
		return h.projectDocuments(ctx, c, in)
	}
	folder, err := parseOptionalID("folder", in.Folder)
	if err != nil {
		return ListDocumentsOutput{}, nil, err
	}
	v := viewer(c)
	nf := types.NewNullIDV7FromIDV7(folder)
	if _, err = h.documents.AccessFolder(ctx, c.Workspace.ID(), v, nf, documents.LevelView); err != nil {
		return ListDocumentsOutput{}, nil, documentError(err)
	}
	folders, docs, err := h.documents.Children(ctx, c.Workspace.ID(), nf)
	if err != nil {
		return ListDocumentsOutput{}, nil, documentError(err)
	}
	ids := make([]types.IDV7, 0, len(folders))
	for _, f := range folders {
		ids = append(ids, f.ID)
	}
	folderLevels, err := h.documents.FolderLevels(ctx, c.Workspace.ID(), v, ids)
	if err != nil {
		return ListDocumentsOutput{}, nil, fmt.Errorf("failed to read folder access: %w", err)
	}
	plain := make([]documents.Document, 0, len(docs))
	for _, d := range docs {
		plain = append(plain, d.Document)
	}
	docLevels, err := h.documents.DocumentLevels(ctx, c.Workspace.ID(), v, plain)
	if err != nil {
		return ListDocumentsOutput{}, nil, fmt.Errorf("failed to read document access: %w", err)
	}
	out := ListDocumentsOutput{Documents: []Document{}}
	for _, f := range folders {
		if folderLevels[f.ID] >= documents.LevelView {
			out.Folders = append(out.Folders, Folder{ID: f.ID.String(), Name: f.Name, Project: nullID(f.Project)})
		}
	}
	for _, d := range plain {
		if docLevels[d.ID] >= documents.LevelView {
			out.Documents = append(out.Documents, documentOut(d))
		}
	}
	return out, nil, nil
}

func (h *Handler) getDocument(ctx context.Context, c *Caller, in GetDocumentInput) (Document, *oauth.Target, error) {
	id, err := parseID("document", in.Document)
	if err != nil {
		return Document{}, nil, err
	}
	d, level, err := h.documents.AccessDocument(ctx, c.Workspace.ID(), viewer(c), id, documents.LevelView)
	if err != nil {
		return Document{}, nil, documentError(err)
	}
	if !d.IsPage() {
		return Document{}, nil, Invalid("no such document, or the user cannot see it")
	}
	out := documentOut(d)
	out.CanEdit = level >= documents.LevelEdit
	version, blocks, err := h.documents.PageVersion(ctx, d.ID, 0)
	if err != nil {
		return Document{}, nil, fmt.Errorf("failed to read the document's content: %w", err)
	}
	links, err := h.linkBase(ctx, c)
	if err != nil {
		return Document{}, nil, fmt.Errorf("failed to read the link base: %w", err)
	}
	out.Version, out.Markdown = version, renderBlocks(blocks, links)
	return out, documentTarget(d), nil
}

func (h *Handler) createDocument(
	ctx context.Context,
	c *Caller,
	in CreateDocumentInput,
) (Document, *oauth.Target, error) {
	folder, err := parseOptionalID("folder", in.Folder)
	if err != nil {
		return Document{}, nil, err
	}
	nf := types.NewNullIDV7FromIDV7(folder)
	if _, err = h.documents.AccessFolder(ctx, c.Workspace.ID(), viewer(c), nf, documents.LevelEdit); err != nil {
		return Document{}, nil, documentError(err)
	}
	d, err := h.documents.Import(ctx, documents.ImportParams{
		Workspace:   c.Workspace.ID(),
		Folder:      nf,
		Name:        strings.TrimSpace(in.Name),
		Format:      documents.ImportMarkdown,
		Content:     in.Markdown,
		Actor:       new(c.User.ID()),
		ImageWidths: true,
		StrictFiles: true,
	})
	if err != nil {
		return Document{}, nil, documentError(err)
	}
	out := documentOut(d)
	out.CanEdit = true
	return out, documentTarget(d), nil
}

func (h *Handler) updateDocument(
	ctx context.Context,
	c *Caller,
	in UpdateDocumentInput,
) (Document, *oauth.Target, error) {
	id, err := parseID("document", in.Document)
	if err != nil {
		return Document{}, nil, err
	}
	params, err := updatePageParams(c, id, in)
	if err != nil {
		return Document{}, nil, err
	}
	d, _, err := h.documents.AccessDocument(ctx, c.Workspace.ID(), viewer(c), id, documents.LevelEdit)
	if err != nil {
		return Document{}, nil, documentError(err)
	}
	if !d.IsPage() {
		return Document{}, nil, Invalid("no such document, or the user cannot see it")
	}
	if in.Markdown != "" || len(in.Edits) > 0 {
		blocks, errBlocks := h.editedBlocks(ctx, c, id, in)
		if errBlocks != nil {
			return Document{}, nil, errBlocks
		}
		params.Blocks = &blocks
	}
	updated, version, err := h.documents.UpdatePage(ctx, params)
	if err != nil {
		return Document{}, nil, documentError(err)
	}
	out := documentOut(updated)
	out.Version, out.CanEdit = version, true
	return out, documentTarget(updated), nil
}

func (h *Handler) moveDocument(
	ctx context.Context,
	c *Caller,
	in MoveDocumentInput,
) (Document, *oauth.Target, error) {
	id, err := parseID("document", in.Document)
	if err != nil {
		return Document{}, nil, err
	}
	folder, err := parseOptionalID("folder", in.Folder)
	if err != nil {
		return Document{}, nil, err
	}
	if _, err = h.managedPage(ctx, c, id); err != nil {
		return Document{}, nil, err
	}
	nf := types.NewNullIDV7FromIDV7(folder)
	if _, err = h.documents.AccessFolder(ctx, c.Workspace.ID(), viewer(c), nf, documents.LevelEdit); err != nil {
		return Document{}, nil, documentError(err)
	}
	d, err := h.documents.Move(ctx, c.Workspace.ID(), id, nf, documents.Position{}, new(c.User.ID()))
	if err != nil {
		return Document{}, nil, documentError(err)
	}
	return documentOut(d), documentTarget(d), nil
}

func (h *Handler) deleteDocument(
	ctx context.Context,
	c *Caller,
	in DeleteDocumentInput,
) (DeleteDocumentOutput, *oauth.Target, error) {
	id, err := parseID("document", in.Document)
	if err != nil {
		return DeleteDocumentOutput{}, nil, err
	}
	d, err := h.managedPage(ctx, c, id)
	if err != nil {
		return DeleteDocumentOutput{}, nil, err
	}
	if err = h.documents.Trash(ctx, c.Workspace.ID(), id, new(c.User.ID())); err != nil {
		return DeleteDocumentOutput{}, nil, documentError(err)
	}
	return DeleteDocumentOutput{Trashed: true, Document: id.String()}, documentTarget(d), nil
}

// projectDocuments lists the pages linked to a project.
func (h *Handler) projectDocuments(
	ctx context.Context,
	c *Caller,
	in ListDocumentsInput,
) (ListDocumentsOutput, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return ListDocumentsOutput{}, nil, err
	}
	params := documents.ListParams{Workspace: c.Workspace.ID(), Project: new(p.ID()), Viewer: new(viewer(c))}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	docs, total, err := h.documents.List(ctx, params)
	if err != nil {
		return ListDocumentsOutput{}, nil, documentError(err)
	}
	out := ListDocumentsOutput{Documents: make([]Document, 0, len(docs)), Total: total}
	for _, d := range docs {
		out.Documents = append(out.Documents, documentOut(d))
	}
	return out, projectTarget(p), nil
}

// contentMarkdown renders the latest content of a document in Markdown,
// its BusyPeople links as `x-busypeople:` URIs.
func (h *Handler) contentMarkdown(ctx context.Context, c *Caller, id types.IDV7) (string, error) {
	content, err := h.documents.LatestContent(ctx, id)
	if err != nil {
		return "", fmt.Errorf("failed to read the document's content: %w", err)
	}
	links, err := h.linkBase(ctx, c)
	if err != nil {
		return "", fmt.Errorf("failed to read the link base: %w", err)
	}
	return renderMarkdown(content, links), nil
}

// managedPage is a page the caller manages (moves, trashes).
func (h *Handler) managedPage(ctx context.Context, c *Caller, id types.IDV7) (documents.Document, error) {
	d, _, err := h.documents.AccessDocument(ctx, c.Workspace.ID(), viewer(c), id, documents.LevelManage)
	if err != nil {
		return documents.Document{}, documentError(err)
	}
	if !d.IsPage() {
		return documents.Document{}, Invalid("no such document, or the user cannot see it")
	}
	return d, nil
}

// editedBlocks are a page's blocks once update_document's markdown or
// edits apply to the version the app read.
func (h *Handler) editedBlocks(
	ctx context.Context,
	c *Caller,
	id types.IDV7,
	in UpdateDocumentInput,
) ([]documents.NewBlock, error) {
	_, current, err := h.documents.PageVersion(ctx, id, int32(in.Version))
	if err != nil {
		return nil, documentError(err)
	}
	links, err := h.linkBase(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("failed to read the link base: %w", err)
	}
	render := func(content json.RawMessage) string {
		return documents.BlockMarkdownLinks(content, links)
	}
	convert := func(markdown string) ([]documents.NewBlock, error) {
		return documents.ConvertMarkdown(ctx, markdown, links, pageResolver{h: h, c: c})
	}
	var blocks []documents.NewBlock
	if in.Markdown != "" {
		blocks, err = documents.ReplacePage(current, in.Markdown, render, convert)
	} else {
		edits := make([]documents.PageEdit, 0, len(in.Edits))
		for _, e := range in.Edits {
			edits = append(edits, documents.PageEdit{
				Action: documents.EditAction(e.Action), Heading: e.Heading, Markdown: e.Markdown, Find: e.Find,
			})
		}
		blocks, err = documents.EditPage(current, edits, render, convert)
	}
	if err != nil {
		return nil, documentError(err)
	}
	return blocks, nil
}

// linkBase is where the links of the Markdown tools read and write point:
// the workspace's, an image's display width included.
func (h *Handler) linkBase(ctx context.Context, c *Caller) (documents.LinkBase, error) {
	links, err := h.documents.LinkBase(ctx, c.Workspace.ID())
	if err != nil {
		return documents.LinkBase{}, err
	}
	links.ImageWidths = true
	return links, nil
}

// markdownBlocks converts Markdown into the blocks of a document.
func (h *Handler) markdownBlocks(ctx context.Context, c *Caller, markdown string) ([]documents.NewBlock, error) {
	if strings.TrimSpace(markdown) == "" {
		return nil, nil
	}
	links, err := h.linkBase(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("failed to read the link base: %w", err)
	}
	raw, _, err := documents.ConvertImport(ctx, documents.ImportMarkdown, markdown, links, pageResolver{h: h, c: c})
	if err != nil {
		return nil, documentError(err)
	}
	blocks, err := documents.ParseProseMirror(raw)
	if err != nil {
		return nil, documentError(err)
	}
	return blocks, nil
}

// updatePageParams checks what update_document was given, and starts the
// page's change.
func updatePageParams(c *Caller, id types.IDV7, in UpdateDocumentInput) (documents.UpdatePageParams, error) {
	if in.Version <= 0 || in.Version > math.MaxInt32 {
		return documents.UpdatePageParams{}, Invalid("give the version get_document returned")
	}
	if in.Markdown != "" && len(in.Edits) > 0 {
		return documents.UpdatePageParams{}, Invalid("give markdown or edits, not both")
	}
	params := documents.UpdatePageParams{
		Workspace: c.Workspace.ID(), Document: id, Version: int32(in.Version), Actor: new(c.User.ID()),
	}
	if name := strings.TrimSpace(in.Name); name != "" {
		params.Name = &name
	}
	if params.Name == nil && in.Markdown == "" && len(in.Edits) == 0 {
		return documents.UpdatePageParams{}, Invalid("nothing to change: give a name, markdown or edits")
	}
	return params, nil
}

// renderBlocks renders a version's blocks in Markdown, its BusyPeople
// links as `x-busypeople:` URIs.
func renderBlocks(blocks []documents.Block, links documents.LinkBase) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if md := documents.BlockMarkdownLinks(b.Content, links); md != "" {
			parts = append(parts, md)
		}
	}
	return strings.Join(parts, "\n\n")
}

// renderMarkdown renders a document's content in Markdown, its BusyPeople
// links as `x-busypeople:` URIs; empty for an empty document.
func renderMarkdown(content json.RawMessage, links documents.LinkBase) string {
	blocks, err := documents.ParseProseMirror(content)
	if err != nil {
		// An empty document has no block to render.
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if md := documents.BlockMarkdownLinks(b.Content, links); md != "" {
			parts = append(parts, md)
		}
	}
	return strings.Join(parts, "\n\n")
}

// viewer is the caller, for the document access rules.
func viewer(c *Caller) documents.Viewer {
	return documents.Viewer{User: c.User.ID(), Admin: c.Admin}
}

// documentOut writes a page, without its content.
func documentOut(d documents.Document) Document {
	return Document{
		ID: d.ID.String(), Name: d.Name, Folder: nullID(d.Folder), UpdatedAt: d.UpdatedAt,
		CreatedViaApp: appName(d.CreatedViaApp), UpdatedViaApp: appName(d.UpdatedViaApp),
	}
}

// documentTarget is a page, for the call history.
func documentTarget(d documents.Document) *oauth.Target {
	return &oauth.Target{Type: "document", ID: d.ID.String(), Label: d.Name}
}

// documentError tells the app why a document call failed, or keeps an
// unexpected error to log.
func documentError(err error) error {
	var (
		content *documents.ContentError
		edit    *documents.EditError
	)
	switch {
	case errors.As(err, &content):
		return Invalid("this content cannot go in this document: %s", content.Error())
	case errors.Is(err, documents.ErrNoSuchDocument):
		return Invalid("no such document, or the user cannot see it")
	case errors.Is(err, documents.ErrNoSuchFolder):
		return Invalid("no such folder, or the user cannot see it")
	case errors.Is(err, documents.ErrForbidden):
		return Denied("the user may not change this folder or document")
	case errors.Is(err, documents.ErrDisabled):
		return Denied("documents are turned off in this workspace")
	case errors.Is(err, documents.ErrNotAllowed):
		return Denied("the workspace does not allow this")
	case errors.Is(err, documents.ErrTrashed):
		return Invalid("the folder or document is in the trash")
	case errors.Is(err, documents.ErrQuota):
		return Denied("the workspace reached its documents quota")
	case errors.Is(err, documents.ErrInvalidSearch):
		return Invalid("search for at least one word")
	case errors.Is(err, documents.ErrInvalidImport), errors.Is(err, documents.ErrEmptyImport):
		return Invalid("the Markdown is empty or too large (1 MiB at most)")
	case errors.Is(err, documents.ErrVersionConflict):
		return Invalid("the page changed since that version: read it again with get_document, and make the " +
			"change on its latest version")
	case errors.Is(err, documents.ErrLiveEditing):
		return Invalid("a member is editing the page live, or did in the last minutes, and their latest " +
			"changes are not saved yet: try again in a few minutes")
	case errors.As(err, &edit):
		return Invalid("%s", edit.Error())
	case errors.Is(err, documents.ErrInvalidDocumentName):
		return Invalid("invalid document name")
	case errors.Is(err, documents.ErrInvalidBlock):
		return Invalid("this content cannot go in this document: %s", invalidBlockReason(err))
	case errors.Is(err, projects.ErrProjectArchived):
		return Denied("the project is archived: it is read-only")
	default:
		return err
	}
}

// invalidBlockReason is what a documents.ErrInvalidBlock says of the
// block at fault, such as "file <id> does not exist".
func invalidBlockReason(err error) string {
	if _, reason, ok := strings.Cut(err.Error(), documents.ErrInvalidBlock.Error()+": "); ok {
		return reason
	}
	return "a block is invalid"
}

// pageResolver is what Markdown written through MCP may reference: files,
// no message embed, the tasks the user can see, for the to-dos'
// `{task=...}` links, and the workspace's custom emoji.
type pageResolver struct {
	h *Handler
	c *Caller
}

// ImportFile accepts every file: saving the content checks each one, and
// refuses a file the document may not hold with an error naming it,
// rather than keeping its link's text.
func (pageResolver) ImportFile(context.Context, documents.BlockType, string) (bool, error) {
	return true, nil
}

// ImportMessages accepts no message.
func (pageResolver) ImportMessages(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

// ImportEmoji returns the shortcodes of the workspace's custom emoji
// among shortcodes; the others stay text.
func (r pageResolver) ImportEmoji(ctx context.Context, shortcodes []string) (map[string]bool, error) {
	list, err := r.h.emoji.List(ctx, r.c.Workspace.ID())
	if err != nil {
		return nil, fmt.Errorf("failed to read the custom emoji: %w", err)
	}
	out := map[string]bool{}
	for _, e := range list {
		if slices.Contains(shortcodes, e.Shortcode) {
			out[e.Shortcode] = true
		}
	}
	return out, nil
}

// ImportTasks returns the ids of the tasks the user can see, by id or
// number; the others are left out, and their to-dos stay unlinked.
func (r pageResolver) ImportTasks(ctx context.Context, refs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, ref := range refs {
		id, err := r.taskRef(ctx, ref)
		if err == nil {
			_, _, err = r.h.projects.VisibleTask(ctx, r.h.projectActor(r.c), r.c.Workspace.ID(), id)
		}
		switch {
		case err == nil:
			out[ref] = id.String()
		case errors.Is(err, errNoTaskRef),
			errors.Is(err, projects.ErrNoSuchTask),
			errors.Is(err, projects.ErrNoSuchProject):
		default:
			return nil, fmt.Errorf("failed to read a to-do's task: %w", err)
		}
	}
	return out, nil
}

// errNoTaskRef is a to-do's task reference that is neither an id nor a
// number.
var errNoTaskRef = errors.New("not a task reference")

// taskRef is the task a to-do's reference names: its id, or a number.
func (r pageResolver) taskRef(ctx context.Context, ref string) (types.IDV7, error) {
	if n, ok := projects.ParseTaskNumber(ref); ok {
		t, err := r.h.projects.GetTaskByNumber(ctx, r.c.Workspace.ID(), n)
		return t.ID, err
	}
	id, err := types.NewIDV7(ref)
	if err != nil {
		return types.IDV7{}, errNoTaskRef
	}
	return id, nil
}
