package files

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	xdraw "golang.org/x/image/draw"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"

	// Blank import: registers the WebP decoder, which the standard
	// library does not ship.
	_ "golang.org/x/image/webp"
	// Blank imports: registered with the image package for their
	// decoder side effects, so image.Decode and image.DecodeConfig
	// recognise each format.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

const (
	// maxThumbnailSourcePixels caps the decoded dimensions of a source
	// image. Decoding allocates roughly 4 bytes per pixel whatever the
	// compressed size, so a few-kilobyte file declaring 40000x40000 would
	// otherwise ask for gigabytes of memory. The limit is read from the
	// header before any pixel is decoded.
	maxThumbnailSourcePixels = 50_000_000
	// maxThumbnailSourceBytes caps how much of an upload is buffered in
	// memory for decoding. Images beyond it keep their bytes but get no
	// renditions.
	maxThumbnailSourceBytes = 32 << 20 // 32 MiB
	// thumbnailJPEGQuality is the encoder quality for renditions without
	// an alpha channel.
	thumbnailJPEGQuality = 82
)

// generateThumbnails derives scaled renditions of an image file.
//
// Failure is never fatal: the upload has already succeeded and the
// original bytes are safe, so a source this build cannot decode, an
// oversized image or a backend hiccup leaves the file without renditions
// rather than failing the request. Every exit path logs why.
func (i *Instance) generateThumbnails(ctx context.Context, f *File) {
	if !strings.HasPrefix(f.MimeType(), "image/") || !f.IsReady() {
		return
	}

	enabled, err := i.settings.GetBool(ctx, settings.FilesCategory, settings.FilesThumbnailsEnabled)
	if err != nil {
		i.logger.Warn("failed to read thumbnails setting", zap.Error(err))
		return
	}
	if !enabled {
		return
	}

	widths, err := i.thumbnailWidths(ctx)
	if err != nil || len(widths) == 0 {
		return
	}

	if f.SizeBytes() > maxThumbnailSourceBytes {
		RenditionsTotal.Add(float64(len(widths)), "skipped")
		i.logger.Debug(
			"skipping thumbnails for oversized source",
			zap.String("file_id", f.ID().String()),
			zap.Int64("size_bytes", f.SizeBytes()),
		)
		return
	}

	source, err := i.readSource(ctx, f)
	if err != nil {
		RenditionsTotal.Add(float64(len(widths)), "error")
		i.logger.Warn("failed to read source for thumbnails",
			zap.String("file_id", f.ID().String()), zap.Error(err))
		return
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(source))
	if err != nil {
		RenditionsTotal.Add(float64(len(widths)), "skipped")
		i.logger.Debug("undecodable image, skipping thumbnails",
			zap.String("file_id", f.ID().String()), zap.Error(err))
		return
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxThumbnailSourcePixels {
		RenditionsTotal.Add(float64(len(widths)), "skipped")
		i.logger.Warn("image exceeds the pixel budget, skipping thumbnails",
			zap.String("file_id", f.ID().String()),
			zap.Int("width", cfg.Width),
			zap.Int("height", cfg.Height),
		)
		return
	}

	src, _, err := image.Decode(bytes.NewReader(source))
	if err != nil {
		RenditionsTotal.Add(float64(len(widths)), "skipped")
		i.logger.Debug("failed to decode image, skipping thumbnails",
			zap.String("file_id", f.ID().String()), zap.Error(err))
		return
	}

	for _, width := range widths {
		// Upscaling buys nothing but bytes.
		if int32(src.Bounds().Dx()) <= width {
			continue
		}
		start := time.Now()
		err = i.storeThumbnail(ctx, f, src, width)
		RenditionsDurationSeconds.Since(start)
		if err == nil {
			RenditionsTotal.Inc("ok")
		} else {
			RenditionsTotal.Inc("error")
			i.logger.Warn("failed to store thumbnail",
				zap.String("file_id", f.ID().String()),
				zap.Int32("width", width),
				zap.Error(err),
			)
		}
	}
}

// encodeThumbnail renders a scaled copy and encodes it.
//
// PNG preserves transparency; everything else goes out as JPEG, which is
// substantially smaller for photographic content.
func encodeThumbnail(src image.Image, width int32) ([]byte, int32, string, error) {
	bounds := src.Bounds()
	height := max(int32(float64(width)*float64(bounds.Dy())/float64(bounds.Dx())), 1)

	dst := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Src, nil)

	var buf bytes.Buffer
	if hasAlpha(src) {
		if err := png.Encode(&buf, dst); err != nil {
			return nil, 0, "", fmt.Errorf("failed to encode png thumbnail: %w", err)
		}
		return buf.Bytes(), height, mimePNG, nil
	}
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: thumbnailJPEGQuality}); err != nil {
		return nil, 0, "", fmt.Errorf("failed to encode jpeg thumbnail: %w", err)
	}
	return buf.Bytes(), height, mimeJPEG, nil
}

// hasAlpha reports whether an image's colour model carries transparency.
func hasAlpha(src image.Image) bool {
	switch src.(type) {
	case *image.NRGBA, *image.NRGBA64, *image.RGBA, *image.RGBA64, *image.Alpha, *image.Alpha16, *image.Paletted:
		return true
	default:
		return false
	}
}

// readSource buffers a file's bytes for decoding, refusing to read past
// the in-memory budget however large the object turns out to be.
func (i *Instance) readSource(ctx context.Context, f *File) ([]byte, error) {
	rc, err := i.GetContent(ctx, f)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rc.Close(); closeErr != nil {
			i.logger.Warn("failed to close source reader", zap.Error(closeErr))
		}
	}()

	return io.ReadAll(io.LimitReader(rc, maxThumbnailSourceBytes))
}

// storeThumbnail writes one rendition and records it, crediting its bytes
// to the storage counter in the same transaction as the row.
func (i *Instance) storeThumbnail(ctx context.Context, f *File, src image.Image, width int32) error {
	encoded, height, mimeType, err := encodeThumbnail(src, width)
	if err != nil {
		return err
	}

	drv, err := i.storage.Driver(f.Storage())
	if err != nil {
		return ErrNoStorage
	}

	path := variantPath(f.Path(), repository.FileVariantKindThumbnail, width)
	if err = drv.Put(ctx, path, bytes.NewReader(encoded)); err != nil {
		return fmt.Errorf("failed to store thumbnail: %w", err)
	}

	ownTx, txs, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), txs...)
	size := int64(len(encoded))

	if _, err = q.InsertFileVariant(ctx, &repository.InsertFileVariantParams{
		File:      f.ID(),
		Kind:      repository.FileVariantKindThumbnail,
		Width:     width,
		Height:    height,
		MimeType:  mimeType,
		SizeBytes: size,
		Path:      path,
	}); err != nil {
		// A duplicate means a concurrent run already produced this
		// rendition; its object is byte-identical, so drop ours
		// rather than double-counting the bytes.
		if db.IsUniqueViolation(err) {
			i.deleteObject(ctx, drv, path)
			return nil
		}
		return db.Error(err)
	}

	if err = i.addStorageBytes(ctx, q, f.Storage(), size); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// thumbnailWidths parses the configured widths, dropping anything that is
// not a positive integer. The setting's validator already rejects those,
// so this only guards against a value written before the validator
// existed.
func (i *Instance) thumbnailWidths(ctx context.Context) ([]int32, error) {
	raw, err := i.settings.GetString(ctx, settings.FilesCategory, settings.FilesThumbnailWidths)
	if err != nil {
		i.logger.Warn("failed to read thumbnail widths setting", zap.Error(err))
		return nil, err
	}

	seen := map[int32]struct{}{}
	widths := make([]int32, 0, 4)
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		w, convErr := strconv.ParseInt(part, 10, 32)
		if convErr != nil || w <= 0 {
			continue
		}
		if _, dup := seen[int32(w)]; dup {
			continue
		}
		seen[int32(w)] = struct{}{}
		widths = append(widths, int32(w))
	}
	slices.Sort(widths)
	return widths, nil
}
