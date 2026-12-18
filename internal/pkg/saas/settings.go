package saas

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

// SettingsCategory is the instance settings category of the SaaS.
const SettingsCategory settings.Key = "saas"

const (
	// SettingsEnabled opens the /saas routes to the SaaS. It needs a public
	// key.
	// Setting type: bool.
	SettingsEnabled settings.Key = "enabled"
	// SettingsPublicKeys are the Ed25519 public keys the SaaS tokens are
	// signed with: empty, no SaaS manages the instance.
	// Setting type: string.
	SettingsPublicKeys settings.Key = "public_keys"
)

// ErrInvalidPublicKeys is returned when the public keys setting holds
// something else than Ed25519 public keys.
var ErrInvalidPublicKeys = errors.New("invalid Ed25519 public keys")

// ParsePublicKeys reads the Ed25519 public keys of the setting: PEM blocks
// (`PUBLIC KEY`, PKIX), or the base64 of the 32 bytes of each key,
// separated by spaces or line breaks. Empty, there is none.
func ParsePublicKeys(value string) ([]ed25519.PublicKey, error) {
	if strings.Contains(value, "-----BEGIN") {
		return parsePEMKeys(value)
	}
	var keys []ed25519.PublicKey
	for field := range strings.FieldsSeq(value) {
		raw, err := base64.StdEncoding.DecodeString(field)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%w: %q is not the base64 of a 32 bytes key", ErrInvalidPublicKeys, field)
		}
		keys = append(keys, ed25519.PublicKey(raw))
	}
	return keys, nil
}

// enabled tells whether the switch of the /saas routes is on.
func (i *Instance) enabled(ctx context.Context) (bool, error) {
	on, err := i.settings.GetBool(ctx, SettingsCategory, SettingsEnabled)
	if err != nil {
		return false, fmt.Errorf("failed to read whether the SaaS API is enabled: %w", err)
	}
	return on, nil
}

// publicKeys are the keys of the setting, none while it is empty.
func (i *Instance) publicKeys(ctx context.Context) ([]ed25519.PublicKey, error) {
	value, err := i.settings.GetString(ctx, SettingsCategory, SettingsPublicKeys)
	if err != nil {
		return nil, fmt.Errorf("failed to read the SaaS public keys: %w", err)
	}
	return ParsePublicKeys(value)
}

// parsePEMKeys reads PEM `PUBLIC KEY` blocks, nothing else around them.
func parsePEMKeys(value string) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	rest := []byte(value)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "PUBLIC KEY" {
			return nil, fmt.Errorf("%w: unexpected PEM block %q", ErrInvalidPublicKeys, block.Type)
		}
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidPublicKeys, err)
		}
		key, ok := parsed.(ed25519.PublicKey)
		if !ok {
			return nil, fmt.Errorf("%w: not an Ed25519 key", ErrInvalidPublicKeys)
		}
		keys = append(keys, key)
	}
	if strings.TrimSpace(string(rest)) != "" {
		return nil, fmt.Errorf("%w: text outside the PEM blocks", ErrInvalidPublicKeys)
	}
	return keys, nil
}

// validateEnabled refuses to open the /saas routes without a public key.
func validateEnabled(ctx context.Context, s *settings.Instance, value any) error {
	if on, _ := value.(bool); !on {
		return nil
	}
	keys, err := s.GetString(ctx, SettingsCategory, SettingsPublicKeys)
	if err != nil {
		return i18n.DefaultLocale.Errorf("failed to read the SaaS public keys: %w", err)
	}
	if strings.TrimSpace(keys) == "" {
		return i18n.DefaultLocale.Errorf("set the SaaS public keys first")
	}
	return nil
}

// registerInstanceSettings registers the switch of the /saas routes and the
// SaaS public keys.
func registerInstanceSettings() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "SaaS"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"The SaaS that sells the workspaces of this instance and manages them",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsEnabled,
		Category: SettingsCategory,
		Default:  false,
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Enable the SaaS API"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Let the SaaS that holds the private key of a SaaS public key manage its workspaces and plans on this instance. Set the SaaS public keys first. Disabled, all its calls are refused",
		),
		Validator: validateEnabled,
	}, settings.RegisterParams{
		Key:      SettingsPublicKeys,
		Category: SettingsCategory,
		Default:  "",
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "SaaS public keys"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Ed25519 public keys the SaaS signs its calls with, as PEM blocks or the base64 of each key, one per line. Several keys let one rotate: add the new key, then remove the old one. Empty, no SaaS manages this instance",
		),
		Warning: i18n.DefaultLocale.GetC(
			settings.SETTING_WARNING_CONTEXT,
			"Whoever holds the private key of one of these keys can create, change and delete the workspaces and plans of the SaaS",
		),
		Validator: func(_ context.Context, _ *settings.Instance, value any) error {
			s, _ := value.(string)
			_, err := ParsePublicKeys(s)
			return err
		},
	}); err != nil {
		panic(err)
	}
}

func init() {
	registerInstanceSettings()
}
