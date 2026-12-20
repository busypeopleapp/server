//go:generate bptool go-enum --output-suffix=.enum --marshal --values --no-iota

// Package renders draws as PNG images the content clients cannot show
// otherwise, such as a terminal: diagrams and math, from their source, by
// kind. Each kind has its renderer (mermaid-cli, a Gotenberg screenshot),
// optional: without it, the kind is unavailable. Images are cached by a
// hash of what drew them.
package renders

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/gotenberg"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mermaid"
)

const (
	// Scale is how many image pixels draw a CSS pixel, for every kind:
	// images are drawn at twice their display size.
	Scale = mermaid.Scale
	// DefaultWidth is the width a formula is laid out in when the request
	// gives none, in CSS pixels.
	DefaultWidth = 800
	// MinWidth is the smallest width of a request, in CSS pixels.
	MinWidth = 100
	// MaxWidth is the largest width of a request, in CSS pixels.
	MaxWidth = 4000
	// MaxSourceLength is the longest source drawn, in characters: the
	// longest diagram of a document.
	MaxSourceLength = 20_000
	// cacheTTL is how long an image stays cached: a drawing is cheap to
	// redo, and most come back within a session.
	cacheTTL = 24 * time.Hour
	// MaxCachedSize is the largest image cached, in bytes. The cache store
	// is in memory (Valkey), next to sessions and live state, and holds
	// values as JSON (base64, a third larger): a formula weighs a few KB,
	// a diagram tens to hundreds; larger images are drawn again.
	MaxCachedSize = 256 << 10
	// revision names how images are drawn: change it when a renderer
	// draws differently, so that the cache does not serve old images.
	revision = "1"
)

var (
	// ErrUnknownKind is returned for a kind without a renderer.
	ErrUnknownKind = errors.New("unknown kind of content")
	// ErrInvalidRequest is returned for an empty or too long source, or a
	// width out of bounds.
	ErrInvalidRequest = errors.New("invalid render request")
	// ErrUnavailable is returned when the kind's renderer is not set up on
	// this instance.
	ErrUnavailable = errors.New("this kind of content cannot be drawn here")
	// ErrRender is returned when the source could not be drawn: invalid,
	// or a renderer that failed.
	ErrRender = errors.New("the content could not be drawn")
)

// Kind is a kind of content drawn.
/*
ENUM(
mermaid      // A Mermaid diagram (a diagram block of kind mermaid)
math         // A LaTeX formula shown as a block (a mathBlock)
math_inline  // A LaTeX formula in a line of text (a mathInline)
).
*/
type Kind string

// Theme is the look of an image.
/*
ENUM(
light  // Dark ink on a light background
dark   // Light ink on a dark background
).
*/
type Theme string

// Options are how content is drawn; the zero value is light, on white, a
// diagram at its natural size and a formula laid out in [DefaultWidth].
type Options struct {
	Theme Theme
	// Width is, in CSS pixels, a diagram's longest side, or the width a
	// formula is laid out in (the image is cropped to it); 0 for the
	// default. The image is [Scale] times larger.
	Width int
	// Transparent leaves the background transparent, for a client that
	// draws the image over its own.
	Transparent bool
}

// Request is content to draw.
type Request struct {
	Kind    Kind
	Source  string
	Options Options
}

// Module is the fx module for renders.
var Module = fx.Module("renders",
	fx.Provide(fx.Annotate(New, fx.From(new(*mermaid.Instance), new(*gotenberg.Instance)))),
)

// Instance draws content by kind.
type Instance struct {
	mermaid     Mermaid
	screenshots Screenshots
	cache       cachestore.Storer
	logger      *zap.Logger
}

// New creates a renders instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(m Mermaid, s Screenshots, cache cachestore.Storer, logger *zap.Logger) *Instance {
	return &Instance{mermaid: m, screenshots: s, cache: cache, logger: log.ComponentLogger(logger, "renders")}
}

// Available returns the kinds this instance draws, in [KindValues] order.
func (i *Instance) Available(ctx context.Context) []Kind {
	var out []Kind
	for _, k := range KindValues() {
		if i.available(ctx, k) {
			out = append(out, k)
		}
	}
	return out
}

// Render draws content as a PNG image, from the cache when it was drawn
// already. It returns [ErrUnknownKind], [ErrInvalidRequest],
// [ErrUnavailable] or [ErrRender].
func (i *Instance) Render(ctx context.Context, req Request) ([]byte, error) {
	req, err := normalize(req)
	if err != nil {
		return nil, err
	}
	key := cacheKey(req)
	var image []byte
	if errGet := i.cache.Get(ctx, key, &image); errGet == nil && len(image) > 0 {
		return image, nil
	}
	if image, err = i.draw(ctx, req); err != nil {
		return nil, err
	}
	if len(image) <= MaxCachedSize {
		if errSet := i.cache.Set(ctx, key, image, cacheTTL); errSet != nil {
			i.logger.Debug("failed to cache an image", zap.Error(errSet))
		}
	}
	return image, nil
}

// available tells whether a kind's renderer is set up.
func (i *Instance) available(ctx context.Context, k Kind) bool {
	switch k {
	case KindMermaid:
		_, err := i.mermaid.Binary(ctx)
		return err == nil
	case KindMath, KindMathInline:
		return i.screenshots.Enabled(ctx)
	}
	return false
}

// draw draws content with its kind's renderer.
func (i *Instance) draw(ctx context.Context, req Request) ([]byte, error) {
	switch req.Kind {
	case KindMermaid:
		return i.drawMermaid(ctx, req)
	case KindMath, KindMathInline:
		return i.drawMath(ctx, req)
	}
	return nil, ErrUnknownKind
}

// drawMermaid draws a Mermaid diagram with mermaid-cli.
func (i *Instance) drawMermaid(ctx context.Context, req Request) ([]byte, error) {
	opts := mermaid.Options{
		Theme:      "default",
		Size:       req.Options.Width,
		Background: palettes[req.Options.Theme].background,
	}
	if req.Options.Theme == ThemeDark {
		opts.Theme = "dark"
	}
	if req.Options.Transparent {
		opts.Background = "transparent"
	}
	image, err := i.mermaid.Render(ctx, req.Source, opts)
	switch {
	case errors.Is(err, mermaid.ErrUnavailable):
		return nil, ErrUnavailable
	case errors.Is(err, mermaid.ErrRender):
		return nil, fmt.Errorf("%w: %w", ErrRender, err)
	case err != nil:
		return nil, fmt.Errorf("failed to draw a diagram: %w", err)
	}
	return image, nil
}

// normalize checks a request and fills its defaults.
func normalize(req Request) (Request, error) {
	if !req.Kind.IsValid() {
		return Request{}, ErrUnknownKind
	}
	if req.Options.Theme == "" {
		req.Options.Theme = ThemeLight
	}
	if !req.Options.Theme.IsValid() {
		return Request{}, fmt.Errorf("%w: unknown theme", ErrInvalidRequest)
	}
	if req.Options.Width != 0 && (req.Options.Width < MinWidth || req.Options.Width > MaxWidth) {
		return Request{}, fmt.Errorf("%w: width out of bounds", ErrInvalidRequest)
	}
	if strings.TrimSpace(req.Source) == "" || utf8.RuneCountInString(req.Source) > MaxSourceLength {
		return Request{}, fmt.Errorf("%w: empty or too long source", ErrInvalidRequest)
	}
	return req, nil
}

// cacheKey is the cache key of a request's image: a hash of all that
// draws it.
func cacheKey(req Request) string {
	h := sha256.New()
	for _, part := range []string{
		revision, string(req.Kind), string(req.Options.Theme), strconv.Itoa(req.Options.Width),
		strconv.FormatBool(req.Options.Transparent), req.Source,
	} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return "renders:" + hex.EncodeToString(h.Sum(nil))
}
