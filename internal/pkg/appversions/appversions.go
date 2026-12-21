// Package appversions holds the minimum version of each BusyPeople app an
// instance takes: the higher of the code's floor and the instance's
// setting. See README.md.
package appversions

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/log"
)

// refreshEvery is how long the minimums are kept without a change
// notification, in case one is missed.
const refreshEvery = time.Minute

// Refusal is why an app is refused: its kind, and the minimum version of
// that kind.
type Refusal struct {
	Kind       auth.ClientKind
	MinVersion string
}

// Instance gives the minimum versions in force, cached until a setting of
// [SettingsCategory] changes.
type Instance struct {
	broker   Broker
	settings Settings
	floors   map[auth.ClientKind]Version
	logger   *zap.Logger
	now      func() time.Time

	mu       sync.Mutex
	mins     map[auth.ClientKind]Version
	loadedAt time.Time
}

// New returns the minimum versions of the apps, over floors (see
// [Floors]); a floor that is not a version is left out.
func New(
	b Broker,
	s Settings,
	floors map[auth.ClientKind]string,
	logger *zap.Logger,
) *Instance {
	parsed := make(map[auth.ClientKind]Version, len(floors))
	for kind, floor := range floors {
		if v, ok := ParseVersion(floor); ok && ValidMinVersion(floor) {
			parsed[kind] = v
		}
	}
	return &Instance{
		broker: b, settings: s, floors: parsed,
		logger: log.ComponentLogger(logger, "appversions"),
		now:    time.Now,
	}
}

// MinVersions returns the minimum version in force of each app kind that
// has one (major.minor.patch). A setting that cannot be read counts as
// none, and is read again at the next call.
func (i *Instance) MinVersions(ctx context.Context) map[auth.ClientKind]string {
	mins := i.minVersions(ctx)
	out := make(map[auth.ClientKind]string, len(mins))
	for kind, v := range mins {
		out[kind] = v.String()
	}
	return out
}

// Check tells whether the app a [auth.ClientHeader] value names is older
// than the minimum of its kind. A missing header, a kind without a
// minimum (web, unknown kinds) and a version that cannot be read (dev)
// are never refused.
func (i *Instance) Check(ctx context.Context, header string) (Refusal, bool) {
	if header == "" {
		return Refusal{}, false
	}
	client := auth.ParseClient(header, "")
	if _, ok := Kinds[client.Kind]; !ok {
		return Refusal{}, false
	}
	version, ok := ParseVersion(client.Version)
	if !ok {
		return Refusal{}, false
	}
	minVersion, ok := i.minVersions(ctx)[client.Kind]
	if !ok || !version.Less(minVersion) {
		return Refusal{}, false
	}
	return Refusal{Kind: client.Kind, MinVersion: minVersion.String()}, true
}

// Invalidate drops the cached minimums: the next call reads the settings
// again.
func (i *Instance) Invalidate() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.mins = nil
}

// minVersions returns the minimums in force, read again when invalidated
// or older than [refreshEvery].
func (i *Instance) minVersions(ctx context.Context) map[auth.ClientKind]Version {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.mins != nil && i.now().Sub(i.loadedAt) < refreshEvery {
		return i.mins
	}
	mins, complete := i.load(ctx)
	if complete {
		i.mins, i.loadedAt = mins, i.now()
	}
	return mins
}

// load reads the minimums in force; complete is false when a setting
// could not be read.
func (i *Instance) load(ctx context.Context) (map[auth.ClientKind]Version, bool) {
	mins := make(map[auth.ClientKind]Version, len(Kinds))
	complete := true
	for kind, key := range Kinds {
		minVersion, hasMin := i.floors[kind]
		value, err := i.settings.GetString(ctx, SettingsCategory, key, true)
		if err != nil {
			i.logger.Warn("failed to read a minimum app version", zap.String("setting", string(key)), zap.Error(err))
			complete = false
		} else if v, ok := ParseVersion(value); ok && ValidMinVersion(value) && (!hasMin || minVersion.Less(v)) {
			minVersion, hasMin = v, true
		}
		if hasMin {
			mins[kind] = minVersion
		}
	}
	return mins, complete
}
