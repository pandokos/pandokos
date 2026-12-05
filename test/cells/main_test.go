package cells

import (
	"fmt"
	"os"
	"testing"

	"github.com/pandokos/pandokos/test/instance"
)

// TestMain builds the binary once and fails early, with a clear message, when it cannot be built. The
// database and the counter store are required: the gates of dbtest and valkeytest fail the suite in CI and
// skip it only where the opt-out variables are set outside CI, as for every other suite of test/.
func TestMain(m *testing.M) {
	if _, err := instance.TryBuild(); err != nil {
		fmt.Fprintln(os.Stderr, "building the binary:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
