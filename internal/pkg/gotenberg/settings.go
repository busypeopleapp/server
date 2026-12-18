package gotenberg

import (
	"context"
	"errors"
	"net/url"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

const (
	// SettingsCategory is the instance settings category of PDF exports.
	SettingsCategory settings.Key = "gotenberg"
	// SettingsURL is the base URL of the Gotenberg service; empty disables
	// PDF exports.
	SettingsURL settings.Key = "url"
	// SettingsTimeout is the longest conversion.
	SettingsTimeout settings.Key = "timeout"
	// minTimeout and maxTimeout bound the conversion timeout.
	minTimeout = time.Second
	maxTimeout = 10 * time.Minute
	// defaultTimeout is the conversion timeout by default.
	defaultTimeout = time.Minute
)

var (
	// errURL is returned for a Gotenberg URL that is not an http(s) URL.
	errURL = errors.New("value must be an http or https URL")
	// errTimeout is returned for a timeout out of bounds.
	errTimeout = errors.New("value must be a duration from 1 second to 10 minutes")
)

// serviceURL checks the Gotenberg URL: empty, or an http(s) URL with a
// host.
func serviceURL(_ context.Context, _ *settings.Instance, value any) error {
	s, _ := value.(string)
	if s == "" {
		return nil
	}
	if !validURL(s) {
		return errURL
	}
	return nil
}

// timeout checks the conversion timeout: from 1 second to 10 minutes.
func timeout(_ context.Context, _ *settings.Instance, value any) error {
	d, ok := value.(time.Duration)
	if !ok || d < minTimeout || d > maxTimeout {
		return errTimeout
	}
	return nil
}

// validURL tells whether s is an http(s) URL with a host.
func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func init() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "PDF exports"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"How documents are converted to PDF",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsURL,
		Category: SettingsCategory,
		Default:  "",
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Gotenberg URL"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Base URL of the Gotenberg service that converts document exports to PDF, like http://gotenberg:3000; empty, PDF exports are not offered",
		),
		Warning: i18n.DefaultLocale.GetC(
			settings.SETTING_WARNING_CONTEXT,
			"The server sends the exported pages to this service: Gotenberg has no authentication, keep it on a private network",
		),
		Validator: serviceURL,
	}, settings.RegisterParams{
		Key:      SettingsTimeout,
		Category: SettingsCategory,
		Default:  defaultTimeout,
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Conversion timeout"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Longest conversion of a document to PDF, from 1 second to 10 minutes; a longer one fails",
		),
		Validator: timeout,
	}); err != nil {
		panic(err)
	}
}
