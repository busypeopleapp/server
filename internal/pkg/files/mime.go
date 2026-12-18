package files

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/settings"
)

// ErrUnsupportedMIME is returned when a media type is refused, either by
// the instance allowlist or by the built-in deny list.
var ErrUnsupportedMIME = errors.New("unsupported media type")

// defaultMIME is what an unparseable or absent media type falls back to.
const defaultMIME = "application/octet-stream"

// deniedMIMEs are refused whatever the instance allowlist says.
//
// Everything here is a type a browser will happily execute in the origin
// of whoever opens it. Downloads already go out as attachments with
// `nosniff`, so this is the second lock rather than the first — but an
// allowlist is operator-editable and a stored HTML file is a permanent
// stored-XSS primitive, so the two guards are worth keeping independent.
var deniedMIMEs = map[string]struct{}{
	"application/ecmascript":  {},
	"application/javascript":  {},
	"application/x-httpd-php": {},
	"application/xhtml+xml":   {},
	"image/svg+xml":           {},
	"text/ecmascript":         {},
	"text/html":               {},
	"text/javascript":         {},
}

// inlineSafeMIMEs may be served with an inline Content-Disposition, so a
// browser can render them in an <img> tag. Raster images only: they have
// no scripting surface, unlike SVG.
var inlineSafeMIMEs = map[string]struct{}{
	"image/avif": {},
	"image/gif":  {},
	mimeJPEG:     {},
	mimePNG:      {},
	"image/webp": {},
}

// NormalizeMIME strips parameters and casing from a media type, so
// `Text/HTML; charset=utf-8` and `text/html` compare equal. An
// unparseable value degrades to [defaultMIME] rather than erroring: the
// deny list and allowlist then judge that, which fails closed.
func NormalizeMIME(value string) string {
	parsed, _, err := mime.ParseMediaType(strings.TrimSpace(value))
	if err != nil || parsed == "" {
		return defaultMIME
	}
	return strings.ToLower(parsed)
}

// checkMIME reports whether a normalized media type may be stored.
//
// The deny list wins over everything. Past that, an empty allowlist
// setting means "anything else goes"; a populated one is exhaustive, with
// a trailing `/*` entry allowing a whole tree.
func (i *Instance) checkMIME(ctx context.Context, value string) error {
	if _, denied := deniedMIMEs[value]; denied {
		return ErrUnsupportedMIME
	}

	raw, err := i.settings.GetString(ctx, settings.FilesCategory, settings.FilesAllowedMimeTypes)
	if err != nil {
		i.logger.Warn("failed to read allowed mime types setting", zap.Error(err))
		return err
	}

	allowed := strings.TrimSpace(raw)
	if allowed == "" {
		return nil
	}
	for entry := range strings.SplitSeq(allowed, ",") {
		if mimeMatches(strings.ToLower(strings.TrimSpace(entry)), value) {
			return nil
		}
	}
	return ErrUnsupportedMIME
}

// ContentDisposition builds the Content-Disposition header for a download.
//
// Only raster images are offered inline; everything else is forced to
// download, so a media type that turns out to be renderable cannot
// execute in the instance's origin. The filename goes out RFC 5987
// encoded, which keeps non-ASCII names intact and strips any quoting
// games out of the header.
func ContentDisposition(name, mimeType string) string {
	disposition := "attachment"
	if IsInlineSafe(mimeType) {
		disposition = "inline"
	}
	return fmt.Sprintf(
		"%s; filename*=UTF-8''%s",
		disposition,
		url.PathEscape(name),
	)
}

// IsInlineSafe reports whether a media type may be rendered inline by a
// browser instead of being forced to download. The value is normalized
// first, so a caller may pass a raw header value.
func IsInlineSafe(value string) bool {
	_, ok := inlineSafeMIMEs[NormalizeMIME(value)]
	return ok
}

// mimeMatches reports whether an allowlist entry covers a media type,
// honouring a trailing `/*` wildcard.
func mimeMatches(entry, value string) bool {
	if entry == "" {
		return false
	}
	if prefix, found := strings.CutSuffix(entry, "/*"); found {
		return strings.HasPrefix(value, prefix+"/")
	}
	return entry == value
}
