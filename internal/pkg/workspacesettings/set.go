package workspacesettings

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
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
// stored as a reset (but with [RegisterParams.KeepDefault]). Each change is written to the admin log with `actor`.
// Returns the workspace's settings after the change.
func (i *Instance) Set(
	ctx context.Context,
	workspace types.IDV7,
	changes []Change,
	actor *types.IDV7,
) ([]Setting, error) {
	normalized, err := i.normalizeAll(ctx, workspace, changes)
	if err != nil {
		return nil, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	if err = i.write(ctx, tx[0], workspace, normalized, actor); err != nil {
		return nil, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	for _, c := range normalized {
		ChangesTotal.Inc(string(c.Key))
	}
	i.Forget(ctx, workspace)
	return i.List(ctx, workspace)
}

// SetTx is [Instance.Set] in the caller's transaction, for a change made
// with others: the workspace may have been created in it. Once it is
// committed, the caller drops the cached settings with [Instance.Forget].
func (i *Instance) SetTx(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	changes []Change,
	actor *types.IDV7,
) error {
	normalized, err := i.normalizeAll(ctx, workspace, changes)
	if err != nil {
		return err
	}
	if err = i.write(ctx, tx, workspace, normalized, actor); err != nil {
		return err
	}
	for _, c := range normalized {
		ChangesTotal.Inc(string(c.Key))
	}
	return nil
}

// SetIfUnset sets a setting nobody ever set in the workspace, in the caller's
// transaction, and answers its stored value: another one when it was set
// already, which stays. For a setting with [RegisterParams.KeepDefault], whose
// default may be a choice. No admin is behind the change in the admin log.
// Once it is committed, the caller drops the cached settings with
// [Instance.Forget].
func (i *Instance) SetIfUnset(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	key Key,
	value string,
) (string, error) {
	c, err := i.normalize(ctx, workspace, Change{Key: key, Value: &value})
	if err != nil {
		return "", err
	}
	if c.Value == nil {
		return value, nil
	}
	stored, err := i.db.Write().GetRepository().WithTx(tx).InsertWorkspaceSetting(
		ctx, &repository.InsertWorkspaceSettingParams{Workspace: workspace, Key: string(key), Value: *c.Value})
	if err != nil {
		i.logger.Warn("failed to write workspace setting", zap.Error(err))
		return "", db.Error(err)
	}
	if !stored.Inserted {
		return stored.Value, nil
	}
	if err = i.log(ctx, tx, workspace, key, *c.Value, nil); err != nil {
		return "", err
	}
	ChangesTotal.Inc(string(key))
	return stored.Value, nil
}

// Forget drops the cached settings of a workspace.
func (i *Instance) Forget(ctx context.Context, workspace types.IDV7) {
	i.store.Delete(ctx, cacheKey(workspace.String()))
}

// Preview checks changes as [Instance.Set] does and returns them in their
// stored form, without saving anything: a value equal to its default
// comes back as a reset (nil), but with [RegisterParams.KeepDefault].
func (i *Instance) Preview(ctx context.Context, workspace types.IDV7, changes []Change) ([]Change, error) {
	return i.normalizeAll(ctx, workspace, changes)
}

// write stores normalized changes in `tx`, each with its admin log entry.
func (i *Instance) write(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	changes []Change,
	actor *types.IDV7,
) error {
	q := i.db.Write().GetRepository().WithTx(tx)
	for _, c := range changes {
		var err error
		value := ""
		if c.Value == nil {
			err = q.DeleteWorkspaceSetting(ctx, &repository.DeleteWorkspaceSettingParams{
				Workspace: workspace,
				Key:       string(c.Key),
			})
		} else {
			value = *c.Value
			err = q.UpsertWorkspaceSetting(ctx, &repository.UpsertWorkspaceSettingParams{
				Workspace: workspace,
				Key:       string(c.Key),
				Value:     value,
				UpdatedBy: types.NewNullIDV7FromIDV7(actor),
			})
		}
		if err != nil {
			i.logger.Warn("failed to write workspace setting", zap.Error(err))
			return db.Error(err)
		}
		if err = i.log(ctx, tx, workspace, c.Key, value, actor); err != nil {
			return err
		}
	}
	return nil
}

// log writes the admin log entry of a change, value empty for a reset.
func (i *Instance) log(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	key Key,
	value string,
	actor *types.IDV7,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       actor,
		Action:      repository.AdminLogActionUpdate,
		SubjectType: repository.AdminLogSubjectTypeWorkspace,
		SubjectID:   workspace.String(),
		Metadata:    map[string]string{"setting": string(key), "value": value},
	}, tx); err != nil {
		return fmt.Errorf("failed to record the setting change: %w", err)
	}
	return nil
}

// normalizeAll normalizes every change, or returns the error of the first
// one refused.
func (i *Instance) normalizeAll(ctx context.Context, workspace types.IDV7, changes []Change) ([]Change, error) {
	normalized := make([]Change, 0, len(changes))
	for _, c := range changes {
		n, err := i.normalize(ctx, workspace, c)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, n)
	}
	return normalized, nil
}

// normalize validates a change against the instance caps and the
// workspace's plan, and turns a value equal to the default into a reset
// (but with [RegisterParams.KeepDefault]).
// The plan is only read for a setting that depends on it: one of a
// workspace whose creation is not committed yet would be cached as none.
func (i *Instance) normalize(ctx context.Context, workspace types.IDV7, c Change) (Change, error) {
	s, ok := getSpec(c.Key)
	if !ok {
		return Change{}, &SettingError{Key: c.Key, Err: ErrUnknownSetting}
	}
	if c.Value == nil {
		return c, nil
	}
	ent, errPlan := i.entitlements(ctx, workspace, s)
	if errPlan != nil {
		return Change{}, errPlan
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
	if value == s.defaultString() && !s.KeepDefault {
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
