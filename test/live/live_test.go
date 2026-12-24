//go:build live

package live

import (
	"os"
	"testing"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestLive is the measure of "make live". With real providers it spends money, under the caps given to it: no
// automated job builds this file.
func TestLive(t *testing.T) {
	s, err := settingsFrom(os.Getenv, testutil.RepoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	// No process that the run starts inherits a key.
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"} {
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	var up *fakeprovider.Server
	if s.fake && !s.replay {
		if err := os.RemoveAll(s.dir); err != nil {
			t.Fatal(err)
		}
		up = fakeprovider.New(t)
	}
	measure(t, s, up)
}
