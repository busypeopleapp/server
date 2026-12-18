package mcp

import (
	"context"
	"errors"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

const (
	// Resource is the name of the MCP server as an OAuth resource, stored
	// on its grants and calls.
	Resource = "mcp"
	// Path is where the MCP server of a workspace lives: `/mcp/<slug>`.
	Path = "/mcp"
)

// The scopes of the MCP server. Writing includes reading: a grant always
// has [ScopeRead].
const (
	// ScopeRead reads.
	ScopeRead oauth.Scope = "mcp:read"
	// ScopeWrite also changes things.
	ScopeWrite oauth.Scope = "mcp:write"
	// ScopeInvite also invites people from outside the workspace by email.
	// It needs [ScopeWrite].
	ScopeInvite oauth.Scope = "mcp:invite"
)

// PlanFeature is the plan feature of MCP: a workspace whose plan does not
// include it cannot turn it on.
const PlanFeature plans.Feature = "mcp"

// WorkspaceEnabled lets the members of a workspace connect AI apps to it
// through MCP (off by default, changed by its admins). Off, the apps'
// calls and tokens are refused, and the grants are kept.
const WorkspaceEnabled workspacesettings.Key = "mcp.enabled"

// WorkspaceShowAIContent tells the web app to show which content AI apps
// wrote (on by default). The server records and returns it either way
// (package viaapp): this only says whether to show it.
const WorkspaceShowAIContent workspacesettings.Key = "mcp.show_ai_content"

// SettingsCategory is the instance settings category of the MCP server.
const SettingsCategory settings.Key = "mcp"

// SettingsCallsPerMinute bounds the tool calls of a grant in a minute.
const SettingsCallsPerMinute settings.Key = "mcp.calls_per_minute"

// Default and bound of the calls per minute.
const (
	DefaultCallsPerMinute = 60
	MaxCallsPerMinute     = 1000
)

var errCallsPerMinute = errors.New("must be from 1 to 1000")

// registerResource registers the MCP server with the authorization
// server.
func registerResource() {
	if err := oauth.RegisterResource(oauth.ResourceSpec{
		Name:    Resource,
		Path:    Path,
		Scopes:  []oauth.Scope{ScopeRead, ScopeWrite, ScopeInvite},
		Needs:   map[oauth.Scope]oauth.Scope{ScopeInvite: ScopeWrite},
		Feature: PlanFeature,
		Setting: WorkspaceEnabled,
	}); err != nil {
		panic(err)
	}
}

// registerWorkspaceSettings registers the plan feature and the workspace
// setting of MCP.
func registerWorkspaceSettings() {
	if err := plans.RegisterFeature(plans.FeatureInfo{
		Key:   PlanFeature,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "AI assistants (MCP)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members connect AI apps (Claude, ChatGPT, Cursor...) to the workspace through MCP",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.RegisterCategory(workspacesettings.CategoryInfo{
		Key:   "mcp",
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "AI assistants"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"AI apps connected to the workspace through MCP",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(workspacesettings.RegisterParams{
		Key:     WorkspaceEnabled,
		Default: false,
		Feature: PlanFeature,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "AI assistants (MCP)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Lets members connect AI apps (Claude, ChatGPT, Cursor...) to this workspace through MCP, each with their own approval.",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(workspacesettings.RegisterParams{
		Key:     WorkspaceShowAIContent,
		Default: true,
		Feature: PlanFeature,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Show content written by AI apps"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Marks the tasks, pages, messages and events that AI apps created or changed through MCP, and their changes in the histories.",
		),
	}); err != nil {
		panic(err)
	}
}

// registerInstanceSettings registers the rate limit of the tool calls.
func registerInstanceSettings() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "AI assistants (MCP)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"The MCP server AI apps call, in every workspace that turned it on",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsCallsPerMinute,
		Category: SettingsCategory,
		Default:  uint16(DefaultCallsPerMinute),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Tool calls per minute"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"How many tool calls a connected AI app may make in a minute, beyond which they are refused: 1 to 1000",
		),
		Validator: func(_ context.Context, _ *settings.Instance, value any) error {
			if n, _ := value.(uint16); n == 0 || n > MaxCallsPerMinute {
				return errCallsPerMinute
			}
			return nil
		},
	}); err != nil {
		panic(err)
	}
}

func init() {
	registerWorkspaceSettings()
	registerInstanceSettings()
	registerResource()
}
