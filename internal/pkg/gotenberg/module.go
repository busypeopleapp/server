// Package gotenberg converts HTML to PDF through a Gotenberg service
// (headless Chromium), an optional dependency like ffmpeg: without its
// URL (the gotenberg.url instance setting), PDF conversion is disabled.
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
	"strings"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/settings"
)

// MaxPDFSize is the largest PDF read back, in bytes.
const MaxPDFSize = 64 << 20

// margin is the page margin of PDFs, in inches.
const margin = "0.6"

// ErrDisabled is returned when no Gotenberg service is configured.
var ErrDisabled = errors.New("PDF conversion is disabled")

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
	base := i.serviceURL(ctx)
	if base == "" {
		return nil, ErrDisabled
	}
	ctx, cancel := context.WithTimeout(ctx, i.timeout(ctx))
	defer cancel()
	body, contentType, err := form(page, paper)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/forms/chromium/convert/html", body)
	if err != nil {
		return nil, fmt.Errorf("failed to build the conversion request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := i.client.Do(req)
	if err != nil {
		i.logger.Warn("PDF conversion failed", zap.Error(err))
		return nil, fmt.Errorf("failed to convert to PDF: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		i.logger.Warn("PDF conversion refused", zap.Int("status", resp.StatusCode), zap.ByteString("detail", detail))
		return nil, fmt.Errorf("failed to convert to PDF: status %d", resp.StatusCode)
	}
	pdf, err := io.ReadAll(io.LimitReader(resp.Body, MaxPDFSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read the PDF: %w", err)
	}
	if len(pdf) > MaxPDFSize {
		return nil, errors.New("the PDF is too large")
	}
	return pdf, nil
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

// form builds the multipart form of a conversion: the page as index.html,
// the paper size and margins in inches.
func form(page []byte, paper Paper) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	f, err := w.CreateFormFile("files", "index.html")
	if err != nil {
		return nil, "", fmt.Errorf("failed to build the conversion form: %w", err)
	}
	if _, err = f.Write(page); err != nil {
		return nil, "", fmt.Errorf("failed to build the conversion form: %w", err)
	}
	width, height := "8.27", "11.7"
	if paper == PaperLetter {
		width, height = "8.5", "11"
	}
	for key, value := range map[string]string{
		"paperWidth": width, "paperHeight": height, "marginTop": margin, "marginBottom": margin,
		"marginLeft": margin, "marginRight": margin, "printBackground": "true",
	} {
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
