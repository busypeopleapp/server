package turn

import (
	"net/netip"
)

// PublicPeer tells whether a relay may reach an address by default: a
// global unicast address, neither private nor reserved. Loopback,
// link-local, multicast, unspecified, private (RFC 1918, fc00::/7),
// shared (100.64.0.0/10) and other special ranges are refused.
func PublicPeer(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, prefix := range specialRanges {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// specialRanges are the reserved ranges IsGlobalUnicast and IsPrivate let
// through.
var specialRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // shared address space (CGNAT)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64, which maps IPv4 ones
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local NAT64
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("2002::/16"),       // 6to4, which maps IPv4 ones
}
