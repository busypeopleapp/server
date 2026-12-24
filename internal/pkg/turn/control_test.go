package turn_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/internal/pkg/turn"
	"busypeople.tech/server/pkg/types"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/turn"
)

// signed are the credentials of a new user, under a key of the API.
func signed(k callcontrol.TURNKey, ttl time.Duration) (string, string) {
	return roomtoken.TURNCredentials(k.Secret, k.ID, types.NewIDV7Random(), time.Now().Add(ttl))
}

func allocate(t *testing.T, i *turn.Instance, k callcontrol.TURNKey) error {
	t.Helper()
	username, password := signed(k, time.Hour)
	relay, err := newClient(t, i.Addr(), username, password).Allocate()
	if err == nil {
		_ = relay.Close()
	}
	return err
}

func Test_Instance_Keys(t *testing.T) {
	old := callcontrol.TURNKey{ID: "t1", Secret: "first"}
	current := callcontrol.TURNKey{ID: "t2", Secret: "second"}
	peer := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}

	t.Run("the username names the key", func(t *testing.T) {
		i, _ := getInstance(t, testConfig(), current, old)
		require.NoError(t, allocate(t, i, current))
		require.NoError(t, allocate(t, i, old))
		require.Error(t, allocate(t, i, callcontrol.TURNKey{ID: "t2", Secret: "first"}), "the secret of another key")
		require.Error(t, allocate(t, i, callcontrol.TURNKey{ID: "t3", Secret: "second"}), "a key it does not hold")
		require.Error(t, allocate(t, i, secretKey("second")), "no key named")
	})

	t.Run("a previous key past its time only serves the open relays", func(t *testing.T) {
		i, a := getInstance(t, testConfig(), old)
		username, password := signed(old, time.Hour)
		c := newClient(t, i.Addr(), username, password)
		relay, err := c.Allocate()
		require.NoError(t, err)

		ended := old
		ended.OpensUntil = new(time.Now().Add(-time.Second))
		a.configure(t, current, ended)
		require.Error(t, allocate(t, i, old))
		require.NoError(t, c.CreatePermission(peer))
		// Closing refreshes the relay, for no time.
		require.NoError(t, relay.Close())
		assert.Eventually(t, func() bool { return i.Allocations() == 0 }, waitFor, 10*time.Millisecond)
	})

	t.Run("an open relay outlives its credentials", func(t *testing.T) {
		i, _ := getInstance(t, testConfig(), current)
		username, password := signed(current, 2*time.Second)
		c := newClient(t, i.Addr(), username, password)
		_, err := c.Allocate()
		require.NoError(t, err)
		time.Sleep(2100 * time.Millisecond)
		_, err = newClient(t, i.Addr(), username, password).Allocate()
		require.Error(t, err, "they open nothing any more")
		require.NoError(t, c.CreatePermission(peer))
	})

	t.Run("a dropped key no longer serves its relays", func(t *testing.T) {
		i, a := getInstance(t, testConfig(), old)
		username, password := signed(old, time.Hour)
		c := newClient(t, i.Addr(), username, password)
		_, err := c.Allocate()
		require.NoError(t, err)
		a.configure(t, current)
		require.Error(t, c.CreatePermission(peer))
		require.NoError(t, allocate(t, i, current))
	})
}

func Test_Instance_Control(t *testing.T) {
	t.Run("before the API gave the keys, it answers STUN and opens no relay", func(t *testing.T) {
		down := func(context.Context) (callcontrol.Conn, error) { return nil, errors.New("the API is down") }
		i, err := turn.New(down, mocks.NewMetrics(t), testConfig(), zap.NewNop())
		require.NoError(t, err)
		require.NoError(t, i.Start(t.Context()))
		t.Cleanup(func() { _ = i.Stop() })
		_, err = newClient(t, i.Addr(), "", "").SendBindingRequest()
		require.NoError(t, err)
		require.Error(t, allocate(t, i, secretKey(secret)))
	})

	t.Run("it tells its address and its load", func(t *testing.T) {
		cfg := testConfig()
		cfg.Control.Load = 20 * time.Millisecond
		a := &api{
			hellos: make(chan callcontrol.Hello, 4), loads: make(chan callcontrol.Load, 1),
			cfg: configWith(secretKey(secret)), acked: map[types.IDV7]bool{},
		}
		i, err := turn.New(a.dial, anyMetrics(t), cfg, zap.NewNop())
		require.NoError(t, err)
		require.NoError(t, i.Start(t.Context()))
		t.Cleanup(func() { _ = i.Stop() })
		assert.Equal(t, []string{"127.0.0.1"}, (<-a.hellos).PublicIPs)
		a.configure(t, secretKey(secret))

		username, password := credentials(secret, types.NewIDV7Random(), time.Hour)
		relay, err := newClient(t, i.Addr(), username, password).Allocate()
		require.NoError(t, err)
		require.Eventually(t, func() bool {
			_, err = relay.WriteTo(make([]byte, 1000), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9})
			load := <-a.loads
			return err == nil && load.Relays != nil && *load.Relays == 1 && load.BandwidthOut > 0 && load.Rooms == nil
		}, waitFor, time.Millisecond)
	})

	t.Run("its own address replaces that of the metrics settings", func(t *testing.T) {
		for own, want := range map[string]string{"": ":9102", ":9202": ":9202"} {
			cfg := testConfig()
			cfg.MetricsListen = own
			m := mocks.NewMetrics(t)
			m.EXPECT().Apply(mock.Anything, exporter.Config{Enabled: true, Listen: want, Prefix: "toto"}).Once()
			i, err := turn.New(nil, m, cfg, zap.NewNop())
			require.NoError(t, err)
			i.Configure(
				callcontrol.Config{Metrics: callcontrol.Metrics{Enabled: true, Listen: ":9102", Prefix: "toto"}},
			)
		}
	})
}
