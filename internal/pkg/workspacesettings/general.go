package workspacesettings

import (
	"context"
	"strings"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// GeneralCategory is the category of the general settings of a workspace.
// Other packages register settings in it too (e.g. its time zone).
const GeneralCategory = "workspace"

// DefaultLocale is the locale of the accounts created when inviting people
// to the workspace, unless the inviting admin picks another.
const DefaultLocale Key = GeneralCategory + ".default_locale"

// UseCivility lets members have a civility (title) in the workspace.
// Turned off, none can be set; the ones set stay, for when it is turned
// back on.
const UseCivility Key = GeneralCategory + ".civility"

// UseNicknames lets members have a nickname in the workspace. Turned off,
// none can be set; the ones set stay, for when it is turned back on.
const UseNicknames Key = GeneralCategory + ".nicknames"

// UseMemberPictures lets members have a profile picture in the workspace.
// Turned off, none can be set or shown; the ones set are kept until it is
// turned back on.
const UseMemberPictures Key = GeneralCategory + ".member_pictures"

// MemberPicturesUsed tells whether members have profile pictures in a
// workspace.
func (i *Instance) MemberPicturesUsed(ctx context.Context, workspace types.IDV7) (bool, error) {
	return i.Bool(ctx, workspace, UseMemberPictures)
}

// MemberLocale is the language to write to a member of a workspace in:
// theirs (locale, empty when they have none), else the workspace's
// ([DefaultLocale]), else the server's.
func (i *Instance) MemberLocale(ctx context.Context, workspace types.IDV7, locale string) (repository.Locale, error) {
	if l := repository.Locale(locale); l.Valid() {
		return l, nil
	}
	v, err := i.String(ctx, workspace, DefaultLocale)
	if err != nil {
		return "", err
	}
	if l := repository.Locale(v); l.Valid() {
		return l, nil
	}
	return i18n.DefaultLocale.Code(), nil
}

// DisabledNameField returns the JSON name of a member name the workspace
// does not use, among those being set (a civility, a nickname; nil or
// blank sets nothing), or "" when they all are in use.
func (i *Instance) DisabledNameField(
	ctx context.Context,
	workspace types.IDV7,
	title, nickname *string,
) (string, error) {
	for _, f := range []struct {
		key   Key
		field string
		value *string
	}{
		{UseCivility, "title", title},
		{UseNicknames, "nickname", nickname},
	} {
		if f.value == nil || strings.TrimSpace(*f.value) == "" {
			continue
		}
		used, err := i.Bool(ctx, workspace, f.key)
		if err != nil {
			return "", err
		}
		if !used {
			return f.field, nil
		}
	}
	return "", nil
}

// localeChoices are the available locales, labeled with their own names.
func localeChoices() []settings.Choice {
	var res []settings.Choice
	for _, code := range repository.AllLocaleValues() {
		if loc, err := i18n.Get(code); err == nil {
			res = append(res, settings.Choice{Value: string(code), Label: loc.LocalizedName()})
		}
	}
	return res
}

func init() {
	if err := RegisterCategory(CategoryInfo{
		Key:   GeneralCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Workspace"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"General settings of the workspace",
		),
	}); err != nil {
		panic(err)
	}
	if err := Register(RegisterParams{
		Key:     DefaultLocale,
		Default: string(repository.LocaleEnUS),
		Values:  localeChoices(),
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Default language"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Language of the accounts created when inviting people to the workspace (e.g. en_US, fr_FR); the person inviting can pick another",
		),
	}, RegisterParams{
		Key:     UseCivility,
		Default: true,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Civility"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members have a civility (Mr, Ms, Dr...). Turned off, none can be set or shown; the ones set are kept until it is turned back on",
		),
	}, RegisterParams{
		Key:     UseNicknames,
		Default: true,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Nicknames"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members have a nickname. Turned off, none can be set or shown; the ones set are kept until it is turned back on",
		),
	}, RegisterParams{
		Key:     UseMemberPictures,
		Default: true,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Profile pictures"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members have a profile picture. Turned off, none can be set or shown; the ones set are kept until it is turned back on",
		),
	}); err != nil {
		panic(err)
	}
}
