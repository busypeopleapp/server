package settings

import (
	"context"
	"fmt"
	"net/url"
	"unicode/utf8"

	"busypeople.tech/server/internal/pkg/i18n"
)

const (
	// CommonCategory is the category key for common settings.
	CommonCategory Key = "common"
	// CommonInsecureMode defines whether the application should use insecure protocols (HTTP, no TLS, etc.)
	// Setting type: bool.
	CommonInsecureMode Key = "common.insecure_mode"
	// CommonAppDomain defines the domain for the application.
	// Setting type: string.
	CommonAppDomain Key = "common.app_domain"
	// CommonAdminContact is how workspace admins reach the instance
	// administrators: an email address, a phone number, anything. Empty, no
	// contact is given. Only workspace admins read it. Relative to its
	// category, as new keys are.
	// Setting type: string.
	CommonAdminContact Key = "admin_contact"
	// MaxAdminContactLength is the most characters of CommonAdminContact.
	MaxAdminContactLength = 500
	// CommonRootRedirect is where the web app sends the visitors of the bare
	// domain (https://<domain>), which serves neither a workspace nor the
	// instance admin UI (admin.<domain>): an absolute http or https URL.
	// Setting type: string.
	CommonRootRedirect Key = "root_redirect"
	// DefaultRootRedirect is the default of CommonRootRedirect.
	DefaultRootRedirect = "https://busypeople.app"
)

func init() {
	if err := RegisterCategory(
		CategoryRegisterParams{
			Key: CommonCategory,
			Title: i18n.DefaultLocale.GetC(
				SETTING_CATEGORY_TITLE_CONTEXT,
				"Common",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_CATEGORY_DESCRIPTION_CONTEXT,
				"Common application settings",
			),
		},
	); err != nil {
		panic(err)
	}

	if err := Register(
		RegisterParams{
			Key:      CommonInsecureMode,
			Category: CommonCategory,
			Default:  false,
			Public:   true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Insecure mode",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"Should use insecure protocols (HTTP, no TLS, etc.)",
			),
		},
		RegisterParams{
			Key:      CommonAppDomain,
			Category: CommonCategory,
			Default:  "busypeople.app",
			Public:   true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Application domain",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"Domain for the application: workspaces are served at https://<slug>.<domain>, the instance administration at https://admin.<domain>",
			),
			Validator: func(_ context.Context, _ *Instance, value any) error {
				v, _ := value.(string)
				_, err := url.Parse(fmt.Sprintf("https://%s/", v))
				if err != nil {
					return fmt.Errorf("invalid domain: %w", err)
				}
				return nil
			},
		},
		RegisterParams{
			Key:      CommonAdminContact,
			Category: CommonCategory,
			Default:  "",
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Instance administrator contact",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"How workspace admins can reach the instance administrators if needed: an email address, a phone number, anything. Only workspace admins see it. Empty, no contact is given",
			),
			Validator: func(_ context.Context, _ *Instance, value any) error {
				v, _ := value.(string)
				if utf8.RuneCountInString(v) > MaxAdminContactLength {
					return i18n.DefaultLocale.Errorf("give at most %d characters", MaxAdminContactLength)
				}
				return nil
			},
		},
		RegisterParams{
			Key:      CommonRootRedirect,
			Category: CommonCategory,
			Default:  DefaultRootRedirect,
			Public:   true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Redirection of the bare domain",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"Where visitors of https://<domain> are sent: the domain itself serves neither a workspace nor the administration",
			),
			Validator: func(_ context.Context, _ *Instance, value any) error {
				v, _ := value.(string)
				u, err := url.Parse(v)
				if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
					return i18n.DefaultLocale.Errorf("give an absolute http or https address")
				}
				return nil
			},
		},
	); err != nil {
		panic(err)
	}
}
