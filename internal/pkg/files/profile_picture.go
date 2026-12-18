package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"go.uber.org/zap"
	xdraw "golang.org/x/image/draw"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// ProfilePictureMinSize is the smallest side, in pixels, a profile
	// picture may have.
	ProfilePictureMinSize = 128
	// ProfilePictureMaxSize is the largest side, in pixels, a profile
	// picture may have.
	ProfilePictureMaxSize = 2048
	// ProfilePictureMaxBytes is the largest profile picture accepted.
	ProfilePictureMaxBytes = 5 << 20 // 5 MiB
	// ProfilePictureSquareTolerance is how many pixels a profile
	// picture's sides may differ by, for croppers that round.
	ProfilePictureSquareTolerance = 1
	// profilePictureStoredSize caps the side of the stored picture.
	profilePictureStoredSize = 512
	// profilePictureJPEGQuality is the encoder quality of profile
	// pictures without transparency and their renditions.
	profilePictureJPEGQuality = 88
	// mimeJPEG and mimePNG are the media types of encoded images.
	mimeJPEG = "image/jpeg"
	mimePNG  = "image/png"
)

// AvatarWidths are the sides of the `avatar` renditions every profile
// picture gets.
var AvatarWidths = []int32{64, 128, 256}

// ErrInvalidPicture is matched by every [*PictureError].
var ErrInvalidPicture = errors.New("invalid profile picture")

// PictureProblem is why a profile picture is refused.
type PictureProblem string

const (
	// PictureFormat is content that is not a JPEG, PNG, GIF or WebP image.
	PictureFormat PictureProblem = "format"
	// PictureAnimated is a GIF with more than one frame.
	PictureAnimated PictureProblem = "animated"
	// PictureNotSquare is an image whose sides differ by more than
	// [ProfilePictureSquareTolerance].
	PictureNotSquare PictureProblem = "not_square"
	// PictureTooSmall is an image under [ProfilePictureMinSize].
	PictureTooSmall PictureProblem = "too_small"
	// PictureTooLarge is an image over [ProfilePictureMaxSize].
	PictureTooLarge PictureProblem = "too_large"
	// PictureTooHeavy is content over [ProfilePictureMaxBytes].
	PictureTooHeavy PictureProblem = "too_heavy"
)

// PictureError is a profile picture refused for its content.
type PictureError struct {
	Problem PictureProblem
}

// ProfilePicture is a stored profile picture.
type ProfilePicture struct {
	// File is the picture's file, ready, with its `avatar` renditions.
	File *File
	// Color is its dominant colour, as #rrggbb, lightness kept between
	// a quarter and three quarters so initials stay readable on it.
	Color string
}

// Error returns the error message.
func (e *PictureError) Error() string {
	return fmt.Sprintf("invalid profile picture: %s", e.Problem)
}

// Is matches [ErrInvalidPicture].
func (e *PictureError) Is(target error) bool { return target == ErrInvalidPicture }

// CreateProfilePicture checks an image is a valid profile picture, and
// stores it for a member of a workspace: a ready file marked as a profile
// picture, at most 512 px wide, re-encoded (its metadata, EXIF included,
// dropped) as JPEG, or PNG when it has transparency, with its `avatar`
// renditions ([AvatarWidths]).
//
// A [*PictureError] when the content is refused (format, animation,
// shape, dimensions, size), [ErrQuota] when the workspace storage cannot
// hold it, [ErrNoStorage] without a usable backend. The caller sets it as
// the member's picture, and deletes it when that fails.
func (i *Instance) CreateProfilePicture(
	ctx context.Context,
	workspace, uploader types.IDV7,
	body io.Reader,
) (*ProfilePicture, error) {
	data, err := io.ReadAll(io.LimitReader(body, ProfilePictureMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read the picture: %w", err)
	}
	if len(data) > ProfilePictureMaxBytes {
		return nil, &PictureError{Problem: PictureTooHeavy}
	}
	src, err := decodeSquarePicture(data, ProfilePictureMinSize, ProfilePictureMaxSize)
	if err != nil {
		return nil, err
	}

	renders, err := renderPicture(src, profilePictureStoredSize, AvatarWidths)
	if err != nil {
		return nil, err
	}

	w, storageID, err := i.resolveStorage(ctx, workspace)
	if err != nil {
		return nil, err
	}
	if err = i.checkStorageQuota(ctx, w, renders.bytes()); err != nil {
		return nil, err
	}

	f, err := i.storePicture(ctx, workspace, uploader, storageID, renders, pictureProfile)
	if err != nil {
		return nil, err
	}
	return &ProfilePicture{File: f, Color: renders.color}, nil
}

// DominantColor finds the colour most of an image is: pixels are put in
// 4096 buckets (4 bits a channel), transparent ones ignored, and the
// fullest bucket's pixels averaged. Its lightness is kept between a
// quarter and three quarters. Returned as #rrggbb; mid grey for an image
// without an opaque pixel.
func DominantColor(img image.Image) string {
	type bucket struct {
		count   int
		r, g, b int
	}
	var buckets [4096]bucket
	var best *bucket
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c, ok := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if !ok || c.A < 128 {
				continue
			}
			bk := &buckets[int(c.R>>4)<<8|int(c.G>>4)<<4|int(c.B>>4)]
			bk.count++
			bk.r += int(c.R)
			bk.g += int(c.G)
			bk.b += int(c.B)
			if best == nil || bk.count > best.count {
				best = bk
			}
		}
	}
	if best == nil {
		return "#808080"
	}
	r, g, bl := clampLightness(
		float64(best.r)/float64(best.count)/255,
		float64(best.g)/float64(best.count)/255,
		float64(best.b)/float64(best.count)/255,
	)
	return fmt.Sprintf("#%02x%02x%02x", to8(r), to8(g), to8(bl))
}

// DeleteFiles removes files, logging the ones it fails to: for the
// pictures a member no longer uses.
func (i *Instance) DeleteFiles(ctx context.Context, ids ...types.IDV7) {
	for _, id := range ids {
		if err := i.Delete(ctx, id); err != nil && !errors.Is(err, ErrNoSuchFile) {
			i.logger.Warn("failed to delete a file", zap.String("file_id", id.String()), zap.Error(err))
		}
	}
}

// pictureRender is an encoded image: the stored picture or one of its
// renditions.
type pictureRender struct {
	data     []byte
	width    int32
	mimeType string
}

// pictureRenders are what a profile picture stores.
type pictureRenders struct {
	picture pictureRender
	avatars []pictureRender
	color   string
}

func (r *pictureRenders) bytes() int64 {
	n := int64(len(r.picture.data))
	for _, a := range r.avatars {
		n += int64(len(a.data))
	}
	return n
}

// pictureKind is what a stored picture is: a profile picture or a custom
// emoji's image.
type pictureKind struct {
	// name is the file's name, without its extension.
	name  string
	emoji bool
}

var (
	pictureProfile = pictureKind{name: "profile-picture"}
	pictureEmoji   = pictureKind{name: "emoji", emoji: true}
)

// decodeSquarePicture checks an image is a square (within
// [ProfilePictureSquareTolerance]), non-animated JPEG, PNG, GIF or WebP
// whose sides are between minSide and maxSide, from its header before
// decoding it, and decodes it.
func decodeSquarePicture(data []byte, minSide, maxSide int) (image.Image, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, &PictureError{Problem: PictureFormat}
	}
	switch format {
	case "jpeg", "png", "gif", "webp":
	default:
		return nil, &PictureError{Problem: PictureFormat}
	}
	switch {
	case max(cfg.Width, cfg.Height) > maxSide:
		return nil, &PictureError{Problem: PictureTooLarge}
	case min(cfg.Width, cfg.Height) < minSide:
		return nil, &PictureError{Problem: PictureTooSmall}
	case abs(cfg.Width-cfg.Height) > ProfilePictureSquareTolerance:
		return nil, &PictureError{Problem: PictureNotSquare}
	}

	if format == "gif" {
		all, gifErr := gif.DecodeAll(bytes.NewReader(data))
		if gifErr != nil {
			return nil, &PictureError{Problem: PictureFormat}
		}
		if len(all.Image) != 1 {
			return nil, &PictureError{Problem: PictureAnimated}
		}
	}

	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, &PictureError{Problem: PictureFormat}
	}
	return src, nil
}

// renderPicture crops an image to its centred square (the tolerated pixel
// goes), scales it to storedSize at most and to each of the avatar widths,
// encodes them all, and finds the dominant colour (on the first avatar).
func renderPicture(src image.Image, storedSize int, avatarWidths []int32) (*pictureRenders, error) {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	square := image.Rect(0, 0, side, side).Add(b.Min).
		Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	opaque := isOpaque(src)

	stored := scaleSquare(src, square, min(side, storedSize))
	picture, err := encodePicture(stored, opaque)
	if err != nil {
		return nil, err
	}

	out := &pictureRenders{picture: picture, avatars: make([]pictureRender, 0, len(avatarWidths))}
	for _, width := range avatarWidths {
		scaled := scaleSquare(stored, stored.Bounds(), int(width))
		avatar, encErr := encodePicture(scaled, opaque)
		if encErr != nil {
			return nil, encErr
		}
		out.avatars = append(out.avatars, avatar)
		if out.color == "" {
			out.color = DominantColor(scaled)
		}
	}
	return out, nil
}

// storePicture writes a picture and its renditions, then records them
// ready and credits their bytes in one transaction. On failure, whatever
// was written is removed.
func (i *Instance) storePicture(
	ctx context.Context,
	workspace, uploader, storageID types.IDV7,
	renders *pictureRenders,
	kind pictureKind,
) (*File, error) {
	drv, err := i.storage.Driver(storageID)
	if err != nil {
		return nil, ErrNoStorage
	}

	name := kind.name + ".jpg"
	if renders.picture.mimeType == mimePNG {
		name = kind.name + ".png"
	}
	id := types.NewIDV7Random()
	row, err := i.db.Write().GetRepository().InsertFile(ctx, &repository.InsertFileParams{
		ID:             id,
		Workspace:      workspace,
		Storage:        storageID,
		Uploader:       types.NewNullIDV7FromIDV7(&uploader),
		Name:           name,
		MimeType:       renders.picture.mimeType,
		DeclaredBytes:  int64(len(renders.picture.data)),
		Path:           objectPath(workspace, id),
		ProfilePicture: !kind.emoji,
		Emoji:          kind.emoji,
	})
	if err != nil {
		i.logger.Warn("failed to insert a picture", zap.String("kind", kind.name), zap.Error(err))
		return nil, db.Error(err)
	}
	f := FromDB(row)

	paths := make([]string, 0, 1+len(renders.avatars))
	cleanup := func() {
		for _, p := range paths {
			i.deleteObject(ctx, drv, p)
		}
		if delErr := i.db.Write().GetRepository().DeleteFile(ctx, f.ID()); delErr != nil {
			i.logger.Warn("failed to drop a picture", zap.String("file_id", f.ID().String()), zap.Error(delErr))
		}
	}

	paths = append(paths, f.Path())
	if err = drv.Put(ctx, f.Path(), bytes.NewReader(renders.picture.data)); err != nil {
		cleanup()
		return nil, fmt.Errorf("failed to store a picture: %w", err)
	}
	for _, a := range renders.avatars {
		p := variantPath(f.Path(), repository.FileVariantKindAvatar, a.width)
		paths = append(paths, p)
		if err = drv.Put(ctx, p, bytes.NewReader(a.data)); err != nil {
			cleanup()
			return nil, fmt.Errorf("failed to store an avatar: %w", err)
		}
	}

	if err = i.markPictureReady(ctx, f, renders); err != nil {
		cleanup()
		return nil, err
	}
	return i.Get(ctx, f.ID())
}

// markPictureReady flips a stored picture ready, records its renditions
// and credits their bytes, in one transaction.
func (i *Instance) markPictureReady(ctx context.Context, f *File, renders *pictureRenders) error {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), txs...)

	hash := sha256.Sum256(renders.picture.data)
	if _, err = q.MarkFileReady(ctx, &repository.MarkFileReadyParams{
		ID:          f.ID(),
		SizeBytes:   int64(len(renders.picture.data)),
		ContentHash: hash[:],
		Width:       db.FromInt4(renders.picture.width),
		Height:      db.FromInt4(renders.picture.width),
	}); err != nil {
		i.logger.Warn("failed to mark a picture ready", zap.Error(err))
		return db.Error(err)
	}
	for _, a := range renders.avatars {
		if _, err = q.InsertFileVariant(ctx, &repository.InsertFileVariantParams{
			File:      f.ID(),
			Kind:      repository.FileVariantKindAvatar,
			Width:     a.width,
			Height:    a.width,
			MimeType:  a.mimeType,
			SizeBytes: int64(len(a.data)),
			Path:      variantPath(f.Path(), repository.FileVariantKindAvatar, a.width),
		}); err != nil {
			i.logger.Warn("failed to record an avatar", zap.Error(err))
			return db.Error(err)
		}
	}
	if err = i.addStorageBytes(ctx, q, f.Storage(), renders.bytes()); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// scaleSquare draws the square `from` of an image at `side` pixels.
func scaleSquare(src image.Image, from image.Rectangle, side int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, side, side))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, from, draw.Src, nil)
	return dst
}

// encodePicture encodes a square image: JPEG when opaque, PNG otherwise.
func encodePicture(img *image.NRGBA, opaque bool) (pictureRender, error) {
	var buf bytes.Buffer
	out := pictureRender{width: int32(img.Bounds().Dx())}
	if opaque {
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: profilePictureJPEGQuality}); err != nil {
			return pictureRender{}, fmt.Errorf("failed to encode a jpeg picture: %w", err)
		}
		out.mimeType = mimeJPEG
	} else {
		if err := png.Encode(&buf, img); err != nil {
			return pictureRender{}, fmt.Errorf("failed to encode a png picture: %w", err)
		}
		out.mimeType = mimePNG
	}
	out.data = buf.Bytes()
	return out, nil
}

// isOpaque tells whether an image has no transparent pixel.
func isOpaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
				return false
			}
		}
	}
	return true
}

// clampLightness keeps a colour's HSL lightness between 0.25 and 0.75,
// its hue and saturation unchanged. Channels are in [0, 1].
func clampLightness(r, g, b float64) (float64, float64, float64) {
	hi, lo := max(r, g, b), min(r, g, b)
	l := (hi + lo) / 2
	target := min(max(l, 0.25), 0.75)
	if target == l {
		return r, g, b
	}
	// Scaling each channel's distance to the grey of the same lightness
	// keeps hue and saturation (HSL chroma is relative to lightness).
	var s float64
	if hi != lo {
		s = (hi - lo) / (1 - abs(2*l-1))
	}
	chroma := (1 - abs(2*target-1)) * s
	if hi == lo {
		return target, target, target
	}
	scale := chroma / (hi - lo)
	mid := (hi + lo) / 2
	return target + (r-mid)*scale, target + (g-mid)*scale, target + (b-mid)*scale
}

// to8 turns a channel in [0, 1] into a byte, rounding.
func to8(v float64) uint8 {
	return uint8(min(max(v*255+0.5, 0), 255))
}

func abs[T int | float64](v T) T {
	if v < 0 {
		return -v
	}
	return v
}
