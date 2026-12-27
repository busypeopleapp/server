package call_test

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// errTest is the refusal of the tests' checks.
var errTest = errors.New("not this one")

// trap listens on a port, over UDP and TCP, and counts who comes.
type trap struct {
	host string
	port int
	hits atomic.Int64
}

// newTrap listens on an address of the machine, skipping the test when it
// does not have it.
func newTrap(t *testing.T, host string) *trap {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Skipf("no %s here: %v", host, err)
	}
	t.Cleanup(func() { _ = l.Close() })
	tr := &trap{host: host, port: l.Addr().(*net.TCPAddr).Port}
	p, err := net.ListenPacket("udp", l.Addr().String())
	if err != nil {
		t.Skipf("UDP port taken: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })
	go func() {
		for {
			c, errAccept := l.Accept()
			if errAccept != nil {
				return
			}
			tr.hits.Add(1)
			_ = c.Close()
		}
	}()
	go func() {
		b := make([]byte, 1500)
		for {
			if _, _, errRead := p.ReadFrom(b); errRead != nil {
				return
			}
			tr.hits.Add(1)
		}
	}()
	return tr
}

// address is the trap's, with its port.
func (tr *trap) address() string {
	return net.JoinHostPort(tr.host, strconv.Itoa(tr.port))
}

// ownAddress is an address of the machine that is not a loopback one, as
// those the media server gives.
func ownAddress(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
			return n.IP.String()
		}
	}
	t.Skip("no network here")
	return ""
}

// checkedCall joins a call as a bot with a check, which refuses the
// addresses refuses tells: the call, and how many addresses it refused.
func checkedCall(
	t *testing.T, w *world, refuses func(netip.Addr) bool,
) (*call.Call, string, *atomic.Int64) {
	t.Helper()
	refused := new(atomic.Int64)
	client := integration.NewClient(w.client().Installation(), integration.WithHTTPClient(w.fake.Client()),
		integration.WithLogger(slog.New(slog.DiscardHandler)),
		integration.WithAddressCheck(func(addr netip.Addr) error {
			if refuses(addr) {
				refused.Add(1)
				return errTest
			}
			return nil
		}))
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	w.fake.AnswerCall(id, w.alice, "accepted")
	c, err := call.Join(t.Context(), client, id, texts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c, id, refused
}

// gaveUp checks that a call ends for a refused address, and that the bot
// left it.
func gaveUp(t *testing.T, w *world, c *call.Call) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(time.Minute):
		t.Fatal("the bot still tries")
	}
	if err := c.Err(); !errors.Is(err, integration.ErrAddressRefused) || !errors.Is(err, errTest) {
		t.Errorf("the call ended with %v", err)
	}
	if n := len(w.fake.CallJoins(c.ID())); n != 1 {
		t.Errorf("joined %d times", n)
	}
	if calls, err := w.client().ListCalls(t.Context()); err != nil || len(calls) != 0 {
		t.Errorf("the bot did not leave: %v, %v", calls, err)
	}
}

// media is a media server at an address of the test's choice.
type media struct {
	integrationtest.CallMedia

	url string
}

func (m media) Access(string, string) (string, string, time.Time) {
	return m.url, "token", time.Now().Add(time.Hour)
}

func TestAddressCheck_MediaServer(t *testing.T) {
	t.Parallel()
	w, tr := newWorld(t, func(*world) {}), newTrap(t, "::1")
	w.fake.SetCallMedia(media{CallMedia: w.media, url: "ws://" + tr.address()})
	c, _, _ := checkedCall(t, w, netip.Addr.Is6)
	gaveUp(t, w, c)
	if n := tr.hits.Load(); n != 0 {
		t.Errorf("reached %d times", n)
	}
}

// TestAddressCheck_ICEServers checks that a refused STUN or TURN server is
// never reached, and does not prevent a call which can do without.
func TestAddressCheck_ICEServers(t *testing.T) {
	t.Parallel()
	for _, format := range []string{
		"stun:%s", "turn:%s?transport=udp", "turn:%s?transport=tcp", "turns:%s?transport=tcp", "turns:%s?transport=udp",
	} {
		for _, refuse := range []bool{true, false} {
			t.Run(fmt.Sprintf(format, map[bool]string{true: "refused", false: "accepted"}[refuse]), func(t *testing.T) {
				t.Parallel()
				w, tr := newWorld(t, func(*world) {}), newTrap(t, "::1")
				w.fake.SetCallICEServers(integrationtest.CallICEServer{
					URLs: []string{fmt.Sprintf(format, tr.address())}, Username: "bot", Credential: "secret",
				})
				h := newHeard()
				c, id, refused := checkedCall(
					t,
					w,
					func(a netip.Addr) bool { return refuse && a.IsLoopback() && a.Is6() },
				)
				go h.listen(c)
				defer talk(w.media.Speak(id, w.alice, "laptop"), 1)()
				eventually(t, "her voice", func() bool { return len(h.words("Alice Martin/laptop")) > 10 })
				eventually(t, "the server tried", func() bool { return tr.hits.Load()+refused.Load() > 0 })
				if reached := tr.hits.Load() > 0; reached == refuse {
					t.Errorf("reached: %t", reached)
				}
			})
		}
	}
}

// TestAddressCheck_Candidates checks that the addresses the media server
// gives for the audio are never reached when refused, and that the bot then
// gives up.
func TestAddressCheck_Candidates(t *testing.T) {
	t.Parallel()
	own := ownAddress(t)
	for _, refuse := range []bool{true, false} {
		t.Run(fmt.Sprintf("refused=%t", refuse), func(t *testing.T) {
			t.Parallel()
			w, udp, tcp := newWorld(t, func(*world) {}), newTrap(t, own), newTrap(t, own)
			w.media.SetCandidates(
				fmt.Sprintf("candidate:1 1 udp 2130706431 %s %d typ host", own, udp.port),
				fmt.Sprintf("candidate:2 1 tcp 1671430143 %s %d typ host tcptype passive", own, tcp.port),
			)
			h := newHeard()
			// The WebSocket is on the loopback address, the audio is not.
			c, id, refused := checkedCall(t, w, func(a netip.Addr) bool { return refuse && !a.IsLoopback() })
			go h.listen(c)
			defer talk(w.media.Speak(id, w.alice, "laptop"), 1)()
			if !refuse {
				eventually(t, "her voice", func() bool { return len(h.words("Alice Martin/laptop")) > 10 })
				// Over UDP only: the bot has no use for TCP candidates.
				eventually(t, "the other address tried", func() bool { return udp.hits.Load() > 0 })
				return
			}
			gaveUp(t, w, c)
			if udp.hits.Load()+tcp.hits.Load() != 0 || refused.Load() < 2 {
				t.Errorf("reached %d times over UDP and %d over TCP, %d refusals",
					udp.hits.Load(), tcp.hits.Load(), refused.Load())
			}
			if len(h.words("Alice Martin/laptop")) != 0 {
				t.Error("heard through a refused address")
			}
		})
	}
}
