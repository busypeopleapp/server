package call

import (
	"fmt"
	"net"
	"net/netip"
	"sync"

	"github.com/pion/ice/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
	"github.com/pion/webrtc/v4"

	"busypeople.tech/server/pkg/integration/internal/connect"
)

// guard keeps a peer connection to the addresses a check accepts
// ([integration.WithAddressCheck]): it is the network the WebRTC library
// reaches the STUN and TURN servers through, and filters the candidates of
// the media server.
type guard struct {
	*stdnet.Net

	check connect.Check

	mtx     sync.Mutex
	refused error
}

// newGuard creates the guard of a connection: nil without a check.
func newGuard(check connect.Check) (*guard, error) {
	if check == nil {
		return nil, nil //nolint:nilnil // no check, no guard
	}
	n, err := stdnet.NewNet()
	if err != nil {
		return nil, fmt.Errorf("failed to read the network interfaces: %w", err)
	}
	return &guard{Net: n, check: check}, nil
}

// ResolveIPAddr resolves a name to an accepted address.
func (g *guard) ResolveIPAddr(network, address string) (*net.IPAddr, error) {
	a, err := g.Net.ResolveIPAddr(network, address)
	if err != nil {
		return nil, err //nolint:wrapcheck // the network's own
	}
	return a, g.ip(a.IP)
}

// ResolveUDPAddr resolves the address of a STUN or TURN server, over UDP: the
// library then sends to the address given here, never to the name.
func (g *guard) ResolveUDPAddr(network, address string) (*net.UDPAddr, error) {
	a, err := g.Net.ResolveUDPAddr(network, address)
	if err != nil {
		return nil, err //nolint:wrapcheck // the network's own
	}
	return a, g.ip(a.IP)
}

// ResolveTCPAddr resolves the address of a TURN server, over TCP or TLS.
func (g *guard) ResolveTCPAddr(network, address string) (*net.TCPAddr, error) {
	a, err := g.Net.ResolveTCPAddr(network, address)
	if err != nil {
		return nil, err //nolint:wrapcheck // the network's own
	}
	return a, g.ip(a.IP)
}

// Dial connects to an accepted address.
func (g *guard) Dial(network, address string) (net.Conn, error) {
	return connect.Dialer(g.addr).Dial(network, address) //nolint:wrapcheck // the interface's
}

// DialUDP connects to an accepted address.
func (g *guard) DialUDP(network string, laddr, raddr *net.UDPAddr) (transport.UDPConn, error) {
	if err := g.ip(raddr.IP); err != nil {
		return nil, err
	}
	return g.Net.DialUDP(network, laddr, raddr) //nolint:wrapcheck // the network's own
}

// DialTCP connects to an accepted address.
func (g *guard) DialTCP(network string, laddr, raddr *net.TCPAddr) (transport.TCPConn, error) {
	if err := g.ip(raddr.IP); err != nil {
		return nil, err
	}
	return g.Net.DialTCP(network, laddr, raddr) //nolint:wrapcheck // the network's own
}

// CreateDialer creates a dialer to the accepted addresses.
func (g *guard) CreateDialer(d *net.Dialer) transport.Dialer {
	checked := *d
	checked.Control, checked.ControlContext = connect.Dialer(g.addr).Control, nil
	return g.Net.CreateDialer(&checked)
}

// set makes the peer connections of an engine use the guard.
func (g *guard) set(e *webrtc.SettingEngine) {
	e.SetNet(g)
	// Every candidate goes through it, those found in the packets received
	// included, before anything is sent to it.
	e.SetRemoteIPFilter(func(ip net.IP) bool { return g.ip(ip) == nil })
	// Names in .local would be asked to the whole local network.
	e.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
}

// ip checks an address.
func (g *guard) ip(ip net.IP) error {
	addr, _ := netip.AddrFromSlice(ip)
	return g.addr(addr)
}

// addr checks an address, and remembers the first refused: the library logs
// the refusals only.
func (g *guard) addr(addr netip.Addr) error {
	err := g.check(addr)
	if err != nil {
		g.mtx.Lock()
		defer g.mtx.Unlock()
		if g.refused == nil {
			g.refused = err
		}
	}
	return err
}

// refusal is the first refusal, nil when nothing was refused, or checked.
func (g *guard) refusal() error {
	if g == nil {
		return nil
	}
	g.mtx.Lock()
	defer g.mtx.Unlock()
	return g.refused
}
