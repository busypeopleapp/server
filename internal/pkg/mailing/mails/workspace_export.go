package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// ExportsPath is the page of the web app listing the user's exports, to
// download them.
const ExportsPath = "/exports"

// WorkspaceExportParams describes an export of a member's data for its
// mails.
type WorkspaceExportParams struct {
	// WorkspaceName is the workspace's name, kept with the export.
	WorkspaceName string
	// Workspace is the workspace, when the recipient is still one of its
	// members: the link then opens it. Null otherwise.
	Workspace types.NullIDV7
	// Own tells the recipient exported their own data; else an instance
	// admin exported a member's.
	Own bool
	// ExpiresAt is when the archive is deleted.
	ExpiresAt time.Time
}

// WorkspaceExportReady returns the mail telling the requester of an export
// that its archive is ready to download.
func WorkspaceExportReady(
	_ context.Context,
	user users.User,
	params WorkspaceExportParams,
) (*mailing.Message, error) {
	l := user.Locale()

	lead := l.GetD(EMAILS_DOMAIN, "The archive of your data is ready to download.")
	if !params.Own {
		lead = l.GetD(EMAILS_DOMAIN, "The archive of the member's data you asked for is ready to download.")
	}
	day := l.FormatDate(params.ExpiresAt.In(userLocation(user)), l.LongDate())
	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "Your data export is ready"),
		Workspace:   headerNamed(params.WorkspaceName),
		// @gettext:%s is the workspace name
		Title: l.GetD(EMAILS_DOMAIN, `Your export of "%s" is ready`, params.WorkspaceName),
		Lead:  lead,
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Download the archive"),
			Link: ExportsPath,
		},
		Notes: []string{
			// @gettext:%s is a date
			l.GetD(EMAILS_DOMAIN, "The archive is deleted on %s.", day),
			l.GetD(EMAILS_DOMAIN, "Keep it safe: it holds personal data."),
		},
		Help: helpYourData(l),
	})
	return &mailing.Message{
		Template:  "workspace_export_ready",
		Recipient: user.ID(),
		Workspace: params.Workspace,
		// @gettext:%s is the workspace name
		Subject:    l.GetD(EMAILS_DOMAIN, `Your export of "%s" is ready`, params.WorkspaceName),
		Data:       &data,
		Expiration: params.ExpiresAt,
	}, nil
}

// WorkspaceExportFailed returns the mail telling the requester of an
// export that it could not be built.
func WorkspaceExportFailed(
	_ context.Context,
	user users.User,
	params WorkspaceExportParams,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "Your data export failed"),
		Workspace:   headerNamed(params.WorkspaceName),
		// @gettext:%s is the workspace name
		Title: l.GetD(EMAILS_DOMAIN, `Your export of "%s" failed`, params.WorkspaceName),
		Lead:  l.GetD(EMAILS_DOMAIN, "The archive could not be built. You can ask for it again."),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "See my exports"),
			Link: ExportsPath,
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "If it fails again, please contact the instance administrator."),
		},
		Help: helpYourData(l),
	})
	return &mailing.Message{
		Template:  "workspace_export_failed",
		Recipient: user.ID(),
		Workspace: params.Workspace,
		// @gettext:%s is the workspace name
		Subject:    l.GetD(EMAILS_DOMAIN, `Your export of "%s" failed`, params.WorkspaceName),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}

// userLocation is a user's time zone, UTC without a known one.
func userLocation(user users.User) *time.Location {
	if zone := user.TimeZone(); zone != nil {
		if l, err := time.LoadLocation(*zone); err == nil {
			return l
		}
	}
	return time.UTC
}
