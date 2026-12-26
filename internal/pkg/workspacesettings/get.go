package workspacesettings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrUnknownSetting is returned for a key that is not registered.
	ErrUnknownSetting = errors.New("unknown workspace setting")
	// ErrWrongKind is returned when reading a setting with the getter of
	// another kind.
	ErrWrongKind = errors.New("workspace setting has another kind")
	// ErrOffOnInstance is returned when turning on a bool setting whose
	// instance cap is off.
	ErrOffOnInstance = errors.New("turned off on the instance")
	// ErrNotInPlan is returned when turning on a setting whose feature the
	// workspace's plan does not include, or setting an int above the
	// plan's limit.
	ErrNotInPlan = errors.New("not included in the workspace's plan")
)

// The reasons a setting is not available ([Setting.UnavailableReason]).
const (
	// UnavailablePlan: the workspace's plan does not include the setting's
	// feature.
	UnavailablePlan = "plan"
	// UnavailableInstance: the instance turned off the setting capping it.
	UnavailableInstance = "instance"
)

// Setting is the state of one workspace setting.
type Setting struct {
	Key Key
	// Category is the key of the setting's category (see [Categories]).
	Category    string
	Kind        Kind
	Title       string
	Description string
	// Value is the effective value, as a string (an int clamped to its
	// cap, or the default when not customized).
	Value string
	// Default is the registered default value, as a string.
	Default string
	// Min and Max bound an int setting (Max is the current instance cap);
	// nil for a bool one.
	Min *int64
	Max *int64
	// Step is what an int setting's values are multiples of; nil for any.
	Step *int64
	// Customized is true when the workspace changed the value.
	Customized bool
	UpdatedAt  *time.Time
	UpdatedBy  *types.IDV7
	// Feature is the plan feature the setting needs, empty for none, and
	// Available false when the workspace's plan does not include it, or
	// when the instance turned off the bool setting capping it;
	// UnavailableReason then says which ([UnavailablePlan],
	// [UnavailableInstance]).
	Feature           plans.Feature
	Available         bool
	UnavailableReason string
	// PlanMax is the plan's limit on an int setting, nil when it sets
	// none (Max is already the lower of it and the instance cap).
	PlanMax *int64
	// Format tells clients how to edit a string setting's value
	// ([FormatDomains], [FormatTimeZone]); empty for plain text.
	Format string
	// Values are the only values a string setting takes, labels
	// untranslated ([settings.SETTING_VALUE_CONTEXT]); nil for any.
	Values []settings.Option
}

// Int returns the effective value of an int setting for a workspace: the
// stored value or the default, never above the instance cap.
func (i *Instance) Int(ctx context.Context, workspace types.IDV7, key Key) (int64, error) {
	s, ok := getSpec(key)
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrUnknownSetting, key)
	}
	if s.kind != KindInt {
		return 0, fmt.Errorf("%w: %s", ErrWrongKind, key)
	}
	rows, err := i.rows(ctx, workspace)
	if err != nil {
		return 0, err
	}
	ent, err := i.entitlements(ctx, workspace, s)
	if err != nil {
		return 0, err
	}
	capValue, _, err := i.capFor(ctx, s, ent)
	if err != nil {
		return 0, err
	}
	return effectiveInt(s, rows[key], capValue), nil
}

// Bool returns the effective value of a bool setting for a workspace.
func (i *Instance) Bool(ctx context.Context, workspace types.IDV7, key Key) (bool, error) {
	s, ok := getSpec(key)
	if !ok {
		return false, fmt.Errorf("%w: %s", ErrUnknownSetting, key)
	}
	if s.kind != KindBool {
		return false, fmt.Errorf("%w: %s", ErrWrongKind, key)
	}
	rows, err := i.rows(ctx, workspace)
	if err != nil {
		return false, err
	}
	if !effectiveBool(s, rows[key]) {
		return false, nil
	}
	ent, err := i.entitlements(ctx, workspace, s)
	if err != nil {
		return false, err
	}
	reason, err := i.unavailable(ctx, s, ent)
	return reason == "" && err == nil, err
}

// String returns the effective value of a string setting for a workspace.
func (i *Instance) String(ctx context.Context, workspace types.IDV7, key Key) (string, error) {
	s, ok := getSpec(key)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrUnknownSetting, key)
	}
	if s.kind != KindString {
		return "", fmt.Errorf("%w: %s", ErrWrongKind, key)
	}
	rows, err := i.rows(ctx, workspace)
	if err != nil {
		return "", err
	}
	return effectiveString(s, rows[key]), nil
}

// Customized tells whether a workspace set a setting, rather than reading
// its default. A value equal to the default only counts for a setting with
// [RegisterParams.KeepDefault].
func (i *Instance) Customized(ctx context.Context, workspace types.IDV7, key Key) (bool, error) {
	if _, ok := getSpec(key); !ok {
		return false, fmt.Errorf("%w: %s", ErrUnknownSetting, key)
	}
	rows, err := i.rows(ctx, workspace)
	if err != nil {
		return false, err
	}
	return rows[key] != nil, nil
}

// List returns every registered setting with its effective value for a
// workspace, in registration order.
func (i *Instance) List(ctx context.Context, workspace types.IDV7) ([]Setting, error) {
	rows, err := i.rows(ctx, workspace)
	if err != nil {
		return nil, err
	}
	ent, err := i.plans.Entitlements(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	return i.listWith(ctx, rows, ent)
}

// listWith lists the settings of stored `rows` under the entitlements of a
// plan.
func (i *Instance) listWith(
	ctx context.Context,
	rows map[Key]*repository.WorkspacesSetting,
	ent plans.Entitlements,
) ([]Setting, error) {
	specs := registeredSpecs()
	out := make([]Setting, 0, len(specs))
	for _, s := range specs {
		row := rows[s.Key]
		setting := Setting{
			Key:         s.Key,
			Category:    CategoryOf(s.Key),
			Kind:        s.kind,
			Title:       s.Title,
			Description: s.Description,
			Default:     s.defaultString(),
			Customized:  row != nil,
			Feature:     s.Feature,
			Format:      s.Format,
			Values:      s.options,
		}
		reason, err := i.unavailable(ctx, s, ent)
		if err != nil {
			return nil, err
		}
		setting.Available, setting.UnavailableReason = reason == "", reason
		if row != nil {
			setting.UpdatedAt = &row.UpdatedAt
			if row.UpdatedBy.Valid {
				by := row.UpdatedBy.IDV7
				setting.UpdatedBy = &by
			}
		}
		switch s.kind {
		case KindInt:
			capValue, planMax, errCap := i.capFor(ctx, s, ent)
			if errCap != nil {
				return nil, errCap
			}
			minValue := s.Min
			setting.Min, setting.Max, setting.PlanMax = &minValue, &capValue, planMax
			if s.Step > 0 {
				setting.Step = new(s.Step)
			}
			setting.Value = strconv.FormatInt(effectiveInt(s, row, capValue), 10)
		case KindBool:
			setting.Value = strconv.FormatBool(effectiveBool(s, row) && setting.Available)
		case KindString:
			setting.Value = effectiveString(s, row)
		}
		out = append(out, setting)
	}
	return out, nil
}

// rows returns the stored settings of a workspace by key, cached.
func (i *Instance) rows(ctx context.Context, workspace types.IDV7) (map[Key]*repository.WorkspacesSetting, error) {
	var list []*repository.WorkspacesSetting
	if err := i.store.Once(ctx, cacheKey(workspace.String()), &list, cacheTTL, func(ctx context.Context) (any, error) {
		return i.db.Read().GetRepository().SelectWorkspaceSettings(ctx, workspace)
	}); err != nil {
		i.logger.Warn("failed to load workspace settings", zap.Error(err))
		return nil, fmt.Errorf("failed to load workspace settings: %w", err)
	}
	out := make(map[Key]*repository.WorkspacesSetting, len(list))
	for _, r := range list {
		out[Key(r.Key)] = r
	}
	return out, nil
}

// entitlements reads what the workspace's plan allows, for a setting that
// depends on it (none otherwise: everything).
func (i *Instance) entitlements(ctx context.Context, workspace types.IDV7, s *spec) (plans.Entitlements, error) {
	if s.Feature == "" && s.PlanLimit == "" {
		return plans.Entitlements{}, nil
	}
	ent, err := i.plans.Entitlements(ctx, workspace)
	if err != nil {
		return plans.Entitlements{}, fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	return ent, nil
}

// unavailable says why a setting reads as off whatever its value: the
// workspace's plan does not include its feature ([UnavailablePlan]), or the
// instance turned off the bool setting capping it ([UnavailableInstance]);
// empty when it is available.
func (i *Instance) unavailable(ctx context.Context, s *spec, ent plans.Entitlements) (string, error) {
	if s.Feature != "" && !ent.Includes(s.Feature) {
		return UnavailablePlan, nil
	}
	if s.kind != KindBool || s.CapKey == "" {
		return "", nil
	}
	on, err := i.settings.GetBool(ctx, s.CapCategory, s.CapKey)
	if err != nil {
		return "", fmt.Errorf("failed to read the cap of %s: %w", s.Key, err)
	}
	if !on {
		return UnavailableInstance, nil
	}
	return "", nil
}

// capFor is the cap of an int setting: its instance cap, lowered to the
// plan's limit when it sets one (returned too, nil otherwise).
func (i *Instance) capFor(ctx context.Context, s *spec, ent plans.Entitlements) (int64, *int64, error) {
	capValue, err := i.capOf(ctx, s)
	if err != nil {
		return 0, nil, err
	}
	if s.PlanLimit == "" {
		return capValue, nil, nil
	}
	limit, ok := ent.Limit(s.PlanLimit)
	if !ok {
		return capValue, nil, nil
	}
	return min(capValue, limit), &limit, nil
}

// capOf reads the cap of an int setting: its instance cap, its fixed
// maximum, or the lower of both.
func (i *Instance) capOf(ctx context.Context, s *spec) (int64, error) {
	if s.CapKey == "" {
		return s.Max, nil
	}
	v, err := i.settings.GetInt64(ctx, s.CapCategory, s.CapKey)
	if err != nil {
		return 0, fmt.Errorf("failed to read the cap of %s: %w", s.Key, err)
	}
	if s.Max != 0 {
		v = min(v, s.Max)
	}
	return v, nil
}

// effectiveInt is the stored value, or the default when not stored or not
// parseable, clamped between the minimum and the cap.
func effectiveInt(s *spec, row *repository.WorkspacesSetting, capValue int64) int64 {
	v, _ := s.Default.(int64)
	if row != nil {
		if parsed, err := strconv.ParseInt(row.Value, 10, 64); err == nil {
			v = parsed
		}
	}
	return min(max(v, s.Min), capValue)
}

// effectiveBool is the stored value, or the default when not stored or
// not parseable.
func effectiveBool(s *spec, row *repository.WorkspacesSetting) bool {
	v, _ := s.Default.(bool)
	if row != nil {
		if parsed, err := strconv.ParseBool(row.Value); err == nil {
			v = parsed
		}
	}
	return v
}

// effectiveString is the stored value, or the default when not stored or
// no longer valid.
func effectiveString(s *spec, row *repository.WorkspacesSetting) string {
	v, _ := s.Default.(string)
	if row != nil {
		if normalized, ok := s.Normalize(row.Value); ok {
			v = normalized
		}
	}
	return v
}
