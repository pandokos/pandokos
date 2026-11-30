//go:build sentinel

// Package sentinel is the Sentinel suite (sprint 8.1, build tag sentinel, make test-sentinel): discovery
// and failover of the counter store through Sentinel, against a Compose project the suite starts and
// destroys itself. It never takes an address from the environment. Scaffolding: the cases T-1204 to
// T-1206 are written in part B and made to pass in part D3.
package sentinel

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// composeFile is the topology: a primary, a replica, three Sentinels with a quorum of two.
const composeFile = "compose.sentinel.yaml"

func TestMain(m *testing.M) {
	if out, err := exec.Command("docker", "info").CombinedOutput(); err != nil {
		os.Stderr.WriteString("the sentinel suite needs Docker and cannot reach it: " + err.Error() + "\n" + string(out))
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// TestTopologyFile checks that Compose accepts the topology.
func TestTopologyFile(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	file, err := filepath.Abs(composeFile)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, "docker", "compose", "-f", file, "config", "-q").CombinedOutput(); err != nil {
		t.Fatalf("docker compose config: %v\n%s", err, out)
	}
}
