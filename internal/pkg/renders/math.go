package renders

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"

	"busypeople.tech/server/internal/pkg/docexport"
	"busypeople.tech/server/internal/pkg/gotenberg"
)

// mathPadding is the space kept around a formula, in CSS pixels.
const mathPadding = 4

// palette is the colors of a theme.
type palette struct {
	ink        string
	background string
	fill       color.RGBA
}

// palettes are the colors of each theme.
var palettes = map[Theme]palette{
	ThemeLight: {ink: "#1f2328", background: "#ffffff", fill: color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}},
	ThemeDark:  {ink: "#e6edf3", background: "#0d1117", fill: color.RGBA{R: 0x0d, G: 0x11, B: 0x17, A: 0xff}},
}

// drawMath draws a LaTeX formula: converted to MathML (see
// [docexport.MathML]), laid out by Chromium in a Gotenberg screenshot,
// then cropped to the formula.
func (i *Instance) drawMath(ctx context.Context, req Request) ([]byte, error) {
	mml, ok := docexport.MathML(req.Source, req.Kind == KindMath)
	if !ok {
		return nil, fmt.Errorf("%w: invalid LaTeX", ErrRender)
	}
	p := palettes[req.Options.Theme]
	width := req.Options.Width
	if width == 0 {
		width = DefaultWidth
	}
	shot, err := i.screenshots.HTMLToPNG(ctx, mathPage(mml, p.ink), width*Scale)
	switch {
	case errors.Is(err, gotenberg.ErrDisabled):
		return nil, ErrUnavailable
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrRender, err)
	}
	var fill *color.RGBA
	if !req.Options.Transparent {
		fill = &p.fill
	}
	return crop(shot, mathPadding*Scale, fill)
}

// mathPage is the page a formula is laid out in, at [Scale], in ink.
func mathPage(mml, ink string) []byte {
	var b bytes.Buffer
	b.WriteString(`<!DOCTYPE html><html><head><meta charset="utf-8"><style>html{zoom:`)
	b.WriteString(strconv.Itoa(Scale))
	b.WriteString(`}body{margin:0;padding:0;font-size:16px;display:inline-block;color:`)
	b.WriteString(ink)
	b.WriteString(`}math[display=block]{margin:0}</style></head><body>`)
	b.WriteString(mml)
	b.WriteString(`</body></html>`)
	return b.Bytes()
}

// crop cuts a screenshot down to what it draws (its pixels not fully
// transparent), padding pixels around, on fill when given.
func crop(shot []byte, padding int, fill *color.RGBA) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(shot))
	if err != nil {
		return nil, fmt.Errorf("%w: the screenshot is not a PNG image: %w", ErrRender, err)
	}
	box, ok := drawn(src)
	if !ok {
		return nil, fmt.Errorf("%w: nothing drawn", ErrRender)
	}
	out := image.NewRGBA(image.Rect(0, 0, box.Dx()+2*padding, box.Dy()+2*padding))
	if fill != nil {
		draw.Draw(out, out.Bounds(), image.NewUniform(*fill), image.Point{}, draw.Src)
	}
	draw.Draw(out, box.Sub(box.Min).Add(image.Pt(padding, padding)), src, box.Min, draw.Over)
	var b bytes.Buffer
	if err = png.Encode(&b, out); err != nil {
		return nil, fmt.Errorf("failed to encode an image: %w", err)
	}
	return b.Bytes(), nil
}

// drawn is the smallest rectangle holding the pixels of an image that are
// not fully transparent; false when there is none.
func drawn(img image.Image) (image.Rectangle, bool) {
	b := img.Bounds()
	box := image.Rectangle{Min: b.Max, Max: b.Min}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a == 0 {
				continue
			}
			box.Min.X, box.Min.Y = min(box.Min.X, x), min(box.Min.Y, y)
			box.Max.X, box.Max.Y = max(box.Max.X, x+1), max(box.Max.Y, y+1)
		}
	}
	return box, !box.Empty()
}
