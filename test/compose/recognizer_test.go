//go:build compose

package compose

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

type composeConfig struct {
	Services map[string]struct {
		ReadOnly    bool                    `json:"read_only"`
		CapDrop     []string                `json:"cap_drop"`
		SecurityOpt []string                `json:"security_opt"`
		MemLimit    any                     `json:"mem_limit"`
		Ports       []any                   `json:"ports"`
		Networks    map[string]any          `json:"networks"`
		Environment map[string]any          `json:"environment"`
		Healthcheck struct{ Test []string } `json:"healthcheck"`
	} `json:"services"`
	Networks map[string]struct {
		Internal bool `json:"internal"`
		IPAM     struct {
			Config []struct{ Subnet string } `json:"config"`
		} `json:"ipam"`
	} `json:"networks"`
}

// TestRecognizerOverride is T-1900: with the override the project comes up and Pandokos sees the recognizer, which
// publishes no port and reaches nothing outside; without it the deployment has nothing of the recognizer.
func TestRecognizerOverride(t *testing.T) {
	image, recognizer := os.Getenv("PANDOKOS_TEST_IMAGE"), os.Getenv("PANDOKOS_TEST_RECOGNIZER_IMAGE")
	if image == "" || recognizer == "" {
		t.Fatal("PANDOKOS_TEST_IMAGE and PANDOKOS_TEST_RECOGNIZER_IMAGE must name the built images; this test fails, it does not skip")
	}
	repo := testutil.RepoRoot(t)
	tmp := t.TempDir()
	copyTree(t, filepath.Join(repo, "deploy", "compose"), filepath.Join(tmp, "deploy", "compose"))
	copyTree(t, filepath.Join(repo, "deploy", "postgres"), filepath.Join(tmp, "deploy", "postgres"))
	dir := filepath.Join(tmp, "deploy", "compose")
	override, err := os.ReadFile(filepath.Join(repo, "test", "compose", "recognizer-override.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.yaml"), override, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, errs, err := run(t, dir, "", time.Minute, "./setup.sh"); err != nil {
		t.Fatalf("setup.sh: %v %s %s", err, out, errs)
	}
	var nonce [4]byte
	_, _ = rand.Read(nonce[:])
	project := "pdk-rec-" + hex.EncodeToString(nonce[:])
	config := func(files ...string) (composeConfig, string) {
		args := []string{"compose", "-p", project}
		for _, f := range files {
			args = append(args, "-f", f)
		}
		out, errs, err := run(t, dir, "", time.Minute, "docker", append(args, "config", "--format", "json")...)
		if err != nil {
			t.Fatalf("docker compose config %v: %v %s", files, err, errs)
		}
		var c composeConfig
		if err := json.Unmarshal([]byte(out), &c); err != nil {
			t.Fatal(err)
		}
		return c, out
	}

	t.Run("without the override", func(t *testing.T) {
		_, out := config("compose.yaml")
		if strings.Contains(out, "recognizer") || strings.Contains(out, "PSEUDONYMIZATION") {
			t.Error("the deployment without the override names the recognizer")
		}
	})

	if _, err := os.Stat(filepath.Join(dir, "recognizer", "compose.yaml")); err != nil {
		t.Fatalf("%v (step D1 writes it)", err)
	}
	files := []string{"compose.yaml", "recognizer/compose.yaml", "test.yaml"}
	c, _ := config(files...)
	r, ok := c.Services["recognizer"]
	if !ok {
		t.Fatal("no service recognizer")
	}
	if !r.ReadOnly || !slices.Equal(r.CapDrop, []string{"ALL"}) || !slices.Contains(r.SecurityOpt, "no-new-privileges:true") ||
		len(r.Ports) != 0 || !strings.Contains(strings.Join(r.Healthcheck.Test, " "), "127.0.0.1:8091/readyz") {
		t.Errorf("the service: %+v", r)
	}
	if got := r.MemLimit; got != "1048576000" && got != float64(1048576000) {
		t.Errorf("mem_limit %v, want 1000m", got)
	}
	network := c.Networks["recognizer"]
	if !network.Internal || len(network.IPAM.Config) != 1 || network.IPAM.Config[0].Subnet != "172.31.254.0/29" {
		t.Errorf("the network: %+v", network)
	}
	var joined []string
	for name, s := range c.Services {
		if _, ok := s.Networks["recognizer"]; ok {
			joined = append(joined, name)
		}
	}
	sort.Strings(joined)
	if !slices.Equal(joined, []string{"pandokos", "recognizer"}) || len(r.Networks) != 1 {
		t.Errorf("joined by %v; the recognizer's networks %v", joined, r.Networks)
	}
	env := c.Services["pandokos"].Environment
	if env["PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS"] != "http://recognizer:8090" ||
		env["PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_LOCAL_NETWORKS"] != "172.31.254.0/29" {
		t.Errorf("the environment of pandokos: address %v, networks %v",
			env["PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS"], env["PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_LOCAL_NETWORKS"])
	}

	compose := func(bound time.Duration, args ...string) (string, string, error) {
		full := []string{"compose", "-p", project}
		for _, f := range files {
			full = append(full, "-f", f)
		}
		return run(t, dir, "", bound, "docker", append(full, args...)...)
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _, _ := compose(time.Minute, "logs", "--no-color")
			t.Logf("docker compose logs:\n%s", out)
		}
		_, _, _ = compose(2*time.Minute, "down", "-v", "--remove-orphans")
	})
	if out, errs, err := compose(5*time.Minute, "up", "-d", "--wait", "--wait-timeout", "240"); err != nil {
		t.Fatalf("up: %v %s %s", err, out, errs)
	}
	testutil.Eventually(t, time.Minute, "pandokos logs that the recognizer is available", func() bool {
		out, _, _ := compose(time.Minute, "logs", "--no-color", "pandokos")
		return strings.Contains(out, "recognizer available")
	})
	for _, target := range []string{`("example.com", 443)`, `("1.1.1.1", 443)`, `("postgres", 5432)`} {
		out, errs, err := compose(time.Minute, "exec", "-T", "recognizer", "python3", "-I", "-c",
			"import socket; socket.create_connection("+target+", timeout=5)")
		if err == nil {
			t.Errorf("the recognizer reaches %s: %s %s", target, out, errs)
		}
	}
	// The control: the interpreter in the container does connect where it may.
	if out, errs, err := compose(time.Minute, "exec", "-T", "recognizer", "python3", "-I", "-c",
		`import socket; socket.create_connection(("127.0.0.1", 8091), timeout=5)`); err != nil {
		t.Errorf("the control: %v %s %s", err, out, errs)
	}
}
