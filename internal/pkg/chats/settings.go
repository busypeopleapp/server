package chats

import (
	"context"
	"errors"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// SettingsCategory is the instance settings category of chats.
const SettingsCategory settings.Key = "chats"

// Instance settings: the caps of the workspace settings.
const (
	// SettingsGroupMaxMembersCap caps the group size workspaces can set.
	// Setting type: int64.
	SettingsGroupMaxMembersCap settings.Key = "group.max_members_cap"
	// SettingsMasterPasswordEntropyCap caps the master password strength
	// workspaces can require, keeping it reachable.
	// Setting type: int64.
	SettingsMasterPasswordEntropyCap settings.Key = "private.master_password_entropy_cap"
	// SettingsMessageMaxLengthCap caps the message length workspaces can set.
	// Setting type: int64.
	SettingsMessageMaxLengthCap settings.Key = "message.max_length_cap"
	// SettingsMessageMaxFilesCap caps the attachments per message workspaces
	// can set.
	// Setting type: int64.
	SettingsMessageMaxFilesCap settings.Key = "message.max_files_cap"
	// SettingsEventsRetentionMonthsCap caps the event retention workspaces
	// can set; event partitions older than it are dropped.
	// Setting type: int64.
	SettingsEventsRetentionMonthsCap settings.Key = "events.retention_months_cap"
	// SettingsCallMaxParticipantsCap caps the call size workspaces can set.
	// Setting type: int64.
	SettingsCallMaxParticipantsCap settings.Key = "calls.max_participants_cap"
	// SettingsCallSFUURL is the address of the SFU media server clients join
	// calls on; empty until one is deployed. Setting type: string.
	SettingsCallSFUURL settings.Key = "calls.sfu_url"
	// SettingsCallSFUSecret signs the room tokens the SFU checks.
	// Setting type: string (sensitive).
	SettingsCallSFUSecret settings.Key = "calls.sfu_secret"
	// SettingsCallICEURLs lists the STUN and TURN servers of calls,
	// comma-separated (`stun:...`, `turn:...`, `turns:...`). Setting type: string.
	SettingsCallICEURLs settings.Key = "calls.ice_urls"
	// SettingsCallTURNSecret is the secret shared with the TURN server,
	// deriving short-lived credentials (TURN REST scheme).
	// Setting type: string (sensitive).
	SettingsCallTURNSecret settings.Key = "calls.turn_secret" //nolint:gosec // a setting key, not a secret
)

// Workspace settings.
const (
	// WorkspaceEnabled turns chats on (on by default). Off, every chat route
	// answers 403 and nothing is deleted: chats come back when it is turned
	// on again. It needs the plan feature [PlanFeature].
	WorkspaceEnabled workspacesettings.Key = "chats.enabled"
	// WorkspaceGroupMaxMembers is the maximum number of people in a group.
	WorkspaceGroupMaxMembers workspacesettings.Key = "chats.group.max_members"
	// WorkspaceMessageMaxLength is the maximum length of a message, in
	// characters.
	WorkspaceMessageMaxLength workspacesettings.Key = "chats.message.max_length"
	// WorkspaceMessageMaxFiles is the maximum number of attachments per
	// message.
	WorkspaceMessageMaxFiles workspacesettings.Key = "chats.message.max_files"
	// WorkspaceEventsRetentionMonths is how long clients can catch up from
	// the change log, in months.
	WorkspaceEventsRetentionMonths workspacesettings.Key = "chats.events.retention_months"
	// WorkspaceCallMaxParticipants is the most people in a call.
	WorkspaceCallMaxParticipants workspacesettings.Key = "chats.call.max_participants"
	// WorkspaceCallCustomBackgrounds lets members add their own call
	// backgrounds, and share them (see backgrounds.go).
	WorkspaceCallCustomBackgrounds workspacesettings.Key = "chats.call.custom_backgrounds"
	// WorkspacePrivateEnabled allows private (end-to-end encrypted) chats:
	// direct chats, groups and private channels. Turned off, none can be
	// created and existing ones are unavailable, kept until it is turned
	// back on.
	WorkspacePrivateEnabled workspacesettings.Key = "chats.private.enabled"
	// WorkspacePrivateRecoveryEnabled allows restoring private chats from
	// a backup without any device.
	WorkspacePrivateRecoveryEnabled workspacesettings.Key = "chats.private.recovery_enabled"
	// WorkspaceMasterPasswordMinEntropy is the minimum entropy, in bits, of
	// the master password protecting key backups. Devices check it: the
	// server never sees that password.
	WorkspaceMasterPasswordMinEntropy workspacesettings.Key = "chats.private.master_password_min_entropy_bits"
)

// DefaultMasterPasswordMinEntropy is the default minimum entropy of master
// passwords, in bits: the instance's default strong login password, stricter
// than the minimum for login passwords.
const DefaultMasterPasswordMinEntropy = 75

// errSettingBelowOne is returned when a cap is set below 1.
var errSettingBelowOne = errors.New("value must be at least 1")

func registerInstanceSettings() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Chats"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Limits of the chats of every workspace",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingsMasterPasswordEntropyCap,
			Category: SettingsCategory,
			Default:  int64(128),
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Strictest master password"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Highest master password entropy, in bits, a workspace can require for private chat backups",
			),
			Validator: atLeastOne,
		},
		settings.RegisterParams{
			Key:      SettingsGroupMaxMembersCap,
			Category: SettingsCategory,
			Default:  int64(50),
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Largest group size"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Highest group size a workspace can allow",
			),
			Validator: atLeastOne,
		},
		settings.RegisterParams{
			Key:      SettingsMessageMaxLengthCap,
			Category: SettingsCategory,
			Default:  int64(16000),
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Longest message"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Highest message length, in characters, a workspace can allow",
			),
			Validator: atLeastOne,
		},
		settings.RegisterParams{
			Key:      SettingsMessageMaxFilesCap,
			Category: SettingsCategory,
			Default:  int64(50),
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Most attachments per message"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Highest number of attachments per message a workspace can allow",
			),
			Validator: atLeastOne,
		},
		settings.RegisterParams{
			Key:      SettingsEventsRetentionMonthsCap,
			Category: SettingsCategory,
			Default:  int64(12),
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Chat change log retention"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Months the chat change log is kept; older months are deleted, and workspaces cannot keep more",
			),
			Validator: atLeastOne,
		},
	); err != nil {
		panic(err)
	}
}

// registerCallSettings registers the instance settings of calls: their
// size cap, the SFU media server and the STUN/TURN servers.
func registerCallSettings() {
	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingsCallMaxParticipantsCap,
			Category: SettingsCategory,
			Default:  int64(100),
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Largest call"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Highest number of people in a call a workspace can allow",
			),
			Validator: atLeastOne,
		},
		settings.RegisterParams{
			Key:      SettingsCallSFUURL,
			Category: SettingsCategory,
			Default:  "",
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Calls media server"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Address of the SFU media server of calls; empty, the SFU embedded in the server, if any",
			),
		},
		settings.RegisterParams{
			Key:       SettingsCallSFUSecret,
			Category:  SettingsCategory,
			Default:   "",
			Sensitive: true,
			Title:     i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Calls media server secret"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Secret shared with the SFU media server, signing the tokens that let people into a call; generated when the server starts if empty",
			),
		},
		settings.RegisterParams{
			Key:      SettingsCallICEURLs,
			Category: SettingsCategory,
			Default:  "",
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Calls STUN and TURN servers"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"STUN and TURN server addresses for calls, comma-separated (stun:, turn:, turns:)",
			),
		},
		settings.RegisterParams{
			Key:       SettingsCallTURNSecret,
			Category:  SettingsCategory,
			Default:   "",
			Sensitive: true,
			Title:     i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Calls TURN secret"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Secret shared with the TURN server, from which short-lived call credentials are derived",
			),
		},
	); err != nil {
		panic(err)
	}
}

// Plan feature and limits of chats.
const (
	// PlanFeature is the plan feature of chats.
	PlanFeature plans.Feature = "chats"
	// PlanLimitGroupMembers caps the group size.
	PlanLimitGroupMembers plans.LimitKey = "group_members"
	// PlanLimitMessageLength caps the message length.
	PlanLimitMessageLength plans.LimitKey = "message_length"
	// PlanLimitMessageFiles caps the files per message.
	PlanLimitMessageFiles plans.LimitKey = "message_files"
	// PlanLimitSyncMonths caps the chat sync window.
	PlanLimitSyncMonths plans.LimitKey = "sync_months"
)

// registerPlanEntries registers the plan feature and limits of chats.
func registerPlanEntries() {
	if err := plans.RegisterFeature(plans.FeatureInfo{
		Key:   PlanFeature,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Chats"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Chats: channels, groups, direct messages, threads and calls",
		),
	}); err != nil {
		panic(err)
	}
	if err := plans.RegisterLimit(
		plans.LimitInfo{
			Key:   PlanLimitGroupMembers,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Group size"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT, "Most people in a group chat",
			),
		},
		plans.LimitInfo{
			Key:   PlanLimitMessageLength,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Message length"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT, "Longest chat message, in characters",
			),
		},
		plans.LimitInfo{
			Key:   PlanLimitMessageFiles,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Attachments per message"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT, "Most files attached to a chat message",
			),
		},
		plans.LimitInfo{
			Key:   PlanLimitSyncMonths,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Chat sync window"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT, "Longest chat sync window, in months",
			),
		},
	); err != nil {
		panic(err)
	}
}

func registerWorkspaceSettings() {
	registerPlanEntries()
	registerWorkspaceCategory()
	if err := workspacesettings.Register(
		workspacesettings.RegisterParams{
			Key:     WorkspaceEnabled,
			Default: true,
			Feature: PlanFeature,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Chats"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Turns chats on: channels, groups, direct messages and calls. Turned off, they are unavailable and kept until it is turned back on",
			),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceGroupMaxMembers,
			Default:     int64(10),
			Min:         3,
			CapCategory: SettingsCategory,
			CapKey:      SettingsGroupMaxMembersCap,
			PlanLimit:   PlanLimitGroupMembers,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Group size"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Maximum number of people in a group chat",
			),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceMessageMaxLength,
			Default:     int64(4000),
			Min:         1,
			CapCategory: SettingsCategory,
			CapKey:      SettingsMessageMaxLengthCap,
			PlanLimit:   PlanLimitMessageLength,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Message length"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Maximum length of a chat message, in characters",
			),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceMessageMaxFiles,
			Default:     int64(10),
			Min:         0,
			CapCategory: SettingsCategory,
			CapKey:      SettingsMessageMaxFilesCap,
			PlanLimit:   PlanLimitMessageFiles,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Attachments per message"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Maximum number of files attached to a chat message",
			),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceEventsRetentionMonths,
			Default:     int64(3),
			Min:         1,
			CapCategory: SettingsCategory,
			CapKey:      SettingsEventsRetentionMonthsCap,
			PlanLimit:   PlanLimitSyncMonths,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Chat sync window"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Months during which apps can catch up on missed chat changes; beyond, they reload the latest messages",
			),
		},

		workspacesettings.RegisterParams{
			Key:     WorkspacePrivateEnabled,
			Default: true,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Private chats"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Allow end-to-end encrypted chats: direct chats, groups and private channels. Only their members can read them: the server cannot, so their messages cannot be searched, and no one, admins included, can audit them at any time, even for security. Turned off, none can be created and existing ones are unavailable until it is turned back on",
			),
		},
		workspacesettings.RegisterParams{
			Key:     WorkspacePrivateRecoveryEnabled,
			Default: true,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Private chats recovery"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Allow restoring private chats with a recovery key when every device is lost",
			),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceMasterPasswordMinEntropy,
			Default:     int64(DefaultMasterPasswordMinEntropy),
			Min:         1,
			CapCategory: SettingsCategory,
			CapKey:      SettingsMasterPasswordEntropyCap,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Master password strength"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Minimum entropy, in bits, of the master password protecting private chat backups. Devices check it; members of several workspaces get the strictest",
			),
		},
	); err != nil {
		panic(err)
	}
}

// registerCallWorkspaceSettings registers the workspace settings of calls.
func registerCallWorkspaceSettings() {
	if err := workspacesettings.Register(
		workspacesettings.RegisterParams{
			Key:         WorkspaceCallMaxParticipants,
			Default:     int64(25),
			Min:         2,
			CapCategory: SettingsCategory,
			CapKey:      SettingsCallMaxParticipantsCap,
			PlanLimit:   plans.LimitCallParticipants,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Call size"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Maximum number of people in a call",
			),
		}, workspacesettings.RegisterParams{
			Key:     WorkspaceCallCustomBackgrounds,
			Default: true,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Custom call backgrounds"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Let members add their own images as call backgrounds, and share them with the workspace. Turned off, only the app's backgrounds are offered",
			),
		}); err != nil {
		panic(err)
	}
}

func atLeastOne(_ context.Context, _ *settings.Instance, value any) error {
	if v, _ := value.(int64); v < 1 {
		return errSettingBelowOne
	}
	return nil
}

// registerWorkspaceCategory declares the category of the chats' workspace
// settings.
func registerWorkspaceCategory() {
	if err := workspacesettings.RegisterCategory(workspacesettings.CategoryInfo{
		Key:   "chats",
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Chats"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Chats and calls of the workspace",
		),
	}); err != nil {
		panic(err)
	}
}

func init() {
	registerInstanceSettings()
	registerCallSettings()
	registerWorkspaceSettings()
	registerCallWorkspaceSettings()
}
