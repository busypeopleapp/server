package integration

import (
	"errors"
	"fmt"
	"net/netip"
)

// Why [PublicAddress] and the SDK refuse an address.
var (
	errNotPublic      = errors.New("not a public address")
	errUnknownAddress = errors.New("unknown address")
)

// publicIPv6 holds every public IPv6 address given out so far. It leaves out
// the local addresses, the IPv4-mapped ones (::ffff:0:0/96) and NAT64
// (64:ff9b::/96, 64:ff9b:1::/48).
var publicIPv6 = netip.MustParsePrefix("2000::/3")

// notPublic are the ranges that do not lead to the public internet, or that
// embed an IPv4 address which may not (IANA's special-purpose registries).
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // This network.
	netip.MustParsePrefix("10.0.0.0/8"),      // Private.
	netip.MustParsePrefix("100.64.0.0/10"),   // Carrier-grade NAT.
	netip.MustParsePrefix("127.0.0.0/8"),     // Loopback.
	netip.MustParsePrefix("169.254.0.0/16"),  // Link-local, cloud metadata.
	netip.MustParsePrefix("172.16.0.0/12"),   // Private.
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocols.
	netip.MustParsePrefix("192.0.2.0/24"),    // Documentation.
	netip.MustParsePrefix("192.88.99.0/24"),  // 6to4 relays.
	netip.MustParsePrefix("192.168.0.0/16"),  // Private.
	netip.MustParsePrefix("198.18.0.0/15"),   // Benchmarks.
	netip.MustParsePrefix("198.51.100.0/24"), // Documentation.
	netip.MustParsePrefix("203.0.113.0/24"),  // Documentation.
	netip.MustParsePrefix("224.0.0.0/4"),     // Multicast.
	netip.MustParsePrefix("240.0.0.0/4"),     // Reserved, broadcast.
	netip.MustParsePrefix("2001::/23"),       // IETF protocols, Teredo.
	netip.MustParsePrefix("2001:db8::/32"),   // Documentation.
	netip.MustParsePrefix("2002::/16"),       // 6to4.
	netip.MustParsePrefix("3fff::/20"),       // Documentation.
}

// PublicAddress is a check for [WithAddressCheck] that accepts public
// addresses only. It refuses the private, loopback, link-local, shared,
// multicast and reserved ones, and the IPv6 ranges that embed an IPv4
// address (IPv4-mapped, NAT64, 6to4, Teredo), whichever it is: on a network
// that reaches IPv4 servers through NAT64 only, it refuses them all.
func PublicAddress(addr netip.Addr) error {
	// Prefix.Contains never matches an address with a zone.
	addr = addr.WithZone("")
	if !addr.Is4() && !publicIPv6.Contains(addr) {
		return errNotPublic
	}
	for _, p := range notPublic {
		if p.Contains(addr) {
			return errNotPublic
		}
	}
	return nil
}

// refuseAddress is the error of an address refused, or not checked.
func refuseAddress(err error) error {
	return fmt.Errorf("%w: %w", ErrAddressRefused, err)
}

// addressCheck is an integration's check as the SDK calls it: on the plain
// address, so that neither an IPv4-mapped form nor a zone hides it from the
// ranges compared, and with errors matching [ErrAddressRefused].
func addressCheck(check func(netip.Addr) error) func(netip.Addr) error {
	return func(addr netip.Addr) error {
		if !addr.IsValid() {
			return refuseAddress(errUnknownAddress)
		}
		addr = addr.Unmap().WithZone("")
		if err := check(addr); err != nil {
			return refuseAddress(fmt.Errorf("%s: %w", addr, err))
		}
		return nil
	}
}
