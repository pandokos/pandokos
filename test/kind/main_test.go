//go:build kind

package kind

import (
	"fmt"
	"os"
	"testing"
)

// The images under test: this tree (make image), the next-schema build and the build that must not roll
// (make next-image). TestMain builds nothing: it requires them and fails without them.
var requiredImages = []string{"PANDOKOS_TEST_IMAGE", "PANDOKOS_TEST_IMAGE_NEXT", "PANDOKOS_TEST_IMAGE_NEXT_INCOMPATIBLE"}

func TestMain(m *testing.M) {
	for _, name := range requiredImages {
		if os.Getenv(name) == "" {
			fmt.Fprintf(os.Stderr, "%s is not set: the cluster suite needs the three images (make image next-image; see make test-kind)\n", name)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}
