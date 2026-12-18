package documents

import (
	"context"
	"errors"
	"fmt"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// PlanFeature is the plan feature of the documents base: workspace
// documents, folders and pages. Without it, only task and milestone
// descriptions (and comments) remain, as before.
const PlanFeature plans.Feature = "documents"

// WorkspaceEnabled turns the documents base on (on by default). Off, the
// documents routes answer 403 and nothing is deleted: documents come back
// when it is turned on again. Task and milestone descriptions keep working.
// It needs the plan feature [PlanFeature].
const WorkspaceEnabled workspacesettings.Key = "documents.enabled"

// Group mentions: a mention of a group notifies its members, when it has
// at most [WorkspaceGroupMentionMax] of them; [SettingsGroupMentionMaxCap]
// caps what workspaces set, at [MaxGroupMention].
const (
	// SettingsCategory is the instance settings category of documents.
	SettingsCategory settings.Key = "documents"
	// SettingsGroupMentionMaxCap caps the group mention size workspaces
	// can set.
	SettingsGroupMentionMaxCap settings.Key = "group_mention_max_cap"
	// WorkspaceGroupMentionMax is the largest group a mention notifies.
	WorkspaceGroupMentionMax workspacesettings.Key = "documents.group_mention_max"
	// MaxGroupMention is the absolute largest group a mention notifies.
	MaxGroupMention = 100
)

// Trash retention: pages and folders stay in the trash
// [WorkspaceTrashRetention] days before they are purged;
// [SettingsTrashRetentionCap] caps what workspaces set, at
// [MaxTrashRetention].
const (
	// SettingsTrashRetentionCap caps the trash retention workspaces can
	// set, in days.
	SettingsTrashRetentionCap settings.Key = "trash_retention_days_cap"
	// WorkspaceTrashRetention is how many days the trash keeps pages and
	// folders.
	WorkspaceTrashRetention workspacesettings.Key = "documents.trash_retention_days"
	// DefaultTrashRetention is the default trash retention, in days.
	DefaultTrashRetention = 30
	// MaxTrashRetention is the longest trash retention, in days.
	MaxTrashRetention = 3650
)

// errTrashRetentionCap is returned for a trash retention cap out of 1 to
// [MaxTrashRetention].
var errTrashRetentionCap = fmt.Errorf("value must be from 1 to %d", MaxTrashRetention)

// errGroupMentionCap is returned for a group mention cap out of 1 to
// [MaxGroupMention].
var errGroupMentionCap = fmt.Errorf("value must be from 1 to %d", MaxGroupMention)

// ErrDisabled is returned when the workspace does not have the documents
// base: the workspace setting `documents.enabled` is off, or its plan leaves
// the `documents` feature out. Nothing is deleted.
var ErrDisabled = errors.New("documents are disabled")

// RequireEnabled checks the workspace has the documents base, returning
// ErrDisabled otherwise. Task and milestone descriptions do not need it.
func (i *Instance) RequireEnabled(ctx context.Context, workspace types.IDV7) error {
	enabled, err := i.workspaceSettings.Bool(ctx, workspace, WorkspaceEnabled)
	if err != nil {
		return fmt.Errorf("failed to read whether documents are enabled: %w", err)
	}
	if !enabled {
		return ErrDisabled
	}
	return nil
}

// trashRetentionCap checks the trash retention cap of the instance.
func trashRetentionCap(_ context.Context, _ *settings.Instance, value any) error {
	if v, _ := value.(int64); v < 1 || v > MaxTrashRetention {
		return errTrashRetentionCap
	}
	return nil
}

// groupMentionCap checks the group mention cap of the instance.
func groupMentionCap(_ context.Context, _ *settings.Instance, value any) error {
	if v, _ := value.(int64); v < 1 || v > MaxGroupMention {
		return errGroupMentionCap
	}
	return nil
}

func init() {
	if err := plans.RegisterFeature(plans.FeatureInfo{
		Key:   PlanFeature,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Documents"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Documents base: folders and pages shared in the workspace. Without it, only task and milestone descriptions remain",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.RegisterCategory(workspacesettings.CategoryInfo{
		Key:   "documents",
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Documents"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"The documents base of the workspace: folders and pages",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Documents"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Limits of the documents of every workspace",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsGroupMentionMaxCap,
		Category: SettingsCategory,
		Default:  int64(MaxGroupMention),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Largest group mention"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Largest group, in members, a workspace can let a document mention notify; at most 100",
		),
		Validator: groupMentionCap,
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsTrashRetentionCap,
		Category: SettingsCategory,
		Default:  int64(365),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Longest trash retention"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Most days a workspace can keep trashed pages and folders before they are deleted for good",
		),
		Validator: trashRetentionCap,
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(
		workspacesettings.RegisterParams{
			Key:     WorkspaceEnabled,
			Default: true,
			Feature: PlanFeature,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Documents"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Turns the documents base on: folders and pages shared in the workspace. Turned off, they are unavailable and kept until it is turned back on; task and milestone descriptions keep working",
			),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceGroupMentionMax,
			Default:     int64(MaxGroupMention),
			Min:         1,
			CapCategory: SettingsCategory,
			CapKey:      SettingsGroupMentionMaxCap,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Group mentions"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Largest group, in members, a document mention notifies: a mention of a larger group notifies no one",
			),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceTrashRetention,
			Default:     int64(DefaultTrashRetention),
			Min:         1,
			CapCategory: SettingsCategory,
			CapKey:      SettingsTrashRetentionCap,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Trash retention"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Days trashed pages and folders are kept before they are deleted for good",
			),
		},
	); err != nil {
		panic(err)
	}
}
