package signin

import (
	"context"
	"errors"
	"fmt"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// SettingsCategory is the instance settings category of the sign-in
// methods: auth, registered by the auth package (imported for its init to
// run first).
const SettingsCategory = auth.SettingsCategory

// WorkspacePassword is the workspace setting allowing email and password
// sign-ins.
const WorkspacePassword = connections.WorkspacePassword

// ErrNotConfigured is returned when turning a provider on without its
// credentials.
var ErrNotConfigured = errors.New("the provider's credentials are missing")

// The instance settings of a provider p.
const (
	keyClientID     = "client_id"
	keyClientSecret = "client_secret"
	keyTeamID       = "team_id"
	keyKeyID        = "key_id"
	keyPrivateKey   = "private_key"
)

// SettingMethod is the instance switch of a provider: `methods.<provider>`.
func SettingMethod(provider string) settings.Key {
	return settings.Key("methods." + provider)
}

// WorkspaceMethod is the workspace switch of a provider:
// `auth.methods.<provider>`, capped by the instance's.
func WorkspaceMethod(provider string) workspacesettings.Key {
	return workspacesettings.AuthCategory + workspacesettings.Key(".methods."+provider)
}

// credentialKeys are the instance settings a provider needs.
func credentialKeys(provider string) []settings.Key {
	if provider == ProviderApple {
		return []settings.Key{
			providerKey(provider, keyClientID),
			providerKey(provider, keyTeamID),
			providerKey(provider, keyKeyID),
			providerKey(provider, keyPrivateKey),
		}
	}
	return []settings.Key{providerKey(provider, keyClientID), providerKey(provider, keyClientSecret)}
}

func providerKey(provider, key string) settings.Key {
	return settings.Key(provider + "." + key)
}

// configured tells whether every credential of a provider is set.
func configured(ctx context.Context, s interface {
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}, provider string,
) (bool, error) {
	for _, key := range credentialKeys(provider) {
		v, err := s.GetString(ctx, SettingsCategory, key)
		if err != nil {
			return false, fmt.Errorf("failed to read %s: %w", key, err)
		}
		if v == "" {
			return false, nil
		}
	}
	return true, nil
}

// validateMethod refuses to turn a provider on without its credentials.
func validateMethod(provider string) settings.ValidatorFunc {
	return func(ctx context.Context, s *settings.Instance, value any) error {
		if on, ok := value.(bool); !ok || !on {
			return nil
		}
		ok, err := configured(ctx, s, provider)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotConfigured
		}
		return nil
	}
}

func registerSettings() error {
	loc := i18n.DefaultLocale
	params := []settings.RegisterParams{}
	for _, p := range Providers {
		params = append(params, settings.RegisterParams{
			Category:  SettingsCategory,
			Key:       SettingMethod(p),
			Default:   false,
			Title:     methodTitle(p),
			Public:    true,
			Validator: validateMethod(p),
			Description: loc.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Members can sign in with this provider, in the workspaces that allow it. Needs its credentials, from the provider's developer console",
			),
		})
		params = append(params, settings.RegisterParams{
			Category: SettingsCategory,
			Key:      providerKey(p, keyClientID),
			Default:  "",
			Title:    clientIDTitle(p),
			Description: loc.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"The client ID the provider gave this instance (for Apple, the Services ID)",
			),
		})
		if p == ProviderApple {
			params = append(params, appleSettings()...)
			continue
		}
		params = append(params, settings.RegisterParams{
			Category:  SettingsCategory,
			Key:       providerKey(p, keyClientSecret),
			Default:   "",
			Title:     clientSecretTitle(p),
			Sensitive: true,
			Description: loc.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"The client secret the provider gave this instance",
			),
		})
	}
	if err := settings.Register(params...); err != nil {
		return err
	}
	for _, p := range Providers {
		if err := workspacesettings.Register(workspacesettings.RegisterParams{
			Key:         WorkspaceMethod(p),
			Default:     true,
			CapCategory: SettingsCategory,
			CapKey:      SettingMethod(p),
			Title:       methodTitle(p),
			Description: loc.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Members can sign in with this provider, while the instance offers it",
			),
		}); err != nil {
			return err
		}
	}
	return nil
}

func appleSettings() []settings.RegisterParams {
	loc := i18n.DefaultLocale
	return []settings.RegisterParams{
		{
			Category:    SettingsCategory,
			Key:         providerKey(ProviderApple, keyTeamID),
			Default:     "",
			Title:       loc.GetC(settings.SETTING_TITLE_CONTEXT, "Apple team ID"),
			Description: loc.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "The ID of the Apple Developer team"),
		},
		{
			Category:    SettingsCategory,
			Key:         providerKey(ProviderApple, keyKeyID),
			Default:     "",
			Title:       loc.GetC(settings.SETTING_TITLE_CONTEXT, "Apple key ID"),
			Description: loc.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "The ID of the Sign in with Apple key"),
		},
		{
			Category:  SettingsCategory,
			Key:       providerKey(ProviderApple, keyPrivateKey),
			Default:   "",
			Title:     loc.GetC(settings.SETTING_TITLE_CONTEXT, "Apple private key"),
			Sensitive: true,
			Multiline: true,
			Description: loc.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"The Sign in with Apple key (.p8 file), PEM, as Apple gave it",
			),
		},
	}
}

// methodTitle is the title of a provider's switch, a literal each for its
// translation.
func methodTitle(provider string) string {
	loc := i18n.DefaultLocale
	switch provider {
	case ProviderGoogle:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Sign in with Google")
	case ProviderApple:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Sign in with Apple")
	case ProviderMicrosoft:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Sign in with Microsoft")
	case ProviderLinkedIn:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Sign in with LinkedIn")
	default:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Sign in with GitHub")
	}
}

func clientIDTitle(provider string) string {
	loc := i18n.DefaultLocale
	switch provider {
	case ProviderGoogle:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Google client ID")
	case ProviderApple:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Apple Services ID")
	case ProviderMicrosoft:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Microsoft application (client) ID")
	case ProviderLinkedIn:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "LinkedIn client ID")
	default:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "GitHub client ID")
	}
}

func clientSecretTitle(provider string) string {
	loc := i18n.DefaultLocale
	switch provider {
	case ProviderGoogle:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Google client secret")
	case ProviderMicrosoft:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "Microsoft client secret")
	case ProviderLinkedIn:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "LinkedIn client secret")
	default:
		return loc.GetC(settings.SETTING_TITLE_CONTEXT, "GitHub client secret")
	}
}

func init() {
	if err := registerSettings(); err != nil {
		panic(err)
	}
}
