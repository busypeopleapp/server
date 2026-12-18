package oauth

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"sort"

	xdraw "golang.org/x/image/draw"

	// Blank import: registers the WebP decoder, which the standard
	// library does not ship.
	_ "golang.org/x/image/webp"
	// Blank imports: registered with the image package for their decoder
	// side effects, so image.Decode and image.DecodeConfig recognise each
	// format. GIF decodes its first frame.
	_ "image/gif"
	_ "image/jpeg"
)

const (
	// LogoMaxSize is the largest side of a kept logo, in pixels.
	LogoMaxSize = 256
	// maxLogoPixels caps the declared dimensions of a fetched image,
	// checked before decoding: a few kilobytes may declare a picture that
	// would take gigabytes once decoded.
	maxLogoPixels = 4 << 20
	// maxIconSide is the largest side of an ICO bitmap.
	maxIconSide   = 256
	bmpHeaderSize = 40
)

// errUnsupportedImage is a logo in a format the server does not keep (SVG,
// BMP...), or that it cannot decode.
var errUnsupportedImage = errors.New("unsupported image")

// pngSignature starts every PNG file.
var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// NormalizeLogo decodes a logo (PNG, JPEG, WebP, GIF's first frame, or ICO
// with PNG or 24/32-bit bitmap entries), detected from its bytes, and
// re-encodes it as a PNG of at most [LogoMaxSize] pixels on its largest
// side. Anything else (SVG first) is refused.
func NormalizeLogo(b []byte) ([]byte, error) {
	var (
		img image.Image
		err error
	)
	switch sniffImage(b) {
	case "ico":
		img, err = decodeICO(b)
	case "png", "jpeg", "gif", "webp":
		img, err = decodeRaster(b)
	default:
		return nil, errUnsupportedImage
	}
	if err != nil {
		return nil, err
	}
	return encodeLogo(img, LogoMaxSize)
}

// ScaleLogo scales a kept logo (a PNG) down to at most size pixels on its
// largest side. A logo already that small is returned as is.
func ScaleLogo(b []byte, size int) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("failed to read a logo: %w", err)
	}
	if cfg.Width <= size && cfg.Height <= size {
		return b, nil
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("failed to read a logo: %w", err)
	}
	return encodeLogo(img, size)
}

// sniffImage names the format of an image from its first bytes.
func sniffImage(b []byte) string {
	switch {
	case bytes.HasPrefix(b, pngSignature):
		return "png"
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "jpeg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "gif"
	case len(b) >= 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "webp"
	case bytes.HasPrefix(b, []byte{0, 0, 1, 0}):
		return "ico"
	default:
		return ""
	}
}

// decodeRaster decodes a PNG, JPEG, GIF or WebP image, within the pixel
// budget.
func decodeRaster(b []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUnsupportedImage, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxLogoPixels {
		return nil, fmt.Errorf("%w: %dx%d", errUnsupportedImage, cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUnsupportedImage, err)
	}
	return img, nil
}

// iconEntry is an image of an ICO file.
type iconEntry struct {
	area int
	data []byte
}

// decodeICO decodes the largest image of an ICO file it can: a PNG one,
// or a 24 or 32-bit bitmap.
func decodeICO(b []byte) (image.Image, error) {
	if len(b) < 6 || binary.LittleEndian.Uint16(b[2:]) != 1 {
		return nil, errUnsupportedImage
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	if n == 0 || len(b) < 6+16*n {
		return nil, errUnsupportedImage
	}
	entries := make([]iconEntry, 0, n)
	for k := range n {
		e := b[6+16*k:]
		w, h := int(e[0]), int(e[1])
		if w == 0 {
			w = maxIconSide
		}
		if h == 0 {
			h = maxIconSide
		}
		size, offset := uint64(binary.LittleEndian.Uint32(e[8:])), uint64(binary.LittleEndian.Uint32(e[12:]))
		if size == 0 || offset+size > uint64(len(b)) {
			continue
		}
		entries = append(entries, iconEntry{area: w * h, data: b[offset : offset+size]})
	}
	sort.SliceStable(entries, func(a, c int) bool { return entries[a].area > entries[c].area })
	for _, e := range entries {
		var (
			img image.Image
			err error
		)
		if bytes.HasPrefix(e.data, pngSignature) {
			img, err = decodeRaster(e.data)
		} else {
			img, err = decodeIconBitmap(e.data)
		}
		if err == nil {
			return img, nil
		}
	}
	return nil, errUnsupportedImage
}

// decodeIconBitmap decodes the bitmap of an ICO entry: a
// BITMAPINFOHEADER, then bottom-up rows of 24 or 32-bit BGR(A) pixels and
// an AND mask (1 is transparent), each row padded to 4 bytes. The header
// height counts both. A 32-bit bitmap carries its own alpha, unless it is
// all zero.
func decodeIconBitmap(d []byte) (image.Image, error) {
	if len(d) < bmpHeaderSize {
		return nil, errUnsupportedImage
	}
	header := int(binary.LittleEndian.Uint32(d[0:]))
	w := int(int32(binary.LittleEndian.Uint32(d[4:])))
	h := int(int32(binary.LittleEndian.Uint32(d[8:]))) / 2
	bpp := int(binary.LittleEndian.Uint16(d[14:]))
	compression := binary.LittleEndian.Uint32(d[16:])
	if header < bmpHeaderSize || header > len(d) || compression != 0 || (bpp != 24 && bpp != 32) ||
		w <= 0 || h <= 0 || w > maxIconSide || h > maxIconSide {
		return nil, errUnsupportedImage
	}
	pix := d[header:]
	stride := (w*bpp + 31) / 32 * 4
	if len(pix) < stride*h {
		return nil, errUnsupportedImage
	}
	img, ownAlpha := readBitmapPixels(pix, w, h, bpp, stride)
	if !ownAlpha {
		applyIconMask(img, pix[stride*h:], (w+31)/32*4)
	}
	return img, nil
}

// readBitmapPixels reads the bottom-up BGR(A) rows of a bitmap, and
// whether any pixel has alpha of its own.
func readBitmapPixels(pix []byte, w, h, bpp, stride int) (*image.NRGBA, bool) {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	ownAlpha := false
	step := bpp / 8
	for y := range h {
		row := pix[(h-1-y)*stride:]
		for x := range w {
			p := row[x*step:]
			c := color.NRGBA{R: p[2], G: p[1], B: p[0], A: 0xff}
			if bpp == 32 {
				c.A = p[3]
				ownAlpha = ownAlpha || p[3] != 0
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img, ownAlpha
}

// applyIconMask makes a bitmap opaque but where its AND mask (bottom-up,
// 1 bit a pixel, if whole) makes it transparent.
func applyIconMask(img *image.NRGBA, mask []byte, maskStride int) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	hasMask := len(mask) >= maskStride*h
	for y := range h {
		for x := range w {
			c := img.NRGBAAt(x, y)
			c.A = 0xff
			if hasMask && mask[(h-1-y)*maskStride+x/8]>>(7-x%8)&1 == 1 {
				c.A = 0
			}
			img.SetNRGBA(x, y, c)
		}
	}
}

// encodeLogo encodes an image as a PNG of at most size pixels on its
// largest side, keeping its proportions.
func encodeLogo(src image.Image, size int) ([]byte, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > size || h > size {
		if w >= h {
			w, h = size, max(h*size/b.Dx(), 1)
		} else {
			w, h = max(w*size/b.Dy(), 1), size
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	} else {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, dst); err != nil {
		return nil, fmt.Errorf("failed to encode a logo: %w", err)
	}
	return buf.Bytes(), nil
}
