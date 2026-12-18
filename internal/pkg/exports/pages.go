package exports

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/docexport"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

const (
	// maxPageImages is how many distinct images a page embeds; the others
	// show as boxes.
	maxPageImages = 100
	// maxPageImageBytes is the largest image a page embeds.
	maxPageImageBytes = 10 << 20
	// maxPageImagesBytes caps the images of a page, together.
	maxPageImagesBytes = 64 << 20
	// maxEmojiImageBytes is the largest custom emoji image embedded (they
	// are stored at 128 pixels at most).
	maxEmojiImageBytes = 1 << 20
)

// pageMeta is a page in pages.json.
type pageMeta struct {
	ID        types.IDV7 `json:"id"`
	Name      string     `json:"name"`
	File      string     `json:"file"`
	Created   bool       `json:"created"`
	Owned     bool       `json:"owned"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	TrashedAt *time.Time `json:"trashed_at"`
}

// pages writes the pages they own or created under pages/, as HTML with
// their images, and pages.json listing them.
func (a *archive) pages(ctx context.Context) error {
	var list []pageMeta
	after := types.IDV7{}
	for {
		rows, err := a.q.SelectExportPages(ctx, &repository.SelectExportPagesParams{
			Workspace: a.workspace, UserID: a.user, After: after, MaxRows: pageSize,
		})
		if err != nil {
			return fmt.Errorf("failed to list the pages: %w", db.Error(err))
		}
		for _, row := range rows {
			meta, errPage := a.page(ctx, row)
			if errPage != nil {
				return errPage
			}
			list = append(list, meta)
		}
		if len(rows) < pageSize {
			break
		}
		after = rows[len(rows)-1].ID
	}

	return a.lists(ctx, "pages.json", a.loc.Get("The pages you own or created, each in pages/ as HTML"), section{
		key: "pages",
		list: func(context.Context) ([][]byte, error) {
			out := make([][]byte, 0, len(list))
			for _, p := range list {
				data, err := json.Marshal(p)
				if err != nil {
					return nil, fmt.Errorf("failed to write a page: %w", err)
				}
				out = append(out, data)
			}
			return out, nil
		},
	})
}

// page writes one page as HTML: its latest version, with its images and
// its live custom emoji; the names of what it mentions are left out.
func (a *archive) page(ctx context.Context, row *repository.SelectExportPagesRow) (pageMeta, error) {
	name := row.Name
	if strings.TrimSpace(name) == "" {
		name = a.loc.Get("Untitled")
	}
	meta := pageMeta{
		ID: row.ID, Name: row.Name, File: fmt.Sprintf("pages/%s-%s.html", row.ID, safeName(name)),
		Created: row.Created, Owned: row.Owned, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		TrashedAt: db.ToTimePTR(row.TrashedAt),
	}
	content, err := a.i.documents.LatestContent(ctx, row.ID)
	if err != nil {
		return pageMeta{}, fmt.Errorf("failed to read page %s: %w", row.ID, err)
	}
	images, err := a.images(ctx, docexport.ImageFiles(content))
	if err != nil {
		return pageMeta{}, err
	}
	emoji, err := a.pageEmoji(ctx, docexport.EmojiShortcodes(content))
	if err != nil {
		return pageMeta{}, err
	}
	page, err := docexport.HTML(docexport.Document{
		Title: name, Content: content, ExportedAt: a.now, Labels: map[string]string{},
		CommentsTitle: a.loc.Get("Comments"), ResolvedLabel: a.loc.Get("resolved"),
		Names: docexport.LocaleNames(a.loc), Dates: docexport.LocaleDates(a.loc, a.reader.TimeZone()),
		Images: images, Emoji: emoji,
	})
	if err != nil {
		return pageMeta{}, fmt.Errorf("failed to render page %s: %w", row.ID, err)
	}
	w, err := a.create(meta.File, zip.Deflate)
	if err != nil {
		return pageMeta{}, err
	}
	if _, err = w.Write(page); err != nil {
		return pageMeta{}, fmt.Errorf("failed to write page %s: %w", row.ID, err)
	}
	return meta, nil
}

// images reads the images of a page: files of the workspace (not of a
// chat), ready, shown inline, within the caps. What cannot be read shows
// as a box.
func (a *archive) images(ctx context.Context, ids []string) (map[string]docexport.Image, error) {
	out := map[string]docexport.Image{}
	total := int64(0)
	for _, raw := range ids[:min(len(ids), maxPageImages)] {
		id, err := types.NewIDV7(raw)
		if err != nil {
			continue
		}
		f, err := a.i.files.Get(ctx, id)
		if errors.Is(err, files.ErrNoSuchFile) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to get an image: %w", err)
		}
		limit := min(int64(maxPageImageBytes), maxPageImagesBytes-total)
		if !f.Workspace().Equal(a.workspace) || f.Chat().Valid || !f.IsReady() ||
			!files.IsInlineSafe(f.MimeType()) || f.SizeBytes() > limit {
			continue
		}
		data, err := a.readImage(ctx, f, limit)
		if err != nil {
			return nil, err
		}
		if data != nil {
			out[raw] = docexport.Image{Data: data, MimeType: files.NormalizeMIME(f.MimeType())}
			total += int64(len(data))
		}
	}
	return out, nil
}

// pageEmoji returns the images of a page's custom emoji that are live in
// the workspace, by shortcode; the others show as their shortcode. The
// workspace's emoji are listed, and each image read, once per archive.
func (a *archive) pageEmoji(ctx context.Context, shortcodes []string) (map[string]docexport.Image, error) {
	out := map[string]docexport.Image{}
	if len(shortcodes) == 0 {
		return out, nil
	}
	if a.liveEmoji == nil {
		rows, err := a.q.SelectWorkspaceEmojis(ctx, a.workspace)
		if err != nil {
			return nil, fmt.Errorf("failed to list the custom emoji: %w", db.Error(err))
		}
		a.liveEmoji = make(map[string]*emojiImage, len(rows))
		for _, r := range rows {
			if r.File.Valid {
				a.liveEmoji[r.Shortcode] = &emojiImage{file: r.File.IDV7}
			}
		}
	}
	for _, sc := range shortcodes {
		e, ok := a.liveEmoji[sc]
		if !ok {
			continue
		}
		if !e.read {
			img, err := a.emojiImage(ctx, e.file)
			if err != nil {
				return nil, err
			}
			e.image, e.read = img, true
		}
		if e.image.Data != nil {
			out[sc] = e.image
		}
	}
	return out, nil
}

// emojiImage reads a custom emoji's image; empty when it cannot be shown.
func (a *archive) emojiImage(ctx context.Context, id types.IDV7) (docexport.Image, error) {
	f, err := a.i.files.Get(ctx, id)
	if errors.Is(err, files.ErrNoSuchFile) {
		return docexport.Image{}, nil
	}
	if err != nil {
		return docexport.Image{}, fmt.Errorf("failed to get a custom emoji's image: %w", err)
	}
	if !f.Workspace().Equal(a.workspace) || !f.Emoji() || !f.IsReady() || !files.IsInlineSafe(f.MimeType()) {
		return docexport.Image{}, nil
	}
	data, err := a.readImage(ctx, f, maxEmojiImageBytes)
	if err != nil || data == nil {
		return docexport.Image{}, err
	}
	return docexport.Image{Data: data, MimeType: files.NormalizeMIME(f.MimeType())}, nil
}

// readImage reads an image, up to limit bytes; nil when it is larger or
// cannot be read.
func (a *archive) readImage(ctx context.Context, f *files.File, limit int64) ([]byte, error) {
	body, err := a.i.files.GetContent(ctx, f)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("failed to read an image: %w", context.Cause(ctx))
		}
		a.i.logger.Warn("failed to open an image for an export", zap.Error(err))
		return nil, nil
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || int64(len(data)) > limit {
		if err != nil {
			a.i.logger.Warn("failed to read an image for an export", zap.Error(err))
		}
		return nil, nil
	}
	return data, nil
}
