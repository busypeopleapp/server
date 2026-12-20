package renders_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/gotenberg"
	"busypeople.tech/server/internal/pkg/mermaid"
	"busypeople.tech/server/internal/pkg/renders"
	"busypeople.tech/server/testhelpers"
	rendersMocks "busypeople.tech/server/testhelpers/mocks/internals/renders"
)

type mocks struct {
	mermaid     *rendersMocks.Mermaid
	screenshots *rendersMocks.Screenshots
}

func getInstance(t *testing.T) (*renders.Instance, mocks) {
	t.Helper()
	m := mocks{mermaid: rendersMocks.NewMermaid(t), screenshots: rendersMocks.NewScreenshots(t)}
	return renders.New(m.mermaid, m.screenshots, testhelpers.NewMemoryStore(), zap.NewNop()), m
}

// screenshot is a transparent PNG image of width × height pixels with an
// opaque black rectangle drawn at r.
func screenshot(t *testing.T, width, height int, r image.Rectangle) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.Set(x, y, color.Black)
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}

func Test_Instance_Render(t *testing.T) {
	t.Run("a Mermaid diagram is drawn by mermaid-cli once, then cached", func(t *testing.T) {
		i, m := getInstance(t)
		m.mermaid.On("Render", mock.Anything, "graph TD", mermaid.Options{
			Theme: "dark", Size: 640, Background: "transparent",
		}).Return([]byte("\x89PNG"), nil).Once()

		req := renders.Request{Kind: renders.KindMermaid, Source: "graph TD", Options: renders.Options{
			Theme: renders.ThemeDark, Width: 640, Transparent: true,
		}}
		for range 2 {
			out, err := i.Render(t.Context(), req)
			require.NoError(t, err)
			assert.Equal(t, "\x89PNG", string(out))
		}
	})

	t.Run("an image too large for the cache is drawn each time", func(t *testing.T) {
		i, m := getInstance(t)
		large := bytes.Repeat([]byte{1}, renders.MaxCachedSize+1)
		m.mermaid.On("Render", mock.Anything, "big", mock.Anything).Return(large, nil).Twice()

		for range 2 {
			out, err := i.Render(t.Context(), renders.Request{Kind: renders.KindMermaid, Source: "big"})
			require.NoError(t, err)
			assert.Len(t, out, renders.MaxCachedSize+1)
		}
	})

	t.Run("the defaults draw like the exports", func(t *testing.T) {
		i, m := getInstance(t)
		m.mermaid.On("Render", mock.Anything, "pie", mermaid.Options{
			Theme: "default", Background: "#ffffff",
		}).Return([]byte("\x89PNG"), nil).Once()

		_, err := i.Render(t.Context(), renders.Request{Kind: renders.KindMermaid, Source: "pie"})
		require.NoError(t, err)
	})

	t.Run("mermaid-cli's errors are the renderer's", func(t *testing.T) {
		i, m := getInstance(t)
		m.mermaid.On("Render", mock.Anything, "bad", mock.Anything).Return(nil, mermaid.ErrRender).Once()
		m.mermaid.On("Render", mock.Anything, "missing", mock.Anything).Return(nil, mermaid.ErrUnavailable).Once()

		_, err := i.Render(t.Context(), renders.Request{Kind: renders.KindMermaid, Source: "bad"})
		require.ErrorIs(t, err, renders.ErrRender)
		_, err = i.Render(t.Context(), renders.Request{Kind: renders.KindMermaid, Source: "missing"})
		require.ErrorIs(t, err, renders.ErrUnavailable)
	})

	t.Run("a formula is screenshot as MathML, cropped to it, on its theme", func(t *testing.T) {
		i, m := getInstance(t)
		shot := screenshot(t, 1600, 60, image.Rect(10, 20, 110, 40))
		m.screenshots.On("HTMLToPNG", mock.Anything, mock.MatchedBy(func(page []byte) bool {
			return bytes.Contains(page, []byte(`<math display="block"`)) && bytes.Contains(page, []byte("#e6edf3"))
		}), renders.DefaultWidth*renders.Scale).Return(shot, nil).Once()

		out, err := i.Render(t.Context(), renders.Request{
			Kind: renders.KindMath, Source: `e^{i\pi}+1=0`, Options: renders.Options{Theme: renders.ThemeDark},
		})
		require.NoError(t, err)
		img, err := png.Decode(bytes.NewReader(out))
		require.NoError(t, err)
		// 100 × 20 drawn, 8 pixels of padding around.
		assert.Equal(t, image.Rect(0, 0, 116, 36), img.Bounds())
		_, _, _, a := img.At(0, 0).RGBA()
		assert.Equal(t, uint32(0xffff), a, "the background is the theme's")
	})

	t.Run("a transparent inline formula keeps its background transparent", func(t *testing.T) {
		i, m := getInstance(t)
		shot := screenshot(t, 400, 40, image.Rect(0, 0, 30, 10))
		m.screenshots.On("HTMLToPNG", mock.Anything, mock.MatchedBy(func(page []byte) bool {
			return !bytes.Contains(page, []byte(`display="block"`))
		}), 200*renders.Scale).Return(shot, nil).Once()

		out, err := i.Render(t.Context(), renders.Request{
			Kind: renders.KindMathInline, Source: "x^2", Options: renders.Options{Width: 200, Transparent: true},
		})
		require.NoError(t, err)
		img, err := png.Decode(bytes.NewReader(out))
		require.NoError(t, err)
		_, _, _, a := img.At(0, 0).RGBA()
		assert.Zero(t, a)
	})

	t.Run("math without Gotenberg is unavailable", func(t *testing.T) {
		i, m := getInstance(t)
		m.screenshots.On("HTMLToPNG", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, gotenberg.ErrDisabled).Once()

		_, err := i.Render(t.Context(), renders.Request{Kind: renders.KindMath, Source: "x"})
		require.ErrorIs(t, err, renders.ErrUnavailable)
	})

	t.Run("invalid LaTeX cannot be drawn", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Render(t.Context(), renders.Request{Kind: renders.KindMath, Source: `\frac{1}{`})
		require.ErrorIs(t, err, renders.ErrRender)
	})

	t.Run("invalid requests are refused", func(t *testing.T) {
		i, _ := getInstance(t)
		for name, tc := range map[string]struct {
			req renders.Request
			err error
		}{
			"unknown kind":  {renders.Request{Kind: "excalidraw", Source: "{}"}, renders.ErrUnknownKind},
			"empty source":  {renders.Request{Kind: renders.KindMermaid, Source: " "}, renders.ErrInvalidRequest},
			"too long":      {renders.Request{Kind: renders.KindMermaid, Source: strings.Repeat("a", 20_001)}, renders.ErrInvalidRequest},
			"too narrow":    {renders.Request{Kind: renders.KindMermaid, Source: "pie", Options: renders.Options{Width: 99}}, renders.ErrInvalidRequest},
			"unknown theme": {renders.Request{Kind: renders.KindMermaid, Source: "pie", Options: renders.Options{Theme: "blue"}}, renders.ErrInvalidRequest},
		} {
			_, err := i.Render(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, name)
		}
	})
}

func Test_Instance_Available(t *testing.T) {
	i, m := getInstance(t)
	m.mermaid.On("Binary", mock.Anything).Return("", mermaid.ErrUnavailable).Once()
	m.screenshots.On("Enabled", mock.Anything).Return(true).Twice()

	assert.Equal(t, []renders.Kind{renders.KindMath, renders.KindMathInline}, i.Available(t.Context()))
}
