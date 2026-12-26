package sfu_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/pkg/types"
)

// signer is a key that signs room tokens.
type signer struct {
	id  string
	key ed25519.PrivateKey
}

func newSigner(id string) signer {
	_, key, _ := ed25519.GenerateKey(nil)
	return signer{id: id, key: key}
}

func (s signer) public() callcontrol.RoomKey {
	public, _ := s.key.Public().(ed25519.PublicKey)
	return callcontrol.RoomKey{ID: s.id, Public: public}
}

// api is the API of the tests, at the other end of the control channel: it
// acknowledges everything, and keeps the events of the calls.
type api struct {
	mu      sync.Mutex
	down    bool
	conn    callcontrol.Conn
	welcome callcontrol.Welcome
	acked   map[types.IDV7]bool
	// hellos are the rooms told at each connection.
	hellos chan callcontrol.Hello
	// lost and quota are the events the API acts on; rooms, the others.
	lost  chan callcontrol.DeviceLeft
	quota chan callcontrol.QuotaReached
	rooms chan callcontrol.Type
	// bots are the bots that came and went, refusals what people refused.
	bots     chan callcontrol.BotState
	refusals chan callcontrol.AudioRefused
}

func newAPI(cfg callcontrol.Config) *api {
	return &api{
		welcome:  callcontrol.Welcome{Config: cfg},
		acked:    map[types.IDV7]bool{},
		hellos:   make(chan callcontrol.Hello, 16),
		lost:     make(chan callcontrol.DeviceLeft, 16),
		quota:    make(chan callcontrol.QuotaReached, 16),
		rooms:    make(chan callcontrol.Type, 64),
		bots:     make(chan callcontrol.BotState, 16),
		refusals: make(chan callcontrol.AudioRefused, 16),
	}
}

func (a *api) dial(context.Context) (callcontrol.Conn, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.down {
		return nil, errors.New("the API is down")
	}
	node, mine := callcontrol.Pipe()
	a.conn = mine
	go a.serve(mine)
	return node, nil
}

func (a *api) serve(conn callcontrol.Conn) {
	for {
		m, err := conn.Read()
		if err != nil {
			return
		}
		switch m.Type {
		case callcontrol.TypeAck:
			a.mu.Lock()
			a.acked[m.ID] = true
			a.mu.Unlock()
			continue
		case callcontrol.TypeHello:
			hello, _ := callcontrol.Decode[callcontrol.Hello](m)
			a.hellos <- hello
			a.mu.Lock()
			welcome := a.welcome
			a.mu.Unlock()
			welcome.Clock = time.Now()
			answer, _ := callcontrol.NewMessage(callcontrol.TypeWelcome, welcome)
			_ = conn.Write(answer)
		case callcontrol.TypeDeviceLeft:
			left, _ := callcontrol.Decode[callcontrol.DeviceLeft](m)
			a.lost <- left
		case callcontrol.TypeQuotaReached:
			reached, _ := callcontrol.Decode[callcontrol.QuotaReached](m)
			a.quota <- reached
		case callcontrol.TypeRoomOpened, callcontrol.TypeRoomClosed:
			a.rooms <- m.Type
		case callcontrol.TypeBotState:
			state, _ := callcontrol.Decode[callcontrol.BotState](m)
			a.bots <- state
		case callcontrol.TypeAudioRefused:
			refused, _ := callcontrol.Decode[callcontrol.AudioRefused](m)
			a.refusals <- refused
		}
		_ = conn.Write(callcontrol.Ack(m.ID))
	}
}

// tell sends a message to the SFU, and waits until it is applied.
func (a *api) tell(t *testing.T, kind callcontrol.Type, data any) {
	t.Helper()
	m, err := callcontrol.NewMessage(kind, data)
	require.NoError(t, err)
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()
	require.NoError(t, conn.Write(m))
	require.Eventually(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.acked[m.ID]
	}, waitFor, time.Millisecond)
}

// cut closes the channel, and refuses the SFU until restore.
func (a *api) cut() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.down = true
	a.conn.Close(callcontrol.CloseNormal, "cut")
}

// restore lets the SFU connect again, changing what it is welcomed with.
func (a *api) restore(change func(*callcontrol.Welcome)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.down = false
	change(&a.welcome)
}

// received waits for an event of the SFU.
func received[T any](t *testing.T, events <-chan T) T {
	t.Helper()
	select {
	case e := <-events:
		return e
	case <-time.After(waitFor):
		require.FailNow(t, "the SFU did not tell the API")
		panic("unreachable")
	}
}

// controlTimings are short delays before connecting again.
func controlTimings() callcontrol.Timings {
	tm := callcontrol.DefaultTimings()
	tm.RetryMin, tm.RetryMax, tm.Restart = 10*time.Millisecond, 20*time.Millisecond, 10*time.Millisecond
	return tm
}

// keysOf are the public parts of keys.
func keysOf(signers ...signer) []callcontrol.RoomKey {
	keys := make([]callcontrol.RoomKey, 0, len(signers))
	for s := range slices.Values(signers) {
		keys = append(keys, s.public())
	}
	return keys
}
