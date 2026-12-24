package turn_test

import (
	"crypto/tls"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	pionturn "github.com/pion/turn/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/turn"
	"busypeople.tech/server/pkg/types"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/turn"
)

func Test_Instance_STUN(t *testing.T) {
	i, _ := getInstance(t, testConfig(), secretKey(secret))
	c := newClient(t, i.Addr(), "", "")

	mapped, err := c.SendBindingRequest()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1", mapped.(*net.UDPAddr).IP.String())
}

func Test_Instance_Relay(t *testing.T) {
	t.Run("relays both ways with the API's credentials", func(t *testing.T) {
		i, _ := getInstance(t, testConfig(), secretKey(secret))
		username, password := credentials(secret, types.NewIDV7Random(), time.Hour)
		c := newClient(t, i.Addr(), username, password)

		relay, err := c.Allocate()
		require.NoError(t, err)
		t.Cleanup(func() { _ = relay.Close() })
		assert.Eventually(t, func() bool { return i.Allocations() == 1 }, waitFor, 10*time.Millisecond)

		peer, err := net.ListenPacket("udp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = peer.Close() })

		_, err = relay.WriteTo([]byte("hello"), peer.LocalAddr())
		require.NoError(t, err)
		buf := make([]byte, 64)
		require.NoError(t, peer.SetReadDeadline(time.Now().Add(waitFor)))
		n, from, err := peer.ReadFrom(buf)
		require.NoError(t, err)
		assert.Equal(t, "hello", string(buf[:n]))
		assert.Equal(t, relay.LocalAddr().String(), from.String())

		_, err = peer.WriteTo([]byte("back"), from)
		require.NoError(t, err)
		require.NoError(t, relay.SetReadDeadline(time.Now().Add(waitFor)))
		n, _, err = relay.ReadFrom(buf)
		require.NoError(t, err)
		assert.Equal(t, "back", string(buf[:n]))
	})

	t.Run("refuses bad credentials", func(t *testing.T) {
		i, _ := getInstance(t, testConfig(), secretKey(secret))
		user := types.NewIDV7Random()
		expired, expiredPassword := credentials(secret, user, -time.Minute)
		forged, forgedPassword := credentials("another-secret", user, time.Hour)
		cases := map[string][2]string{
			"expired":         {expired, expiredPassword},
			"another secret":  {forged, forgedPassword},
			"not a timestamp": {"soon:" + user.String(), forgedPassword},
			"no user":         {"4102444800", forgedPassword},
		}
		for name, creds := range cases {
			t.Run(name, func(t *testing.T) {
				c := newClient(t, i.Addr(), creds[0], creds[1])
				_, err := c.Allocate()
				require.Error(t, err)
			})
		}
		assert.Zero(t, i.Allocations())
	})

	t.Run("refuses everyone without a secret", func(t *testing.T) {
		i, _ := getInstance(t, testConfig(), secretKey(""))
		username, password := credentials("", types.NewIDV7Random(), time.Hour)
		c := newClient(t, i.Addr(), username, password)
		_, err := c.Allocate()
		require.Error(t, err)
	})
}

func Test_Instance_Quota(t *testing.T) {
	cfg := testConfig()
	cfg.UserAllocations = 1
	i, _ := getInstance(t, cfg, secretKey(secret))
	user := types.NewIDV7Random()
	username, password := credentials(secret, user, time.Hour)

	first, err := newClient(t, i.Addr(), username, password).Allocate()
	require.NoError(t, err)

	second := newClient(t, i.Addr(), username, password)
	_, err = second.Allocate()
	require.Error(t, err, "a second relay of the same user")

	other, otherPassword := credentials(secret, types.NewIDV7Random(), time.Hour)
	_, err = newClient(t, i.Addr(), other, otherPassword).Allocate()
	require.NoError(t, err, "another user")

	require.NoError(t, first.Close())
	assert.Eventually(t, func() bool {
		relay, allocErr := newClient(t, i.Addr(), username, password).Allocate()
		if allocErr != nil {
			return false
		}
		_ = relay.Close()
		return true
	}, waitFor, 50*time.Millisecond, "a relay once the first one closed")
}

func Test_Instance_Peers(t *testing.T) {
	t.Run("refuses a loopback peer by default", func(t *testing.T) {
		cfg := testConfig()
		cfg.AllowedPeers = nil
		i, _ := getInstance(t, cfg, secretKey(secret))
		username, password := credentials(secret, types.NewIDV7Random(), time.Hour)
		c := newClient(t, i.Addr(), username, password)
		_, err := c.Allocate()
		require.NoError(t, err)

		peer, err := net.ListenPacket("udp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = peer.Close() })
		require.Error(t, c.CreatePermission(peer.LocalAddr()))
	})

	t.Run("refuses an invalid allowed range", func(t *testing.T) {
		cfg := testConfig()
		cfg.AllowedPeers = []string{"10.0.0.0/33"}
		_, err := turn.New(nil, mocks.NewMetrics(t), cfg, zap.NewNop())
		require.Error(t, err)
	})
}

func Test_PublicPeer(t *testing.T) {
	cases := map[string]bool{
		"8.8.8.8":              true,
		"51.255.171.112":       true,
		"2001:4860:4860::8888": true,
		"::ffff:8.8.8.8":       true,
		"127.0.0.1":            false,
		"10.1.2.3":             false,
		"172.16.0.1":           false,
		"192.168.1.1":          false,
		"169.254.169.254":      false,
		"100.64.0.1":           false,
		"0.0.0.0":              false,
		"0.1.2.3":              false,
		"224.0.0.1":            false,
		"255.255.255.255":      false,
		"240.0.0.1":            false,
		"198.18.0.1":           false,
		"::1":                  false,
		"::":                   false,
		"fe80::1":              false,
		"fd00::1":              false,
		"ff02::1":              false,
		"::ffff:127.0.0.1":     false,
		"::ffff:10.0.0.1":      false,
		"64:ff9b::a00:1":       false,
		"2002:a00:1::1":        false,
		"2001:db8::1":          false,
		"64:ff9b:1::a00:1":     false,
		"192.0.0.8":            false,
		"203.0.113.7":          false,
		"192.0.3.1":            true,
		"100.128.0.1":          true,
		"172.32.0.1":           true,
		"198.20.0.1":           true,
	}
	for raw, want := range cases {
		assert.Equal(t, want, turn.PublicPeer(netip.MustParseAddr(raw)), raw)
	}
}

func Test_Instance_TLS(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeCert(t, dir, "first.example.com")
	cfg := testConfig()
	cfg.TLSCertFile, cfg.TLSKeyFile = certFile, keyFile
	i, _ := getInstance(t, cfg, secretKey(secret))
	require.NotEmpty(t, i.TLSAddr())

	served := func() string {
		conn, err := tls.Dial("tcp", i.TLSAddr(), &tls.Config{InsecureSkipVerify: true})
		require.NoError(t, err)
		defer conn.Close()
		return conn.ConnectionState().PeerCertificates[0].Subject.CommonName
	}

	t.Run("relays over TLS", func(t *testing.T) {
		conn, err := tls.Dial("tcp", i.TLSAddr(), &tls.Config{InsecureSkipVerify: true})
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		username, password := credentials(secret, types.NewIDV7Random(), time.Hour)
		c := startClient(t, pionturn.NewSTUNConn(conn), i.TLSAddr(), username, password)
		relay, err := c.Allocate()
		require.NoError(t, err)
		t.Cleanup(func() { _ = relay.Close() })
	})

	t.Run("serves a renewed certificate", func(t *testing.T) {
		assert.Equal(t, "first.example.com", served())
		writeCert(t, dir, "second.example.com")
		later := time.Now().Add(time.Minute)
		require.NoError(t, os.Chtimes(certFile, later, later))
		assert.Equal(t, "second.example.com", served())
	})

	t.Run("keeps the certificate when a renewal cannot be read", func(t *testing.T) {
		require.NoError(t, os.WriteFile(certFile, []byte("garbage"), 0o600))
		later := time.Now().Add(2 * time.Minute)
		require.NoError(t, os.Chtimes(certFile, later, later))
		assert.Equal(t, "second.example.com", served())
	})
}

func Test_Instance_Start(t *testing.T) {
	t.Run("fails on a certificate it cannot read", func(t *testing.T) {
		cfg := testConfig()
		cfg.TLSCertFile, cfg.TLSKeyFile = "/nonexistent/cert.pem", "/nonexistent/key.pem"
		i, err := turn.New(nil, mocks.NewMetrics(t), cfg, zap.NewNop())
		require.NoError(t, err)
		require.Error(t, i.Start(t.Context()))
	})

	t.Run("serves UDP and TCP on one port", func(t *testing.T) {
		i, _ := getInstance(t, testConfig(), secretKey(secret))
		conn, err := net.Dial("tcp", i.Addr())
		require.NoError(t, err)
		_ = conn.Close()
	})

	t.Run("stops twice", func(t *testing.T) {
		i, _ := getInstance(t, testConfig(), secretKey(secret))
		require.NoError(t, i.Stop())
		require.NoError(t, i.Stop())
		assert.Zero(t, i.Allocations())
	})
}
