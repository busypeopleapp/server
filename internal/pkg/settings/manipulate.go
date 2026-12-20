package settings

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Set updates a setting in the database, publishes an update notification and
// records an audit log entry. The three writes happen in a single transaction;
// caches are invalidated after a successful commit.
func (i *Instance) Set(ctx context.Context, category, key Key, value any) error {
	specs, strVal, err := i.validateSet(ctx, category, key, value)
	if err != nil {
		return err
	}

	params, err := i.buildUpsertParams(category, key, specs, strVal)
	if err != nil {
		return err
	}

	if err = i.persistSet(ctx, Key(params.Key), params, auditValue(specs, strVal)); err != nil {
		return err
	}

	ChangesTotal.Inc(string(category))
	i.invalidateSetCache(ctx, category, key)
	return nil
}

// ParseValue parses a value into :
// - Its string representation
// - Its repos type value
// - Its parser from string.
func ParseValue(v any) (string, repository.SettingType, func(v string) (any, error), error) {
	switch vv := v.(type) {
	case bool:
		return strconv.FormatBool(vv), repository.SettingTypeBool, parseBool, nil
	case float32:
		return fmt.Sprintf("%f", vv), repository.SettingTypeFloat32, parseFloat(32), nil
	case float64:
		return fmt.Sprintf("%f", vv), repository.SettingTypeFloat64, parseFloat(64), nil
	case int8:
		return strconv.FormatInt(int64(vv), 10), repository.SettingTypeInt8, parseInt(8), nil
	case int16:
		return strconv.FormatInt(int64(vv), 10), repository.SettingTypeInt16, parseInt(16), nil
	case int32:
		return strconv.FormatInt(int64(vv), 10), repository.SettingTypeInt32, parseInt(32), nil
	case int64:
		return strconv.FormatInt(vv, 10), repository.SettingTypeInt64, parseInt(64), nil
	case string:
		return vv, repository.SettingTypeString, parseString, nil
	case time.Duration:
		return strconv.FormatInt(vv.Nanoseconds(), 10), repository.SettingTypeDuration, parseDuration, nil
	case time.Time:
		return strconv.FormatInt(vv.UnixMilli(), 10), repository.SettingTypeTime, parseTime, nil
	case uint8:
		return strconv.FormatUint(uint64(vv), 10), repository.SettingTypeUint8, parseUint(8), nil
	case uint16:
		return strconv.FormatUint(uint64(vv), 10), repository.SettingTypeUint16, parseUint(16), nil
	case uint32:
		return strconv.FormatUint(uint64(vv), 10), repository.SettingTypeUint32, parseUint(32), nil
	case uint64:
		return strconv.FormatUint(vv, 10), repository.SettingTypeUint64, parseUint(64), nil
	case types.NullIDV7:
		if vv.Valid {
			return vv.IDV7.String(), repository.SettingTypeNullUuid, parseNullIDV7, nil
		}
		return NullIDStr, repository.SettingTypeNullUuid, parseNullIDV7, nil
	case types.IDV7:
		return vv.String(), repository.SettingTypeUuid, parseIDV7, nil
	}
	return "", repository.SettingType(""), nil, fmt.Errorf("%w: %T", ErrUnhandledType, v)
}

// validateSet checks the value against the registered setting specs and
// returns the specs alongside the parsed string representation.
func (i *Instance) validateSet(
	ctx context.Context,
	category, key Key,
	value any,
) (*Specs, string, error) {
	specs, err := GetSpecs(category, key)
	if err != nil {
		return nil, "", err
	}
	strVal, typ, _, err := ParseValue(value)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidValue, err)
	}
	if specs.Type != typ {
		return nil, "", fmt.Errorf("%w: expected setting type %v, got %v", ErrInvalidValue, specs.Type, typ)
	}
	if err = specs.limits.check(specs.RegisterParams, strVal, value); err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidValue, err)
	}
	if specs.Validator != nil {
		if errValidator := specs.Validator(ctx, i, value); errValidator != nil {
			return nil, "", fmt.Errorf("%w: validator failed: %w", ErrInvalidValue, errValidator)
		}
	}
	return specs, strVal, nil
}

// buildUpsertParams produces the UpsertSetting parameters. A value matching
// the registered default is stored as NULL; sensitive values are encrypted.
func (i *Instance) buildUpsertParams(
	category, key Key,
	specs *Specs,
	strVal string,
) (*repository.UpsertSettingParams, error) {
	params := &repository.UpsertSettingParams{
		Key:  string(FullKey(category, key)),
		Type: specs.Type,
	}
	if strVal == specs.defstrval {
		return params, nil
	}
	encrypted, err := i.Crypt(specs, strVal)
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt setting value: %w", err)
	}
	params.Value = db.FromString(encrypted)
	return params, nil
}

// persistSet upserts the setting, publishes the update message via the outbox
// and records the audit log entry, with its metadata — all in a single
// transaction. Any failure rolls the whole change back. `key` is the full
// key, `<category>.<key>`: what the message and the audit log name.
func (i *Instance) persistSet(
	ctx context.Context,
	key Key,
	params *repository.UpsertSettingParams,
	metadata map[string]string,
) error {
	tx, err := i.db.Write().GetConn().Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func(errp *error) {
		if *errp == nil {
			return
		}
		if errRollback := tx.Rollback(ctx); errRollback != nil {
			i.logger.Warn("failed to rollback transaction", zap.Error(errRollback))
		}
	}(&err)

	if err = i.db.Write().GetRepository().WithTx(tx).UpsertSetting(ctx, params); err != nil {
		return fmt.Errorf("failed to set setting in database: %w", err)
	}

	if _, err = i.broker.Publish(
		ctx,
		broker.ChannelSettings,
		messages.NewSettingUpdated(string(key)),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to publish settings updated message: %w", err)
	}

	if _, err = i.adminLogs.Create(
		ctx,
		adminlogs.CreateParams{
			Admin:       authctx.GetUserID(ctx),
			Action:      repository.AdminLogActionUpdate,
			SubjectType: repository.AdminLogSubjectTypeSetting,
			SubjectID:   string(key),
			Metadata:    metadata,
		},
		tx,
	); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// auditValue is the audit log metadata of a new value: the value itself,
// never a sensitive one's.
func auditValue(specs *Specs, strVal string) map[string]string {
	if specs.Sensitive {
		return map[string]string{"sensitive": "true"}
	}
	return map[string]string{"value": strVal}
}

// invalidateSetCache drops the per-setting and the publics cache entries.
func (i *Instance) invalidateSetCache(ctx context.Context, category, key Key) {
	i.store.Delete(ctx, getSettingCacheKey(category, key))
	i.store.Delete(ctx, getPublicSettingCacheKey())
}

func (i *Instance) getCached(
	ctx context.Context,
	category, key Key,
	forceRefresh ...bool,
) (string, error) {
	specs, err := GetSpecs(category, key)
	if err != nil {
		return "", err
	}
	v := &repository.Setting{}

	if err = i.store.Once(
		ctx,
		getSettingCacheKey(category, key),
		&v,
		settingsCacheTTL,
		func(ctx context.Context) (any, error) {
			res, errGet := i.db.Read().GetRepository().SelectSetting(ctx, string(FullKey(category, key)))
			if errGet != nil && !db.IsErrNotFound(errGet) {
				return v, errGet
			}
			return res, nil
		},
		forceRefresh...,
	); err != nil {
		return "", err
	}

	if v.Key == "" {
		return specs.defstrval, nil
	}

	if !v.Value.Valid {
		return specs.defstrval, nil
	}

	if v.Type != specs.Type {
		return "", fmt.Errorf("expected setting type %v, got %v from database", specs.Type, v.Type)
	}

	strVal, err := i.Decrypt(specs, v.Value.String)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt setting value: %w", err)
	}

	return strVal, nil
}
