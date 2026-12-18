package documents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/docexport"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

const (
	// maxExportImages is how many distinct images an export embeds; the
	// others show as boxes.
	maxExportImages = 100
	// maxExportImageBytes is the largest image embedded; a larger one is
	// replaced by its rendition, else shows as a box.
	maxExportImageBytes = 10 << 20
	// maxExportImagesBytes caps the images of an export, together.
	maxExportImagesBytes = 64 << 20
	// exportImageWidth is the width, in pixels, of the rendition preferred
	// over a wider original: sharp in print at the page's width.
	exportImageWidth = 1600
	// maxExportEmojiBytes is the largest custom emoji image embedded (they
	// are stored at 128 pixels at most).
	maxExportEmojiBytes = 1 << 20
)

// exportableTypes are the image types exports embed as they are.
var exportableTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true}

// exportImages reads the files of the content's images: files of the
// workspace (not of a chat), ready, of an image type. A rendition about
// exportImageWidth wide replaces a wider or heavier original; what cannot
// be read in the caps shows as a box.
func (r *Resources) exportImages(
	ctx context.Context,
	workspace types.IDV7,
	ids []string,
) (map[string]docexport.Image, error) {
	out := map[string]docexport.Image{}
	total := int64(0)
	for _, raw := range ids[:min(len(ids), maxExportImages)] {
		id, err := types.NewIDV7(raw)
		if err != nil {
			continue
		}
		img, err := r.exportImage(ctx, workspace, id, maxExportImagesBytes-total)
		if err != nil {
			return nil, err
		}
		if img.Data != nil {
			out[raw] = img
			total += int64(len(img.Data))
		}
	}
	return out, nil
}

// exportImage reads one image, within budget bytes; empty when it cannot
// be embedded.
func (r *Resources) exportImage(
	ctx context.Context,
	workspace types.IDV7,
	id types.IDV7,
	budget int64,
) (docexport.Image, error) {
	f, err := r.files.Get(ctx, id)
	if errors.Is(err, files.ErrNoSuchFile) {
		return docexport.Image{}, nil
	}
	if err != nil {
		return docexport.Image{}, fmt.Errorf("failed to get an image: %w", err)
	}
	if !f.Workspace().Equal(workspace) || f.Chat().Valid || f.Background() || f.ProfilePicture() || f.Emoji() ||
		!f.IsReady() ||
		!files.IsInlineSafe(f.MimeType()) {
		return docexport.Image{}, nil
	}
	limit := min(budget, maxExportImageBytes)
	variants, err := r.files.GetVariants(ctx, id)
	if err != nil {
		return docexport.Image{}, fmt.Errorf("failed to list an image's renditions: %w", err)
	}
	rendition := exportRendition(variants, limit)
	original := f.SizeBytes() <= limit && exportableTypes[files.NormalizeMIME(f.MimeType())]
	width, _, _ := f.Dimensions()
	switch {
	case rendition != nil && (!original || width > exportImageWidth):
		return r.readImage(ctx, rendition.MimeType(), func() (io.ReadCloser, error) {
			return r.files.GetVariantContent(ctx, f, rendition)
		}, limit)
	case original || f.SizeBytes() <= limit:
		// A WebP or AVIF original without a rendition shows in HTML and PDF.
		return r.readImage(ctx, files.NormalizeMIME(f.MimeType()), func() (io.ReadCloser, error) {
			return r.files.GetContent(ctx, f)
		}, limit)
	}
	return docexport.Image{}, nil
}

// exportRendition is the rendition to embed: the narrowest at least
// exportImageWidth wide, else the widest, in a type exports embed and
// within limit; nil without one.
func exportRendition(variants []*files.Variant, limit int64) *files.Variant {
	var best *files.Variant
	for _, v := range variants {
		if !exportableTypes[files.NormalizeMIME(v.MimeType())] || v.SizeBytes() > limit {
			continue
		}
		switch {
		case best == nil:
			best = v
		case best.Width() < exportImageWidth:
			if v.Width() > best.Width() {
				best = v
			}
		case v.Width() >= exportImageWidth && v.Width() < best.Width():
			best = v
		}
	}
	return best
}

// readImage reads an image's content, up to limit bytes; empty when it
// is larger or cannot be read.
func (r *Resources) readImage(
	ctx context.Context,
	mimeType string,
	open func() (io.ReadCloser, error),
	limit int64,
) (docexport.Image, error) {
	body, err := open()
	if err != nil {
		if ctx.Err() != nil {
			return docexport.Image{}, fmt.Errorf("failed to read an image: %w", context.Cause(ctx))
		}
		r.logger.Warn("failed to open an image for an export", zap.Error(err))
		return docexport.Image{}, nil
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || int64(len(data)) > limit {
		if err != nil {
			r.logger.Warn("failed to read an image for an export", zap.Error(err))
		}
		return docexport.Image{}, nil
	}
	return docexport.Image{Data: data, MimeType: mimeType}, nil
}

// exportEmoji reads the images of the content's custom emoji that are live
// in the workspace, by shortcode; the others show as their shortcode.
func (r *Resources) exportEmoji(
	ctx context.Context,
	workspace types.IDV7,
	shortcodes []string,
) (map[string]docexport.Image, error) {
	out := map[string]docexport.Image{}
	if len(shortcodes) == 0 {
		return out, nil
	}
	list, err := r.emoji.List(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to list the custom emoji: %w", err)
	}
	for _, e := range list {
		if !slices.Contains(shortcodes, e.Shortcode) {
			continue
		}
		f, errGet := r.files.Get(ctx, e.File)
		if errors.Is(errGet, files.ErrNoSuchFile) {
			continue
		}
		if errGet != nil {
			return nil, fmt.Errorf("failed to get a custom emoji's image: %w", errGet)
		}
		if !f.Workspace().Equal(workspace) || !f.Emoji() || !f.IsReady() {
			continue
		}
		img, errRead := r.readImage(ctx, files.NormalizeMIME(f.MimeType()), func() (io.ReadCloser, error) {
			return r.files.GetContent(ctx, f)
		}, maxExportEmojiBytes)
		if errRead != nil {
			return nil, errRead
		}
		if img.Data != nil {
			out[e.Shortcode] = img
		}
	}
	return out, nil
}
