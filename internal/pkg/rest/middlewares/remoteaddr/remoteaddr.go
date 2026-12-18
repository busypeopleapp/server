// Package remoteaddr is a middleware that resolves the client IP address of
// a request, trusting X-Forwarded-For only from configured proxies.
package remoteaddr

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
)

// Header is the HTTP header used to transmit the original client IP behind a proxy.
var Header = http.CanonicalHeaderKey("X-Forwarded-For")

// MaxWarnedAddresses bounds the source addresses the untrusted
// X-Forwarded-For warning is logged for, once each.
const MaxWarnedAddresses = 16

// Proxies are the addresses of the trusted proxies, as IP ranges. Read from
// an environment variable as comma-separated IPs or CIDRs, IPv4 or IPv6: a
// bare IP is a /32 or /128 range.
type Proxies []netip.Prefix

// UnmarshalText parses comma-separated IPs or CIDRs. An invalid entry fails
// with the entry named.
func (p *Proxies) UnmarshalText(text []byte) error {
	var proxies Proxies
	for entry := range strings.SplitSeq(string(text), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		prefix, err := parseProxy(entry)
		if err != nil {
			return err
		}
		proxies = append(proxies, prefix)
	}
	*p = proxies
	return nil
}

// Contains tells whether addr is in one of the ranges.
func (p Proxies) Contains(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	for _, prefix := range p {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// Resolver resolves the client address of requests: the connection's
// address, unless it is a trusted proxy, in which case X-Forwarded-For is
// walked from the right to the first address that is not a trusted proxy.
type Resolver struct {
	logger  *zap.Logger
	mu      sync.Mutex
	setting string
	trusted Proxies
	warned  map[netip.Addr]struct{}
}

// New creates a Resolver trusting the X-Forwarded-For of the given proxies.
// setting names the environment variable that lists them, for the warning
// logged when the header comes from another address.
func New(trusted Proxies, setting string, logger *zap.Logger) *Resolver {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Resolver{
		logger:  log.ComponentLogger(logger, "middlewares", "remoteaddr"),
		setting: setting,
		trusted: trusted,
		warned:  make(map[netip.Addr]struct{}),
	}
}

// Middleware stores the client address of the request in its context. A
// request whose context already holds one, resolved by an outer server
// (the embedded SFU behind the REST server), keeps it.
func (r *Resolver) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, ok := req.Context().Value(ctxValue).(net.IPAddr); ok {
			next.ServeHTTP(w, req)
			return
		}
		addr := r.resolve(req)
		next.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), ctxValue, addr)))
	})
}

// Get returns the client address stored by the middleware, or a zero
// [net.IPAddr].
func Get(ctx context.Context) net.IPAddr {
	addr, _ := ctx.Value(ctxValue).(net.IPAddr)
	return addr
}

var ctxValue = ctxValueKey("remoteaddr")

type ctxValueKey string

// resolve returns the client address of req.
func (r *Resolver) resolve(req *http.Request) net.IPAddr {
	conn, ok := connectionAddr(req.RemoteAddr)
	forwarded := req.Header.Values(Header)
	if !ok || len(forwarded) == 0 {
		return toIPAddr(conn)
	}
	if !r.trusted.Contains(conn) {
		r.warnUntrusted(conn)
		return toIPAddr(conn)
	}

	var entries []string
	for _, value := range forwarded {
		for entry := range strings.SplitSeq(value, ",") {
			entries = append(entries, strings.TrimSpace(entry))
		}
	}

	// Each trusted proxy appends the address it saw: the first entry from
	// the right that is not a trusted proxy is the client. An unparsable
	// entry stops the walk at the last trusted hop.
	client := conn
	for _, entry := range slices.Backward(entries) {
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			break
		}
		client = addr.Unmap().WithZone("")
		if !r.trusted.Contains(client) {
			break
		}
	}
	return toIPAddr(client)
}

// warnUntrusted logs, once per address and for the first MaxWarnedAddresses
// addresses, that X-Forwarded-For was ignored.
func (r *Resolver) warnUntrusted(addr netip.Addr) {
	r.mu.Lock()
	_, seen := r.warned[addr]
	if seen || len(r.warned) >= MaxWarnedAddresses {
		r.mu.Unlock()
		return
	}
	r.warned[addr] = struct{}{}
	r.mu.Unlock()

	r.logger.Warn(
		"X-Forwarded-For ignored: sent by an address that is not a trusted proxy;"+
			" if it is your reverse proxy, add it to the setting",
		zap.String("address", addr.String()),
		zap.String("setting", r.setting),
	)
}

// connectionAddr parses the address of the connection, with or without a
// port.
func connectionAddr(remote string) (netip.Addr, bool) {
	host := remote
	if h, _, err := net.SplitHostPort(remote); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap().WithZone(""), true
}

// parseProxy parses a trusted proxy entry: a CIDR, or a bare IP as a /32 or
// /128 range.
func parseProxy(entry string) (netip.Prefix, error) {
	if strings.Contains(entry, "/") {
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return netip.Prefix{}, fmt.Errorf("invalid trusted proxy %q: %w", entry, err)
		}
		return prefix.Masked(), nil
	}
	addr, err := netip.ParseAddr(entry)
	if err != nil || addr.Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("invalid trusted proxy %q: not an IP address or a CIDR", entry)
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// toIPAddr converts addr to the [net.IPAddr] stored in the context, in the
// 16-byte form of [net.ParseIP]; a zero addr gives a zero [net.IPAddr].
func toIPAddr(addr netip.Addr) net.IPAddr {
	if !addr.IsValid() {
		return net.IPAddr{}
	}
	ip := addr.As16()
	return net.IPAddr{IP: net.IP(ip[:])}
}
