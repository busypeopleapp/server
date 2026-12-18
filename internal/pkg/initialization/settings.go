package initialization

import (
	"context"
	"fmt"
	"strings"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/settings"
)

// CheckSettings checks if required settings are configured, and prompts for missing ones.
func (i *I) CheckSettings(ctx context.Context) (bool, error) {
	for _, check := range []func(context.Context) error{
		i.checkInsecureMode,
		i.checkAppDomain,
	} {
		if err := check(ctx); err != nil {
			return false, err
		}
	}

	return true, nil
}

// isSettingSet tells whether a setting was ever written, even to its
// default value. Settings are stored by full key (see [settings.FullKey]).
func (i *I) isSettingSet(ctx context.Context, category, key settings.Key) (bool, error) {
	full := settings.FullKey(category, key)
	_, err := i.DB.Read().GetRepository().SelectSetting(ctx, string(full))
	if db.IsErrNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to check setting %s: %w", full, err)
	}
	return true, nil
}

func (i *I) checkInsecureMode(ctx context.Context) error {
	set, err := i.isSettingSet(ctx, settings.CommonCategory, settings.CommonInsecureMode)
	if err != nil {
		return err
	}
	if set {
		return nil
	}

	fmt.Fprint(i.Writer, "Insecure mode (HTTP, no TLS)? [y/N]: ")
	answer, err := i.Reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("reading insecure mode: %w", err)
	}
	insecure := strings.ToLower(strings.TrimSpace(answer)) == "y"
	if err = i.Settings.Set(
		ctx,
		settings.CommonCategory,
		settings.CommonInsecureMode,
		insecure,
	); err != nil {
		return fmt.Errorf("failed to set insecure mode: %w", err)
	}

	i.Logger.Info("insecure mode configured")
	return nil
}

func (i *I) checkAppDomain(ctx context.Context) error {
	set, err := i.isSettingSet(ctx, settings.CommonCategory, settings.CommonAppDomain)
	if err != nil {
		return err
	}
	if set {
		return nil
	}

	fmt.Fprint(i.Writer, "Application domain (e.g. busypeople.app): ")
	domain, err := i.Reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("reading app domain: %w", err)
	}
	domain = strings.TrimSpace(domain)
	if err = i.Settings.Set(ctx, settings.CommonCategory, settings.CommonAppDomain, domain); err != nil {
		return fmt.Errorf("failed to set app domain: %w", err)
	}

	i.Logger.Info("app domain configured")
	return nil
}
