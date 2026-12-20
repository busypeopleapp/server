package mermaid_test

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/mermaid"
	mermaidMocks "busypeople.tech/server/testhelpers/mocks/internals/mermaid"
)

// fakeMMDC writes a fake mmdc in a directory: it copies its input next to
// the asked output, then writes a PNG signature and the options it got (or
// fails on "bad").
const fakeMMDC = `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in
    --input) in="$2"; shift ;;
    --output) out="$2"; shift ;;
    --scale) scale="$2"; shift ;;
    --theme) theme="$2"; shift ;;
    --size) size="$2"; shift ;;
    --backgroundColor) bg="$2"; shift ;;
  esac
  shift
done
if grep -q bad "$in"; then echo "Parse error" >&2; exit 1; fi
cp "$in" "$out.src"
printf '\211PNG\r\n\032\nscale=%s theme=%s size=%s bg=%s' "$scale" "$theme" "$size" "$bg" > "$out"
`

func writeFake(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(fakeMMDC), 0o700))
	return path
}

func instance(t *testing.T, path string) *mermaid.Instance {
	t.Helper()
	s := mermaidMocks.NewSettings(t)
	s.On("GetString", mock.Anything, mermaid.SettingsCategory, mermaid.SettingsBinaryPath).Return(path, nil)
	return mermaid.New(s, zap.NewNop())
}

func Test_Instance_Render(t *testing.T) {
	t.Run("without mmdc in PATH, mermaid-cli is unavailable", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := instance(t, "").Render(t.Context(), "graph TD", mermaid.Options{})
		require.ErrorIs(t, err, mermaid.ErrUnavailable)
	})

	t.Run("mmdc is found in PATH", func(t *testing.T) {
		t.Setenv("PATH", filepath.Dir(writeFake(t, mermaid.Binary)))
		out, err := instance(t, "").Render(t.Context(), "graph TD", mermaid.Options{})
		require.NoError(t, err)
		assert.Equal(t, "\x89PNG\r\n\x1a\nscale=2 theme= size= bg=white", string(out))
	})

	t.Run("the options are passed on", func(t *testing.T) {
		out, err := instance(t, writeFake(t, "mmdc")).Render(t.Context(), "graph TD", mermaid.Options{
			Theme: "dark", Size: 640, Background: "transparent",
		})
		require.NoError(t, err)
		assert.Equal(t, "\x89PNG\r\n\x1a\nscale=2 theme=dark size=640 bg=transparent", string(out))
	})

	t.Run("the set path wins over PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		out, err := instance(t, writeFake(t, "my-mmdc")).Render(t.Context(), "graph TD", mermaid.Options{})
		require.NoError(t, err)
		assert.True(t, bytes.HasPrefix(out, []byte("\x89PNG")))
	})

	t.Run("a set path that is not executable is unavailable", func(t *testing.T) {
		_, err := instance(t, filepath.Join(t.TempDir(), "missing")).Render(t.Context(), "graph TD", mermaid.Options{})
		require.ErrorIs(t, err, mermaid.ErrUnavailable)
	})

	t.Run("a diagram mmdc refuses fails to render", func(t *testing.T) {
		_, err := instance(t, writeFake(t, "mmdc")).Render(t.Context(), "bad diagram", mermaid.Options{})
		require.ErrorIs(t, err, mermaid.ErrRender)
	})
}

func Test_Placeholder(t *testing.T) {
	out, err := mermaid.Placeholder("Le diagramme n'a pas pu être généré")
	require.NoError(t, err)
	cfg, err := png.DecodeConfig(bytes.NewReader(out))
	require.NoError(t, err)
	assert.Equal(t, 72*mermaid.Scale, cfg.Height)
	assert.Greater(t, cfg.Width, 200*mermaid.Scale)
}
