package callnodes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/settings"
)

// ICEURLsKey is the setting of the STUN and TURN servers of the calls, of the
// chats package as [TURNSecretKey].
const ICEURLsKey settings.Key = "calls.ice_urls"

// controlConfig is the whole configuration of a node, from the settings and
// the keys as they are now.
func (i *Instance) controlConfig(ctx context.Context, row *repository.CallsNode) (callcontrol.Config, error) {
	cfg := callcontrol.Config{Node: row.ID, State: string(row.State), URL: db.ToString(row.Url)}
	var err error
	if row.Kind == repository.CallNodeKindTurn {
		cfg.TURNKeys, err = i.turnKeys(ctx)
	} else {
		if cfg.RoomKeys, err = i.roomKeys(ctx); err == nil {
			cfg.STUNURLs, err = i.stunURLs(ctx)
		}
	}
	if err != nil {
		return callcontrol.Config{}, err
	}
	cfg.Metrics, err = i.metricsConfig(ctx, row.Kind)
	return cfg, err
}

// roomKeys are the public parts of the room keys that still work, the current
// one first.
func (i *Instance) roomKeys(ctx context.Context) ([]callcontrol.RoomKey, error) {
	rows, err := i.db.Write().GetRepository().SelectCallKeys(ctx, repository.CallKeyKindRoom)
	if err != nil {
		return nil, db.Error(err)
	}
	now := time.Now()
	keys := make([]callcontrol.RoomKey, 0, len(rows))
	for _, row := range rows {
		if !row.ValidUntil.Valid || row.ValidUntil.Time.After(now) {
			keys = append(keys, callcontrol.RoomKey{ID: row.ID, Public: row.Public})
		}
	}
	return keys, nil
}

// turnKeys are the TURN keys: the secret an instance admin set, or those of
// the ring.
func (i *Instance) turnKeys(ctx context.Context) ([]callcontrol.TURNKey, error) {
	secret, err := i.settings.GetString(ctx, TURNSecretCategory, TURNSecretKey, true)
	if err != nil {
		return nil, fmt.Errorf("failed to read the TURN secret: %w", err)
	}
	if secret != "" {
		return []callcontrol.TURNKey{{Secret: secret}}, nil
	}
	ring, err := i.Keys(ctx, repository.CallKeyKindTurn)
	if err != nil {
		return nil, err
	}
	keys := make([]callcontrol.TURNKey, len(ring))
	for j, k := range ring {
		keys[j] = callcontrol.TURNKey{ID: k.ID, Secret: k.Secret, OpensUntil: k.ValidUntil}
	}
	return keys, nil
}

// stunURLs are the STUN servers of the ICE setting: an SFU has a public
// address, it needs no relay.
func (i *Instance) stunURLs(ctx context.Context) ([]string, error) {
	list, err := i.settings.GetString(ctx, TURNSecretCategory, ICEURLsKey, true)
	if err != nil {
		return nil, fmt.Errorf("failed to read the STUN servers: %w", err)
	}
	var urls []string
	for u := range strings.SplitSeq(list, ",") {
		if u = strings.TrimSpace(u); strings.HasPrefix(u, "stun:") || strings.HasPrefix(u, "stuns:") {
			urls = append(urls, u)
		}
	}
	return urls, nil
}

func (i *Instance) metricsConfig(ctx context.Context, kind repository.CallNodeKind) (callcontrol.Metrics, error) {
	var (
		m   callcontrol.Metrics
		err error
	)
	if m.Enabled, err = i.settings.GetBool(ctx, exporter.SettingsCategory, exporter.SettingEnabled, true); err != nil {
		return m, fmt.Errorf("failed to read the metrics settings: %w", err)
	}
	listen := exporter.SettingSFUListen
	if kind == repository.CallNodeKindTurn {
		listen = exporter.SettingTURNListen
	}
	for _, setting := range []struct {
		key   settings.Key
		value *string
	}{
		{listen, &m.Listen},
		{exporter.SettingAllowedIPs, &m.AllowedIPs},
		{exporter.SettingToken, &m.Token},
		{exporter.SettingPrefix, &m.Prefix},
	} {
		if *setting.value, err = i.settings.GetString(ctx, exporter.SettingsCategory, setting.key, true); err != nil {
			return m, fmt.Errorf("failed to read the metrics settings: %w", err)
		}
	}
	return m, nil
}

// currentKey is the newest key of a configuration; none for the secret an
// instance admin set.
func currentKey(cfg callcontrol.Config) string {
	if len(cfg.RoomKeys) > 0 {
		return cfg.RoomKeys[0].ID
	}
	if len(cfg.TURNKeys) > 0 {
		return cfg.TURNKeys[0].ID
	}
	return ""
}
