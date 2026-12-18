package storer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
)

// mustMarshalJSON returns the JSON encoding of v, failing the test on an
// encoding error. Used to build Settings blobs for [storer.DriverConfig].
func mustMarshalJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

// localSettings builds a marshalled Settings blob for a local driver with
// only the required root_path set; per-test overrides go in extra.
func localSettings(t *testing.T, root string, extra ...map[string]any) []byte {
	t.Helper()
	m := map[string]any{"root_path": root}
	for _, ov := range extra {
		maps.Copy(m, ov)
	}
	return mustMarshalJSON(t, m)
}

// newLocal returns a Local rooted at a fresh per-test temp directory.
func newLocal(t *testing.T) *storer.Local {
	t.Helper()
	l, err := storer.NewLocal(t.Context(), storer.DriverConfig{
		Type:     repository.StorageTypeLocal,
		Settings: localSettings(t, t.TempDir()),
	})
	require.NoError(t, err)
	return l
}

// canceledCtx returns a context that is already in cancelled state.
func canceledCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	return ctx
}

func TestNewLocal(t *testing.T) {
	t.Run("rejects wrong driver type", func(t *testing.T) {
		_, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeS3,
			Settings: localSettings(t, t.TempDir()),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expected driver type")
	})

	t.Run("requires root_path", func(t *testing.T) {
		_, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: []byte(`{}`),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "root_path is required")
	})

	t.Run("rejects whitespace-only root_path", func(t *testing.T) {
		_, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: []byte(`{"root_path": "   "}`),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "root_path is required")
	})

	t.Run("rejects non-numeric file_mode", func(t *testing.T) {
		// file_mode is a JSON number; passing a string fails the unmarshal
		// with a json type-mismatch error wrapped under "decode settings".
		_, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: []byte(`{"root_path": "/tmp", "file_mode": "rwxrwx"}`),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "decode settings")
	})

	t.Run("rejects existing non-directory root", func(t *testing.T) {
		f, err := os.CreateTemp(t.TempDir(), "notadir")
		require.NoError(t, err)
		require.NoError(t, f.Close())

		// MkdirAll itself rejects when the path exists as a regular file —
		// we don't reach the explicit IsDir check, but the operation is
		// still rejected, which is what we care about.
		_, err = storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: localSettings(t, f.Name()),
		})
		require.Error(t, err)
	})

	t.Run("creates missing root directory", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "new", "nested")
		_, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: localSettings(t, root),
		})
		require.NoError(t, err)

		info, err := os.Stat(root)
		require.NoError(t, err)
		assert.True(t, info.IsDir())
	})

	t.Run("accepts numeric file_mode", func(t *testing.T) {
		// 0o644 is a Go literal that JSON-marshals to 420.
		_, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type: repository.StorageTypeLocal,
			Settings: localSettings(t, t.TempDir(), map[string]any{
				"file_mode": 0o644,
			}),
		})
		require.NoError(t, err)
	})

	t.Run("returns ctx.Err on cancelled context", func(t *testing.T) {
		// The filesystem syscalls themselves are not cancellable, but the
		// constructor races them against ctx.Done() so a cancelled caller
		// gets back ctx.Err immediately. (Side effect: a slow MkdirAll may
		// still complete in the background — see the NewLocal doc.)
		_, err := storer.NewLocal(canceledCtx(t), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: localSettings(t, t.TempDir()),
		})
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("startup probe leaves no leftover file in root", func(t *testing.T) {
		root := t.TempDir()
		_, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: localSettings(t, root),
		})
		require.NoError(t, err)

		entries, err := os.ReadDir(root)
		require.NoError(t, err)
		for _, e := range entries {
			assert.NotContains(t, e.Name(), "busypeople-startup-check",
				"probe file must be cleaned up after NewLocal succeeds")
		}
	})

	t.Run("startup probe rejects a read-only root", func(t *testing.T) {
		// Skip when the test process is uid 0 — root bypasses mode bits, so
		// the read-only directory is still writable and the probe succeeds.
		if os.Geteuid() == 0 {
			t.Skip("running as root, mode bits are bypassed")
		}

		root := t.TempDir()
		require.NoError(t, os.Chmod(root, 0o500)) // r-x for owner only
		t.Cleanup(func() { _ = os.Chmod(root, 0o700) })

		_, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: localSettings(t, root),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "startup check")
	})
}

func TestLocal_Put(t *testing.T) {
	t.Run("writes file with content", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Put(t.Context(), "hello.txt", strings.NewReader("hello")))

		rc, err := l.Get(t.Context(), "hello.txt")
		require.NoError(t, err)
		t.Cleanup(func() { _ = rc.Close() })

		got, err := io.ReadAll(rc)
		require.NoError(t, err)
		assert.Equal(t, "hello", string(got))
	})

	t.Run("creates intermediate directories", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Put(t.Context(), "a/b/c/x.bin", strings.NewReader("data")))

		ok, err := l.Exists(t.Context(), "a/b/c/x.bin")
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("overwrites existing file", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Put(t.Context(), "k", strings.NewReader("v1")))
		require.NoError(t, l.Put(t.Context(), "k", strings.NewReader("v2")))

		rc, err := l.Get(t.Context(), "k")
		require.NoError(t, err)
		t.Cleanup(func() { _ = rc.Close() })

		got, err := io.ReadAll(rc)
		require.NoError(t, err)
		assert.Equal(t, "v2", string(got))
	})

	t.Run("anchors traversal under root", func(t *testing.T) {
		// "../escape" cannot escape because resolve() runs filepath.Clean
		// against an absolute prefix; the path is silently anchored to
		// "<root>/escape" instead of being treated as outside.
		root := t.TempDir()
		l, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: localSettings(t, root),
		})
		require.NoError(t, err)

		require.NoError(t, l.Put(t.Context(), "../escape", strings.NewReader("x")))

		_, err = os.Stat(filepath.Join(root, "escape"))
		require.NoError(t, err, "anchored file should exist under root")

		// Sibling of root must not have been touched.
		parent := filepath.Dir(root)
		_, err = os.Stat(filepath.Join(parent, "escape"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("rejects empty path", func(t *testing.T) {
		l := newLocal(t)
		err := l.Put(t.Context(), "", strings.NewReader("x"))
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("honours cancelled context", func(t *testing.T) {
		l := newLocal(t)
		err := l.Put(canceledCtx(t), "k", strings.NewReader("x"))
		require.ErrorIs(t, err, context.Canceled)

		ok, err := l.Exists(t.Context(), "k")
		require.NoError(t, err)
		assert.False(t, ok, "no file should remain on cancelled put")
	})

	t.Run("removes partial file when copy fails", func(t *testing.T) {
		l := newLocal(t)
		err := l.Put(t.Context(), "k", &errReader{err: errors.New("boom")})
		require.Error(t, err)

		ok, err := l.Exists(t.Context(), "k")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("returns ctx.Err when cancelled mid-copy", func(t *testing.T) {
		// Drives the in-flight cancellation path through raceFS: the
		// goroutine is mid-io.Copy when the caller cancels; the embedded
		// ctxReader unblocks the copy with ctx.Err, the goroutine cleans
		// up the partial file and the caller observes context.Canceled
		// (either from the select branch or unwrapped from the goroutine's
		// wrapped write error — both satisfy errors.Is).
		l := newLocal(t)
		ctx, cancel := context.WithCancel(t.Context())
		r := newBlockingReader()
		t.Cleanup(r.unblock)

		errCh := make(chan error, 1)
		go func() { errCh <- l.Put(ctx, "k", r) }()

		// Wait until io.Copy has issued at least one Read so the goroutine
		// is genuinely mid-copy, then cancel.
		<-r.firstRead
		cancel()

		err := <-errCh
		require.ErrorIs(t, err, context.Canceled)

		// The goroutine's deferred cleanup must have run even though the
		// caller raced out via the select branch.
		require.Eventually(t, func() bool {
			ok, existsErr := l.Exists(t.Context(), "k")
			return existsErr == nil && !ok
		}, 2*time.Second, 10*time.Millisecond,
			"partial file should be removed by the goroutine after cancel")
	})

	t.Run("applies configured file mode", func(t *testing.T) {
		// Clear umask so the configured mode lands as-is.
		old := syscall.Umask(0)
		defer syscall.Umask(old)

		// Use a non-existing path so MkdirAll actually creates the root
		// (existing dirs keep their original perms).
		root := filepath.Join(t.TempDir(), "fresh-root")
		l, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type: repository.StorageTypeLocal,
			Settings: localSettings(t, root, map[string]any{
				"file_mode": 0o640,
			}),
		})
		require.NoError(t, err)

		// Put creates the parent dir on demand, with the derived dir mode.
		require.NoError(t, l.Put(t.Context(), "sub/f", strings.NewReader("x")))

		fi, err := os.Stat(filepath.Join(root, "sub", "f"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o640), fi.Mode().Perm())

		// dir mode = file mode + matching execute bits where read bit set.
		di, err := os.Stat(root)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o750), di.Mode().Perm())

		di, err = os.Stat(filepath.Join(root, "sub"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o750), di.Mode().Perm())
	})
}

func TestLocal_Get(t *testing.T) {
	t.Run("returns content of existing file", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Put(t.Context(), "k", strings.NewReader("payload")))

		rc, err := l.Get(t.Context(), "k")
		require.NoError(t, err)
		t.Cleanup(func() { _ = rc.Close() })

		got, err := io.ReadAll(rc)
		require.NoError(t, err)
		assert.Equal(t, "payload", string(got))
	})

	t.Run("errors on missing file", func(t *testing.T) {
		l := newLocal(t)
		_, err := l.Get(t.Context(), "missing")
		require.Error(t, err)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("rejects empty path", func(t *testing.T) {
		l := newLocal(t)
		_, err := l.Get(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("honours cancelled context at open time", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Put(t.Context(), "k", strings.NewReader("x")))

		_, err := l.Get(canceledCtx(t), "k")
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("returned reader observes context cancellation", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Put(t.Context(), "k", strings.NewReader("hello world")))

		ctx, cancel := context.WithCancel(t.Context())
		rc, err := l.Get(ctx, "k")
		require.NoError(t, err)
		t.Cleanup(func() { _ = rc.Close() })

		cancel()
		_, err = rc.Read(make([]byte, 4))
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestLocal_Exists(t *testing.T) {
	t.Run("true for regular file", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Put(t.Context(), "k", strings.NewReader("x")))

		ok, err := l.Exists(t.Context(), "k")
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("false for missing path", func(t *testing.T) {
		l := newLocal(t)
		ok, err := l.Exists(t.Context(), "missing")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("false for directory", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(root, "subdir"), 0o755))

		l, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: localSettings(t, root),
		})
		require.NoError(t, err)

		ok, err := l.Exists(t.Context(), "subdir")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("false for symlink, even to a regular file", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "real")
		require.NoError(t, os.WriteFile(target, []byte("x"), 0o600))
		require.NoError(t, os.Symlink(target, filepath.Join(root, "link")))

		l, err := storer.NewLocal(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: localSettings(t, root),
		})
		require.NoError(t, err)

		ok, err := l.Exists(t.Context(), "link")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("rejects empty path", func(t *testing.T) {
		l := newLocal(t)
		_, err := l.Exists(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("honours cancelled context", func(t *testing.T) {
		l := newLocal(t)
		_, err := l.Exists(canceledCtx(t), "k")
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestLocal_Delete(t *testing.T) {
	t.Run("removes existing file", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Put(t.Context(), "k", strings.NewReader("x")))

		require.NoError(t, l.Delete(t.Context(), "k"))

		ok, err := l.Exists(t.Context(), "k")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("idempotent on missing file", func(t *testing.T) {
		l := newLocal(t)
		require.NoError(t, l.Delete(t.Context(), "never-existed"))
	})

	t.Run("rejects empty path", func(t *testing.T) {
		l := newLocal(t)
		err := l.Delete(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("honours cancelled context", func(t *testing.T) {
		l := newLocal(t)
		err := l.Delete(canceledCtx(t), "k")
		require.ErrorIs(t, err, context.Canceled)
	})
}

// errReader returns the configured error on the first Read. Used to drive
// Put's partial-file cleanup branch without resorting to context tricks.
type errReader struct{ err error }

func (e *errReader) Read([]byte) (int, error) { return 0, e.err }

// blockingReader pulses one byte per call after a short delay, signalling
// when the first Read is observed. The pulse cadence lets a wrapping
// ctxReader notice a context cancellation between Reads — a fully-blocked
// reader would also block [io.Copy] and never give ctxReader a chance to
// short-circuit. unblock() returns EOF on the next pulse so the reader
// terminates cleanly when the test never cancels.
type blockingReader struct {
	firstRead chan struct{} // closed on the first Read
	release   chan struct{} // closed by unblock()
	once      sync.Once
}

func newBlockingReader() *blockingReader {
	return &blockingReader{
		firstRead: make(chan struct{}),
		release:   make(chan struct{}),
	}
}

func (b *blockingReader) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.firstRead) })
	select {
	case <-b.release:
		return 0, io.EOF
	case <-time.After(5 * time.Millisecond):
		if len(p) == 0 {
			return 0, nil
		}
		p[0] = 0
		return 1, nil
	}
}

func (b *blockingReader) unblock() {
	select {
	case <-b.release:
	default:
		close(b.release)
	}
}
