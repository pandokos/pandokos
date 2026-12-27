package egress_test

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/egress"
)

// TestLinkLocalIsForbidden: no class of endpoint reaches a link-local address, in any form that holds one.
func TestLinkLocalIsForbidden(t *testing.T) {
	for addr, want := range map[string]egress.AddrClass{
		"169.254.0.0": egress.AddrForbidden, "169.254.0.1": egress.AddrForbidden, "169.254.255.254": egress.AddrForbidden,
		"169.254.255.255": egress.AddrForbidden, "fe80::1": egress.AddrForbidden, "fe80::1%eth0": egress.AddrForbidden,
		"febf:ffff:ffff:ffff:ffff:ffff:ffff:ffff": egress.AddrForbidden,
		"::ffff:169.254.1.1":                      egress.AddrForbidden, "64:ff9b::a9fe:101": egress.AddrForbidden,
		"2002:a9fe:101::1": egress.AddrForbidden,
		// The platform address of Microsoft Azure, a public address that no connection may reach.
		"168.63.129.16": egress.AddrForbidden, "::ffff:168.63.129.16": egress.AddrForbidden,
		"64:ff9b::a83f:8110": egress.AddrForbidden, "2002:a83f:8110::1": egress.AddrForbidden,
		"168.63.129.15": egress.AddrPublic, "168.63.129.17": egress.AddrPublic,
		"10.0.0.1": egress.AddrPrivate, "127.0.0.1": egress.AddrPrivate, "fc00::1": egress.AddrPrivate,

		// The NAT64 prefix for local use: the IPv4 address in the last 32 bits (a /96 inside it) or at the
		// position of RFC 6052 for the /48 decides when it is forbidden.
		"64:ff9b:1::a9fe:a9fe":         egress.AddrForbidden, // 169.254.169.254, last 32 bits
		"64:ff9b:1:a9fe:a9:fe00::":     egress.AddrForbidden, // 169.254.169.254, /48
		"64:ff9b:1:a9fe:1:100::":       egress.AddrForbidden, // 169.254.1.1, /48
		"64:ff9b:1:abcd::a9fe:101":     egress.AddrForbidden, // 169.254.1.1 under a /96
		"64:ff9b:1::a83f:8110":         egress.AddrForbidden, // 168.63.129.16
		"64:ff9b:1::6464:64c8":         egress.AddrForbidden, // 100.100.100.200
		"64:ff9b:1::e000:1":            egress.AddrForbidden, // multicast
		"64:ff9b:1::a00:1":             egress.AddrPrivate,   // 10.0.0.1
		"64:ff9b:1::808:808":           egress.AddrPrivate,   // the prefix stays private for a public address
		"64:ff9b:1:a00:0:100::":        egress.AddrPrivate,   // 10.0.0.1, /48
		"64:ff9b:1::":                  egress.AddrPrivate,
		"64:ff9b:1::1234":              egress.AddrPrivate,
		"64:ff9b:1:ffff:ffff:ffff::":   egress.AddrForbidden, // 255.255.255.255, /48
		"64:ff9b:1::ffff:ffff":         egress.AddrForbidden, // 255.255.255.255, last 32 bits
		"64:ff9b:2::a9fe:a9fe":         egress.AddrPublic,    // outside the prefix
		"64:ff9b:0:ffff::a9fe:a9fe":    egress.AddrPublic,    // outside both NAT64 prefixes
		"64:ff9b:1:a9fe:a9:fe00:a00:1": egress.AddrForbidden, // the /48 position decides alone
	} {
		if got := egress.Classify(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %s, want %s", addr, className(got), className(want))
		}
	}
}

// TestNeverDialled: a network of which every address is forbidden.
func TestNeverDialled(t *testing.T) {
	for p, want := range map[string]bool{
		"169.254.0.0/16": true, "169.254.10.0/24": true, "169.254.1.1/32": true, "fe80::/10": true, "fe80::/64": true,
		"::ffff:169.254.0.0/112": true, "224.0.0.0/4": true, "168.63.129.16/32": true, "0.0.0.0/8": true,
		"169.254.0.0/15": false, "fe00::/9": false, "0.0.0.0/0": false, "::/0": false, "10.0.0.0/8": false,
		"127.0.0.0/8": false, "::1/128": false, "fc00::/7": false, "168.63.129.0/24": false,
	} {
		if got := egress.NeverDialled(netip.MustParsePrefix(p)); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
}

func wantForbidden(t *testing.T, what string, err error) {
	t.Helper()
	var be *egress.BlockedError
	if !errors.As(err, &be) || be.Reason != egress.BlockForbiddenAddress {
		t.Errorf("%s: %v, want a forbidden address", what, err)
	}
}

// linkLocalTransports are the transports of a guard, each as wide as the operator can make it.
func linkLocalTransports(t *testing.T, g *egress.Guard) map[string]http.RoundTripper {
	t.Helper()
	listed := prefixes("169.254.0.0/16", "fe80::/10")
	_, cert := clientCertificate(t)
	rec, err := g.Recognizer(egress.RecognizerOptions{LocalNetworks: listed, Certificate: cert})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]http.RoundTripper{
		"private": g.Transport(true), "within": g.Within(listed), "key service": g.KeyService(nil), "recognizer": rec,
	}
}

// TestNoTransportDialsLinkLocal: the literals, and the control hooks that see the address dialled.
func TestNoTransportDialsLinkLocal(t *testing.T) {
	g := newGuard(t, egress.Options{})
	for name, rt := range linkLocalTransports(t, g) {
		for _, target := range []string{"https://169.254.1.1:9/", "https://[fe80::1]:9/", "https://[::ffff:169.254.1.1]:9/", "https://[64:ff9b:1::a9fe:101]:9/"} {
			_, err := roundTrip(t, rt, target)
			wantForbidden(t, name+" "+target, err)
		}
	}
	for _, addr := range []string{"169.254.1.1:80", "[fe80::1%eth0]:80"} {
		network := "tcp4"
		if strings.HasPrefix(addr, "[") {
			network = "tcp6"
		}
		wantForbidden(t, "the private control hook, "+addr, g.PrivateControl()(network, addr, nil))
		wantForbidden(t, "the public control hook, "+addr, g.PublicControl()(network, addr, nil))
	}
}

// resolveTo makes every name of this process resolve to the IPv4 address ip, until the test ends. A test that
// calls it must not be parallel.
func resolveTo(t *testing.T, ip netip.Addr) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			// The question starts after the header: a name of labels, then type and class.
			end := 12
			for end < n && buf[end] != 0 {
				end += int(buf[end]) + 1
			}
			end += 5
			if end > n {
				continue
			}
			out := append([]byte(nil), buf[:end]...)
			out[2], out[3] = 0x81, 0x80               // a response, without error
			copy(out[6:12], []byte{0, 0, 0, 0, 0, 0}) // no record, until one is added
			if binary.BigEndian.Uint16(buf[end-4:end-2]) == 1 {
				out[7] = 1
				a := ip.As4()
				out = append(out, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
				out = append(out, a[:]...)
			}
			_, _ = pc.WriteTo(out, from)
		}
	}()
	previous := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", pc.LocalAddr().String())
	}}
	t.Cleanup(func() { net.DefaultResolver = previous })
}

// TestNameResolvingToLinkLocal: the address a name resolves to is the one that is checked.
func TestNameResolvingToLinkLocal(t *testing.T) {
	resolveTo(t, netip.MustParseAddr("169.254.77.7"))
	g := newGuard(t, egress.Options{})
	check := func(what string, err error) {
		t.Helper()
		wantForbidden(t, what, err)
		var be *egress.BlockedError
		if errors.As(err, &be) && be.BlockedAddr() != "169.254.77.7" {
			t.Errorf("%s: refused %q, want the address the name resolves to", what, be.BlockedAddr())
		}
	}
	transports := linkLocalTransports(t, g)
	transports["public"] = g.Transport(false)
	for name, rt := range transports {
		_, err := roundTrip(t, rt, "https://metadata.example.test.:9/")
		check(name, err)
	}
	// The recognizer's transport dials http under a rule of its own: the listed networks do not allow a forbidden address.
	_, err := roundTrip(t, transports["recognizer"], "http://metadata.example.test.:9/")
	check("recognizer over http", err)

	for _, location := range []string{"http://169.254.1.1:9/latest", "http://metadata.example.test.:9/latest"} {
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, location, http.StatusFound)
		}))
		// A client that follows redirects: the hop goes through the guard again.
		client := &http.Client{Transport: g.Transport(true), Timeout: 5 * time.Second}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, first.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		wantForbidden(t, "a redirect to "+location, err)
		first.Close()
	}
}
