package guests

import (
	"context"
	"errors"
	"fmt"

	"busypeople.tech/server/pkg/types"
)

// ErrUnavailable is returned when guest access is off in a workspace; an
// *UnavailableError tells which switch.
var ErrUnavailable = errors.New("guest access is off")

// StoppedBy names the switch that turns guest access off in a workspace.
type StoppedBy string

// The switches.
const (
	StoppedByInstance  StoppedBy = "instance"
	StoppedByPlan      StoppedBy = "plan"
	StoppedByWorkspace StoppedBy = "workspace"
)

// UnavailableError tells which switch turned guest access off. It wraps
// [ErrUnavailable].
type UnavailableError struct {
	By StoppedBy
}

// Error implements error.
func (e *UnavailableError) Error() string {
	return fmt.Sprintf("guest access is off (%s)", e.By)
}

// Unwrap gives ErrUnavailable.
func (e *UnavailableError) Unwrap() error {
	return ErrUnavailable
}

// Availability tells whether people from outside may open the pages and
// calls of a workspace they are invited to: nil when all three switches
// are on, else an *UnavailableError naming the first one off (instance,
// plan, then workspace). Invitations to events do not need it.
func (i *Instance) Availability(ctx context.Context, workspace types.IDV7) error {
	on, err := i.settings.GetBool(ctx, SettingsCategory, SettingsEnabled)
	if err != nil {
		return fmt.Errorf("failed to read whether guest access is allowed: %w", err)
	}
	if !on {
		return &UnavailableError{By: StoppedByInstance}
	}
	ent, err := i.plans.Entitlements(ctx, workspace)
	if err != nil {
		return fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	if !ent.Includes(PlanFeature) {
		return &UnavailableError{By: StoppedByPlan}
	}
	on, err = i.workspaceSettings.Bool(ctx, workspace, WorkspaceEnabled)
	if err != nil {
		return fmt.Errorf("failed to read whether the workspace turned guest access on: %w", err)
	}
	if !on {
		return &UnavailableError{By: StoppedByWorkspace}
	}
	return nil
}
