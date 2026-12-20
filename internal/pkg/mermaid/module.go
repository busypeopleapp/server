// Package mermaid draws Mermaid diagrams as PNG images with mermaid-cli
// (`mmdc`), an optional program: the instance setting
// `mermaid.binary_path` when set, else `mmdc` in PATH. Without it, Render
// returns ErrUnavailable and callers show Placeholder instead.
package mermaid

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/settings"
)

const (
	// Binary is the name of mermaid-cli's program, looked up in PATH.
	Binary = "mmdc"
	// Scale is how many image pixels draw a CSS pixel: images are drawn
	// at twice their display size, to stay sharp on screens and paper.
	Scale = 2
	// MaxImageSize is the largest image read back, in bytes.
	MaxImageSize = 16 << 20
	// renderTimeout caps one drawing, Chromium's start included.
	renderTimeout = time.Minute
	// maxRenders is how many drawings run at once in the process: each
	// starts a headless Chromium.
	maxRenders = 2
	// stderrHead is how much of mmdc's error output is logged: its start,
	// which holds the error (a stack trace follows).
	stderrHead = 1024
)

var (
	// ErrUnavailable is returned when mermaid-cli is not installed: no
	// `mmdc` in PATH, or a set path that is not an executable file.
	ErrUnavailable = errors.New("mermaid-cli is not available")
	// ErrRender is returned when mermaid-cli could not draw a diagram:
	// invalid source, a crash or a timeout.
	ErrRender = errors.New("the diagram could not be drawn")
)

// Options are how a diagram is drawn; the zero value draws it like the
// exports: Mermaid's default theme on white, at its natural size.
type Options struct {
	// Theme is a Mermaid theme (default, dark, forest, neutral); empty for
	// default.
	Theme string
	// Size is the longest side of the diagram, in CSS pixels; 0 for its
	// natural size.
	Size int
	// Background is a CSS color, or transparent; empty for white.
	Background string
}

// Module is the fx module for mermaid.
var Module = fx.Module("mermaid",
	fx.Provide(fx.Annotate(New, fx.From(new(*settings.Instance)))),
)

// Instance draws Mermaid diagrams.
type Instance struct {
	settings Settings
	slots    chan struct{}
	logger   *zap.Logger
}

// New creates a mermaid instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(s Settings, logger *zap.Logger) *Instance {
	return &Instance{
		settings: s,
		slots:    make(chan struct{}, maxRenders),
		logger:   log.ComponentLogger(logger, "mermaid"),
	}
}

// Binary returns the path of mermaid-cli: the instance setting when set,
// else `mmdc` in PATH. ErrUnavailable when there is none.
func (i *Instance) Binary(ctx context.Context) (string, error) {
	path, err := i.settings.GetString(ctx, SettingsCategory, SettingsBinaryPath)
	if err != nil {
		return "", fmt.Errorf("failed to read the mermaid-cli path: %w", err)
	}
	if path == "" {
		found, errLook := exec.LookPath(Binary)
		if errLook != nil {
			return "", ErrUnavailable
		}
		return found, nil
	}
	if !executable(path) {
		i.logger.Warn("the mermaid-cli path is not an executable file", zap.String("path", path))
		return "", ErrUnavailable
	}
	return path, nil
}

// Render draws a diagram as a PNG image, at [Scale], as opts say. It
// returns ErrUnavailable without mermaid-cli and ErrRender when the
// drawing fails.
func (i *Instance) Render(ctx context.Context, source string, opts Options) ([]byte, error) {
	bin, err := i.Binary(ctx)
	if err != nil {
		return nil, err
	}
	select {
	case i.slots <- struct{}{}:
		defer func() { <-i.slots }()
	case <-ctx.Done():
		return nil, fmt.Errorf("failed to wait for a drawing slot: %w", context.Cause(ctx))
	}
	dir, err := os.MkdirTemp("", "mermaid-")
	if err != nil {
		return nil, fmt.Errorf("failed to create a work directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in, out := filepath.Join(dir, "diagram.mmd"), filepath.Join(dir, "diagram.png")
	if err = os.WriteFile(in, []byte(source), 0o600); err != nil {
		return nil, fmt.Errorf("failed to write the diagram: %w", err)
	}
	if err = i.run(ctx, bin, dir, renderArgs(in, out, opts)); err != nil {
		return nil, err
	}
	return readPNG(out)
}

// renderArgs are the arguments of mermaid-cli drawing in into out.
func renderArgs(in, out string, opts Options) []string {
	background := opts.Background
	if background == "" {
		background = "white"
	}
	args := []string{"--input", in, "--output", out, "--backgroundColor", background, "--scale", strconv.Itoa(Scale)}
	if opts.Theme != "" {
		args = append(args, "--theme", opts.Theme)
	}
	if opts.Size > 0 {
		args = append(args, "--size", strconv.Itoa(opts.Size))
	}
	return args
}

// run runs mermaid-cli with args.
func (i *Instance) run(ctx context.Context, bin, dir string, args []string) error {
	ctx, cancel := context.WithTimeout(ctx, renderTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = nil, &stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		detail := stderr.Bytes()
		if len(detail) > stderrHead {
			detail = detail[:stderrHead]
		}
		i.logger.Info("mermaid-cli failed", zap.Error(err), zap.ByteString("stderr", detail))
		return fmt.Errorf("%w: %w", ErrRender, err)
	}
	return nil
}

// readPNG reads the drawn image, checking its size and signature.
func readPNG(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%w: no image written: %w", ErrRender, err)
	}
	if info.Size() > MaxImageSize {
		return nil, fmt.Errorf("%w: the image is too large", ErrRender)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read the image: %w", err)
	}
	if !bytes.HasPrefix(data, pngSignature) {
		return nil, fmt.Errorf("%w: not a PNG image", ErrRender)
	}
	return data, nil
}

// pngSignature starts every PNG file.
var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// executable tells whether path is an executable regular file.
func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}
