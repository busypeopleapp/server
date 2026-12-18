package i18n_test

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
)

func TestGet_FormatArgs(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	got := loc.Get("hello %s, you have %d items", "world", 5)
	assert.Equal(t, "hello world, you have 5 items", got)
}

func TestGet_MissingTranslation(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	got := loc.Get("this message does not exist in any PO file")
	assert.Equal(t, "this message does not exist in any PO file", got, "should fall back to msgid")
}

func TestGetN_MissingTranslation(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	got := loc.GetN("one item missing", "many items missing", 5)
	assert.Equal(t, "many items missing", got, "the locale's plural rule: the plural for 5")

	got = loc.GetN("one item missing", "many items missing", 1)
	assert.Equal(t, "one item missing", got, "the locale's plural rule: the singular for 1")

	got = loc.GetN("one item missing", "many items missing", 0)
	assert.Equal(t, "many items missing", got, "the locale's plural rule: English counts 0 in the plural")
}

func TestErrorf(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.Errorf("something went wrong: %s", "details")
	require.Error(t, e)
	assert.Equal(t, "something went wrong: details", e.Error())
}

func TestErrorfN(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.ErrorfN("one error", "many errors", 3)
	require.Error(t, e)
	assert.Equal(t, "many errors", e.Error(), "should fall back to msgid_plural when n>0")

	e = loc.ErrorfN("one error", "many errors", 1)
	require.Error(t, e)
	assert.Equal(t, "one error", e.Error(), "the locale's plural rule: the singular for 1")
}

func TestGeneralError(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.GeneralError()
	require.Error(t, e)
	assert.NotEmpty(t, e.Error())
}

func TestErrorfD(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.ErrorfD("nonexistent domain", "domain error: %s", "oops")
	require.Error(t, e)
	assert.Equal(t, "domain error: oops", e.Error())
}

func TestErrorfC(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.ErrorfC("some context", "context error")
	require.Error(t, e)
	assert.Equal(t, "context error", e.Error())
}

func TestErrorfCN(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.ErrorfCN("ctx", "one contextual error", "many contextual errors", 5)
	require.Error(t, e)
	assert.Equal(t, "many contextual errors", e.Error())
}

func TestErrorfDC(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.ErrorfDC("domain", "ctx", "dc error")
	require.Error(t, e)
	assert.Equal(t, "dc error", e.Error())
}

func TestErrorfDN(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.ErrorfDN("domain", "one dn error", "many dn errors", 2)
	require.Error(t, e)
	assert.Equal(t, "many dn errors", e.Error())
}

func TestErrorfDCN(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	e := loc.ErrorfDCN("domain", "ctx", "one dcn error", "many dcn errors", 2)
	require.Error(t, e)
	assert.Equal(t, "many dcn errors", e.Error())
}

func TestErrorf_WrapsError(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	cause := io.EOF
	e := loc.Errorf("read failed: %w", cause)
	require.Error(t, e)
	assert.Equal(t, "read failed: EOF", e.Error())
	require.ErrorIs(t, e, io.EOF, "should unwrap to the original error")
}

func TestGetD_QuotedPlaceholder(t *testing.T) {
	// Catalog strings with quotes must read back as written in the code:
	// escaped twice, they would never match and stay in English.
	loc, err := i18n.Get(repository.LocaleFrFR)
	require.NoError(t, err)
	require.NoError(t, loc.Load(t.Context(), nil))

	got := loc.GetD("mails", `You are no longer an administrator of "%s"`, "Test")
	assert.Equal(t, `Vous n’êtes plus administrateur de "Test"`, got)
}
