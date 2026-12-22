package connection_test

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// T-1650: for the static schemes disabled, no_credential, ready, in that precedence, whatever a grant says.
func TestStatus(t *testing.T) {
	now := time.Now()
	stray := connection.Grant{Present: true, Failure: "invalid_client", FailedAt: &now}
	for _, typ := range []string{"api_key_header", "bearer", "basic"} {
		for _, c := range []struct {
			enabled, stored bool
			want            string
		}{{false, false, "disabled"}, {false, true, "disabled"}, {true, false, "no_credential"}, {true, true, "ready"}} {
			for _, g := range []connection.Grant{{}, stray} {
				if got := connection.StatusOf(c.enabled, c.stored, typ, g, now); got != c.want {
					t.Errorf("StatusOf(%v, %v, %s, %+v) = %q, want %q", c.enabled, c.stored, typ, g, got, c.want)
				}
			}
		}
	}
}
