package workspaces

import (
	"context"
	"errors"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

// SettingsCategory is the instance settings category of the workspaces.
const SettingsCategory settings.Key = "workspaces"

// SettingsPurgeDays is how many days a deleted workspace is kept, and can
// be restored, before it is purged.
// Setting type: uint16.
const SettingsPurgeDays settings.Key = "workspaces.purge_days"

// Default and bounds of the purge delay, in days.
const (
	DefaultPurgeDays = 30
	MaxPurgeDays     = 3650
)

var errPurgeDays = errors.New("must be from 1 to 3650 days")

// PurgeBefore returns when a workspace must have been deleted, at `now`,
// to be due for the purge ([SettingsPurgeDays] earlier): one deleted before
// is purged by the next run and cannot be restored any more.
func (i *Instance) PurgeBefore(ctx context.Context, now time.Time) (time.Time, error) {
	days, err := i.settings.GetUint16(ctx, SettingsCategory, SettingsPurgeDays)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to read the purge delay: %w", err)
	}
	return now.Add(-time.Duration(days) * 24 * time.Hour), nil
}

// registerInstanceSettings registers the purge delay.
func registerInstanceSettings() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Workspaces"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"What happens to the workspaces deleted on this instance",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsPurgeDays,
		Category: SettingsCategory,
		Default:  uint16(DefaultPurgeDays),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Purge of deleted workspaces (days)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Number of days a deleted workspace is kept, and can be restored, before all its data is deleted for good: 1 to 3650",
		),
		Warning: i18n.DefaultLocale.GetC(
			settings.SETTING_WARNING_CONTEXT,
			"Lowering it purges at once the workspaces deleted longer ago than the new value",
		),
		Validator: func(_ context.Context, _ *settings.Instance, value any) error {
			if d, _ := value.(uint16); d == 0 || d > MaxPurgeDays {
				return errPurgeDays
			}
			return nil
		},
	}); err != nil {
		panic(err)
	}
}

func init() {
	registerInstanceSettings()
}
