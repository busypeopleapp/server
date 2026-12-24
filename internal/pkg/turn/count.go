package turn

import (
	"net"
	"sync/atomic"

	"github.com/pion/turn/v5"
)

// countedPackets counts the bytes sent on a packet connection.
type countedPackets struct {
	net.PacketConn

	sent *atomic.Uint64
}

// WriteTo implements [net.PacketConn].
func (c *countedPackets) WriteTo(p []byte, addr net.Addr) (int, error) {
	n, err := c.PacketConn.WriteTo(p, addr)
	c.sent.Add(uint64(max(n, 0)))
	return n, err
}

// countedListener counts the bytes sent on the connections it accepts.
type countedListener struct {
	net.Listener

	sent *atomic.Uint64
}

// Accept implements [net.Listener].
func (l *countedListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &countedConn{Conn: conn, sent: l.sent}, nil
}

type countedConn struct {
	net.Conn

	sent *atomic.Uint64
}

// Write implements [net.Conn].
func (c *countedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.sent.Add(uint64(max(n, 0)))
	return n, err
}

// countedRelays counts the bytes the relays send to the peers.
type countedRelays struct {
	*turn.RelayAddressGeneratorPortRange

	sent *atomic.Uint64
}

// AllocatePacketConn implements [turn.RelayAddressGenerator].
func (r *countedRelays) AllocatePacketConn(conf turn.AllocateListenerConfig) (net.PacketConn, net.Addr, error) {
	conn, addr, err := r.RelayAddressGeneratorPortRange.AllocatePacketConn(conf)
	if err != nil {
		return nil, nil, err
	}
	return &countedPackets{PacketConn: conn, sent: r.sent}, addr, nil
}
