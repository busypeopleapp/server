package testhelpers

import (
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
)

// TestSettingOption is a functional option for NewTestSetting.
type TestSettingOption func(*settings.Setting)

// NewTestSetting creates a Setting with the given key and type, and applies any options.
func NewTestSetting(key string, typ repository.SettingType, opts ...TestSettingOption) *settings.Setting {
	s := &settings.Setting{
		Key:  settings.Key(key),
		Type: typ,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// NewTestSpecs creates a Specs with the given sensitive flag.
func NewTestSpecs(sensitive bool) *settings.Specs {
	return &settings.Specs{
		Sensitive: sensitive,
	}
}

// WithValue sets the setting's current value.
func WithValue(v string) TestSettingOption {
	return func(s *settings.Setting) { s.Value = v }
}

// WithDefault sets the setting's default value as string.
func WithDefault(v string) TestSettingOption {
	return func(s *settings.Setting) { s.Default = v }
}

// WithTypedDefault sets the typed default value on RegisterParams.
func WithTypedDefault(v any) TestSettingOption {
	return func(s *settings.Setting) { s.Specs.RegisterParams.Default = v }
}

// WithTitle sets the setting title.
func WithTitle(v string) TestSettingOption {
	return func(s *settings.Setting) { s.Title = v }
}

// WithDescription sets the setting description.
func WithDescription(v string) TestSettingOption {
	return func(s *settings.Setting) { s.Description = v }
}

// WithWarning sets the setting warning.
func WithWarning(v string) TestSettingOption {
	return func(s *settings.Setting) { s.Warning = v }
}

// WithSensitive marks the setting as sensitive.
func WithSensitive() TestSettingOption {
	return func(s *settings.Setting) { s.Sensitive = true }
}

// WithCategory sets the setting's category key.
func WithCategory(key settings.Key) TestSettingOption {
	return func(s *settings.Setting) { s.Category = key }
}

// WithPublic marks the setting as public.
func WithPublic() TestSettingOption {
	return func(s *settings.Setting) { s.Public = true }
}

// WithLastEdited sets the last edited time.
func WithLastEdited(t *time.Time) TestSettingOption {
	return func(s *settings.Setting) { s.LastEdited = t }
}
