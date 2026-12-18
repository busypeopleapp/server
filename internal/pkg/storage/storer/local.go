package storer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"busypeople.tech/server/internal/pkg/db/repository"
)

// ErrUnsafePath is returned when a caller-supplied path resolves outside
// the configured Local root (i.e. it escapes via "../" or absolute paths).
var ErrUnsafePath = errors.New("path escapes storage root")

// defaultLocalFileMode applies to the stored files themselves: rw for the
// owner only, no execute bit (these are plain blobs). The directory mode
// is derived by [dirModeFor]: each class that has the read bit set also
// gets the execute bit, otherwise the dir cannot be listed or traversed.
const defaultLocalFileMode os.FileMode = 0o600

// Local is a [Driver] backed by the local filesystem. All paths are
// resolved relative to a configured root directory; any path that would
// resolve outside the root is rejected with [ErrUnsafePath].
type Local struct {
	root     string
	fileMode os.FileMode
}

// LocalSettings is the local filesystem driver configuration.
type LocalSettings struct {
	RootPath string      `json:"root_path"`
	FileMode os.FileMode `json:"file_mode,omitzero"`
}

// NewLocal creates a Local driver from a [DriverConfig]. The config's Type
// must be [TypeLocal] and Settings is parsed into a localSettings struct
// (root_path required; file_mode optional, defaults to 0o600, accepts
// decimal or 0/0o-prefixed octal). The root directory is created (with
// parents) if it does not exist; an error is returned if the path exists
// but is not a directory.
//
// A small put-then-delete probe runs against the resolved root before the
// driver is returned, so configuration mistakes (read-only mount, full
// disk, missing write permissions on an existing directory) surface here
// rather than on the first real Put call.
func NewLocal(ctx context.Context, cfg DriverConfig) (*Local, error) {
	if cfg.Type != repository.StorageTypeLocal {
		return nil, fmt.Errorf("expected driver type %q, got %q", repository.StorageTypeLocal, cfg.Type)
	}
	s, err := parseLocalSettings(cfg.Settings)
	if err != nil {
		return nil, fmt.Errorf("parse local settings: %w", err)
	}

	inst, err := raceFS(ctx, func() (*Local, error) {
		abs, absErr := filepath.Abs(s.RootPath)
		if absErr != nil {
			return nil, fmt.Errorf("resolve storage root: %w", absErr)
		}
		if mkErr := os.MkdirAll(abs, dirModeFor(s.FileMode)); mkErr != nil {
			return nil, fmt.Errorf("create storage root %q: %w", abs, mkErr)
		}
		info, statErr := os.Stat(abs)
		if statErr != nil {
			return nil, fmt.Errorf("stat storage root %q: %w", abs, statErr)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("storage root %q is not a directory", abs)
		}
		return &Local{root: abs, fileMode: s.FileMode}, nil
	}, nil)
	if err != nil {
		return nil, err
	}

	if probeErr := inst.startupCheck(ctx); probeErr != nil {
		return nil, fmt.Errorf("startup check: %w", probeErr)
	}
	return inst, nil
}

// parseLocalSettings decodes the JSON Settings blob carried by
// [DriverConfig] into a [LocalSettings] struct, applies defaults and
// validates required fields. An empty or nil blob is treated as "no
// settings" — required-field validation then surfaces the missing
// root_path. file_mode is read as a JSON number (e.g. 384 for 0o600,
// or the Go-source literal 0o600 which marshals to the same value);
// when absent it defaults to defaultLocalFileMode.
func parseLocalSettings(raw []byte) (LocalSettings, error) {
	s := LocalSettings{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s); err != nil {
			return s, fmt.Errorf("decode settings: %w", err)
		}
	}

	s.RootPath = strings.TrimSpace(s.RootPath)
	if s.RootPath == "" {
		return s, errors.New("root_path is required")
	}
	if s.FileMode == 0 {
		s.FileMode = defaultLocalFileMode
	}
	return s, nil
}

// Delete implements [Driver]. Removing a missing file is not an error.
// The [os.Remove] syscall runs in a goroutine raced against ctx so a
// slow or hung filesystem (e.g. unresponsive NFS mount) cannot block
// the caller indefinitely.
func (l *Local) Delete(ctx context.Context, path string) error {
	abs, err := l.resolve(path)
	if err != nil {
		return err
	}
	_, err = raceFS(ctx, func() (struct{}, error) {
		if rmErr := os.Remove(abs); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return struct{}{}, fmt.Errorf("delete %q: %w", path, rmErr)
		}
		return struct{}{}, nil
	}, nil)
	return err
}

// Exists implements [Driver]. Only regular files count as existing —
// directories and symlinks (even ones pointing at regular files) report
// false. We use [os.Lstat] so the symlink itself is inspected rather than
// its target. The Lstat syscall runs in a goroutine raced against ctx.
func (l *Local) Exists(ctx context.Context, path string) (bool, error) {
	abs, err := l.resolve(path)
	if err != nil {
		return false, err
	}
	return raceFS(ctx, func() (bool, error) {
		info, statErr := os.Lstat(abs)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return false, nil
			}
			return false, fmt.Errorf("stat %q: %w", path, statErr)
		}
		return info.Mode().IsRegular(), nil
	}, nil)
}

// Get implements [Driver]. The caller closes the returned reader; reads
// against it observe cancellation of the supplied ctx. The [os.Open]
// syscall is raced against ctx so a hung filesystem cannot block the
// caller; if the open completes after the caller has already abandoned
// the call, the file descriptor is closed in the background.
func (l *Local) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	abs, err := l.resolve(path)
	if err != nil {
		return nil, err
	}
	f, err := raceFS(ctx, func() (*os.File, error) {
		opened, openErr := os.Open(abs)
		if openErr != nil {
			return nil, fmt.Errorf("open %q: %w", path, openErr)
		}
		return opened, nil
	}, func(abandoned *os.File) { _ = abandoned.Close() })
	if err != nil {
		return nil, err
	}
	return &ctxReadCloser{ctx: ctx, rc: f}, nil
}

// Put implements [Driver]. Parent directories are created on demand. If a
// file already exists at the destination it is overwritten. The copy from
// content honours ctx cancellation between Read calls; on cancel the
// partially-written destination file is removed. The whole MkdirAll +
// OpenFile + Copy sequence runs in a goroutine raced against ctx so a
// hung filesystem cannot block the caller.
func (l *Local) Put(ctx context.Context, path string, content io.Reader) error {
	abs, err := l.resolve(path)
	if err != nil {
		return err
	}
	_, err = raceFS(ctx, func() (struct{}, error) {
		if mkErr := os.MkdirAll(filepath.Dir(abs), dirModeFor(l.fileMode)); mkErr != nil {
			return struct{}{}, fmt.Errorf("create parent dir for %q: %w", path, mkErr)
		}
		f, openErr := os.OpenFile(abs, os.O_RDWR|os.O_CREATE|os.O_TRUNC, l.fileMode)
		if openErr != nil {
			return struct{}{}, fmt.Errorf("create %q: %w", path, openErr)
		}
		defer func() { _ = f.Close() }()
		if _, copyErr := io.Copy(f, &ctxReader{ctx: ctx, r: content}); copyErr != nil {
			// Best-effort cleanup of the partial file so a cancelled
			// or failed Put does not leave a half-written object behind.
			_ = os.Remove(abs)
			return struct{}{}, fmt.Errorf("write %q: %w", path, copyErr)
		}
		return struct{}{}, nil
	}, nil)
	return err
}

// startupCheck performs a Put + Delete round-trip in the storage root so
// permission/mount/disk problems surface at construction time rather than
// on the first real call. The probe file uses a recognisable prefix so a
// crash between the two steps is easy to spot in a directory listing.
func (l *Local) startupCheck(ctx context.Context) error {
	key, err := startupCheckKey()
	if err != nil {
		return fmt.Errorf("generate probe key: %w", err)
	}
	if err = l.Put(ctx, key, strings.NewReader("ok")); err != nil {
		return fmt.Errorf("put: %w", err)
	}
	if err = l.Delete(ctx, key); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	return nil
}

// ctxReader wraps an [io.Reader] and checks ctx before each Read so that a
// long-running [io.Copy] bails out promptly on cancellation.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// ctxReadCloser is the read-closer counterpart returned by Get.
type ctxReadCloser struct {
	ctx context.Context
	rc  io.ReadCloser
}

func (c *ctxReadCloser) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.rc.Read(p)
}

func (c *ctxReadCloser) Close() error { return c.rc.Close() }

// raceFS runs a synchronous filesystem operation in a goroutine and races
// it against ctx.Done(). It exists because Go's filesystem syscalls are
// not natively cancellable — wrapping them lets the caller abandon a slow
// or hung operation (typically an unresponsive NFS / network mount) and
// move on, even though the underlying syscall keeps running until the OS
// completes it.
//
// On cancellation, the goroutine's eventual result is drained on a second
// goroutine so the buffered channel write never blocks. If the caller
// supplies onAbandoned, it is called with any successful value the
// operation produced after the caller had already given up — used to
// close opened [os.File] handles so descriptors aren't leaked.
//
// The pre-goroutine ctx.Err() check avoids spawning a goroutine at all
// when ctx is already cancelled, which is the hot path for "cancellation
// fanned out to many drivers".
func raceFS[T any](ctx context.Context, op func() (T, error), onAbandoned func(T)) (T, error) {
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, err
	}

	type result struct {
		value T
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := op()
		ch <- result{v, err}
	}()

	select {
	case <-ctx.Done():
		go func() {
			r := <-ch
			if r.err == nil && onAbandoned != nil {
				onAbandoned(r.value)
			}
		}()
		var zero T
		return zero, ctx.Err()
	case r := <-ch:
		return r.value, r.err
	}
}

func dirModeFor(fileMode os.FileMode) os.FileMode {
	// Read bits: 0o444 (r--r--r--). Shifted right by 2 they line up with
	// the execute bits 0o111 (--x--x--x). OR-ing in propagates exactly the
	// classes that already had read access.
	return fileMode | ((fileMode & 0o444) >> 2)
}

// resolve joins the caller-supplied path under the configured root and
// guards against directory-traversal escapes.
func (l *Local) resolve(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	// filepath.Clean normalises separators and collapses "..".
	cleaned := filepath.Clean("/" + path)
	abs := filepath.Join(l.root, cleaned)
	if !strings.HasPrefix(abs, l.root+string(filepath.Separator)) && abs != l.root {
		return "", fmt.Errorf("%w: %q", ErrUnsafePath, path)
	}
	return abs, nil
}
