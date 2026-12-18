package messages

import "busypeople.tech/server/pkg/types"

// Entitlements is what a workspace's plan allowed or allows, as carried by
// plan messages: Planned false means no plan (everything allowed).
type Entitlements struct {
	Planned  bool             `json:"planned"`
	Features []string         `json:"features,omitempty"`
	Limits   map[string]int64 `json:"limits,omitempty"`
}

// PlanUpdated is published when a plan's features or limits changed; the
// workspace settings module looks for settings it turned off or lowered
// in the workspaces on it.
type PlanUpdated struct {
	PlanID types.IDV7   `json:"plan_id"`
	Before Entitlements `json:"before"`
	After  Entitlements `json:"after"`
}

// NewPlanUpdated creates a PlanUpdated message.
func NewPlanUpdated(plan types.IDV7, before, after Entitlements) Message {
	return &PlanUpdated{PlanID: plan, Before: before, After: after}
}

// GetType returns the type of the message.
func (m *PlanUpdated) GetType() Type {
	return TypePlanUpdated
}

// WorkspacePlanChanged is published when another plan, or none, is
// assigned to a workspace.
type WorkspacePlanChanged struct {
	WorkspaceID types.IDV7   `json:"workspace_id"`
	Before      Entitlements `json:"before"`
	After       Entitlements `json:"after"`
}

// NewWorkspacePlanChanged creates a WorkspacePlanChanged message.
func NewWorkspacePlanChanged(workspace types.IDV7, before, after Entitlements) Message {
	return &WorkspacePlanChanged{WorkspaceID: workspace, Before: before, After: after}
}

// GetType returns the type of the message.
func (m *WorkspacePlanChanged) GetType() Type {
	return TypeWorkspacePlanChanged
}

// SettingCut is a workspace setting a plan change turned off or lowered.
type SettingCut struct {
	Key string `json:"key"`
	// Title is the setting's English title, translated by its readers.
	Title  string `json:"title"`
	Kind   string `json:"kind"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// WorkspaceSettingsCut is published when a plan change turned off or
// lowered settings of a workspace; its admins are emailed.
type WorkspaceSettingsCut struct {
	WorkspaceID types.IDV7   `json:"workspace_id"`
	Admins      []types.IDV7 `json:"admins"`
	Settings    []SettingCut `json:"settings"`
}

// NewWorkspaceSettingsCut creates a WorkspaceSettingsCut message.
func NewWorkspaceSettingsCut(workspace types.IDV7, admins []types.IDV7, settings []SettingCut) Message {
	return &WorkspaceSettingsCut{WorkspaceID: workspace, Admins: admins, Settings: settings}
}

// GetType returns the type of the message.
func (m *WorkspaceSettingsCut) GetType() Type {
	return TypeWorkspaceSettingsCut
}
