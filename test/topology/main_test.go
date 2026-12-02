package topology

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
