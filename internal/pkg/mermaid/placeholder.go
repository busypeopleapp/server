package mermaid

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Placeholder draws a PNG image, at [Scale], standing for a diagram that
// could not be drawn: text on a light grey box.
func Placeholder(text string) ([]byte, error) {
	f, err := placeholderFont()
	if err != nil {
		return nil, fmt.Errorf("failed to load the placeholder font: %w", err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: placeholderFontSize * Scale, DPI: 72})
	if err != nil {
		return nil, fmt.Errorf("failed to load the placeholder font: %w", err)
	}
	defer func() { _ = face.Close() }()
	pad, border := placeholderPadding*Scale, Scale
	width := font.MeasureString(face, text).Ceil() + 2*pad
	height := placeholderHeight * Scale
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(placeholderBorder), image.Point{}, draw.Src)
	draw.Draw(img, img.Bounds().Inset(border), image.NewUniform(placeholderBackground), image.Point{}, draw.Src)
	m := face.Metrics()
	d := font.Drawer{Dst: img, Src: image.NewUniform(placeholderText), Face: face}
	d.Dot = fixed.P(pad, (height+m.Ascent.Ceil()-m.Descent.Ceil())/2)
	d.DrawString(text)
	var buf bytes.Buffer
	if err = png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("failed to encode the placeholder: %w", err)
	}
	return buf.Bytes(), nil
}

// Placeholder look, in CSS pixels.
const (
	placeholderFontSize = 14
	placeholderPadding  = 24
	placeholderHeight   = 72
)

// Placeholder colours, those of exported code blocks.
var (
	placeholderBackground = color.RGBA{R: 0xf6, G: 0xf8, B: 0xfa, A: 0xff}
	placeholderBorder     = color.RGBA{R: 0xd0, G: 0xd7, B: 0xde, A: 0xff}
	placeholderText       = color.RGBA{R: 0x57, G: 0x60, B: 0x6a, A: 0xff}
)

// placeholderFont is Go Regular, parsed once.
var placeholderFont = sync.OnceValues(func() (*opentype.Font, error) {
	return opentype.Parse(goregular.TTF)
})
