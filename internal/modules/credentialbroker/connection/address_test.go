package connection_test

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// T-1647: the five rules of section 5.4 over literals of each class (IPv4, IPv6, mapped, NAT64) and host names,
// with an empty and a non-empty list of networks.
func TestCheckAddress(t *testing.T) {
	nets := []netip.Prefix{netip.MustParsePrefix("10.1.0.0/16"), netip.MustParsePrefix("fd12:3456::/32"), netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("224.0.0.0/4"), netip.MustParsePrefix("0.0.0.0/8")}
	const ok, refused = true, false
	cases := []struct {
		name, url     string
		private       bool
		empty, listed bool // the answer with an empty list and with nets
	}{
		// A host name is accepted in both cases when private connections are enabled (rule 5, rule 3).
		{"a name", "https://api.example.test", false, ok, ok},
		{"a private name", "https://api.example.test", true, refused, ok},
		// Public literals.
		{"public IPv4", "https://93.184.216.34", false, ok, ok},
		{"public IPv6", "https://[2606:2800:220:1::1]", false, ok, ok},
		{"public IPv4, marked private and outside the list", "https://93.184.216.34", true, refused, refused},
		// Private literals need the mark (rule 2) and a listed network (rule 4).
		{"private IPv4 without the mark", "https://10.1.2.3", false, refused, refused},
		{"private IPv4 inside", "https://10.1.2.3", true, refused, ok},
		{"private IPv4 inside, with a port and a path", "http://10.1.2.3:8080/v1", true, refused, ok},
		{"private IPv4 outside", "https://10.2.0.1", true, refused, refused},
		{"private IPv4 of another block", "https://192.168.1.1", true, refused, refused},
		{"loopback without the mark", "https://127.0.0.1", false, refused, refused},
		{"loopback inside", "https://127.0.0.1", true, refused, ok},
		{"private IPv6 inside", "https://[fd12:3456::1]", true, refused, ok},
		{"private IPv6 outside", "https://[fd00::1]", true, refused, refused},
		{"private IPv6 without the mark", "https://[fd12:3456::1]", false, refused, refused},
		// Forbidden addresses are refused whatever the mark and the list (rule 1).
		{"metadata IPv4", "https://169.254.169.254", false, refused, refused},
		{"metadata IPv4 private", "https://169.254.169.254", true, refused, refused},
		{"multicast", "https://224.0.0.1", false, refused, refused},
		{"multicast private", "https://224.0.0.1", true, refused, refused},
		{"unspecified", "https://0.0.0.0", true, refused, refused},
		{"unspecified IPv6", "https://[::]", true, refused, refused},
		{"metadata, mapped in IPv6", "https://[::ffff:169.254.169.254]", true, refused, refused},
		{"metadata, through NAT64", "https://[64:ff9b::a9fe:a9fe]", true, refused, refused},
		{"private, mapped in IPv6, without the mark", "https://[::ffff:10.1.2.3]", false, refused, refused},
		{"private, mapped in IPv6, inside", "https://[::ffff:10.1.2.3]", true, refused, ok},
		{"private, mapped in IPv6, outside", "https://[::ffff:10.2.0.1]", true, refused, refused},
		{"private, through NAT64, without the mark", "https://[64:ff9b::a01:203]", false, refused, refused},
		// Link-local addresses and the platform address of Azure are forbidden, inside a listed network too.
		{"link-local IPv4 private, inside", "https://169.254.1.1", true, refused, refused},
		{"link-local IPv4 over http, private", "http://169.254.1.1", true, refused, refused},
		{"link-local IPv6 private", "https://[fe80::1]", true, refused, refused},
		{"link-local IPv6 with a zone, private", "https://[fe80::1%25eth0]", true, refused, refused},
		{"link-local, through the local NAT64 prefix", "https://[64:ff9b:1::a9fe:101]", true, refused, refused},
		{"the Azure platform address", "https://168.63.129.16", false, refused, refused},
	}
	for _, c := range cases {
		for _, l := range []struct {
			what string
			nets []netip.Prefix
			want bool
		}{{"an empty list", nil, c.empty}, {"the list", nets, c.listed}} {
			err := connection.CheckAddress(c.url, c.private, l.nets)
			if got := err == nil; got != l.want {
				t.Errorf("%s with %s: accepted %v (%v), want %v", c.name, l.what, got, err, l.want)
			}
			if err != nil {
				if f := fieldOf(err); f != "base_url" && f != "private" {
					t.Errorf("%s: the error names %q: %v", c.name, f, err)
				}
				if strings.Contains(err.Error(), c.url) {
					t.Errorf("%s: the error quotes the address: %v", c.name, err)
				}
			}
		}
	}
	// The other spellings of an address never reach this check: the base address is refused, private or not.
	for _, host := range []string{"127.1", "0x7f.1", "0xa9.0xfe.0xa9.0xfe", "2852039166", "017700000001", "010.0.0.1", "169.254.43518"} {
		for _, private := range []bool{false, true} {
			if got, err := connection.CanonicalBaseURL("https://"+host, private); err == nil {
				t.Errorf("CanonicalBaseURL accepts the spelling %s (private %v) as %s", host, private, got)
			}
		}
	}
}
