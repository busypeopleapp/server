package turn

import (
	"cmp"
	"context"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/turn/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/roomtoken"
)

// RefreshValidity is how long an open relay can be used past the expiry of
// its credentials: the longest call.
const RefreshValidity = 12 * time.Hour

// Configure implements [callcontrol.Handler]: relays opened with a key that
// is gone end at their next check.
func (i *Instance) Configure(c callcontrol.Config) {
	keys := make(map[string]callcontrol.TURNKey, len(c.TURNKeys))
	for _, k := range c.TURNKeys {
		if k.Secret != "" {
			keys[k.ID] = k
		}
	}
	if i.keys.Swap(&keys) == nil {
		i.logger.Info("configured by the API", zap.Stringer("node", c.Node), zap.String("state", c.State))
	}
	served := exporter.Config(c.Metrics)
	served.Listen = cmp.Or(i.cfg.MetricsListen, served.Listen)
	i.metrics.Apply(context.Background(), served)
}

// EndCall implements [callcontrol.Handler]: a TURN server knows no call.
func (*Instance) EndCall(callcontrol.CallEnded) {}

// RemoveGuest implements [callcontrol.Handler]: see [Instance.EndCall].
func (*Instance) RemoveGuest(callcontrol.GuestRemoved) {}

// RemoveDevice implements [callcontrol.Handler]: see [Instance.EndCall].
func (*Instance) RemoveDevice(callcontrol.DeviceRemoved) {}

// ChangeBot implements [callcontrol.Handler]: there are none here.
func (*Instance) ChangeBot(callcontrol.BotChanged) {}

// Rooms implements [callcontrol.Handler]: see [Instance.EndCall].
func (*Instance) Rooms() []callcontrol.Room { return nil }

// Load implements [callcontrol.Handler].
func (i *Instance) Load() callcontrol.Load {
	load := callcontrol.Load{Relays: new(int64(i.Allocations()))}
	load.BandwidthOut, load.CPU = i.meter.Read()
	return load
}

// authenticate checks the credentials of a request. It gives the user, for
// the quota, and the key pion checks the request's integrity with. Expiry,
// of the credentials and of a previous key, applies to opening a relay: one
// already open goes on until the end of its call. pion only lets a user use
// their own relay.
func (i *Instance) authenticate(ra *turn.RequestAttributes) (string, []byte, bool) {
	user, err := roomtoken.ParseTURNUsername(ra.Username)
	if err != nil {
		return "", nil, false
	}
	keys := i.keys.Load()
	if keys == nil {
		return "", nil, false
	}
	key, ok := (*keys)[user.KeyID]
	if !ok {
		return "", nil, false
	}
	now, expiry := time.Now(), user.ExpiresAt
	if ra.Method == stun.MethodAllocate {
		if key.OpensUntil != nil && !key.OpensUntil.After(now) {
			return "", nil, false
		}
	} else {
		expiry = expiry.Add(RefreshValidity)
	}
	if !expiry.After(now) {
		return "", nil, false
	}
	password := roomtoken.TURNCredential(key.Secret, ra.Username)
	return user.User.String(), turn.GenerateAuthKey(ra.Username, ra.Realm, password), true
}
