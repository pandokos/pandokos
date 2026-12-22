package connection_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// T-1650: disabled, no_credential, ready, in that precedence.
func TestStatus(t *testing.T) {
	for _, c := range []struct {
		enabled, stored bool
		want            string
	}{{false, false, "disabled"}, {false, true, "disabled"}, {true, false, "no_credential"}, {true, true, "ready"}} {
		if got := connection.Status(c.enabled, c.stored); got != c.want {
			t.Errorf("Status(%v, %v) = %q, want %q", c.enabled, c.stored, got, c.want)
		}
	}
}
