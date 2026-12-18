package mermaid

import (
	"context"
	"errors"
	"path/filepath"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

const (
	// SettingsCategory is the instance settings category of diagrams.
	SettingsCategory settings.Key = "mermaid"
	// SettingsBinaryPath is the path of mermaid-cli (`mmdc`); empty looks
	// it up in PATH.
	SettingsBinaryPath settings.Key = "binary_path"
)

// errBinaryPath is returned for a mermaid-cli path that is not an absolute
// path to an executable file.
var errBinaryPath = errors.New("value must be the absolute path of an executable file")

// binaryPath checks the mermaid-cli path: empty, or an absolute path to an
// executable file.
func binaryPath(_ context.Context, _ *settings.Instance, value any) error {
	path, _ := value.(string)
	if path == "" {
		return nil
	}
	if !filepath.IsAbs(path) || !executable(path) {
		return errBinaryPath
	}
	return nil
}

func init() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Diagrams"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"How Mermaid diagrams are drawn in document exports",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsBinaryPath,
		Category: SettingsCategory,
		Default:  "",
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "mermaid-cli path"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Absolute path of mermaid-cli (mmdc), which draws diagrams in HTML, PDF and Word exports; empty looks for mmdc in the server's PATH. Without it, exports show a placeholder",
		),
		Warning: i18n.DefaultLocale.GetC(
			settings.SETTING_WARNING_CONTEXT,
			"The server runs this program on every export with diagrams: only point it at mermaid-cli",
		),
		Validator: binaryPath,
	}); err != nil {
		panic(err)
	}
}
