package documents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"busypeople.tech/server/internal/pkg/docexport"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/gotenberg"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mermaid"
	"busypeople.tech/server/internal/pkg/renders"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// exportTimeout caps an export, from rendering to the end of the download:
// the route timeout also covers streaming the file to slow clients. A PDF
// conversion is capped separately by the gotenberg.timeout setting.
const exportTimeout = 30 * time.Minute

// exportHTMLPolicy is the Content-Security-Policy of exported HTML: no
// script, no request, only its inline styles and data-URI images, as an
// opaque origin.
const exportHTMLPolicy = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'"

// exportFormats are the media types and extensions of the formats.
var exportFormats = map[string]struct{ mime, ext string }{
	formatMarkdown: {"text/markdown; charset=utf-8", "md"},
	formatHTML:     {"text/html; charset=utf-8", "html"},
	formatDOCX:     {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", formatDOCX},
	formatPDF:      {"application/pdf", formatPDF},
}

// Export formats named more than once.
const (
	formatMarkdown = "markdown"
	formatHTML     = "html"
	formatDOCX     = "docx"
	formatPDF      = "pdf"
)

// HandleExport exports a document's latest version as a download. It needs
// the view level.
func (r *Resources) HandleExport(ctx context.Context, in ExportInput) (route.Response, error) {
	if in.Format == formatPDF && !r.pdf.Enabled(ctx) {
		return route.Response{}, resterrors.NewNoPDF()
	}
	d, _, err := r.loadDocument(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView)
	if err != nil {
		return route.Response{}, err
	}
	if err = r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceExports); err != nil {
		return route.Response{}, err
	}
	content, err := r.documents.LatestContent(ctx, d.ID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the document: %w", err)
	}
	data, err := r.render(ctx, in, d, content)
	if err != nil {
		return route.Response{}, err
	}
	maxMB, err := r.documents.Limit(ctx, in.WorkspaceID, docsModule.WorkspaceExportMaxMB)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the export size limit: %w", err)
	}
	if int64(len(data)) > maxMB<<20 {
		return route.Response{}, resterrors.NewPlanQuota(
			locale.Get(ctx).Get("the export is larger than the workspace allows"),
		)
	}
	contentType, headers := exportHeaders(in, exportName(d))
	return route.Response{
		StatusCode: http.StatusOK, Headers: headers, Body: io.NopCloser(bytes.NewReader(data)),
		ContentType: contentType, ContentLength: int64(len(data)),
	}, nil
}

// exportHeaders are an export's media type and headers: a download, or,
// inline, a page the browser shows (Markdown as plain text; DOCX is always
// a download). HTML is sandboxed either way.
func exportHeaders(in ExportInput, name string) (string, http.Header) {
	format := exportFormats[in.Format]
	contentType, disposition := format.mime, "attachment"
	if in.Inline && in.Format != formatDOCX {
		disposition = "inline"
		if in.Format == formatMarkdown {
			contentType = "text/plain; charset=utf-8"
		}
	}
	headers := http.Header{}
	headers.Set("Content-Disposition", disposition+"; filename*=UTF-8''"+url.PathEscape(name+"."+format.ext))
	headers.Set("X-Content-Type-Options", "nosniff")
	if in.Format == formatHTML {
		headers.Set("Content-Security-Policy", exportHTMLPolicy)
	}
	return contentType, headers
}

// RegisterExportRoutes registers the export route.
func (r *Resources) RegisterExportRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/export", r.HandleExport,
		route.WithRouteTimeout(exportTimeout),
		route.WithResponse(http.StatusNotImplemented, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "PDF asked without a PDF converter (NoPDF)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Export a document")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Downloads the latest version as Markdown, HTML, DOCX or PDF (PDF needs a Gotenberg service), or with inline, serves it for display in the browser (not DOCX). Mentions show the names the caller sees; images come as pictures, other embeds as labelled boxes.",
		)),
	)
}

// render renders a document in the asked format.
func (r *Resources) render(
	ctx context.Context,
	in ExportInput,
	d docsModule.Document,
	content json.RawMessage,
) ([]byte, error) {
	name := exportName(d)
	if in.Format == formatMarkdown {
		links, err := r.documents.LinkBase(ctx, in.WorkspaceID)
		if err != nil {
			return nil, err
		}
		return exportMarkdown(name, content, links)
	}
	labels, err := r.exportLabels(ctx, in.AuthenticatedWorkspaceUser, content)
	if err != nil {
		return nil, err
	}
	loc := locale.Get(ctx)
	doc := docexport.Document{
		Title: name, Content: content, Labels: labels, TableOfContents: in.TOC, ExportedAt: time.Now(),
		CommentsTitle: loc.Get("Comments"), ResolvedLabel: loc.Get("resolved"),
		Names: docexport.LocaleNames(loc), Dates: docexport.LocaleDates(loc, userTimeZone(in.User)),
	}
	if doc.Diagrams, err = r.exportDiagrams(ctx, content); err != nil {
		return nil, err
	}
	if doc.Images, err = r.exportImages(ctx, in.WorkspaceID, docexport.ImageFiles(content)); err != nil {
		return nil, err
	}
	if in.Format != formatDOCX {
		if doc.Emoji, err = r.exportEmoji(ctx, in.WorkspaceID, docexport.EmojiShortcodes(content)); err != nil {
			return nil, err
		}
	}
	if in.Comments && d.IsPage() {
		if doc.Comments, err = r.exportComments(ctx, in.AuthenticatedWorkspaceUser, d.ID); err != nil {
			return nil, err
		}
	}
	switch in.Format {
	case formatDOCX:
		return docexport.DOCX(doc)
	case formatPDF:
		page, errHTML := docexport.HTML(doc)
		if errHTML != nil {
			return nil, fmt.Errorf("failed to render the document: %w", errHTML)
		}
		paper := gotenberg.PaperA4
		if in.Paper == string(gotenberg.PaperLetter) {
			paper = gotenberg.PaperLetter
		}
		return r.pdf.HTMLToPDF(ctx, page, paper)
	default:
		return docexport.HTML(doc)
	}
}

// maxExportDiagrams is how many distinct diagrams an export draws; the
// others show their source.
const maxExportDiagrams = 50

// exportDiagrams draws the content's Mermaid diagrams (see renders). A
// diagram it cannot draw shows its source; without mermaid-cli, every
// diagram shows a placeholder asking to install it.
func (r *Resources) exportDiagrams(ctx context.Context, content json.RawMessage) (map[string][]byte, error) {
	sources := docexport.DiagramSources(content)
	images := map[string][]byte{}
	var placeholder []byte
	for _, source := range sources[:min(len(sources), maxExportDiagrams)] {
		if placeholder != nil {
			images[source] = placeholder
			continue
		}
		image, err := r.renders.Render(ctx, renders.Request{Kind: renders.KindMermaid, Source: source})
		switch {
		case err == nil:
			images[source] = image
		case errors.Is(err, renders.ErrUnavailable):
			if placeholder, err = mermaid.Placeholder(
				locale.Get(ctx).Get("Diagram could not be generated, install mermaid-cli"),
			); err != nil {
				return nil, fmt.Errorf("failed to draw the diagram placeholder: %w", err)
			}
			images[source] = placeholder
		case ctx.Err() != nil:
			return nil, fmt.Errorf("failed to draw a diagram: %w", context.Cause(ctx))
		case errors.Is(err, renders.ErrRender), errors.Is(err, renders.ErrInvalidRequest):
			// Shown as its source; mermaid logged why.
		default:
			return nil, fmt.Errorf("failed to draw a diagram: %w", err)
		}
	}
	return images, nil
}

// exportMarkdown renders a document as Markdown, its blocks' renditions,
// with BusyPeople links under links.
func exportMarkdown(name string, content json.RawMessage, links docsModule.LinkBase) ([]byte, error) {
	blocks, err := docsModule.ParseProseMirror(content)
	if err != nil {
		return nil, fmt.Errorf("failed to render the document: %w", err)
	}
	parts := []string{"# " + name}
	for _, b := range blocks {
		if md := docsModule.BlockMarkdownLinks(b.Content, links); md != "" {
			parts = append(parts, md)
		}
	}
	return []byte(strings.Join(parts, "\n\n") + "\n"), nil
}

// exportLabels resolves the names of what content references, as the
// caller sees them (100 at most).
func (r *Resources) exportLabels(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	content json.RawMessage,
) (map[string]string, error) {
	refs := collectExportRefs(content)
	if len(refs) == 0 {
		return map[string]string{}, nil
	}
	resp, err := r.HandleResolve(ctx, ResolveInput{AuthenticatedWorkspaceUser: in, References: refs})
	if err != nil {
		return nil, err
	}
	out, _ := resp.Response.(ResolveOutput)
	labels := map[string]string{}
	for id, m := range out.Members {
		labels[id] = memberLabel(m)
	}
	for id, g := range out.Groups {
		labels[id] = g.Name
	}
	for id, doc := range out.Documents {
		labels[id] = doc.Name
	}
	for id, t := range out.Tasks {
		if t.Name != "" {
			labels[id] = fmt.Sprintf("#%d %s", t.Number, t.Name)
		}
	}
	for id, p := range out.Projects {
		labels[id] = p.Name
	}
	return labels, nil
}

// exportComments returns the threads of a page, with their authors' names
// and comments as text.
func (r *Resources) exportComments(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	document types.IDV7,
) ([]docexport.Thread, error) {
	threads, err := r.documents.Threads(ctx, document)
	if err != nil {
		return nil, fmt.Errorf("failed to list threads: %w", err)
	}
	names, err := r.commentAuthors(ctx, in, threads)
	if err != nil {
		return nil, err
	}
	out := make([]docexport.Thread, 0, len(threads))
	for _, t := range threads {
		thread := docexport.Thread{Resolved: t.ResolvedAt != nil}
		if t.Quote != nil {
			thread.Quote = *t.Quote
		}
		if t.Anchor == docsModule.AnchorBlock && t.Block.Valid {
			thread.Block = t.Block.IDV7.String()
		}
		for _, c := range t.Comments {
			if c.DeletedAt != nil {
				continue
			}
			comment, errComment := r.exportComment(ctx, c, names)
			if errComment != nil {
				return nil, errComment
			}
			thread.Comments = append(thread.Comments, comment)
		}
		out = append(out, thread)
	}
	return out, nil
}

// exportComment returns a comment with its author's name and its text.
func (r *Resources) exportComment(
	ctx context.Context,
	c docsModule.Comment,
	names map[string]string,
) (docexport.Comment, error) {
	body, err := r.documents.LatestContent(ctx, c.Body)
	if err != nil {
		return docexport.Comment{}, fmt.Errorf("failed to read a comment: %w", err)
	}
	text, _ := exportMarkdown("", body, docsModule.LinkBase{})
	author := ""
	if c.Author.Valid {
		author = names[c.Author.IDV7.String()]
	}
	return docexport.Comment{
		Author: author, At: c.CreatedAt, Text: strings.TrimSpace(strings.TrimPrefix(string(text), "# ")),
	}, nil
}

// commentAuthors resolves the names of the comments' authors, as the caller
// sees them (100 at most).
func (r *Resources) commentAuthors(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	threads []docsModule.Thread,
) (map[string]string, error) {
	var refs []ReferenceInput
	seen := map[types.IDV7]bool{}
	for _, t := range threads {
		for _, c := range t.Comments {
			if c.Author.Valid && !seen[c.Author.IDV7] && len(refs) < maxResolveReferences {
				seen[c.Author.IDV7] = true
				refs = append(refs, ReferenceInput{Kind: "member", ID: c.Author.IDV7})
			}
		}
	}
	names := map[string]string{}
	if len(refs) == 0 {
		return names, nil
	}
	resp, err := r.HandleResolve(ctx, ResolveInput{AuthenticatedWorkspaceUser: in, References: refs})
	if err != nil {
		return nil, err
	}
	out, _ := resp.Response.(ResolveOutput)
	for id, m := range out.Members {
		names[id] = memberLabel(m)
	}
	return names, nil
}

// maxResolveReferences is how many references a resolution takes.
const maxResolveReferences = 100

// collectExportRefs returns the references to resolve for an export:
// mentions, page links and widget targets (100 at most).
func collectExportRefs(content json.RawMessage) []ReferenceInput {
	var doc any
	if err := json.Unmarshal(content, &doc); err != nil {
		return nil
	}
	var refs []ReferenceInput
	seen := map[string]bool{}
	add := func(kind string, raw any) {
		s, _ := raw.(string)
		id, err := types.NewIDV7(s)
		if err != nil || seen[s] || len(refs) >= maxResolveReferences {
			return
		}
		seen[s] = true
		refs = append(refs, ReferenceInput{Kind: kind, ID: id})
	}
	var walk func(any)
	walk = func(v any) {
		node, ok := v.(map[string]any)
		if !ok {
			return
		}
		attrs, _ := node["attrs"].(map[string]any)
		switch node["type"] {
		case "mention":
			kind, _ := attrs["kind"].(string)
			if kind == "page" {
				kind = "document"
			}
			add(kind, attrs["id"])
		case "pageLink":
			add("document", attrs["document"])
		case "widget":
			kind, _ := attrs["kind"].(string)
			scheme, _, _ := strings.Cut(kind, ".")
			add(scheme, attrs["target"])
		}
		children, _ := node["content"].([]any)
		for _, c := range children {
			walk(c)
		}
	}
	walk(doc)
	return refs
}

// memberLabel is a member's display name.
func memberLabel(m ResolvedMember) string {
	if m.Nickname != "" {
		return m.Nickname
	}
	return strings.TrimSpace(strings.Join([]string{m.FirstName, m.LastName}, " "))
}

// userTimeZone is a user's time zone, nil without one.
func userTimeZone(user users.User) *string {
	if user == nil {
		return nil
	}
	return user.TimeZone()
}

// exportName is the name of an exported document.
func exportName(d docsModule.Document) string {
	if d.IsPage() && strings.TrimSpace(d.Name) != "" {
		return d.Name
	}
	return "document"
}
