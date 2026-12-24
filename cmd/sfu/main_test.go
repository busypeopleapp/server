package main_test

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// internals is where the packages an SFU must do without are.
const internals = "busypeople.tech/server/internal/pkg/"

func TestImports(t *testing.T) {
	t.Parallel()
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", ".").Output()
	require.NoError(t, err)
	deps := strings.Fields(string(out))
	require.Contains(t, deps, internals+"callcontrol")
	for _, forbidden := range []string{"broker", "cachestore", "chats", "db", "rest", "settings"} {
		assert.NotContains(t, deps, internals+forbidden)
	}
}

func TestStart(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "sfu")
	built, errBuild := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, errBuild, string(built))

	t.Run("needs only the API's address and its key", func(t *testing.T) {
		t.Parallel()
		listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		require.NoError(t, err)
		address := listener.Addr().String()
		require.NoError(t, listener.Close())
		cmd := exec.CommandContext(t.Context(), bin)
		// The API is down: the SFU starts, and waits for it.
		cmd.Env = []string{
			"SFU_CONTROL_URL=http://127.0.0.1:1", "SFU_CONTROL_KEY=bpn_test", "SFU_LISTEN=" + address,
			"HOME=" + os.Getenv("HOME"),
		}
		require.NoError(t, cmd.Start())
		require.Eventually(t, func() bool {
			req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address+"/", nil)
			if reqErr != nil {
				return false
			}
			res, reqErr := http.DefaultClient.Do(req)
			if reqErr != nil {
				return false
			}
			_ = res.Body.Close()
			return res.StatusCode == http.StatusServiceUnavailable
		}, 20*time.Second, 50*time.Millisecond)
		require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
		require.NoError(t, cmd.Wait())
	})

	t.Run("says what is missing", func(t *testing.T) {
		t.Parallel()
		cmd := exec.CommandContext(t.Context(), bin)
		cmd.Env = []string{"HOME=" + os.Getenv("HOME")}
		out, err := cmd.CombinedOutput()
		require.Error(t, err)
		assert.Contains(t, string(out), "SFU_CONTROL_URL")
	})
}
