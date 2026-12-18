package exporter

import (
	"context"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

// Settings of the metrics (instance settings, category metrics).
const (
	// SettingsCategory is the category of the metrics settings.
	SettingsCategory settings.Key = "metrics"
	// SettingEnabled turns the metrics servers on. Setting type: bool.
	SettingEnabled settings.Key = "enabled"
	// SettingServerListen is where the API servers serve their metrics,
	// host:port; required to turn metrics on. Setting type: string.
	SettingServerListen settings.Key = "server_listen"
	// SettingSFUListen is where the SFU servers serve theirs, host:port;
	// none when empty. Setting type: string.
	SettingSFUListen settings.Key = "sfu_listen"
	// SettingTURNListen is where the TURN servers serve theirs, host:port;
	// none when empty. Setting type: string.
	SettingTURNListen settings.Key = "turn_listen"
	// SettingAllowedIPs are the IPs and ranges (CIDR) allowed to read the
	// metrics, comma-separated; all when empty. Setting type: string.
	SettingAllowedIPs settings.Key = "allowed_ips"
	// SettingToken is the bearer token readers must give; none when
	// empty. Setting type: string (sensitive).
	SettingToken settings.Key = "token"
	// SettingPrefix starts the names of our metrics: `<prefix>_bp_...`;
	// none when empty. Setting type: string.
	SettingPrefix settings.Key = "prefix"
)

// minTokenLength is the shortest bearer token accepted.
const minTokenLength = 16

var prefixPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// ParseAllowedIPs reads a comma-separated list of IPs and ranges (CIDR).
func ParseAllowedIPs(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for item := range strings.SplitSeq(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, i18n.DefaultLocale.Errorf("%s is not an IP range (CIDR)", item)
			}
			out = append(out, p.Masked())
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil {
			return nil, i18n.DefaultLocale.Errorf("%s is not an IP", item)
		}
		addr = addr.Unmap()
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

// checkListen checks a listen address: empty, or host:port.
func checkListen(addr string) error {
	if addr == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return i18n.DefaultLocale.Errorf("give host:port, like 127.0.0.1:9100 or :9100")
	}
	if n, convErr := strconv.Atoi(port); convErr != nil || n < 1 || n > 65535 {
		return i18n.DefaultLocale.Errorf("give a port from 1 to 65535")
	}
	return nil
}

// validateEnabled refuses turning metrics on without the API servers'
// listen address.
func validateEnabled(ctx context.Context, s *settings.Instance, value any) error {
	if enabled, _ := value.(bool); !enabled {
		return nil
	}
	addr, err := s.GetString(ctx, SettingsCategory, SettingServerListen)
	if err != nil {
		return i18n.DefaultLocale.Errorf("failed to read the metrics listen address: %w", err)
	}
	if addr == "" {
		return i18n.DefaultLocale.Errorf("set the API servers' metrics listen address first")
	}
	return nil
}

// validateServerListen checks the API servers' listen address, which
// cannot be cleared while metrics are on.
func validateServerListen(ctx context.Context, s *settings.Instance, value any) error {
	addr := asString(value)
	if err := checkListen(addr); err != nil || addr != "" {
		return err
	}
	enabled, err := s.GetBool(ctx, SettingsCategory, SettingEnabled)
	if err != nil {
		return i18n.DefaultLocale.Errorf("failed to read whether metrics are enabled: %w", err)
	}
	if enabled {
		return i18n.DefaultLocale.Errorf("metrics are enabled: they need this address")
	}
	return nil
}

// validateToken accepts no token, or a long enough one.
func validateToken(_ context.Context, _ *settings.Instance, value any) error {
	if token := asString(value); token != "" && len(token) < minTokenLength {
		return i18n.DefaultLocale.Errorf("give a token of at least 16 characters, or none")
	}
	return nil
}

// validatePrefix accepts no prefix, or the start of a metric name.
func validatePrefix(_ context.Context, _ *settings.Instance, value any) error {
	if prefix := asString(value); prefix != "" && !prefixPattern.MatchString(prefix) {
		return i18n.DefaultLocale.Errorf("give lowercase letters, digits and _, starting with a letter, up to 32")
	}
	return nil
}

func asString(value any) string {
	s, _ := value.(string)
	return s
}

func init() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Metrics"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Prometheus metrics, served on their own listen addresses, never on the public API",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(
		settings.RegisterParams{
			Key: SettingEnabled, Category: SettingsCategory, Default: false,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Metrics enabled"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Serve Prometheus metrics on /metrics of the listen addresses; the API servers' address is required",
			),
			Validator: validateEnabled,
		},
		settings.RegisterParams{
			Key: SettingServerListen, Category: SettingsCategory, Default: "",
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Metrics listen address (API servers)"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"host:port where each API server serves its metrics, on a server of its own (e.g. 10.0.0.5:9100, :9100)",
			),
			Validator: validateServerListen,
		},
		settings.RegisterParams{
			Key: SettingSFUListen, Category: SettingsCategory, Default: "",
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Metrics listen address (SFU servers)"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"host:port where each SFU server serves its metrics; none when empty. An SFU embedded in the API server serves its metrics with it.",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				return checkListen(asString(value))
			},
		},
		settings.RegisterParams{
			Key: SettingTURNListen, Category: SettingsCategory, Default: "",
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Metrics listen address (TURN servers)"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"host:port where each STUN/TURN server serves its metrics; none when empty.",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				return checkListen(asString(value))
			},
		},
		settings.RegisterParams{
			Key: SettingAllowedIPs, Category: SettingsCategory, Default: "",
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "IPs allowed to read metrics"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"IPs and ranges (CIDR) allowed to read the metrics, comma-separated (e.g. 10.0.0.0/8, 192.168.1.7); all when empty. The connection's address is checked, never a forwarded one.",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				_, err := ParseAllowedIPs(asString(value))
				return err
			},
		},
		settings.RegisterParams{
			Key: SettingToken, Category: SettingsCategory, Default: "", Sensitive: true,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Metrics bearer token"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Token readers must give (Authorization: Bearer), at least 16 characters; none when empty",
			),
			Validator: validateToken,
		},
		settings.RegisterParams{
			Key: SettingPrefix, Category: SettingsCategory, Default: "",
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Metrics prefix"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Starts the names of BusyPeople's metrics: with toto, toto_bp_...; none when empty. Standard metrics (go_, process_, pgxpool_) keep their names.",
			),
			Validator: validatePrefix,
		},
	); err != nil {
		panic(err)
	}
}
