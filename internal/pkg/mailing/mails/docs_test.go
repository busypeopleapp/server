package mails_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	mailsMocks "busypeople.tech/server/testhelpers/mocks/internals/mailing/mails"
)

// Test_Help checks that each mail links to the page of the documentation
// about it, in the language of its reader (the test user's is French).
func Test_Help(t *testing.T) {
	ctx := t.Context()
	user, ws := testhelpers.GetTestUser(t), testhelpers.GetTestWorkspace(t)
	fr, in := user.Locale(), types.NullIDV7{}
	expires := time.Now().Add(time.Hour)

	auth := mailsMocks.NewAuth(t)
	auth.EXPECT().GetOneTimeToken(mock.Anything, mock.Anything, mock.Anything).Return("tok", expires, nil)
	auth.EXPECT().GetValidOneTimeToken(mock.Anything, mock.Anything, mock.Anything).Return("tok", expires, nil)
	project := mailsMocks.NewProject(t)
	project.EXPECT().ID().Return(ws.ID()).Maybe()
	project.EXPECT().Name().Return("Apollo")

	check := func(page string) func(*mailing.Message, error) {
		return func(msg *mailing.Message, err error) {
			t.Helper()
			require.NoError(t, err)
			require.NotNil(t, msg.Data.Help, msg.Template)
			assert.Equal(t, "https://docs.busypeople.app/"+page+"/", msg.Data.Help.Link, msg.Template)
			assert.NotEmpty(t, msg.Data.Help.Text, msg.Template)
		}
	}

	check(
		"fr/start/activate-your-account",
	)(
		mails.WorkspaceInvitation(ctx, auth, user, ws, mails.Invitation{Zone: time.UTC}),
	)
	check("fr/start/get-set-up")(mails.AccountActivated(ctx, user, in))
	check("fr/start/what-is-busypeople")(mails.NewUserConfirm(ctx, fr, auth, user, in))
	check("fr/start/recover-your-password")(mails.AccountRecover(ctx, auth, user, in, nil))

	check("fr/account/protect-your-account")(mails.AccountRecovered(ctx, user, in, true))
	check("fr/account/protect-your-account")(mails.PasswordAdded(ctx, user, in))
	check("fr/account/protect-your-account")(mails.MFAFactorAdded(ctx, user, in, "Phone"))
	check("fr/account/protect-your-account")(mails.MFAFactorRemoved(ctx, user, in, "Phone"))
	check("fr/account/protect-your-account")(mails.MFARecoveryCodes(ctx, user, in))
	check("fr/account/protect-your-account")(mails.MFAReset(ctx, user))
	check("fr/account/protect-your-account")(mails.SignInMethodLinked(ctx, user, in, "Google"))
	check("fr/account/protect-your-account")(mails.SignInMethodUnlinked(ctx, user, in, "Google"))
	check("fr/fix/cannot-sign-in")(mails.SessionsEndedByAdmin(ctx, user, in))

	check("fr/start/workspaces")(mails.WorkspaceAdded(ctx, user, ws, nil))
	check("fr/workspace/look-after-a-workspace")(mails.WorkspaceAdminGranted(ctx, user, ws))
	check("fr/start/workspaces")(mails.WorkspaceAdminRevoked(ctx, user, ws))
	check("fr/fix/something-is-missing")(mails.WorkspaceRemoved(ctx, user, ws))
	check("fr/workspace/settings")(mails.WorkspaceSettingsCut(ctx, user, ws, nil))
	check("fr/account/your-data")(mails.WorkspaceExportReady(ctx, user, mails.WorkspaceExportParams{}))
	check("fr/account/your-data")(mails.WorkspaceExportFailed(ctx, user, mails.WorkspaceExportParams{}))
	check("fr/instance/look-after-an-instance")(mails.InstanceAdminGranted(ctx, user))
	check("fr/start/workspaces")(mails.InstanceAdminRevoked(ctx, user))

	check("fr/projects/create-a-project")(mails.ProjectAdded(ctx, user, project, ws))
	check("fr/projects/create-a-project")(mails.ProjectAdminGranted(ctx, user, project, ws))
	check("fr/projects/create-a-project")(mails.ProjectAdminRevoked(ctx, user, project, ws))
	check("fr/fix/something-is-missing")(mails.ProjectRemoved(ctx, user, project, ws))

	check("fr/overview/choose-how-you-are-told")(mails.NotificationsDigest(ctx, user, ws, nil, 2, true))
	check("fr/chats/notifications")(mails.ChatDigest(ctx, user, ws, nil, 2, true))

	event := mails.CalendarMailEvent{Title: "Review"}
	check("fr/calendar/answer-an-invitation")(mails.CalendarEvent(ctx, user, ws, mails.CalendarInvited, event))

	// Those without an account get the language of who invites them.
	for language, l := range map[string]i18n.Locale{"fr": fr, "en": i18n.DefaultLocale} {
		check(language + "/calendar/answer-an-invitation")(
			mails.CalendarExternalEvent(l, ws, mails.CalendarInvited, "ann@example.com", "tok", "", event))
		check(language+"/calls/invite-someone-external")(mails.GuestCallInvitation(l, ws, mails.GuestCall{}), nil)
		check(language+"/calls/invite-someone-external")(
			mails.GuestEventCallInvitation(l, ws, mails.GuestEventCall{}), nil)
		check(language+"/calls/invite-someone-external")(mails.GuestCode(l, ws, mails.GuestCodeData{Call: true}), nil)
		check(language+"/documents/invite-someone-external")(mails.GuestCode(l, ws, mails.GuestCodeData{}), nil)
		check(language+"/documents/invite-someone-external")(
			mails.GuestPageInvitation(l, ws, mails.GuestPage{Zone: time.UTC}), nil)
	}
}
