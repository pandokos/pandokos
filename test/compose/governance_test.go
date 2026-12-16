//go:build compose

package compose

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestGovernance is T-1581: one organization with two tenants and a webhook. The platform's per-day ceiling on the
// organization is exhausted by the two tenants together (neither of them has a ceiling of its own), both are
// refused from then on, and the receiver of the organization's webhook gets the signed event of the exhaustion.
func TestGovernance(t *testing.T) {
	image := os.Getenv("PANDOKOS_TEST_IMAGE")
	if image == "" {
		t.Fatal("PANDOKOS_TEST_IMAGE is not set: build the image (make image) and name it; this test fails, it does not skip")
	}
	repo := testutil.RepoRoot(t)
	tmp := t.TempDir()
	copyTree(t, filepath.Join(repo, "deploy", "compose"), filepath.Join(tmp, "deploy", "compose"))
	copyTree(t, filepath.Join(repo, "deploy", "postgres"), filepath.Join(tmp, "deploy", "postgres"))
	dir := filepath.Join(tmp, "deploy", "compose")
	override, err := os.ReadFile(filepath.Join(repo, "test", "compose", "governance-override.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "override.yaml"), override, 0o644); err != nil {
		t.Fatal(err)
	}
	var nonce [4]byte
	_, _ = rand.Read(nonce[:])
	s := &stack{t: t, dir: dir, project: "pdk-gov-" + hex.EncodeToString(nonce[:])}
	t.Setenv("PANDOKOS_TEST_IMAGE", image)
	if out, errs, err := run(t, dir, "", 60*time.Second, "./setup.sh"); err != nil {
		t.Fatalf("setup.sh: %v\n%s\n%s", err, out, errs)
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _, _ := s.compose("", 60*time.Second, "logs", "--no-color")
			t.Logf("docker compose logs:\n%s", out)
		}
		_, _, _ = s.compose("", 120*time.Second, "down", "-v", "--remove-orphans")
	})
	ca := x509.NewCertPool()
	pem, err := os.ReadFile(filepath.Join(dir, "secrets", "tls_cert"))
	if err != nil {
		t.Fatal(err)
	}
	ca.AppendCertsFromPEM(pem)
	trusting := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca, ServerName: "localhost"}}}
	s.mustCompose("", 10*time.Minute, "up", "-d", "--wait")

	fake := fakeprovider.NewOn(t, "0.0.0.0:0")
	fake.Accept(fixtures.CanaryCredential)
	receiver := dbtest.NewOrganizationWebhookReceiverOn(t, "0.0.0.0:0")
	const boot, orgKey = "/home/nonroot/bootstrap.key", "/home/nonroot/governance-org.key"
	s.mustCompose("", 60*time.Second, "exec", "-T", "pandokos", "/pandokos", "init", "--key-out", boot)
	s.pdk(boot, "", "organization", "create", "--max-tenants", "10", "--administrator-key-out", orgKey, "governance-org")
	s.pdk(boot, "", "endpoint", "update", "--base-url", fmt.Sprintf("http://host.docker.internal:%d", fake.Port()), "--private", "openai", "default")
	s.pdk(boot, "", "model", "create", "--availability", "all", "openai/fake-basic")

	// Two tenants of the organization, each with a credential and an inference key, and no ceiling of its own.
	keys := map[string]string{}
	for _, name := range []string{"first", "second"} {
		admin := "/home/nonroot/" + name + "-admin.key"
		s.pdk(orgKey, "", "tenant", "create", "--organization", "governance-org", "--admin-key-out", admin, name)
		s.pdk(admin, fixtures.CanaryCredential, "credential", "create", "--provider", "openai", "--secret-file", "/dev/stdin", "main")
		s.pdk(admin, "", "service-account", "create", "--role", "inference", "app")
		s.pdk(admin, "", "key", "create", "--service-account", "app", "--key-out", "/home/nonroot/"+name+".key")
		local := filepath.Join(tmp, name+".key")
		s.mustCompose("", 60*time.Second, "cp", "pandokos:/home/nonroot/"+name+".key", local)
		b, err := os.ReadFile(local)
		if err != nil {
			t.Fatal(err)
		}
		keys[name] = strings.TrimSpace(string(b))
	}

	// The platform's ceiling on the organization as a whole, and the organization's webhook (its secret is printed once, to a
	// file of the container that the test reads).
	s.pdk(boot, "", "platform-limit", "create", "--organization", "governance-org", "--metric", "requests_per_day", "--limit", "4")
	s.pdk(orgKey, "", "organization", "webhook", "set", "--organization", "governance-org",
		"--url", fmt.Sprintf("http://host.docker.internal:%d/events", receiver.Port()), "--secret-out", "/home/nonroot/webhook.secret")
	secretFile := filepath.Join(tmp, "webhook.secret")
	s.mustCompose("", 60*time.Second, "cp", "pandokos:/home/nonroot/webhook.secret", secretFile)
	b, err := os.ReadFile(secretFile)
	if err != nil {
		t.Fatal(err)
	}
	receiver.Accept(strings.TrimSpace(string(b)))

	call := func(key string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://localhost:8080/openai/v1/chat/completions",
			strings.NewReader(`{"model":"fake-basic","messages":[{"role":"user","content":"governance"}]}`))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := trusting.Do(req)
		if err != nil {
			t.Fatalf("an inference call: %v", err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	testutil.Eventually(t, 90*time.Second, "readiness over TLS", func() bool {
		resp, err := trusting.Get("https://localhost:8080/readyz")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == 200
	})

	t.Run("the two tenants share the ceiling of their organization", func(t *testing.T) {
		for i, name := range []string{"first", "second", "first", "second"} {
			if status := call(keys[name]); status != http.StatusOK {
				t.Fatalf("call %d of tenant %s within the ceiling of 4: %d", i+1, name, status)
			}
		}
		for _, name := range []string{"first", "second"} {
			if status := call(keys[name]); status != http.StatusTooManyRequests {
				t.Errorf("tenant %s above the ceiling of its organization: %d, want 429", name, status)
			}
		}
	})

	t.Run("the receiver gets the signed event of the exhaustion", func(t *testing.T) {
		const exhausted = "io.pandokos.organization.limit_exhausted.v1"
		testutil.Eventually(t, 2*time.Minute, "the event of the exhaustion at the receiver", func() bool {
			for _, d := range receiver.Deliveries() {
				if strings.Contains(string(d.Body), exhausted) {
					return true
				}
			}
			return false
		})
		for _, d := range receiver.Deliveries() {
			if !d.Verified {
				t.Errorf("a delivery whose signature does not verify with the secret the webhook returned: %s", d.ID)
			}
		}
		if out := s.pdk(orgKey, "", "organization", "events", "export", "--organization", "governance-org"); !strings.Contains(out, exhausted) {
			t.Errorf("the log of the organization does not hold the event of the exhaustion:\n%s", out)
		}
	})
}
