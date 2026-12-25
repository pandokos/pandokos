package cli

import (
	"testing"
	"time"
)

// The bounds as they ship. That of a connection is read on the dialer: an address that swallows a connection
// attempt cannot be relied on in a test.
func TestBoundsAsShipped(t *testing.T) {
	if got := newDialer().Timeout; got != 10*time.Second {
		t.Errorf("the dialer: %v", got)
	}
	if requestTimeout != 70*time.Second || streamIdle != 90*time.Second {
		t.Errorf("a plain call %v, a silent stream %v", requestTimeout, streamIdle)
	}
}
