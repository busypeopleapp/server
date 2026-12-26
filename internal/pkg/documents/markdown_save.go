package documents

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// SaveMarkdownParams carries a new version of a page or a description
// written in Markdown, by [Instance.SaveMarkdown].
type SaveMarkdownParams struct {
	Workspace types.IDV7
	Document  types.IDV7
	// Version is the version the Markdown was written on: the latest, else
	// [ErrVersionConflict]; 0 for the latest.
	Version  int32
	Markdown string
	Actor    *types.IDV7
}

// MarkdownLinks is the link base of the Markdown members read and write
// through the API: a workspace's, an image's display width included.
func (i *Instance) MarkdownLinks(ctx context.Context, workspace types.IDV7) (LinkBase, error) {
	links, err := i.LinkBase(ctx, workspace)
	if err != nil {
		return LinkBase{}, err
	}
	links.ImageWidths = true
	return links, nil
}

// MarkdownBlocks converts Markdown a member writes in a workspace into
// blocks, for a comment, a description or a page (saving them checks the
// profile): BusyPeople's Markdown (see [ConvertMarkdown]), its to-dos
// linking the workspace's tasks, its quotes the messages of its public
// chats, and `:shortcode:` its live custom emoji. Saving the blocks checks
// the files they embed. Markdown with nothing to show has no block; more
// than [MaxImportSize] bytes is [ErrInvalidImport].
func (i *Instance) MarkdownBlocks(ctx context.Context, workspace types.IDV7, markdown string) ([]NewBlock, error) {
	links, err := i.MarkdownLinks(ctx, workspace)
	if err != nil {
		return nil, err
	}
	return i.convertMarkdown(ctx, workspace, links, markdown)
}

// ContentMarkdown renders blocks in Markdown, as [Instance.MarkdownBlocks]
// and [Instance.SaveMarkdown] read it back, under links (see
// [Instance.MarkdownLinks]); empty without blocks.
func ContentMarkdown(blocks []Block, links LinkBase) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if md := BlockMarkdownLinks(b.Content, links); md != "" {
			parts = append(parts, md)
		}
	}
	return strings.Join(parts, "\n\n")
}

// ProseMirrorMarkdown renders a document's ProseMirror content (see
// [BuildProseMirror]) in Markdown, like [ContentMarkdown] its blocks: as
// [Instance.MarkdownBlocks] reads it back under links (see
// [Instance.MarkdownLinks]); empty for an empty document.
func ProseMirrorMarkdown(content json.RawMessage, links LinkBase) string {
	blocks, err := ParseProseMirror(content)
	if err != nil {
		// An empty document has no block to render.
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if md := BlockMarkdownLinks(b.Content, links); md != "" {
			parts = append(parts, md)
		}
	}
	return strings.Join(parts, "\n\n")
}

// SaveMarkdown saves a new version of a page or a description from
// Markdown written on its latest version (see [ContentMarkdown]), like
// [Instance.UpdatePage] saves new content: [ErrVersionConflict] when the
// document changed since, [ErrLiveEditing] while co-editing steps wait for
// a snapshot. A block the Markdown writes as it was is kept as it was, its
// id and the threads on it included; threads whose block or marked text
// the new version no longer holds become threads on the whole page.
func (i *Instance) SaveMarkdown(ctx context.Context, params SaveMarkdownParams) (Version, error) {
	number, blocks, err := i.markdownOn(ctx, params.Workspace, params.Document, params.Version, params.Markdown)
	if err != nil {
		return Version{}, err
	}
	var out Version
	err = i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		row, errLock := i.lockContent(ctx, q, params.Workspace, params.Document, number, takesMarkdown)
		if errLock != nil {
			return errLock
		}
		out, errLock = i.savePageContent(ctx, q, tx, row, number, blocks, params.Actor)
		return errLock
	})
	return out, err
}

// markdownOn converts Markdown written on a version of a document, the
// latest when version is 0, into its new blocks: those it writes as they
// were are kept. Returns the version's number.
func (i *Instance) markdownOn(
	ctx context.Context,
	workspace, document types.IDV7,
	version int32,
	markdown string,
) (int32, []NewBlock, error) {
	number, current, err := i.PageVersion(ctx, document, version)
	if err != nil {
		return 0, nil, err
	}
	// The Markdown was read with the linked to-dos' live state.
	if current, err = i.WithTaskStates(ctx, workspace, current); err != nil {
		return 0, nil, err
	}
	links, err := i.MarkdownLinks(ctx, workspace)
	if err != nil {
		return 0, nil, err
	}
	blocks, err := ReplacePage(
		current,
		markdown,
		func(content json.RawMessage) string { return BlockMarkdownLinks(content, links) },
		func(markdown string) ([]NewBlock, error) {
			return i.convertMarkdown(ctx, workspace, links, markdown)
		},
	)
	return number, blocks, err
}

// convertMarkdown converts Markdown written in a workspace, under links
// (see [Instance.MarkdownBlocks]).
func (i *Instance) convertMarkdown(
	ctx context.Context,
	workspace types.IDV7,
	links LinkBase,
	markdown string,
) ([]NewBlock, error) {
	resolver := &importResolver{q: i.db.Read().GetRepository(), workspace: workspace}
	return ConvertMarkdown(ctx, markdown, links, resolver)
}

// takesMarkdown tells whether a document's versions may be written in
// Markdown: a page's or a description's, not a comment's.
func takesMarkdown(d Document) bool {
	return d.Profile != ProfileComment
}
