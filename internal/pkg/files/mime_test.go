package files_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/files"
)

func Test_NormalizeMIME(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want string
	}{
		"plain":            {"image/png", "image/png"},
		"uppercase":        {"Image/PNG", "image/png"},
		"with parameters":  {"text/plain; charset=utf-8", "text/plain"},
		"surrounded":       {"  image/jpeg  ", "image/jpeg"},
		"empty":            {"", "application/octet-stream"},
		"garbage":          {"not a media type", "application/octet-stream"},
		"missing subtype":  {"image/", "application/octet-stream"},
		"parameter only":   {"; charset=utf-8", "application/octet-stream"},
		"vendor with plus": {"application/vnd.api+json", "application/vnd.api+json"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, files.NormalizeMIME(tc.in))
		})
	}
}

func Test_IsInlineSafe(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want bool
	}{
		"png":          {"image/png", true},
		"jpeg":         {"image/jpeg", true},
		"webp":         {"image/webp", true},
		"with charset": {"image/png; charset=binary", true},
		// SVG is an image that can script, which is exactly why it is
		// never served inline.
		"svg":      {"image/svg+xml", false},
		"html":     {"text/html", false},
		"pdf":      {"application/pdf", false},
		"unknown":  {"application/octet-stream", false},
		"nonsense": {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, files.IsInlineSafe(tc.in))
		})
	}
}
