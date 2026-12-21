package auth_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/auth"
)

func TestClientKind_Native(t *testing.T) {
	for _, kind := range auth.ClientKindValues() {
		switch kind {
		case auth.ClientKindWeb, auth.ClientKindUnknown:
			assert.False(t, kind.Native(), kind)
		default:
			assert.True(t, kind.Native(), kind)
		}
	}
}

func TestParseDeviceName(t *testing.T) {
	long := strings.Repeat("é", auth.MaxDeviceName+10)
	for name, tc := range map[string]struct{ header, want string }{
		"none":                       {"", ""},
		"plain":                      {"Julien's MacBook Pro", "Julien's MacBook Pro"},
		"trimmed":                    {"  Work laptop \t", "Work laptop"},
		"blank":                      {"   ", ""},
		"only control characters":    {"\x00\x07\x1b\x7f", ""},
		"control characters dropped": {"Work\x00 lap\x1btop", "Work laptop"},
		"invalid UTF-8 dropped":      {"Mac\xff\xfeBook", "MacBook"},
		"percent-encoded UTF-8":      {"Julien%E2%80%99s%20MacBook%20Pro", "Julien\u2019s MacBook Pro"},
		"raw UTF-8":                  {"Julien\u2019s MacBook Pro 💻", "Julien\u2019s MacBook Pro 💻"},
		"a percent sign kept":        {"100% Mac", "100% Mac"},
		"an encoded control dropped": {"Mac%0ABook", "MacBook"},
		"cut on a character":         {long, strings.Repeat("é", auth.MaxDeviceName)},
		"no trailing space at a cut": {strings.Repeat("a", auth.MaxDeviceName-1) + " b", strings.Repeat("a", auth.MaxDeviceName-1)},
	} {
		t.Run(name, func(t *testing.T) {
			got := auth.ParseDeviceName(tc.header)
			assert.Equal(t, tc.want, got)
			assert.True(t, utf8.ValidString(got))
			assert.LessOrEqual(t, utf8.RuneCountInString(got), auth.MaxDeviceName)
		})
	}
}

func TestCleanDeviceName_Idempotent(t *testing.T) {
	// A name read once stays as it is when cleaned again (at the insert).
	for _, name := range []string{"Julien\u2019s MacBook Pro", "100%25 Mac", strings.Repeat("é", 100)} {
		once := auth.ParseDeviceName(name)
		assert.Equal(t, once, auth.CleanDeviceName(once))
	}
}

func TestNewDevice(t *testing.T) {
	d := auth.NewDevice("desktop/1.4.2", "  Julien%E2%80%99s MacBook Pro ", "BusyPeople/1.4.2", nil)
	assert.Equal(t, auth.Client{Kind: auth.ClientKindDesktop, Version: "1.4.2"}, d.Client)
	assert.Equal(t, "Julien\u2019s MacBook Pro", d.Name)
	assert.Empty(t, auth.NewDevice("web/1.0.0", "", "Mozilla/5.0", nil).Name)
}
