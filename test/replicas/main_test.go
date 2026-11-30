package replicas

import (
	"fmt"
	"os"
	"testing"

	"github.com/pandokos/pandokos/test/instance"
)

// TestMain builds the binary once and fails early, with a clear message, when it cannot be built.
func TestMain(m *testing.M) {
	if _, err := instance.TryBuild(); err != nil {
		fmt.Fprintln(os.Stderr, "building the binary:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// TestWorld starts a World and its three proxies; the replicas themselves start with the shared store
// (sprint 8.1, part C).
func TestWorld(t *testing.T) {
	t.Parallel()
	w := New(t)
	if w.Inst.PlatformKey == "" {
		t.Fatal("the installation has no platform key")
	}
	for i := range Count {
		if w.Proxy(i).Addr() == "" {
			t.Errorf("replica %d has no proxy", i)
		}
	}
}
