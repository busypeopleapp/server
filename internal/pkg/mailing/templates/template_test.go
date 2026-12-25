package templates_test

import (
	"bytes"
	ht "html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
	tt "text/template"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/templates"
)

func Test_Stress(t *testing.T) {
	assert.Equal(t, templates.Stressed{Before: "Ada mentioned you in ", Subject: "Specs", After: "!"},
		templates.Stress("Ada mentioned you in Specs!", "Specs"))
	assert.Equal(t, templates.Stressed{Before: "Reminder"}, templates.Stress("Reminder", "Specs"))
	assert.Equal(t, templates.Stressed{Before: "Reminder"}, templates.Stress("Reminder", ""))
	assert.Equal(t, templates.Stressed{Before: "Testeuse Blah commented in ", Subject: "Test"},
		templates.Stress("Testeuse Blah commented in Test", "Test"), "a whole word, not inside a name")
	assert.Equal(t, templates.Stressed{Before: "Testeuse Blah"}, templates.Stress("Testeuse Blah", "Test"))
	assert.Equal(t, templates.Stressed{Before: "Ada mentioned you in \"", Subject: "Été", After: "\""},
		templates.Stress("Ada mentioned you in \"Été\"", "Été"))
}

func Test_Templates(t *testing.T) {
	digest := mailing.MessageData{
		Lang:        "fr",
		PreviewText: "Ada mentioned you in Specs",
		Workspace:   &mailing.MessageWorkspace{Name: "Northwind Studio", Initial: "N"},
		Title:       "5 unread notifications",
		Items: []mailing.MessageItem{
			{Kind: mailing.ItemMention, Text: "Ada mentioned you in Specs", Subject: "Specs", Place: "Documents",
				At: "09:41"},
			{Kind: mailing.ItemTask, Text: "Léa assigned you <Roadmap>", Subject: "<Roadmap>", Key: "APO-142",
				At: "08:00"},
			{Kind: mailing.ItemMessage, Text: "Tom", Subject: "Tom", Place: "#general", Excerpt: "Can we ship?",
				At: "01/12/2026"},
		},
		More:       "+2 more notifications",
		Action:     &mailing.MessageDataLink{Text: "Open my notifications", Link: "https://x.test/notifications"},
		ButtonHelp: "Button not working?",
		FooterNote: "Daily at 08:00",
		LegalText:  "BusyPeople - Paris",
		ContactPreferences: mailing.MessageDataLink{
			Text: "Manage my notification emails", Link: "https://x.test/preferences#emails",
		},
	}
	invitation := mailing.MessageData{
		Layout:      mailing.LayoutPass,
		Lang:        "en",
		PreviewText: "You have been invited to join a BusyPeople workspace",
		Workspace:   &mailing.MessageWorkspace{Name: "Northwind Studio", Initial: "N"},
		Label:       "Invitation",
		Title:       "Welcome aboard, Camille",
		Lead:        "Léa Martin invited you. Set a password and you are in.",
		Facts: []mailing.MessageFact{
			{Label: "From", Value: "Léa Martin"},
			{Label: "Valid until", Value: "04/12/2026 09:30", Mono: true},
		},
		Action:     &mailing.MessageDataLink{Text: "Set my password", Link: "https://northwind.x.test/activate/tok"},
		Notes:      []string{"If you do not expect this invitation, please ignore this email."},
		ButtonHelp: "Button not working?",
		LegalText:  "BusyPeople - Paris",
	}

	digest.Help = &mailing.MessageDataLink{Text: "How it works", Link: "https://docs.x.test/en/page/"}
	invitation.Help = digest.Help

	t.Run("ledger: rows with their subject stressed, escaped, the logo inline", func(t *testing.T) {
		out := renderHTML(t, digest)
		assert.Contains(t, out, `lang="fr"`)
		assert.Contains(t, out, `src="cid:busypeople-logo.png"`)
		assert.Contains(t, out, "Northwind Studio")
		assert.Contains(t, out, `Ada mentioned you in <strong style="font-weight:600;">Specs</strong>`)
		assert.Contains(t, out, "&lt;Roadmap&gt;")
		assert.NotContains(t, out, "<Roadmap>")
		assert.Contains(t, out, "APO-142")
		assert.Contains(t, out, "#general · “Can we ship?”")
		assert.Contains(t, out, "2 more notifications")
		assert.NotContains(t, out, "ZgotmplZ")
		assert.Contains(t, out, `href="https://x.test/notifications"`)
		assert.Contains(t, out, "#0872b9", "the mention's marker")
	})

	t.Run("pass: the workspace's initial, the facts, the action", func(t *testing.T) {
		out := renderHTML(t, invitation)
		assert.Contains(t, out, ">N</td>")
		assert.Contains(t, out, "Invitation")
		assert.Contains(t, out, "Welcome aboard, Camille")
		assert.Contains(t, out, "Valid until")
		assert.Contains(t, out, "border-radius:999px")
		assert.Contains(t, out, `href="https://northwind.x.test/activate/tok"`)
	})

	t.Run("text: the same content", func(t *testing.T) {
		out := renderText(t, digest)
		assert.Contains(t, out, "Northwind Studio · BusyPeople")
		assert.Contains(t, out, "5 unread notifications")
		assert.Contains(t, out, "- 09:41  Ada mentioned you in Specs (Documents)")
		assert.Contains(t, out, "- 08:00  Léa assigned you <Roadmap> [APO-142]")
		assert.Contains(t, out, `  "Can we ship?"`)
		assert.Contains(t, out, "Open my notifications: https://x.test/notifications")
		assert.Contains(t, renderText(t, invitation), "From: Léa Martin")
	})

	outside := mailing.MessageData{
		Lang:        "en",
		PreviewText: "Ada Lovelace invites you to Roadmap review",
		Workspace:   &mailing.MessageWorkspace{Name: "Northwind Studio", Initial: "N"},
		Title:       "Ada Lovelace invites you to Roadmap review",
		Facts: []mailing.MessageFact{
			{Label: "When", Value: "18/12/2026 14:00 - 15:00 (Europe/Paris)", Mono: true},
			{Label: "Where", Value: "Room 4"},
		},
		Choices: []mailing.MessageDataLink{
			{Text: "Yes", Link: "https://northwind.x.test/guest/event?locale=en_US#t=tok&a=yes"},
			{Text: "Maybe", Link: "https://northwind.x.test/guest/event?locale=en_US#t=tok&a=maybe"},
			{Text: "No", Link: "https://northwind.x.test/guest/event?locale=en_US#t=tok&a=no"},
		},
		LegalText: "BusyPeople - Paris",
	}

	t.Run("to an address: the answers, no preferences", func(t *testing.T) {
		out := renderHTML(t, outside)
		assert.Contains(t, out, `href="https://northwind.x.test/guest/event?locale=en_US#t=tok&amp;a=maybe"`)
		assert.NotContains(t, out, `href=""`)
		assert.NotContains(t, out, "ZgotmplZ")

		text := renderText(t, outside)
		assert.Contains(t, text, "Yes: https://northwind.x.test/guest/event?locale=en_US#t=tok&a=yes\n")
		assert.Contains(t, text, "No: https://northwind.x.test/guest/event?locale=en_US#t=tok&a=no\n")
		assert.True(t, strings.HasSuffix(strings.TrimSpace(text), "BusyPeople - Paris"), "no preferences line")
	})

	t.Run("footer: with or without the legal text and the preferences", func(t *testing.T) {
		preferences := mailing.MessageDataLink{Text: "My emails", Link: "https://x.test/prefs"}
		for name, c := range map[string]struct {
			legal       string
			preferences mailing.MessageDataLink
			html, text  string
		}{
			"both": {legal: "ACME", preferences: preferences,
				html: "ACME · <a", text: "\n--\nACME\nMy emails: https://x.test/prefs"},
			"legal text only":  {legal: "ACME", html: ">ACME</div>", text: "\n--\nACME"},
			"preferences only": {preferences: preferences, text: "\n--\nMy emails: https://x.test/prefs"},
			"none":             {},
		} {
			for _, layout := range []mailing.MessageLayout{"", mailing.LayoutPass} {
				data := mailing.MessageData{
					Layout:             layout,
					Workspace:          &mailing.MessageWorkspace{Name: "Northwind", Initial: "N"},
					Title:              "Hello",
					LegalText:          c.legal,
					ContactPreferences: c.preferences,
				}
				html, text := renderHTML(t, data), strings.TrimRight(renderText(t, data), "\n")
				assert.Contains(t, html, c.html, name)
				assert.Equal(t, c.preferences.Link != "", strings.Contains(html, "https://x.test/prefs"), name)
				assert.Equal(t, name == "both", strings.Contains(html, "· <a"), name)
				if c.text == "" {
					assert.NotContains(t, text, "--", name)
				} else {
					assert.True(t, strings.HasSuffix(text, c.text), "%s: %q", name, text)
				}
			}
		}
	})

	t.Run("help: the page of the documentation, in both layouts", func(t *testing.T) {
		for _, data := range []mailing.MessageData{digest, invitation} {
			assert.Contains(t, renderHTML(t, data), `href="https://docs.x.test/en/page/"`)
			assert.Contains(t, renderText(t, data), "\nHow it works: https://docs.x.test/en/page/\n")
		}
		assert.NotContains(t, renderHTML(t, outside), "docs.x.test", "a mail queued without one")
	})

	if dir := os.Getenv("BP_MAIL_PREVIEW_DIR"); dir != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "ledger.html"), []byte(renderHTML(t, digest)), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "pass.html"), []byte(renderHTML(t, invitation)), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "ledger.txt"), []byte(renderText(t, digest)), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "outside.html"), []byte(renderHTML(t, outside)), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "outside.txt"), []byte(renderText(t, outside)), 0o600))
	}
}

func renderHTML(t *testing.T, data mailing.MessageData) string {
	t.Helper()
	tpl, err := ht.New("html.tpl").Funcs(templates.Funcs()).ParseFS(templates.FS, "html.tpl")
	require.NoError(t, err)
	var b bytes.Buffer
	require.NoError(t, tpl.Execute(&b, data))
	return b.String()
}

func renderText(t *testing.T, data mailing.MessageData) string {
	t.Helper()
	tpl, err := tt.New("text.tpl").Funcs(templates.Funcs()).ParseFS(templates.FS, "text.tpl")
	require.NoError(t, err)
	var b bytes.Buffer
	require.NoError(t, tpl.Execute(&b, data))
	return b.String()
}
