package settings

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/go-playground/validator/v10"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

const (
	// SETTING_TITLE_CONTEXT is the i18n context for setting titles.
	//
	//nolint:revive,staticcheck // Exception for xgettext
	SETTING_TITLE_CONTEXT = "setting title"
	// SETTING_DESCRIPTION_CONTEXT is the i18n context for setting descriptions.
	//
	//nolint:revive,staticcheck // Exception for xgettext
	SETTING_DESCRIPTION_CONTEXT = "setting description"
	// SETTING_WARNING_CONTEXT is the i18n context for setting warnings.
	//
	//nolint:revive,staticcheck // Exception for xgettext
	SETTING_WARNING_CONTEXT = "setting warning"
	// SETTING_CATEGORY_TITLE_CONTEXT is the i18n context for category titles.
	//
	//nolint:revive,staticcheck // Exception for xgettext
	SETTING_CATEGORY_TITLE_CONTEXT = "setting category title"
	// SETTING_CATEGORY_DESCRIPTION_CONTEXT is the i18n context for category descriptions.
	//
	//nolint:revive,staticcheck // Exception for xgettext
	SETTING_CATEGORY_DESCRIPTION_CONTEXT = "setting category description"
)

var (
	// ErrAlreadyRegistered is returned when trying to register a setting or category that is already registered.
	ErrAlreadyRegistered = errors.New("setting already registered")
	// ErrUnknown is returned when trying to use an unregistered setting.
	ErrUnknown = errors.New("unknown setting")
	// ErrUnknownCategory is returned when trying to use an unregistered category.
	ErrUnknownCategory = errors.New("unknown category")
	// ErrUnhandledType is returned when the setting type is not handled.
	ErrUnhandledType = errors.New("unhandled setting type")
	// ErrInvalidValue is returned when trying to set an invalid value.
	ErrInvalidValue = errors.New("invalid value")
	// ErrInvalidSpec is returned when trying to register a setting with invalid specifications.
	ErrInvalidSpec = errors.New("invalid specifications")
)

// ValidatorFunc is a function that validates a setting value.
type ValidatorFunc func(ctx context.Context, settings *Instance, value any) error

// CategoryRegisterParams contains a category registration param.
type CategoryRegisterParams struct {
	// Key is the category key. Must not contain dots.
	Key Key `validate:"setting_category_key"`
	// Title is a short title for the category.
	Title string `validate:"required,min=3,max=64"`
	// Description is a description of the category.
	Description string `validate:"omitempty,not_only_spaces"`
}

// Category contains a setting category.
type Category struct {
	CategoryRegisterParams

	settings map[Key]*Specs
}

// RegisterParams contains a setting registration param.
type RegisterParams struct {
	// Key is the setting key.
	Key Key `validate:"setting_key"`
	// Category is the category key this setting belongs to.
	Category Key `validate:"setting_key"`
	// Default is the default value.
	Default any
	// Title is a short title for the setting.
	Title string `validate:"required,min=3,max=64"`
	// Description is a description of the setting.
	Description string `validate:"omitempty,not_only_spaces"`
	// Warning is a warning about the setting impacts.
	Warning string `validate:"omitempty,not_only_spaces"`
	// Sensitive tells that the data is sensitive (password, tokens, etc).
	// Sensitive values won't be exposed to anyone but instance admins.
	Sensitive bool `validate:"excluded_with=Public"`
	// Public tells data is public and will be exposed to anyone.
	Public bool `validate:"excluded_with=Sensitive"`
	// Multiline tells that a string value spans lines (a PEM key): clients
	// edit it in a text area.
	Multiline bool
	// Min is the lowest value allowed, of the type of Default (a number, a
	// duration or a time); nil for none. Set is refused below it, and
	// clients are told about it.
	Min any
	// Max is the highest value allowed, as Min.
	Max any
	// Values are the only values allowed, of the type of Default, which is
	// one of them; nil for any value of the type. Set is refused outside
	// them, and clients offer them.
	Values []Choice
	// Validator is an optional validator of the setting value.
	// It is called before setting the value in the database.
	// If it returns an error, the value is not set.
	Validator ValidatorFunc `json:"-"`
}

// Specs contains a setting specifications.
type Specs struct {
	RegisterParams

	// Type is the setting type.
	Type repository.SettingType

	defstrval string
	limits    limits
}

// Setting represents a setting.
type Setting struct {
	Specs

	// Value is the current as string.
	// If setting is sensitive, it may be empty unless asked.
	Value string
	// Default value as string.
	Default string
	// LastEdited is when the setting was last edited, nil if never edited.
	LastEdited *time.Time
}

// RegisterCategory registers new setting categories.
func RegisterCategory(categories ...CategoryRegisterParams) error {
	listMtx.Lock()
	defer listMtx.Unlock()
	for _, cat := range categories {
		if err := specsValidator.Struct(cat); err != nil {
			return fmt.Errorf("%s: %w: %w", string(cat.Key), ErrInvalidSpec, err)
		}
		if _, ok := list[cat.Key]; ok {
			return fmt.Errorf("%s: %w", string(cat.Key), ErrAlreadyRegistered)
		}
		list[cat.Key] = &Category{
			CategoryRegisterParams: cat,
			settings:               make(map[Key]*Specs),
		}
	}
	return nil
}

// UnregisterCategory removes a category and all its settings from the registry.
// Intended for test cleanup.
func UnregisterCategory(key Key) {
	listMtx.Lock()
	defer listMtx.Unlock()
	delete(list, key)
}

// Register registers a new setting.
func Register(settings ...RegisterParams) error {
	listMtx.Lock()
	defer listMtx.Unlock()
	for _, spec := range settings {
		if err := specsValidator.Struct(spec); err != nil {
			return fmt.Errorf("%s: %w: %w", string(spec.Key), ErrInvalidSpec, err)
		}

		cat, catOK := list[spec.Category]
		if !catOK {
			return fmt.Errorf("%s: %w: %s", string(spec.Key), ErrUnknownCategory, string(spec.Category))
		}

		if _, exists := cat.settings[spec.Key]; exists {
			return fmt.Errorf("%s: %w", string(spec.Key), ErrAlreadyRegistered)
		}

		strVal, typ, _, err := ParseValue(spec.Default)
		if err != nil {
			return fmt.Errorf("%s: %w", string(spec.Key), err)
		}
		lim, err := newLimits(spec)
		if err != nil {
			return fmt.Errorf("%s: %w", string(spec.Key), err)
		}

		cat.settings[spec.Key] = &Specs{
			RegisterParams: spec,
			Type:           typ,
			defstrval:      strVal,
			limits:         lim,
		}
	}
	return nil
}

// IsRegistered checks if a setting is registered.
func IsRegistered(category, key Key) bool {
	listMtx.RLock()
	defer listMtx.RUnlock()
	cat, ok := list[category]
	if !ok {
		return false
	}
	_, ok = cat.settings[key]
	return ok
}

// GetSpecs gets a setting specifications.
// If key is invalid, ErrInvalidKey is returned.
// If category is unknown, ErrUnknownCategory is returned.
// If key is unknown, ErrUnknown is returned.
func GetSpecs(category, key Key) (*Specs, error) {
	if err := category.Valid(); err != nil {
		return nil, err
	}
	if err := key.Valid(); err != nil {
		return nil, err
	}
	listMtx.RLock()
	defer listMtx.RUnlock()
	cat, ok := list[category]
	if !ok {
		return nil, fmt.Errorf("%s: %w", string(category), ErrUnknownCategory)
	}
	specs, ok := cat.settings[key]
	if !ok {
		return nil, fmt.Errorf("%s: %w", string(key), ErrUnknown)
	}
	res := &Specs{}
	*res = *specs
	return res, nil
}

// GetCategory returns the category registration params for a given category key.
// Returns ErrUnknownCategory if the category is not found.
func GetCategory(key Key) (*CategoryRegisterParams, error) {
	if err := key.Valid(); err != nil {
		return nil, err
	}
	listMtx.RLock()
	defer listMtx.RUnlock()
	cat, ok := list[key]
	if !ok {
		return nil, fmt.Errorf("%s: %w", string(key), ErrUnknownCategory)
	}
	res := cat.CategoryRegisterParams
	return &res, nil
}

// ListCategories returns all registered category params.
func ListCategories() []CategoryRegisterParams {
	listMtx.RLock()
	defer listMtx.RUnlock()
	res := make([]CategoryRegisterParams, 0, len(list))
	for _, cat := range list {
		res = append(res, cat.CategoryRegisterParams)
	}
	return res
}

// Inspect returns a setting with full metadata, nil if not exists.
// Intended for admin REST routes — use typed getters for application code.
// If forceGetValue is true, value is set even if sensitive.
func (i *Instance) Inspect(ctx context.Context, category, key Key, forceGetValue ...bool) *Setting {
	listMtx.RLock()
	defer listMtx.RUnlock()
	cat, ok := list[category]
	if !ok {
		return nil
	}
	v, ok := cat.settings[key]
	if !ok {
		return nil
	}
	forceValue := len(forceGetValue) > 0 && forceGetValue[0]
	dbRows := i.fetchRows(ctx, []string{string(FullKey(category, key))})
	row, inDB := dbRows[string(FullKey(category, key))]
	s, ok := i.buildSetting(v, row, inDB, forceValue)
	if !ok {
		return nil
	}
	return s
}

// InspectAll returns all settings with full metadata, grouped by category key.
// Intended for admin REST routes — use typed getters for application code.
// If forceGetValue is true, value is set even if sensitive.
func (i *Instance) InspectAll(ctx context.Context, onlyModified bool, forceGetValue ...bool) map[Key][]*Setting {
	listMtx.RLock()
	defer listMtx.RUnlock()

	forceValue := len(forceGetValue) > 0 && forceGetValue[0]

	// Collect all keys to fetch metadata (LastEdited) from DB.
	keysToFetch := make([]string, 0)
	for catKey, cat := range list {
		for k := range cat.settings {
			keysToFetch = append(keysToFetch, string(FullKey(catKey, k)))
		}
	}

	// Bulk fetch all settings from DB in one query.
	dbValues := i.fetchRows(ctx, keysToFetch)

	res := make(map[Key][]*Setting)
	for catKey, cat := range list {
		for k, v := range cat.settings {
			dbVal, inDB := dbValues[string(FullKey(catKey, k))]
			// A row in the settings table only exists when an admin
			// explicitly called Set, so presence in DB is the modification
			// signal. We don't gate on updated_at: rows persisted before
			// that column was set on INSERT (or by older versions of this
			// code) carry a NULL updated_at and would otherwise be
			// silently filtered out.
			if onlyModified && !inDB {
				continue
			}
			s, ok := i.buildSetting(v, dbVal, inDB, forceValue)
			if !ok {
				continue
			}
			res[catKey] = append(res[catKey], s)
		}
	}
	return res
}

// buildSetting constructs a Setting from specs and an optional DB row.
// It populates the value (decrypting if needed) unless the setting is sensitive
// and forceValue is false. Returns nil and false on decryption/type errors.
func (i *Instance) buildSetting(specs *Specs, row *repository.Setting, inDB bool, forceValue bool) (*Setting, bool) {
	s := &Setting{
		Specs:   *specs,
		Default: specs.defstrval,
	}
	if inDB {
		s.LastEdited = db.ToTimePTR(row.UpdatedAt)
	}
	if specs.Sensitive && !forceValue {
		return s, true
	}
	if !inDB {
		s.Value = specs.defstrval
		return s, true
	}
	val, ok := i.resolveRowValue(specs, row)
	if !ok {
		return nil, false
	}
	s.Value = val
	return s, true
}

// resolveRowValue extracts the string value from a DB row, decrypting if needed.
// Returns the value and true on success, or empty string and false on error.
func (i *Instance) resolveRowValue(specs *Specs, row *repository.Setting) (string, bool) {
	if !row.Value.Valid {
		return specs.defstrval, true
	}
	if row.Type != specs.Type {
		i.logger.Error("setting type mismatch",
			zap.String("key", string(specs.Key)),
			zap.String("expected", string(specs.Type)),
			zap.String("got", string(row.Type)),
		)
		return "", false
	}
	strVal, err := i.Decrypt(specs, row.Value.String)
	if err != nil {
		i.logger.Error("failed to decrypt setting value", zap.String("key", string(specs.Key)), zap.Error(err))
		return "", false
	}
	return strVal, true
}

// fetchRows fetches all settings matching the given keys in a single DB query.
// Returns a map of Key -> *repository.Setting for rows found in the database.
func (i *Instance) fetchRows(ctx context.Context, keys []string) map[string]*repository.Setting {
	if len(keys) == 0 {
		return nil
	}
	rows, err := i.db.Read().GetRepository().SelectSettings(ctx, keys)
	if err != nil && !db.IsErrNotFound(err) {
		i.logger.Error("failed to bulk fetch settings", zap.Error(err))
		return nil
	}
	result := make(map[string]*repository.Setting, len(rows))
	for _, row := range rows {
		result[row.Key] = row
	}
	return result
}

var (
	list    = make(map[Key]*Category)
	listMtx = sync.RWMutex{}

	specsValidator = newSpecsValidator()
)

func newSpecsValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())

	if err := v.RegisterValidation("setting_key", func(fl validator.FieldLevel) bool {
		key, ok := reflect.TypeAssert[Key](fl.Field())
		if !ok {
			return false
		}
		return key.Valid() == nil
	}); err != nil {
		panic(err)
	}

	if err := v.RegisterValidation("setting_category_key", func(fl validator.FieldLevel) bool {
		key, ok := reflect.TypeAssert[Key](fl.Field())
		if !ok {
			return false
		}
		return key.Valid() == nil && !strings.Contains(string(key), ".")
	}); err != nil {
		panic(err)
	}

	if err := v.RegisterValidation("not_only_spaces", func(fl validator.FieldLevel) bool {
		return strings.TrimSpace(fl.Field().String()) != ""
	}); err != nil {
		panic(err)
	}

	return v
}
