package egress

import (
	"net/netip"
	"slices"
)

// AddrClass is the class of a network address.
type AddrClass int

// The classes of an address.
const (
	AddrPublic    AddrClass = iota // reachable by every endpoint
	AddrPrivate                    // reachable by private endpoints only
	AddrForbidden                  // never dialled
)

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// The tables of sprint 3.1, section 5.5, built once.
var (
	forbiddenPrefixes = prefixes(
		"0.0.0.0/8", "::/128",
		"224.0.0.0/4", "ff00::/8",
		"240.0.0.0/4",
		"169.254.169.254/32", "169.254.170.2/32", "100.100.100.200/32", "fd00:ec2::254/128",
		// Instance and pod credential services at their own address, as their vendors document
		// them (ADR 0074): the Amazon EKS Pod Identity agent over IPv4 and over IPv6, the
		// metadata server of Google Compute Engine over IPv6, and the metadata service of
		// OpenStack over IPv6.
		"169.254.170.23/32", "fd00:ec2::23/128",
		"fd20:ce::254/128",
		"fe80::a9fe:a9fe/128",
		// The platform address of Microsoft Azure (WireServer): a public address by its number,
		// which reaches the platform from every virtual machine (ADR 0074).
		"168.63.129.16/32",
		// Link-local: clouds serve instance and pod credentials here, at addresses that change and
		// grow in number, and no service that Pandokos calls lives here.
		"169.254.0.0/16", "fe80::/10",
	)
	privatePrefixes = prefixes(
		"127.0.0.0/8", "::1/128",
		"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
		"100.64.0.0/10",
		"fc00::/7", "fec0::/10",
		"192.0.0.0/24", "198.18.0.0/15",
		"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "2001:db8::/32",
		"2001::/32", "64:ff9b:1::/48",
	)
	// Deprecated IPv4-compatible (::/96) and IPv4-translated (::ffff:0:0:0/96) addresses: refused
	// for every class. Checked after the private table, so that ::1 stays loopback; :: is
	// forbidden already.
	deprecatedEmbeds = prefixes("::/96", "::ffff:0:0:0/96")
	nat64Prefix      = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour        = netip.MustParsePrefix("2002::/16")
	// The NAT64 prefix for local use (RFC 8215).
	localNAT64Prefix = netip.MustParsePrefix("64:ff9b:1::/48")
)

func inAny(list []netip.Prefix, a netip.Addr) bool {
	for _, p := range list {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// embedsForbidden says whether the four bytes read from a translated address hold a forbidden IPv4
// address. A first byte of zero is not an address: it is what the unused one of the two positions
// reads in an address laid out for the other.
func embedsForbidden(b [4]byte) bool {
	return b[0] != 0 && inAny(forbiddenPrefixes, netip.AddrFrom4(b))
}

// NeverDialled says whether every address of p is forbidden because a forbidden range holds all of
// p: a network that an operator lists for a transport and that reaches nothing.
func NeverDialled(p netip.Prefix) bool {
	a, bits := p.Masked().Addr(), p.Bits()
	if a.Is4In6() && bits >= 96 {
		a, bits = a.Unmap(), bits-96
	}
	return slices.ContainsFunc(forbiddenPrefixes, func(f netip.Prefix) bool { return f.Bits() <= bits && f.Contains(a) })
}

// Classify returns the class of a. The table is that of sprint 3.1, section 5.5. An IPv4-mapped
// address is classified as the IPv4 address it holds, the zone is ignored, NAT64 and 6to4
// addresses take the class of the IPv4 address they embed, an address of the NAT64 prefix for local
// use that embeds a forbidden IPv4 address is forbidden, and an invalid address is forbidden.
func Classify(a netip.Addr) AddrClass {
	if !a.IsValid() {
		return AddrForbidden
	}
	a = a.Unmap().WithZone("")
	if inAny(forbiddenPrefixes, a) {
		return AddrForbidden
	}
	if a.Is6() {
		b := a.As16()
		switch {
		case nat64Prefix.Contains(a):
			return Classify(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
		case sixToFour.Contains(a):
			return Classify(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}))
		case localNAT64Prefix.Contains(a):
			// The translator decides where the IPv4 address is: in the last 32 bits (a /96 inside
			// the prefix) or around the reserved octet (RFC 6052, a /48). Either one decides.
			if embedsForbidden([4]byte{b[12], b[13], b[14], b[15]}) || embedsForbidden([4]byte{b[6], b[7], b[9], b[10]}) {
				return AddrForbidden
			}
		}
	}
	if inAny(privatePrefixes, a) {
		return AddrPrivate
	}
	if inAny(deprecatedEmbeds, a) {
		return AddrForbidden
	}
	return AddrPublic
}
