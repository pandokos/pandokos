package config

import "testing"

// With brokered calls on and a proxy for public destinations, a warning says that the proxy has to refuse the
// internal ones (sprint 15.2): the egress guard checks the address it dials, which is then the proxy's.
func TestBrokerProxyWarning(t *testing.T) {
	const enabled, proxy = "PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED=true", "PANDOKOS_UPSTREAM_PROXY_URL=http://proxy.example.test:3128"
	for _, c := range []struct {
		environ []string
		want    int
	}{{nil, 0}, {[]string{enabled}, 0}, {[]string{proxy}, 0}, {[]string{enabled, proxy}, 1}} {
		src := validSource(t)
		src.Environ = append(src.Environ, c.environ...)
		_, warnings, err := Load(src)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		got := 0
		for _, w := range warnings {
			if w.Key == "credential-broker.call.enabled" {
				got++
			}
		}
		if got != c.want {
			t.Errorf("%v: %d warnings, want %d", c.environ, got, c.want)
		}
	}
}
