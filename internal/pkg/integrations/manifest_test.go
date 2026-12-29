package integrations_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
)

// manifestJSON is a valid manifest, changed by edit.
func manifestJSON(t *testing.T, edit func(m map[string]any)) []byte {
	t.Helper()
	m := map[string]any{
		"name":         "  Notes bot  ",
		"description":  map[string]any{"en_US": " Takes notes ", "fr_FR": "Prend des notes"},
		"homepage_url": "https://bot.example",
		"terms_url":    "https://bot.example/terms",
		"privacy_url":  "https://bot.example/privacy",
		"publisher":    map[string]any{"name": "Example", "email": "bots@example.com"},
		"support":      map[string]any{"url": "https://bot.example/help"},
		"setup_url":    "https://bot.example/setup",
		"scopes":       []string{"chats:write", "tasks:read", "chats:write"},
		"events":       []string{"task.created", "bot.mentioned", "task.created"},
	}
	if edit != nil {
		edit(m)
	}
	b, err := json.Marshal(m)
	require.NoError(t, err)
	return b
}

func Test_ParseManifest(t *testing.T) {
	t.Run("a valid manifest, normalized", func(t *testing.T) {
		m, err := integrations.ParseManifest(manifestJSON(t, func(m map[string]any) {
			m["unknown"] = "ignored"
			m["webhook_url"] = "https://bot.example/hook"
			m["logo_url"] = " https://bot.example/logo.png "
		}))
		require.NoError(t, err)
		assert.Equal(t, "Notes bot", m.Name)
		assert.Equal(t, integrations.LocalizedText{"en_US": "Takes notes", "fr_FR": "Prend des notes"}, m.Description)
		assert.Equal(t, "https://bot.example/logo.png", m.LogoURL)
		assert.Equal(t, []integrations.Scope{integrations.ScopeTasksRead, integrations.ScopeChatsWrite}, m.Scopes,
			"in the order of Scopes, without duplicates")
		assert.Equal(t, []integrations.Event{integrations.EventBotMentioned, integrations.EventTaskCreated}, m.Events,
			"sorted, without duplicates")
	})

	t.Run("the direct chats of its bot", func(t *testing.T) {
		parse := func(v any) (integrations.Manifest, error) {
			return integrations.ParseManifest(manifestJSON(t, func(m map[string]any) { m["direct_chats"] = v }))
		}
		m, err := parse("read_only")
		require.NoError(t, err)
		assert.Equal(t, integrations.DirectChatsReadOnly, m.DirectChats)
		assert.True(t, integrations.Integration{Manifest: m}.OnlySends())

		without, err := integrations.ParseManifest(manifestJSON(t, nil))
		require.NoError(t, err)
		assert.False(t, integrations.Integration{Manifest: without}.OnlySends())
		assert.NotEqual(t, without.Digest(), m.Digest())
		m, err = parse("open")
		require.NoError(t, err)
		assert.Equal(t, without.Digest(), m.Digest(), "open is as absent")

		_, err = parse("closed")
		var me *integrations.ManifestError
		require.ErrorAs(t, err, &me)
		require.Len(t, me.Problems, 1)
		assert.Contains(t, me.Problems[0], "direct_chats")
	})

	t.Run("every optional field, normalized", func(t *testing.T) {
		m, err := integrations.ParseManifest(manifestJSON(t, func(m map[string]any) {
			m["summary"] = map[string]any{"en_US": " Notes ", "de_DE": "Notizen", "fr_FR": " "}
			m["documentation_url"] = "https://bot.example/docs"
			m["changelog_url"] = "https://bot.example/changes"
			m["license"] = " MIT OR Apache-2.0 "
			m["source_url"] = "https://git.example/bot"
			m["publisher"] = map[string]any{
				"name":  " Example ",
				"email": "bots@example.com",
				"url":   "https://example.com",
			}
			m["support"] = map[string]any{"url": "https://bot.example/help", "email": "help@example.com"}
			m["categories"] = []string{"automation", "communication", "automation"}
			m["screenshots"] = []any{
				map[string]any{"url": "https://bot.example/1.png", "caption": map[string]any{"en_US": " Notes "}},
				map[string]any{"url": "https://bot.example/2.png"},
			}
			m["pricing"] = "freemium"
			m["data_location"] = []string{" us", "FR", "US"}
		}))
		require.NoError(t, err)
		assert.Equal(t, integrations.LocalizedText{"en_US": "Notes"}, m.Summary,
			"trimmed, without unknown locales nor empty texts")
		assert.Equal(t, "MIT OR Apache-2.0", m.License)
		assert.Equal(t, "Example", m.Publisher.Name)
		assert.Equal(t, []integrations.Category{integrations.CategoryCommunication, integrations.CategoryAutomation},
			m.Categories, "in the order of Categories, without duplicates")
		assert.Equal(t, []integrations.Screenshot{
			{URL: "https://bot.example/1.png", Caption: integrations.LocalizedText{"en_US": "Notes"}},
			{URL: "https://bot.example/2.png"},
		}, m.Screenshots)
		assert.Equal(t, integrations.PricingFreemium, m.Pricing)
		assert.Equal(t, []string{"FR", "US"}, m.DataLocations, "uppercased, sorted, without duplicates")
	})

	t.Run("a license without a source URL but proprietary", func(t *testing.T) {
		_, err := integrations.ParseManifest(manifestJSON(t, func(m map[string]any) { m["license"] = nil }))
		require.NoError(t, err, "null is proprietary")
	})

	t.Run("names and descriptions at their bounds", func(t *testing.T) {
		_, err := integrations.ParseManifest(manifestJSON(t, func(m map[string]any) {
			m["name"] = strings.Repeat("é", integrations.MaxNameLength)
			m["description"] = map[string]any{"en_US": strings.Repeat("é", integrations.MaxDescriptionLength)}
			m["summary"] = map[string]any{"en_US": strings.Repeat("é", integrations.MaxSummaryLength)}
		}))
		require.NoError(t, err, "counted in characters, not bytes")
	})

	t.Run("integration events need no scope", func(t *testing.T) {
		_, err := integrations.ParseManifest(manifestJSON(t, func(m map[string]any) {
			m["scopes"] = []string{"files:write"}
			m["events"] = []string{"installation.deleted", "installation.updated", "file.created", "bot.mentioned"}
		}))
		require.NoError(t, err)
	})

	for name, tc := range map[string]struct {
		edit    func(m map[string]any)
		problem string
	}{
		"no name":         {func(m map[string]any) { m["name"] = "   " }, "name: required"},
		"a name too long": {func(m map[string]any) { m["name"] = strings.Repeat("a", 65) }, "name: at most 64 characters"},
		"a description long": {
			func(m map[string]any) {
				m["description"] = map[string]any{"en_US": "a", "fr_FR": strings.Repeat("a", 501)}
			},
			"description.fr_FR: at most 500 characters",
		},
		"no description":         {func(m map[string]any) { delete(m, "description") }, "description: required"},
		"a blank description":    {func(m map[string]any) { m["description"] = map[string]any{"en_US": " "} }, "description: required"},
		"no English description": {func(m map[string]any) { m["description"] = map[string]any{"fr_FR": "Notes"} }, "description: en_US required"},
		"a malformed locale": {
			func(m map[string]any) { m["description"] = map[string]any{"en_US": "Notes", "french": "Notes"} },
			`description: "french" is not a locale (such as en_US)`,
		},
		"a summary without English": {func(m map[string]any) { m["summary"] = map[string]any{"fr_FR": "Notes"} }, "summary: en_US required"},
		"a summary too long": {
			func(m map[string]any) { m["summary"] = map[string]any{"en_US": strings.Repeat("a", 121)} },
			"summary.en_US: at most 120 characters",
		},
		"no homepage":  {func(m map[string]any) { delete(m, "homepage_url") }, "homepage_url: required"},
		"no terms":     {func(m map[string]any) { delete(m, "terms_url") }, "terms_url: required"},
		"no privacy":   {func(m map[string]any) { delete(m, "privacy_url") }, "privacy_url: required"},
		"no publisher": {func(m map[string]any) { delete(m, "publisher") }, "publisher.name: required"},
		"no publisher email": {
			func(m map[string]any) { m["publisher"] = map[string]any{"name": "Example"} },
			"publisher.email: required",
		},
		"a publisher email with a name": {
			func(m map[string]any) {
				m["publisher"] = map[string]any{"name": "Example", "email": "Ex <bots@example.com>"}
			},
			"publisher.email: not an email address",
		},
		"a publisher name too long": {
			func(m map[string]any) {
				m["publisher"] = map[string]any{"name": strings.Repeat("a", 65), "email": "a@example.com"}
			},
			"publisher.name: at most 64 characters",
		},
		"no support":               {func(m map[string]any) { delete(m, "support") }, "support: a url or an email required"},
		"a bad support email":      {func(m map[string]any) { m["support"] = map[string]any{"email": "nope"} }, "support.email: not an email address"},
		"an http support URL":      {func(m map[string]any) { m["support"] = map[string]any{"url": "http://bot.example"} }, "support.url: must be an https URL"},
		"an unknown license":       {func(m map[string]any) { m["license"] = "Foo"; m["source_url"] = "https://git.example" }, "license: not an SPDX license expression"},
		"a license without source": {func(m map[string]any) { m["license"] = "MIT" }, "source_url: required with a license"},
		"too many categories": {
			func(m map[string]any) {
				m["categories"] = []string{"communication", "productivity", "automation", "analytics"}
			},
			"categories: at most 3",
		},
		"an unknown category": {func(m map[string]any) { m["categories"] = []string{"games"} }, `categories: unknown category "games"`},
		"a screenshot without URL": {
			func(m map[string]any) {
				m["screenshots"] = []any{map[string]any{"caption": map[string]any{"en_US": "x"}}}
			},
			"screenshots[0].url: required",
		},
		"too many screenshots": {
			func(m map[string]any) {
				shot := map[string]any{"url": "https://bot.example/1.png"}
				m["screenshots"] = []any{shot, shot, shot, shot, shot, shot}
			},
			"screenshots: at most 5",
		},
		"an unknown pricing":   {func(m map[string]any) { m["pricing"] = "cheap" }, `pricing: unknown pricing "cheap"`},
		"an unknown country":   {func(m map[string]any) { m["data_location"] = []string{"XX"} }, `data_location: "XX" is not an ISO 3166-1 alpha-2 country code`},
		"a numeric country":    {func(m map[string]any) { m["data_location"] = []string{"250"} }, `data_location: "250" is not an ISO 3166-1 alpha-2 country code`},
		"a continent":          {func(m map[string]any) { m["data_location"] = []string{"EU"} }, `data_location: "EU" is not an ISO 3166-1 alpha-2 country code`},
		"no setup URL":         {func(m map[string]any) { delete(m, "setup_url") }, "setup_url: required"},
		"an http settings URL": {func(m map[string]any) { m["settings_url"] = "http://bot.example/settings" }, "settings_url: must be an https URL"},
		"an http setup URL":    {func(m map[string]any) { m["setup_url"] = "http://bot.example/setup" }, "setup_url: must be an https URL"},
		"a relative URL":       {func(m map[string]any) { m["homepage_url"] = "/home" }, "homepage_url: must be an https URL"},
		"a URL with credentials": {
			func(m map[string]any) { m["webhook_url"] = "https://user:pass@bot.example/hook" },
			"webhook_url: must not hold credentials",
		},
		"a URL with a fragment": {
			func(m map[string]any) { m["logo_url"] = "https://bot.example/logo.png#x" },
			"logo_url: must not have a fragment",
		},
		"a URL too long": {
			func(m map[string]any) { m["homepage_url"] = "https://bot.example/" + strings.Repeat("a", 2048) },
			"homepage_url: at most 2048 characters",
		},
		"not a URL":     {func(m map[string]any) { m["homepage_url"] = "https://bot.example/%zz" }, "homepage_url: not a URL"},
		"no scope":      {func(m map[string]any) { m["scopes"] = []string{} }, "scopes: at least one"},
		"no scopes key": {func(m map[string]any) { delete(m, "scopes"); delete(m, "events") }, "scopes: at least one"},
		"an unknown scope": {
			func(m map[string]any) { m["scopes"] = []string{"tasks:read", "admin:write"} },
			`scopes: unknown scope "admin:write"`,
		},
		"an unknown event": {
			func(m map[string]any) { m["events"] = []string{"task.exploded"} },
			`events: unknown event "task.exploded"`,
		},
		"an event its scopes do not allow": {
			func(m map[string]any) { m["events"] = []string{"page.created"} },
			`events: "page.created" needs the read scope of its area`,
		},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			_, err := integrations.ParseManifest(manifestJSON(t, tc.edit))
			require.ErrorIs(t, err, integrations.ErrInvalidManifest)
			var me *integrations.ManifestError
			require.ErrorAs(t, err, &me)
			assert.Contains(t, me.Problems, tc.problem)
			assert.Contains(t, err.Error(), tc.problem)
		})
	}

	t.Run("lists every problem", func(t *testing.T) {
		_, err := integrations.ParseManifest([]byte(`{"name": "", "scopes": []}`))
		var me *integrations.ManifestError
		require.ErrorAs(t, err, &me)
		assert.Equal(t, []string{
			"name: required",
			"description: required",
			"homepage_url: required",
			"terms_url: required",
			"privacy_url: required",
			"setup_url: required",
			"publisher.name: required",
			"publisher.email: required",
			"support: a url or an email required",
			"scopes: at least one",
		}, me.Problems)
	})

	for name, b := range map[string][]byte{
		"not JSON":     []byte("nope"),
		"a JSON array": []byte(`[]`),
		"too large":    []byte(`{"name": "` + strings.Repeat("a", integrations.MaxManifestSize) + `"}`),
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			_, err := integrations.ParseManifest(b)
			var me *integrations.ManifestError
			require.ErrorAs(t, err, &me)
			require.Len(t, me.Problems, 1)
		})
	}
}

func Test_Manifest_Digest(t *testing.T) {
	a, err := integrations.ParseManifest(manifestJSON(t, nil))
	require.NoError(t, err)
	b, err := integrations.ParseManifest(manifestJSON(t, func(m map[string]any) {
		m["name"] = "Notes bot"
		m["scopes"] = []string{"tasks:read", "chats:write"}
		m["events"] = []string{"bot.mentioned", "task.created"}
		m["unknown"] = 1
	}))
	require.NoError(t, err)
	assert.Len(t, a.Digest(), 64)
	assert.Equal(t, a.Digest(), b.Digest(), "the same content once normalized")

	c, err := integrations.ParseManifest(
		manifestJSON(t, func(m map[string]any) { m["description"] = map[string]any{"en_US": "Other"} }),
	)
	require.NoError(t, err)
	assert.NotEqual(t, a.Digest(), c.Digest())

	again, err := integrations.ParseManifest(a.JSON())
	require.NoError(t, err)
	assert.Equal(t, a.Digest(), again.Digest(), "stable through its stored JSON")

	// Computed before settings_url existed: a server's upgrade changes no
	// digest, so no admin has anything to approve again.
	assert.Equal(t, "9892dad91ee49d4b3c16f1840e759230c7f95913286d884a67097a49c2f44b62", testManifest().Digest())
	withSettings := testManifest()
	withSettings.SettingsURL = "https://bot.example/settings"
	assert.NotEqual(t, testManifest().Digest(), withSettings.Digest())
}

func Test_LocalizedText_Resolve(t *testing.T) {
	text := integrations.LocalizedText{"en_US": "Notes", "fr_FR": "Notes en français"}
	assert.Equal(t, "Notes en français", text.Resolve(repository.LocaleFrFR))
	assert.Equal(t, "Notes", text.Resolve(repository.Locale("de_DE")), "else in English")
	assert.Empty(t, integrations.LocalizedText(nil).Resolve(repository.LocaleFrFR))
}

func Test_Manifest_BaseHandle(t *testing.T) {
	for name, tc := range map[string]struct{ name, want string }{
		"a plain name":    {"Notes Bot", "notes-bot"},
		"accents":         {"Élève", "eleve"},
		"no usable char":  {"!!!", "bot"},
		"a name too long": {strings.Repeat("abc ", 20), ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := integrations.Manifest{Name: tc.name}.BaseHandle()
			assert.LessOrEqual(t, len(h), integrations.MaxHandleLength)
			assert.False(t, strings.HasSuffix(h, "-"))
			assert.NotEmpty(t, h)
			if tc.want != "" {
				assert.Equal(t, tc.want, h)
			}
		})
	}
}
