// Package gotenberg converts HTML to PDF, and takes PNG screenshots of it,
// through a Gotenberg service (headless Chromium), an optional dependency
// like ffmpeg: without its URL (the gotenberg.url instance setting), both
// are disabled.
package gotenberg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/settings"
)

const (
	// MaxPDFSize is the largest PDF read back, in bytes.
	MaxPDFSize = 64 << 20
	// MaxPNGSize is the largest screenshot read back, in bytes.
	MaxPNGSize = 16 << 20
)

// margin is the page margin of PDFs, in inches.
const margin = "0.6"

// ErrDisabled is returned when no Gotenberg service is configured.
var ErrDisabled = errors.New("the Gotenberg service is not set up")

// Paper is a paper size.
type Paper string

const (
	// PaperA4 is A4 (210 × 297 mm).
	PaperA4 Paper = "a4"
	// PaperLetter is US Letter (8.5 × 11 in).
	PaperLetter Paper = "letter"
)

// Module is the fx module for gotenberg.
var Module = fx.Module("gotenberg",
	fx.Provide(fx.Annotate(New, fx.From(new(*settings.Instance)))),
	fx.Invoke(registerHooks),
	health.Register(newHealthCheck),
)

// Instance converts HTML to PDF.
type Instance struct {
	settings Settings
	client   *http.Client
	logger   *zap.Logger
}

// New creates a gotenberg instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(s Settings, logger *zap.Logger) *Instance {
	return &Instance{
		settings: s,
		client:   &http.Client{},
		logger:   log.ComponentLogger(logger, "gotenberg"),
	}
}

// Enabled tells whether PDF conversion is available: a Gotenberg URL is
// set.
func (i *Instance) Enabled(ctx context.Context) bool {
	return i.serviceURL(ctx) != ""
}

// HTMLToPDF converts a standalone HTML page to PDF, on a paper size.
func (i *Instance) HTMLToPDF(ctx context.Context, page []byte, paper Paper) ([]byte, error) {
	width, height := "8.27", "11.7"
	if paper == PaperLetter {
		width, height = "8.5", "11"
	}
	return i.convert(ctx, "/forms/chromium/convert/html", page, map[string]string{
		"paperWidth": width, "paperHeight": height, "marginTop": margin, "marginBottom": margin,
		"marginLeft": margin, "marginRight": margin, "printBackground": "true",
	}, MaxPDFSize)
}

// HTMLToPNG takes a PNG screenshot of a standalone HTML page, laid out on
// a screen width pixels wide: the whole page, however high, on a
// transparent background where the page sets none.
func (i *Instance) HTMLToPNG(ctx context.Context, page []byte, width int) ([]byte, error) {
	return i.convert(ctx, "/forms/chromium/screenshot/html", page, map[string]string{
		"width": strconv.Itoa(width), "height": "1", "format": "png", "omitBackground": "true",
	}, MaxPNGSize)
}

// registerHooks logs at startup whether PDF exports are available, so
// that a missing URL shows in the logs.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{OnStart: func(ctx context.Context) error {
		base := i.serviceURL(ctx)
		if base == "" {
			i.logger.Info("PDF exports disabled: the gotenberg.url setting is empty")
			return nil
		}
		target := "(invalid)"
		if u, err := url.Parse(base); err == nil {
			target = u.Redacted()
		}
		i.logger.Info("PDF exports enabled", zap.String("url", target))
		return nil
	}})
}

// serviceURL is the Gotenberg service's base URL, the setting; empty when
// unset.
func (i *Instance) serviceURL(ctx context.Context) string {
	base, err := i.settings.GetString(ctx, SettingsCategory, SettingsURL)
	if err != nil {
		i.logger.Warn("failed to read the Gotenberg URL setting", zap.Error(err))
		return ""
	}
	return strings.TrimRight(base, "/")
}

// convert posts a page as index.html, with fields, to a route of the
// service; returns the result, max bytes at most.
func (i *Instance) convert(
	ctx context.Context,
	path string,
	page []byte,
	fields map[string]string,
	maxSize int64,
) ([]byte, error) {
	base := i.serviceURL(ctx)
	if base == "" {
		return nil, ErrDisabled
	}
	ctx, cancel := context.WithTimeout(ctx, i.timeout(ctx))
	defer cancel()
	body, contentType, err := form(page, fields)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, body)
	if err != nil {
		return nil, fmt.Errorf("failed to build the conversion request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := i.client.Do(req)
	if err != nil {
		i.logger.Warn("Gotenberg conversion failed", zap.String("route", path), zap.Error(err))
		return nil, fmt.Errorf("failed to convert: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		i.logger.Warn("Gotenberg conversion refused", zap.String("route", path), zap.Int("status", resp.StatusCode),
			zap.ByteString("detail", detail))
		return nil, fmt.Errorf("failed to convert: status %d", resp.StatusCode)
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read the conversion: %w", err)
	}
	if int64(len(out)) > maxSize {
		return nil, errors.New("the conversion is too large")
	}
	return out, nil
}

// form builds the multipart form of a conversion: the page as index.html,
// and the fields.
func form(page []byte, fields map[string]string) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	f, err := w.CreateFormFile("files", "index.html")
	if err != nil {
		return nil, "", fmt.Errorf("failed to build the conversion form: %w", err)
	}
	if _, err = f.Write(page); err != nil {
		return nil, "", fmt.Errorf("failed to build the conversion form: %w", err)
	}
	for key, value := range fields {
		if err = w.WriteField(key, value); err != nil {
			return nil, "", fmt.Errorf("failed to build the conversion form: %w", err)
		}
	}
	if err = w.Close(); err != nil {
		return nil, "", fmt.Errorf("failed to build the conversion form: %w", err)
	}
	return &buf, w.FormDataContentType(), nil
}

// timeout is the longest conversion, the setting (a minute when it cannot
// be read).
func (i *Instance) timeout(ctx context.Context) time.Duration {
	d, err := i.settings.GetDuration(ctx, SettingsCategory, SettingsTimeout)
	if err != nil {
		i.logger.Warn("failed to read the Gotenberg timeout setting", zap.Error(err))
		return defaultTimeout
	}
	return d
}
