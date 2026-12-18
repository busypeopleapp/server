package mfa

import (
	"context"
	"errors"
	"fmt"

	"busypeople.tech/server/pkg/types"
)

// Outcome is what a sign-in needs once its credentials are valid.
type Outcome struct {
	// Challenge asks for a second factor before opening the session; nil
	// when none is asked.
	Challenge *Challenge
	// MFA tells that the session counts as having passed a second factor
	// (a trusted browser).
	MFA bool
	// Device is the new device token of a trusted browser, when one was
	// used.
	Device Device
	// EnrollmentRequired restricts the session to adding a second factor:
	// the workspace requires one and the user has none.
	EnrollmentRequired bool
}

// SignIn decides what a sign-in with valid credentials needs. A user with a
// second factor passes a challenge, unless the browser's device token is
// trusted in the workspace. A user without one in a workspace that
// requires it gets a session restricted to enrollment.
func (i *Instance) SignIn(ctx context.Context, pending Pending, deviceToken string) (Outcome, error) {
	has, err := i.HasFactor(ctx, pending.User)
	if err != nil {
		return Outcome{}, err
	}
	required := false
	if pending.Workspace.Valid {
		if required, err = i.Required(ctx, pending.Workspace.IDV7); err != nil {
			return Outcome{}, err
		}
	}
	if !has {
		return Outcome{EnrollmentRequired: required}, nil
	}
	if pending.Workspace.Valid {
		device, ok, errTrust := i.UseTrustedBrowser(ctx, deviceToken, pending.User, pending.Workspace.IDV7)
		if errTrust != nil {
			return Outcome{}, errTrust
		}
		if ok {
			return Outcome{MFA: true, Device: device}, nil
		}
	}
	pending.Optional = pending.Optional && !required
	challenge, err := i.StartChallenge(ctx, pending)
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{Challenge: &challenge}, nil
}

// Enabled tells whether the instance lets users add a second factor of
// some kind.
func (i *Instance) Enabled(ctx context.Context) (bool, error) {
	kinds, err := i.EnabledKinds(ctx)
	return len(kinds) > 0, err
}

// EnabledKinds lists the kinds of second factors the instance lets users
// add.
func (i *Instance) EnabledKinds(ctx context.Context) ([]string, error) {
	kinds := []string{}
	for _, kind := range []string{KindTOTP, KindWebAuthn} {
		err := i.checkKind(ctx, kind)
		if errors.Is(err, ErrKindDisabled) {
			continue
		}
		if err != nil {
			return nil, err
		}
		kinds = append(kinds, kind)
	}
	return kinds, nil
}

// Required tells whether a workspace requires a second factor: its
// setting, as long as the instance lets users add one.
func (i *Instance) Required(ctx context.Context, workspace types.IDV7) (bool, error) {
	on, err := i.wsSettings.Bool(ctx, workspace, WorkspaceRequired)
	if err != nil {
		return false, fmt.Errorf("failed to read the workspace's second factor setting: %w", err)
	}
	if !on {
		return false, nil
	}
	return i.Enabled(ctx)
}

// RequiredForInstanceAdmins tells whether the instance admin routes need a
// session that passed a second factor.
func (i *Instance) RequiredForInstanceAdmins(ctx context.Context) (bool, error) {
	on, err := i.settings.GetBool(ctx, SettingsCategory, SettingRequiredForInstanceAdmins)
	if err != nil {
		return false, fmt.Errorf("failed to read the instance admins' second factor setting: %w", err)
	}
	return on, nil
}
