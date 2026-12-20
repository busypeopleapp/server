package mermaid_test

import (
	"bytes"
	"fmt"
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

// fakeEnv makes the test binary act as mmdc (see [TestMain]): running it
// costs no new executable, which macOS would check at its first run, a
// check that queues up under the load of the whole test suite.
const fakeEnv = "BP_TEST_FAKE_MMDC"

// TestMain runs the tests, or acts as mmdc when the tests run the test
// binary as one.
func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) == "1" {
		os.Exit(fakeMMDC(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeMMDC copies its input next to the asked output, then writes a PNG
// signature and the options it got; it fails on a "bad" input.
func fakeMMDC(args []string) int {
	opts := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		opts[args[i]] = args[i+1]
	}
	in, err := os.ReadFile(opts["--input"])
	if err != nil {
		return 2
	}
	if bytes.Contains(in, []byte("bad")) {
		_, _ = os.Stderr.WriteString("Parse error\n")
		return 1
	}
	out := opts["--output"]
	if os.WriteFile(out+".src", in, 0o600) != nil {
		return 2
	}
	png := fmt.Sprintf("\x89PNG\r\n\x1a\nscale=%s theme=%s size=%s bg=%s",
		opts["--scale"], opts["--theme"], opts["--size"], opts["--backgroundColor"])
	if os.WriteFile(out, []byte(png), 0o600) != nil {
		return 2
	}
	return 0
}

// writeFake links the test binary as name in a directory, to run as mmdc.
func writeFake(t *testing.T, name string) string {
	t.Helper()
	self, err := os.Executable()
	require.NoError(t, err)
	t.Setenv(fakeEnv, "1")
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.Symlink(self, path))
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
