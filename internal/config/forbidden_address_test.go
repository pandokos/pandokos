package config

import (
	"slices"
	"strings"
	"testing"
)

// A proxy at an address that is never dialled would fail every public call: it is refused at load.
func TestProxyAtForbiddenAddress(t *testing.T) {
	const key, env = "upstream.proxy.url", "PANDOKOS_UPSTREAM_PROXY_URL"
	const message = "the address is one the egress guard never dials"
	for _, host := range []string{
		"169.254.1.1", "169.254.169.254", "[fe80::1]", "[fe80::1%25eth0]", "[::ffff:169.254.1.1]", "[64:ff9b:1::a9fe:101]",
		"168.63.129.16", "100.100.100.200", "0.0.0.0",
	} {
		src := validSource(t)
		src.Environ = append(src.Environ, env+"=http://"+host+":3128")
		_, _, err := Load(src)
		if !hasProblem(err, key) || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: %v, want the problem under %s", host, err, key)
			continue
		}
		if strings.Contains(err.Error(), strings.Trim(host, "[]")) {
			t.Errorf("%s: the problem quotes the address: %v", host, err)
		}
	}
	for _, host := range []string{"10.0.0.1", "127.0.0.1", "[::1]", "8.8.8.8", "proxy.example.test"} {
		src := validSource(t)
		src.Environ = append(src.Environ, env+"=http://"+host+":3128")
		if _, _, err := Load(src); err != nil {
			t.Errorf("%s: %v", host, err)
		}
	}
}

// A listed network of which every address is forbidden reaches nothing: a warning says so.
func TestForbiddenNetworkWarnings(t *testing.T) {
	for _, c := range []struct{ key, env string }{
		{"credential-broker.private_networks", "PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS"},
		{"pseudonymization.recognizer.local_networks", "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_LOCAL_NETWORKS"},
	} {
		for _, n := range []struct {
			list    string
			entries []string
		}{
			{"10.0.0.0/8", nil},
			{"169.254.0.0/15,::/0", nil},
			{"10.0.0.0/8,169.254.0.0/16", []string{"entry 2"}},
			{"fe80::/64,127.0.0.0/8,168.63.129.16/32", []string{"entry 1", "entry 3"}},
		} {
			src := validSource(t)
			src.Environ = append(src.Environ, c.env+"="+n.list)
			if strings.HasPrefix(c.key, "pseudonymization.") {
				src.Environ = append(src.Environ, "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=http://127.0.0.1:8090")
			}
			_, warnings, err := Load(src)
			if err != nil {
				t.Fatalf("%s %s: %v", c.key, n.list, err)
			}
			var got []string
			for _, w := range warnings {
				if w.Key == c.key && strings.Contains(w.Message, "never dials") {
					entry, _, _ := strings.Cut(w.Message, " is ")
					got = append(got, entry)
				}
			}
			if !slices.Equal(got, n.entries) {
				t.Errorf("%s %s: warnings for %v, want %v", c.key, n.list, got, n.entries)
			}
		}
	}
}
