package workspacesettings

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidValue is returned when a value cannot be parsed for its
// setting kind, or is outside its bounds.
var ErrInvalidValue = errors.New("invalid workspace setting value")

// SettingError tells which setting of a change was refused. It wraps
// [ErrUnknownSetting] or [ErrInvalidValue].
type SettingError struct {
	Key Key
	Err error
}

// Error implements the error interface.
func (e *SettingError) Error() string {
	return fmt.Sprintf("%s: %v", e.Key, e.Err)
}

// Unwrap returns the wrapped error.
func (e *SettingError) Unwrap() error {
	return e.Err
}

// Change sets one setting. A nil `Value` resets it to its default.
type Change struct {
	Key   Key
	Value *string
}

// Set applies changes to a workspace's settings in one transaction, after
// validating all of them: an int must be between its minimum and the
// current instance cap, a bool must parse, a string pass its Normalize. A value equal to the default is
// stored as a reset. Each change is written to the admin log with `actor`.
// Returns the workspace's settings after the change.
func (i *Instance) Set(
	ctx context.Context,
	workspace types.IDV7,
	changes []Change,
	actor *types.IDV7,
) ([]Setting, error) {
	ent, err := i.plans.Entitlements(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	normalized := make([]Change, 0, len(changes))
	for _, c := range changes {
		n, errNorm := i.normalize(ctx, c, ent)
		if errNorm != nil {
			return nil, errNorm
		}
		normalized = append(normalized, n)
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])

	for _, c := range normalized {
		if c.Value == nil {
			err = q.DeleteWorkspaceSetting(ctx, &repository.DeleteWorkspaceSettingParams{
				Workspace: workspace,
				Key:       string(c.Key),
			})
		} else {
			err = q.UpsertWorkspaceSetting(ctx, &repository.UpsertWorkspaceSettingParams{
				Workspace: workspace,
				Key:       string(c.Key),
				Value:     *c.Value,
				UpdatedBy: types.NewNullIDV7FromIDV7(actor),
			})
		}
		if err != nil {
			i.logger.Warn("failed to write workspace setting", zap.Error(err))
			return nil, db.Error(err)
		}
		value := ""
		if c.Value != nil {
			value = *c.Value
		}
		if _, err = i.adminLogs.Create(ctx, adminlogs.CreateParams{
			Admin:       actor,
			Action:      repository.AdminLogActionUpdate,
			SubjectType: repository.AdminLogSubjectTypeWorkspace,
			SubjectID:   workspace.String(),
			Metadata:    map[string]string{"setting": string(c.Key), "value": value},
		}, tx[0]); err != nil {
			return nil, fmt.Errorf("failed to record the setting change: %w", err)
		}
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	for _, c := range normalized {
		ChangesTotal.Inc(string(c.Key))
	}
	i.store.Delete(ctx, cacheKey(workspace.String()))
	return i.List(ctx, workspace)
}

// Preview checks changes as [Instance.Set] does and returns them in their
// stored form, without saving anything: a value equal to its default
// comes back as a reset (nil).
func (i *Instance) Preview(ctx context.Context, workspace types.IDV7, changes []Change) ([]Change, error) {
	ent, err := i.plans.Entitlements(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	normalized := make([]Change, 0, len(changes))
	for _, c := range changes {
		n, errNorm := i.normalize(ctx, c, ent)
		if errNorm != nil {
			return nil, errNorm
		}
		normalized = append(normalized, n)
	}
	return normalized, nil
}

// normalize validates a change against the instance caps and the
// workspace's plan, and turns a value equal to the default into a reset.
func (i *Instance) normalize(ctx context.Context, c Change, ent plans.Entitlements) (Change, error) {
	s, ok := getSpec(c.Key)
	if !ok {
		return Change{}, &SettingError{Key: c.Key, Err: ErrUnknownSetting}
	}
	if c.Value == nil {
		return c, nil
	}
	var value string
	switch s.kind {
	case KindInt:
		v, err := i.normalizeInt(ctx, s, *c.Value, ent)
		if errors.Is(err, ErrInvalidValue) || errors.Is(err, ErrNotInPlan) {
			return Change{}, &SettingError{Key: c.Key, Err: err}
		}
		if err != nil {
			return Change{}, err
		}
		value = v
	case KindBool:
		v, err := i.normalizeBool(ctx, s, *c.Value, ent)
		if errors.Is(err, ErrInvalidValue) || errors.Is(err, ErrNotInPlan) || errors.Is(err, ErrOffOnInstance) {
			return Change{}, &SettingError{Key: c.Key, Err: err}
		}
		if err != nil {
			return Change{}, err
		}
		value = v
	case KindString:
		v, valid := s.Normalize(*c.Value)
		if !valid {
			return Change{}, &SettingError{Key: c.Key, Err: ErrInvalidValue}
		}
		value = v
	}
	if value == s.defaultString() {
		return Change{Key: c.Key}, nil
	}
	return Change{Key: c.Key, Value: &value}, nil
}

// normalizeBool checks a bool value (ErrInvalidValue), and that a setting
// turned on is available: included in the plan (ErrNotInPlan) and not
// turned off on the instance (ErrOffOnInstance).
func (i *Instance) normalizeBool(ctx context.Context, s *spec, raw string, ent plans.Entitlements) (string, error) {
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return "", ErrInvalidValue
	}
	if !v {
		return strconv.FormatBool(v), nil
	}
	reason, err := i.unavailable(ctx, s, ent)
	if err != nil {
		return "", err
	}
	switch reason {
	case UnavailablePlan:
		return "", ErrNotInPlan
	case UnavailableInstance:
		return "", ErrOffOnInstance
	}
	return strconv.FormatBool(v), nil
}

// normalizeInt checks an int value against its minimum, its cap and its
// step (ErrInvalidValue) and the plan's limit (ErrNotInPlan).
func (i *Instance) normalizeInt(ctx context.Context, s *spec, raw string, ent plans.Entitlements) (string, error) {
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return "", ErrInvalidValue
	}
	capValue, err := i.capOf(ctx, s)
	if err != nil {
		return "", err
	}
	if v < s.Min || v > capValue || s.Step > 0 && v%s.Step != 0 {
		return "", ErrInvalidValue
	}
	if s.PlanLimit != "" {
		if limit, limited := ent.Limit(s.PlanLimit); limited && v > limit {
			return "", ErrNotInPlan
		}
	}
	return strconv.FormatInt(v, 10), nil
}
