package outbox_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/outbox"
)

// A link-local address is refused when a destination is saved, whether or not its host is listed as private.
func TestValidateURLRefusesLinkLocal(t *testing.T) {
	for _, host := range []string{"169.254.1.1", "[fe80::1]", "[fe80::1%25eth0]", "[::ffff:169.254.1.1]", "[64:ff9b:1::a9fe:101]", "168.63.129.16"} {
		bare := host
		if host[0] == '[' {
			bare = host[1 : len(host)-1]
		}
		for _, listed := range [][]string{nil, {host, bare, "fe80::1%eth0"}} {
			if outbox.ValidateURL("https://"+host+"/in", listed) == nil {
				t.Errorf("%s with %v listed as private: accepted", host, listed)
			}
		}
	}
}
