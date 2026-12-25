package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// WorkspaceSettingsCut returns the mail telling a workspace admin that a
// change of the workspace's plan turned off or lowered settings.
func WorkspaceSettingsCut(
	_ context.Context,
	user users.User,
	workspace workspaces.Workspace,
	cuts []messages.SettingCut,
) (*mailing.Message, error) {
	l := user.Locale()
	facts := make([]mailing.MessageFact, 0, len(cuts))
	for _, c := range cuts {
		facts = append(facts, mailing.MessageFact{
			Label: l.GetC(settings.SETTING_TITLE_CONTEXT, c.Title),
			// @gettext:%s are the value before and the value now
			Value: l.GetD(EMAILS_DOMAIN, "%s, now %s",
				settingValue(l, c.Kind, c.Before), settingValue(l, c.Kind, c.After)),
		})
	}
	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "The workspace's plan changed its settings"),
		Workspace:   header(workspace),
		// @gettext:%s is the workspace name
		Title: l.GetD(EMAILS_DOMAIN, `The plan of "%s" changed its settings`, workspace.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "The new plan no longer allows these settings:"),
		Facts: facts,
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the workspace settings"),
			Link: "/settings",
		},
		Notes: []string{l.GetD(EMAILS_DOMAIN,
			"Nothing was deleted: the settings come back as they were if the plan allows them again.")},
		Help: helpWorkspaceSettings(l),
	})
	return &mailing.Message{
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the workspace name
		Subject:    l.GetD(EMAILS_DOMAIN, `The plan of "%s" changed its settings`, workspace.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
		Template:   "workspace_settings_cut",
	}, nil
}

// settingValue writes a setting value for people: on or off for a bool.
func settingValue(l i18n.Locale, kind, value string) string {
	if kind != "bool" {
		return value
	}
	if value == "true" {
		return l.GetDC(EMAILS_DOMAIN, "setting value", "on")
	}
	return l.GetDC(EMAILS_DOMAIN, "setting value", "off")
}
