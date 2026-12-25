package turn_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	pionturn "github.com/pion/turn/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/internal/pkg/turn"
	"busypeople.tech/server/pkg/types"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/turn"
)

const (
	secret = "turn-secret"
	realm  = "busypeople"
)

// waitFor bounds every wait of the tests.
const waitFor = 5 * time.Second

// testConfig serves on loopback, relays to loopback peers.
func testConfig() turn.Config {
	return turn.Config{
		Listen:          "127.0.0.1:0",
		TLSListen:       "127.0.0.1:0",
		PublicIP:        "127.0.0.1",
		RelayAddress:    "127.0.0.1",
		RelayPortMin:    52000,
		RelayPortMax:    52999,
		Realm:           realm,
		AllowedPeers:    []string{"127.0.0.0/8"},
		UserAllocations: 10,
		Control:         callcontrol.DefaultTimings(),
	}
}

// secretKey is the secret an instance admin set, without identifier.
func secretKey(sec string) callcontrol.TURNKey { return callcontrol.TURNKey{Secret: sec} }

// configWith is a configuration of the API.
func configWith(keys ...callcontrol.TURNKey) callcontrol.Config {
	return callcontrol.Config{Node: types.NewIDV7Random(), State: "active", TURNKeys: keys}
}

// api is the API of the tests, at the other end of the control channel.
type api struct {
	hellos chan callcontrol.Hello
	loads  chan callcontrol.Load

	mu    sync.Mutex
	conn  callcontrol.Conn
	cfg   callcontrol.Config
	acked map[types.IDV7]bool
}

func (a *api) dial(context.Context) (callcontrol.Conn, error) {
	node, mine := callcontrol.Pipe()
	a.mu.Lock()
	a.conn = mine
	a.mu.Unlock()
	go a.serve(mine)
	return node, nil
}

func (a *api) serve(conn callcontrol.Conn) {
	for {
		m, err := conn.Read()
		if err != nil {
			return
		}
		if m.Type == callcontrol.TypeAck {
			a.mu.Lock()
			a.acked[m.ID] = true
			a.mu.Unlock()
			continue
		}
		if m.Type == callcontrol.TypeHello {
			hello, _ := callcontrol.Decode[callcontrol.Hello](m)
			_ = a.send(callcontrol.TypeWelcome, callcontrol.Welcome{Config: a.cfg, Clock: time.Now()})
			a.hellos <- hello
		}
		if m.Type == callcontrol.TypeLoad {
			load, _ := callcontrol.Decode[callcontrol.Load](m)
			select {
			case a.loads <- load:
			default:
			}
		}
		_ = conn.Write(callcontrol.Ack(m.ID))
	}
}

func (a *api) send(kind callcontrol.Type, data any) types.IDV7 {
	m, _ := callcontrol.NewMessage(kind, data)
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()
	_ = conn.Write(m)
	return m.ID
}

// configure gives the TURN server other keys, and waits until it has them.
func (a *api) configure(t *testing.T, keys ...callcontrol.TURNKey) {
	t.Helper()
	id := a.send(callcontrol.TypeConfig, configWith(keys...))
	require.Eventually(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.acked[id]
	}, waitFor, time.Millisecond)
}

// anyMetrics accepts every configuration of the metrics server.
func anyMetrics(t *testing.T) *mocks.Metrics {
	t.Helper()
	m := mocks.NewMetrics(t)
	m.EXPECT().Apply(mock.Anything, mock.Anything).Maybe()
	return m
}

// getInstance starts a TURN server that the API gave keys.
func getInstance(t *testing.T, cfg turn.Config, keys ...callcontrol.TURNKey) (*turn.Instance, *api) {
	t.Helper()
	a := &api{
		hellos: make(chan callcontrol.Hello, 4), loads: make(chan callcontrol.Load, 1),
		cfg: configWith(keys...), acked: map[types.IDV7]bool{},
	}
	i, err := turn.New(a.dial, anyMetrics(t), cfg, zap.NewNop())
	require.NoError(t, err)
	require.NoError(t, i.Start(t.Context()))
	t.Cleanup(func() { _ = i.Stop() })
	<-a.hellos
	a.configure(t, keys...)
	return i, a
}

// credentials are the API's TURN credentials of a user, lasting `ttl`.
func credentials(sec string, user types.IDV7, ttl time.Duration) (string, string) {
	return roomtoken.TURNCredentials(sec, "", user, time.Now().Add(ttl))
}

// newClient is a TURN client of the server over UDP.
func newClient(t *testing.T, addr, username, password string) *pionturn.Client {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return startClient(t, conn, addr, username, password)
}

func startClient(t *testing.T, conn net.PacketConn, addr, username, password string) *pionturn.Client {
	t.Helper()
	c, err := pionturn.NewClient(&pionturn.ClientConfig{
		STUNServerAddr: addr,
		TURNServerAddr: addr,
		Conn:           conn,
		Username:       username,
		Password:       password,
		Realm:          realm,
		RTO:            200 * time.Millisecond,
	})
	require.NoError(t, err)
	require.NoError(t, c.Listen())
	t.Cleanup(c.Close)
	return c
}

// writeCert writes a self-signed certificate for `name` and its key.
func writeCert(t *testing.T, dir, name string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	certFile, keyFile := filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(
		t,
		os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600),
	)
	return certFile, keyFile
}
