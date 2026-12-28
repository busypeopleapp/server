// Package connect makes the connections of the SDK, to checked addresses
// only when the integration checks them (integration.WithAddressCheck).
package connect

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

// Those of [http.DefaultTransport].
const (
	dialTimeout     = 30 * time.Second
	keepAlive       = 30 * time.Second
	idleConnTimeout = 90 * time.Second
)

// Check tells why not to connect to an address: nil to connect.
type Check func(netip.Addr) error

// errTransport is a transport whose connections cannot be checked.
var errTransport = errors.New("the HTTP client's transport is not an *http.Transport: its addresses cannot be checked")

// Dialer connects to the addresses check accepts. The check gets each
// address a name resolves to, right before the connection to it.
func Dialer(check Check) *net.Dialer {
	return &net.Dialer{
		Timeout: dialTimeout, KeepAlive: keepAlive,
		Control: func(_, address string, _ syscall.RawConn) error {
			to, err := netip.ParseAddrPort(address)
			if err != nil {
				return check(netip.Addr{})
			}
			return check(to.Addr())
		},
	}
}

// Client is a copy of c which connects only to the addresses check
// accepts, by itself: without the proxy nor the dialer of c. refuse makes
// the error of a transport that cannot be checked, which then calls nothing.
func Client(c *http.Client, check Check, refuse func(error) error) *http.Client {
	checked := *c
	base := c.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	t, ok := base.(*http.Transport)
	if !ok {
		checked.Transport = refusing{err: refuse(errTransport)}
		return &checked
	}
	t = t.Clone()
	t.Proxy = nil
	t.DialContext = Dialer(check).DialContext
	t.DialTLSContext = nil
	// Deprecated, but still used when set.
	t.Dial = nil    //nolint:staticcheck // see above
	t.DialTLS = nil //nolint:staticcheck // see above
	if t.IdleConnTimeout == 0 {
		// This copy is the SDK's: nobody else closes its connections.
		t.IdleConnTimeout = idleConnTimeout
	}
	checked.Transport = t
	return &checked
}

// WebSocket is a dialer of WebSockets with the TLS configuration of an
// HTTP client. With a check, it connects only to the addresses accepted,
// without a proxy; without, through the proxy of the environment.
func WebSocket(c *http.Client, check Check, handshake time.Duration, subprotocols ...string) *websocket.Dialer {
	d := &websocket.Dialer{
		Subprotocols: subprotocols, HandshakeTimeout: handshake, Proxy: http.ProxyFromEnvironment,
	}
	if t, ok := c.Transport.(*http.Transport); ok && t.TLSClientConfig != nil {
		d.TLSClientConfig = t.TLSClientConfig.Clone()
		// The transport's lists h2, added when it was first used or cloned: a
		// server which speaks HTTP/2 would then choose it, where no WebSocket opens.
		d.TLSClientConfig.NextProtos = []string{"http/1.1"}
	}
	if check != nil {
		d.Proxy = nil
		d.NetDialContext = Dialer(check).DialContext
	}
	return d
}

// refusing is a transport which calls nothing.
type refusing struct {
	err error
}

// RoundTrip refuses a request.
func (r refusing) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		_ = req.Body.Close()
	}
	return nil, fmt.Errorf("request refused: %w", r.err)
}
