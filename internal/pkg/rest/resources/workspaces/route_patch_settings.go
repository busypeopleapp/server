package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/signin"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchSettings changes settings of the session workspace. All
// changes are validated before any is applied. With dry_run, the settings
// come back as they would be, and nothing is saved. Allowed email domains
// that would exclude the admin saving them are refused (SelfExcluded).
func (r *Resources) HandlePatchSettings(ctx context.Context, in PatchSettingsInput) (route.Response, error) {
	loc := locale.Get(ctx)
	changes := settingChanges(in.Settings)
	if err := r.checkMFASetUp(ctx, in, changes); err != nil {
		return route.Response{}, err
	}
	if turnsPasswordOff(changes) {
		if err := r.checkPasswordOff(ctx, in); err != nil {
			return route.Response{}, err
		}
	}

	if in.DryRun || slices.ContainsFunc(changes, isEmailDomainsChange) {
		preview, err := r.checkSettings(ctx, in, changes)
		if err != nil {
			return route.Response{}, err
		}
		if in.DryRun {
			return r.dryRunResponse(ctx, in, preview)
		}
	}

	actor := in.User.ID()
	list, err := r.wsSettings.Set(ctx, in.WorkspaceID, changes, &actor)
	if err != nil {
		return route.Response{}, settingsError(loc, err)
	}
	return r.settingsResponse(ctx, in, list)
}

// RegisterPatchSettingsRoute registers PATCH /settings.
func (r *Resources) RegisterPatchSettingsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/settings",
		r.HandlePatchSettings,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&WorkspaceSettingsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace settings after the change, or as they would be with dry_run"),
		),
		route.WithResponse(
			http.StatusBadRequest,
			resterrors.NewInvalidRequest(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Unknown setting, or a value that is not valid for it"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewPlanLimit(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Turning on a feature or going above a limit the workspace's plan does not allow",
			),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewSelfExcluded(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Allowed email domains that exclude the email address of the admin saving them (SelfExcluded), requiring a second factor (auth.mfa_required) while the admin saving it has none (MfaNotSetUp), or turning auth.methods.password off without being signed in with one of the workspace's identity providers (PasswordOffRefused)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change workspace settings")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Changes settings of the session workspace (admins only). A null value resets a setting to its default; integers must stay within their bounds, including the limits of the workspace's plan. With dry_run=true, the changes are checked and the settings come back as they would be, with excluded_members, without saving anything",
			),
		),
	)
}

// checkSettings checks changes without saving them, refusing allowed
// email domains that exclude the admin saving them, and returns them
// normalized.
func (r *Resources) checkSettings(
	ctx context.Context,
	in PatchSettingsInput,
	changes []workspacesettings.Change,
) ([]workspacesettings.Change, error) {
	preview, err := r.wsSettings.Preview(ctx, in.WorkspaceID, changes)
	if err != nil {
		return nil, settingsError(locale.Get(ctx), err)
	}
	if excludesSelf(in.User, preview) {
		return nil, resterrors.NewSelfExcluded()
	}
	return preview, nil
}

// checkPasswordOff refuses turning the password sign-in off unless the
// admin signed in with one of the workspace's identity providers, which
// can still sign in: they proved it works, and nobody is locked out.
func (r *Resources) checkPasswordOff(ctx context.Context, in PatchSettingsInput) error {
	if !strings.Contains(in.Session.Method, ":") {
		return resterrors.NewPasswordOffRefused()
	}
	allowed, err := r.connections.MethodAllowed(ctx, in.WorkspaceID, in.Session.Method)
	if err != nil {
		return fmt.Errorf("failed to check the session's identity provider: %w", err)
	}
	if !allowed {
		return resterrors.NewPasswordOffRefused()
	}
	return nil
}

// turnsPasswordOff tells whether changes turn the password sign-in off,
// which is refused unless the admin signed in with one of the workspace's
// identity providers ([Resources.checkPasswordOff]): it would lock every
// member out.
func turnsPasswordOff(changes []workspacesettings.Change) bool {
	i := slices.IndexFunc(changes, func(c workspacesettings.Change) bool { return c.Key == signin.WorkspacePassword })
	if i < 0 || changes[i].Value == nil {
		return false
	}
	on, err := strconv.ParseBool(*changes[i].Value)
	return err == nil && !on
}

// checkMFASetUp refuses to require a second factor from the members
// while the admin saving it has none: their next request would be
// refused. A bot (an integration) has no second factor and is not
// checked.
func (r *Resources) checkMFASetUp(
	ctx context.Context,
	in PatchSettingsInput,
	changes []workspacesettings.Change,
) error {
	i := slices.IndexFunc(changes, func(c workspacesettings.Change) bool { return c.Key == mfa.WorkspaceRequired })
	if i < 0 || changes[i].Value == nil || in.User == nil || in.User.Bot() {
		return nil
	}
	if on, err := strconv.ParseBool(*changes[i].Value); err != nil || !on {
		return nil //nolint:nilerr // the settings validation refuses a value that is not a boolean
	}
	has, err := r.mfa.HasFactor(ctx, in.User.ID())
	if err != nil {
		return fmt.Errorf("failed to check the admin's second factors: %w", err)
	}
	if !has {
		return resterrors.NewMfaNotSetUp()
	}
	return nil
}

// dryRunResponse answers with the settings as normalized changes would
// make them.
func (r *Resources) dryRunResponse(
	ctx context.Context,
	in PatchSettingsInput,
	preview []workspacesettings.Change,
) (route.Response, error) {
	list, err := r.wsSettings.List(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list workspace settings: %w", err)
	}
	return r.settingsResponse(ctx, in, applyChanges(list, preview))
}

// settingsResponse answers with the settings list and, on the allowed
// email domains, how many members they exclude.
func (r *Resources) settingsResponse(
	ctx context.Context,
	in PatchSettingsInput,
	list []workspacesettings.Setting,
) (route.Response, error) {
	out := getWorkspaceSettingsOutput(list, locale.Get(ctx))
	if err := r.setExcludedMembers(ctx, in.WorkspaceID, &out); err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// settingChanges turns the input settings into changes, in key order.
func settingChanges(settings map[string]*string) []workspacesettings.Change {
	keys := make([]string, 0, len(settings))
	for k := range settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	changes := make([]workspacesettings.Change, 0, len(keys))
	for _, k := range keys {
		changes = append(changes, workspacesettings.Change{Key: workspacesettings.Key(k), Value: settings[k]})
	}
	return changes
}

// isEmailDomainsChange tells whether c changes the allowed email domains.
func isEmailDomainsChange(c workspacesettings.Change) bool {
	return c.Key == workspacesettings.AllowedEmailDomains
}

// excludesSelf tells whether normalized changes set allowed email domains
// that exclude usr. Bots have no email and are never excluded.
func excludesSelf(usr usersPkg.User, changes []workspacesettings.Change) bool {
	if usr == nil || usr.Bot() {
		return false
	}
	i := slices.IndexFunc(changes, isEmailDomainsChange)
	if i < 0 || changes[i].Value == nil {
		return false
	}
	return !workspacesettings.EmailDomainAllowed(workspacesettings.SplitDomains(*changes[i].Value), usr.Email())
}

// applyChanges returns list with normalized changes applied, as the
// settings would read once saved: a reset (nil) reads as the default.
func applyChanges(list []workspacesettings.Setting, changes []workspacesettings.Change) []workspacesettings.Setting {
	for _, c := range changes {
		i := slices.IndexFunc(list, func(s workspacesettings.Setting) bool { return s.Key == c.Key })
		if i < 0 {
			continue
		}
		list[i].Customized = c.Value != nil
		list[i].Value = list[i].Default
		if c.Value != nil {
			list[i].Value = *c.Value
		}
	}
	return list
}

// settingsError is the REST error of a refused settings change.
func settingsError(loc i18n.Locale, err error) error {
	settingErr, ok := errors.AsType[*workspacesettings.SettingError](err)
	if !ok {
		return fmt.Errorf("failed to change workspace settings: %w", err)
	}
	if errors.Is(err, workspacesettings.ErrNotInPlan) {
		return resterrors.NewPlanLimit(loc.Get("the workspace's plan does not allow this value"))
	}
	restErr := resterrors.NewInvalidRequest()
	switch {
	case errors.Is(err, workspacesettings.ErrUnknownSetting):
		restErr.FieldError("settings."+string(settingErr.Key), loc.Get("unknown setting"))
	case errors.Is(err, workspacesettings.ErrOffOnInstance):
		restErr.FieldError("settings."+string(settingErr.Key), loc.Get("turned off on this instance"))
	default:
		restErr.FieldError("settings."+string(settingErr.Key), loc.Get("invalid value for this setting"))
	}
	return restErr
}
