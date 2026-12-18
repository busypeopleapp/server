package docexport

import (
	"bytes"
	"encoding/json"
	"image"

	// Decoders of the image formats exports read sizes from.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// Image is the content of an image file, for the image blocks showing it.
type Image struct {
	Data []byte
	// MimeType is the content's media type: PNG, JPEG, GIF, WebP or AVIF
	// (DOCX takes the first three only).
	MimeType string
}

// fileAttr is the attribute of an image block naming its file.
const fileAttr = "busypeople.file"

// defaultImageWidth is the display width, in CSS pixels, of an image whose
// size is unknown.
const defaultImageWidth = 400

// docxImageTypes are the image types Word shows, with their extension.
var docxImageTypes = map[string]string{"image/png": "png", "image/jpeg": "jpeg", "image/gif": "gif"}

// htmlImageTypes are the image types exported pages show.
var htmlImageTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/avif": true,
}

// ImageFiles returns the files of the content's image blocks, once each,
// in order.
func ImageFiles(content json.RawMessage) []string {
	doc, err := parse(content)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	var walk func(node)
	walk = func(n node) {
		if n.Type == typeImage {
			if id := stringAttr(n, fileAttr); id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc)
	return out
}

// EmojiShortcodes returns the shortcodes of the content's custom emoji,
// once each, in order.
func EmojiShortcodes(content json.RawMessage) []string {
	doc, err := parse(content)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	var walk func(node)
	walk = func(n node) {
		if n.Type == typeCustomEmoji {
			if sc := stringAttr(n, "shortcode"); sc != "" && !seen[sc] {
				seen[sc] = true
				out = append(out, sc)
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc)
	return out
}

// imageSize is an image block's display size, in CSS pixels: its display
// width (else its width), and the height keeping its proportions. Sizes
// missing from the block are read from the image.
func imageSize(n node, img Image) (int, int) {
	width, height := floatAttr(n, "width"), floatAttr(n, "height")
	if width <= 0 || height <= 0 {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(img.Data)); err == nil {
			width, height = float64(cfg.Width), float64(cfg.Height)
		}
	}
	if width <= 0 || height <= 0 {
		return defaultImageWidth, defaultImageWidth
	}
	display := floatAttr(n, "displayWidth")
	if display <= 0 || display > width {
		display = width
	}
	return max(int(display), 1), max(int(height*display/width), 1)
}

// floatAttr is a number attribute; 0 without it.
func floatAttr(n node, key string) float64 {
	v, _ := n.Attrs[key].(float64)
	return v
}
