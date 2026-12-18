package customemoji

import (
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// MembersManage lets the members of a workspace add custom emoji and
// delete their own (off by default). Its admins always can, and delete
// anyone's.
const MembersManage workspacesettings.Key = workspacesettings.GeneralCategory + ".custom_emoji_members"

func init() {
	if err := workspacesettings.Register(workspacesettings.RegisterParams{
		Key:     MembersManage,
		Default: false,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Members add custom emoji"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members can add custom emoji and delete their own. Admins always can, and can delete any",
		),
	}); err != nil {
		panic(err)
	}
}
