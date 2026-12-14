//go:build compose

package compose

// The Compose reference with three replicas behind each load balancer (sprint 8.1, T-1207 to T-1213), against
// deploy/compose/replicas and a built image (PANDOKOS_TEST_IMAGE). The project of each load balancer is brought
// up for each case and taken down (volumes included) before the next one comes up: the networks of the
// reference have fixed subnets, so two projects cannot coexist.
//
// The contract of the files, which part D2 keeps: deploy/compose/replicas/{setup.sh, compose.yaml,
// compose.haproxy.yaml, compose.traefik.yaml}; the services postgres, migrate, valkey, pandokos-1, pandokos-2,
// pandokos-3 and the load balancer, which is the service lb of both overlays (its DNS name on the network
// management is lb); the load balancer publishes its inference entry point (container port 8080) on 127.0.0.1, over TLS with the certificate of secrets/tls_cert, and has its
// administration entry point (container port 8081) on the network management, which is internal and published
// nowhere; the replicas log in JSON on their standard output.

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

var loadBalancers = []string{"haproxy", "traefik"}

// lbService is the name of the load balancer's service in both overlays.
const lbService = "lb"

// replicaStack is one running project of the replicas reference behind one load balancer.
type replicaStack struct {
	*stack
	lb       string
	secrets  string
	inferURL string
	client   *http.Client
	admin    string // the demo tenant's administrator key file in the replicas' containers
	apiKey   string // the demo tenant's inference key
	tenantID string
	fake     *fakeprovider.Server
}

// replicasFor brings up the project of load balancer lb for the life of t, with a demo tenant, a credential the
// fake provider accepts and an inference key, and takes it down, with its volumes, when t ends. The reference
// fixes the subnets of its networks, so two projects cannot run at once: the caller runs the load balancers one
// after the other and the project of one is gone before the next one starts.
func replicasFor(t *testing.T, lb string) *replicaStack {
	t.Helper()
	image := os.Getenv("PANDOKOS_TEST_IMAGE")
	if image == "" {
		t.Fatal("PANDOKOS_TEST_IMAGE is not set: build the image (make image) and name it; this test fails, it does not skip")
	}
	t.Setenv("PANDOKOS_TEST_IMAGE", image)
	repo := testutil.RepoRoot(t)
	tmp := t.TempDir()
	copyTree(t, filepath.Join(repo, "deploy", "compose"), filepath.Join(tmp, "deploy", "compose"))
	copyTree(t, filepath.Join(repo, "deploy", "postgres"), filepath.Join(tmp, "deploy", "postgres"))
	dir := filepath.Join(tmp, "deploy", "compose", "replicas")
	override, err := os.ReadFile(filepath.Join(repo, "test", "compose", "replicas-override.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "override.yaml"), override, 0o644); err != nil {
		t.Fatal(err)
	}
	var nonce [4]byte
	_, _ = rand.Read(nonce[:])
	s := &replicaStack{stack: &stack{t: t, dir: dir, project: "pdk-" + lb[:2] + "-" + hex.EncodeToString(nonce[:])}, lb: lb, secrets: filepath.Join(dir, "secrets")}
	t.Cleanup(func() {
		if t.Failed() {
			out, _, _ := s.compose("", 2*time.Minute, "logs", "--no-color", "--tail", "100")
			t.Logf("docker compose logs (%s):\n%s", lb, out)
		}
		if out, errs, err := s.compose("", 3*time.Minute, "down", "-v", "--remove-orphans"); err != nil {
			t.Errorf("docker compose down: %v\n%s\n%s", err, out, errs)
		}
	})

	if out, errs, err := run(t, dir, "", 90*time.Second, "./setup.sh"); err != nil {
		t.Fatalf("setup.sh: %v\n%s\n%s", err, out, errs)
	}
	s.mustCompose("", 10*time.Minute, "up", "-d", "--wait")

	pem, err := os.ReadFile(filepath.Join(s.secrets, "tls_cert"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("secrets/tls_cert holds no certificate")
	}
	s.client = &http.Client{Timeout: 2 * time.Minute, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "localhost"}}}
	port := strings.TrimSpace(s.mustCompose("", 30*time.Second, "port", lbService, "8080"))
	s.inferURL = "https://localhost:" + port[strings.LastIndex(port, ":")+1:]
	// The replicas have no Docker health check (the image has no tool to make one), so "up --wait" returns when
	// they run: the load balancer's own checks decide when it sends them requests.
	testutil.Eventually(t, 3*time.Minute, "the load balancer to find a ready replica", func() bool {
		resp, err := s.client.Get(s.inferURL + "/readyz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})

	s.fake = fakeprovider.NewOn(t, "0.0.0.0:0")
	s.fake.Accept(fixtures.CanaryCredential)
	const boot = "/home/nonroot/bootstrap.key"
	s.admin = "/home/nonroot/demo-admin.key"
	s.pdkOn("pandokos-1", boot, "", "init", "--key-out", boot)
	const demoOrg = "/home/nonroot/demo-org.key"
	s.pdkOn("pandokos-1", boot, "", "organization", "create", "--max-tenants", "10", "--administrator-key-out", demoOrg, "demo-org")
	out := s.pdkOn("pandokos-1", demoOrg, "", "tenant", "create", "--organization", "demo-org", "demo", "--admin-key-out", s.admin)
	s.tenantID = regexp.MustCompile(`(?m)^id: ([0-9a-f-]{36})$`).FindStringSubmatch(out)[1]
	s.pdkOn("pandokos-1", boot, "", "endpoint", "update", "--base-url", fmt.Sprintf("http://host.docker.internal:%d", s.fake.Port()), "--private", "openai", "default")
	for _, m := range []string{fakeprovider.ModelBasic, fakeprovider.ModelGatedStream, fakeprovider.ModelTimed} {
		s.pdkOn("pandokos-1", boot, "", "model", "create", "--availability", "all", "openai/"+m)
	}
	s.pdkOn("pandokos-1", s.admin, fixtures.CanaryCredential, "credential", "create", "--provider", "openai", "--secret-file", "/dev/stdin", "openai-main")
	sa := s.pdkOn("pandokos-1", s.admin, "", "service-account", "create", "--role", "inference", "workload")
	saID := regexp.MustCompile(`(?m)^id: ([0-9a-f-]{36})$`).FindStringSubmatch(sa)[1]
	s.apiKey = s.newKey(saID)
	return s
}

// newKey issues a key for a service account of the demo tenant: key create prints the key as the "key:" line
// after the key's metadata, which is how the quick-start reads it (docs/operations/compose.md).
func (s *replicaStack) newKey(serviceAccount string) string {
	s.t.Helper()
	out := s.pdkOn("pandokos-1", s.admin, "", "key", "create", "--service-account", serviceAccount)
	m := regexp.MustCompile(`(?m)^key:\s+(pdk_\S+)$`).FindStringSubmatch(out)
	if m == nil {
		s.t.Fatalf("key create printed no \"key:\" line")
	}
	return m[1]
}

// compose runs docker compose for the project with the overlay of the load balancer (it shadows the method of the
// single-instance reference).
func (s *replicaStack) compose(stdin string, bound time.Duration, args ...string) (string, string, error) {
	full := append([]string{"compose", "-p", s.project, "-f", "compose.yaml", "-f", "compose." + s.lb + ".yaml", "-f", "override.yaml"}, args...)
	return run(s.t, s.dir, stdin, bound, "docker", full...)
}

func (s *replicaStack) mustCompose(stdin string, bound time.Duration, args ...string) string {
	s.t.Helper()
	out, errs, err := s.compose(stdin, bound, args...)
	if err != nil {
		s.t.Fatalf("docker compose %s: %v\nstdout: %s\nstderr: %s", strings.Join(args, " "), err, out, errs)
	}
	return out
}

// pdkOn runs the CLI in a replica's container with a key file.
func (s *replicaStack) pdkOn(service, keyFile, stdin string, args ...string) string {
	s.t.Helper()
	full := append([]string{"exec", "-T", "-e", "PANDOKOS_CLI_KEY_FILE=" + keyFile, service, "/pandokos"}, args...)
	return s.mustCompose(stdin, 90*time.Second, full...)
}

func (s *replicaStack) call(model string) (int, string, error) {
	body := `{"model":"` + model + `","messages":[{"role":"user","content":"call"}]}`
	req, _ := http.NewRequest(http.MethodPost, s.inferURL+"/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), nil
}

func (s *replicaStack) logsOf(service string) string {
	return s.mustCompose("", 60*time.Second, "logs", "--no-color", service)
}

// requestsServed counts the request lines of a replica's log.
func (s *replicaStack) requestsServed(service string) int {
	return strings.Count(s.logsOf(service), `"msg":"request"`)
}

// eachLB runs a case once for each load balancer, one after the other, each against a project of its own that
// is taken down, volumes included, before the next one comes up (the reference fixes the subnets of its
// networks, so two projects cannot coexist).
func eachLB(t *testing.T, f func(t *testing.T, s *replicaStack)) {
	for _, lb := range loadBalancers {
		t.Run(lb, func(t *testing.T) {
			f(t, replicasFor(t, lb))
		})
	}
}

func TestReplicasReference(t *testing.T) { eachLB(t, checkReference) }

func TestReplicasStreaming(t *testing.T) { eachLB(t, checkStreaming) }

func TestReplicasLimits(t *testing.T) { eachLB(t, checkLimits) }

func TestReplicasHealthAndDrain(t *testing.T) { eachLB(t, checkHealthAndDrain) }

func TestReplicasAdminFrontend(t *testing.T) { eachLB(t, checkAdminFrontend) }

func TestReplicasRevocation(t *testing.T) { eachLB(t, checkRevocation) }

func TestReplicasCanary(t *testing.T) { eachLB(t, checkCanary) }

// checkReference is T-1207: setup.sh, up, three replicas healthy, a call through the load balancer,
// containers hardened, Valkey with TLS and the ACL user, only loopback ports.
func checkReference(t *testing.T, s *replicaStack) {
	out := s.mustCompose("", 60*time.Second, "ps", "-a", "--format", "json")
	running := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var c struct {
			Service, State, Health string
			ExitCode               int
			Publishers             []struct {
				URL           string
				PublishedPort int
			}
		}
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		for _, p := range c.Publishers {
			if p.PublishedPort != 0 && p.URL != "127.0.0.1" {
				t.Errorf("%s publishes port %d on %q, want 127.0.0.1", c.Service, p.PublishedPort, p.URL)
			}
			if p.PublishedPort != 0 && (c.Service == "postgres" || c.Service == "valkey" || strings.HasPrefix(c.Service, "pandokos-")) {
				t.Errorf("%s is published on port %d: only the load balancer's inference entry point is", c.Service, p.PublishedPort)
			}
		}
		if c.State == "running" {
			running[c.Service] = true
		}
		if c.Service == "migrate" && (c.State != "exited" || c.ExitCode != 0) {
			t.Errorf("migrate: %s exit %d", c.State, c.ExitCode)
		}
	}
	for _, name := range []string{"pandokos-1", "pandokos-2", "pandokos-3", "valkey", "postgres", lbService} {
		if !running[name] {
			t.Errorf("%s is not running", name)
		}
	}
	if code, body, err := s.call(fakeprovider.ModelBasic); err != nil || code != 200 || !strings.Contains(body, `"choices"`) {
		t.Fatalf("a call through %s: %d %v %s", s.lb, code, err, body)
	}
	// Hardened containers: read-only root, no capabilities, no new privileges, not privileged.
	for _, name := range []string{"pandokos-1", "pandokos-2", "pandokos-3", "valkey", lbService} {
		id := strings.TrimSpace(s.mustCompose("", 30*time.Second, "ps", "-q", name))
		insp, errs, err := run(t, "", "", 30*time.Second, "docker", "inspect", id, "--format", "{{.HostConfig.ReadonlyRootfs}} {{.HostConfig.Privileged}} {{.HostConfig.CapDrop}} {{.HostConfig.SecurityOpt}}")
		if err != nil {
			t.Fatalf("inspect %s: %v %s", name, err, errs)
		}
		insp = strings.TrimSpace(insp)
		if !strings.HasPrefix(insp, "true false") || !strings.Contains(insp, "ALL") || !strings.Contains(insp, "no-new-privileges") {
			t.Errorf("%s is not hardened (read-only, not privileged, cap_drop ALL, no-new-privileges): %s", name, insp)
		}
	}
	// Valkey speaks TLS only and has the ACL user: the replicas are ready, so they authenticated, and a plain
	// connection is not answered.
	if out, _, _ := s.compose("", 30*time.Second, "exec", "-T", "valkey", "sh", "-c", "printf 'PING\\r\\n' | timeout 3 nc 127.0.0.1 6379"); strings.Contains(out, "PONG") {
		t.Error("Valkey answered PING in clear text")
	}
	if logs := s.logsOf("valkey"); !strings.Contains(strings.ToLower(logs), "ready to accept") {
		t.Errorf("Valkey did not start:\n%s", logs)
	}
	if logs := s.logsOf("pandokos-1"); !strings.Contains(logs, `"msg":"counter store ready"`) || !strings.Contains(logs, `"tls":true`) {
		t.Errorf("replica 1 did not log \"counter store ready\" with tls true")
	}
}

// checkStreaming is T-1208: the chunks of a stream arrive with the provider's gaps; a silent gap of
// 45 s survives; a client that leaves cancels the provider's request.
func checkStreaming(t *testing.T, s *replicaStack) {
	open := func() *http.Response {
		body := `{"model":"` + fakeprovider.ModelGatedStream + `","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"call"}]}`
		req, _ := http.NewRequest(http.MethodPost, s.inferURL+"/openai/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+s.apiKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	first := make([]byte, 1)
	// A client that leaves cancels the provider's request. This comes first: Release opens the gate of the fake
	// provider for good, and a stream that is not held has no request to cancel.
	resp2 := open()
	if resp2.StatusCode != 200 {
		resp2.Body.Close()
		t.Fatalf("stream: %d", resp2.StatusCode)
	}
	if _, err := io.ReadFull(resp2.Body, first); err != nil {
		resp2.Body.Close()
		t.Fatalf("the first byte of a stream: %v", err)
	}
	_ = resp2.Body.Close()
	if !s.fake.WaitCancelled(30 * time.Second) {
		t.Error("the provider's request was not cancelled when the client left")
	}

	resp := open()
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("stream: %d", resp.StatusCode)
	}
	start := time.Now()
	if _, err := io.ReadFull(resp.Body, first); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the first byte took %v: the load balancer buffers", d)
	}
	time.Sleep(45 * time.Second) // a silent gap: the load balancer must not cut it
	s.fake.Release()
	rest, err := io.ReadAll(resp.Body)
	if err != nil || !strings.HasSuffix(string(rest), "data: [DONE]\n\n") {
		t.Errorf("the stream did not survive a silent gap of 45 s: %v %.80q", err, rest)
	}
	if gap := time.Since(start); gap < 45*time.Second {
		t.Errorf("the whole stream took %v, the first chunk came long before the last", gap)
	}
}

// checkLimits is T-1209: request rate and concurrency exact through the load balancer, every replica
// served requests, and consecutive requests on one client connection reach more than one replica.
func checkLimits(t *testing.T, s *replicaStack) {
	rule := s.pdkOn("pandokos-1", s.admin, "", "limit", "create", "--tenant", s.tenantID, "--metric", "requests_per_minute", "--limit", "30")
	ruleID := regexp.MustCompile(`(?m)^id: (\S+)$`).FindStringSubmatch(rule)
	if ruleID == nil {
		t.Fatalf("limit create printed no id:\n%s", rule)
	}
	// The rule is the tenant's for the rest of the project: the next cases make calls of their own.
	t.Cleanup(func() {
		if _, errs, err := s.compose("", 90*time.Second, "exec", "-T", "-e", "PANDOKOS_CLI_KEY_FILE="+s.admin, "pandokos-1", "/pandokos", "limit", "delete", "--tenant", s.tenantID, ruleID[1]); err != nil {
			t.Errorf("limit delete: %v\n%s", err, errs)
		}
		time.Sleep(3 * time.Second)
	})
	time.Sleep(3 * time.Second)
	ok, refused := 0, 0
	for range 60 {
		switch code, _, err := s.call(fakeprovider.ModelBasic); {
		case err != nil:
			t.Fatal(err)
		case code == 200:
			ok++
		case code == 429:
			refused++
		}
	}
	if ok != 30 || refused != 30 {
		t.Errorf("a limit of 30 a minute through %s: %d admitted and %d refused of 60, want 30 and 30", s.lb, ok, refused)
	}
	for _, name := range []string{"pandokos-1", "pandokos-2", "pandokos-3"} {
		if n := s.requestsServed(name); n == 0 {
			t.Errorf("%s served no request through %s", name, s.lb)
		}
	}
	// One client connection: the load balancer balances requests, not connections.
	before := map[string]int{}
	names := []string{"pandokos-1", "pandokos-2", "pandokos-3"}
	for _, n := range names {
		before[n] = s.requestsServed(n)
	}
	conn := &http.Client{Transport: s.client.Transport.(*http.Transport).Clone()}
	for range 30 {
		req, _ := http.NewRequest(http.MethodPost, s.inferURL+"/openai/v1/chat/completions", strings.NewReader(`{"model":"`+fakeprovider.ModelBasic+`","messages":[{"role":"user","content":"call"}]}`))
		req.Header.Set("Authorization", "Bearer "+s.apiKey)
		req.Header.Set("Content-Type", "application/json")
		if resp, err := conn.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}
	moved := 0
	for _, n := range names {
		if s.requestsServed(n) > before[n] {
			moved++
		}
	}
	if moved < 2 {
		t.Errorf("30 requests on one client connection reached %d replicas, want more than one: the load balancer balances requests, not connections", moved)
	}
}

// checkHealthAndDrain is T-1210: a replica that is killed gets no request after two failed checks and
// only its requests in flight fail; one that is stopped gracefully fails none; started again it serves.
func checkHealthAndDrain(t *testing.T, s *replicaStack) {
	var mu sync.Mutex
	type result struct {
		at   time.Time
		code int
		err  error
	}
	var results []result
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				code, _, err := s.call(fakeprovider.ModelBasic)
				mu.Lock()
				results = append(results, result{time.Now(), code, err})
				mu.Unlock()
				time.Sleep(20 * time.Millisecond)
			}
		}()
	}
	time.Sleep(5 * time.Second)
	killed := time.Now()
	s.mustCompose("", 60*time.Second, "kill", "pandokos-2")
	time.Sleep(20 * time.Second)
	stopped := time.Now()
	s.mustCompose("", 120*time.Second, "stop", "pandokos-3")
	time.Sleep(10 * time.Second)
	s.mustCompose("", 60*time.Second, "start", "pandokos-2", "pandokos-3")
	testutil.Eventually(t, 120*time.Second, "the replicas to run", func() bool {
		out := s.mustCompose("", 30*time.Second, "ps", "--format", "json")
		return strings.Count(out, `"Service":"pandokos-`) >= 3 && !strings.Contains(out, `"State":"restarting"`)
	})
	time.Sleep(10 * time.Second)
	close(stop)
	wg.Wait()
	var after, graceful int
	for _, r := range results {
		failed := r.err != nil || (r.code != 200 && r.code != 429)
		switch {
		case failed && r.at.After(killed.Add(8*time.Second)) && r.at.Before(stopped):
			after++
		case failed && r.at.After(stopped) && r.at.Before(stopped.Add(10*time.Second)):
			graceful++
		}
	}
	if after != 0 {
		t.Errorf("%d requests failed more than 8 s after a replica was killed: after 2 failed checks it must get none", after)
	}
	if graceful != 0 {
		t.Errorf("%d requests failed while a replica was stopped gracefully, want none", graceful)
	}
	for _, name := range []string{"pandokos-2", "pandokos-3"} {
		before := s.requestsServed(name)
		testutil.Eventually(t, 90*time.Second, name+" to serve after it was started again", func() bool {
			for range 10 {
				_, _, _ = s.call(fakeprovider.ModelBasic)
			}
			return s.requestsServed(name) > before
		})
	}
}

// oneShot runs the CLI in a throwaway container of the image on the management network, which is where the
// load balancer's administration entry point is.
func (s *replicaStack) oneShot(keyFile string, args ...string) (string, string, error) {
	// The container runs as the image's user, which cannot read the secrets directory: it gets a copy of the
	// certificate, which is public, readable by all.
	pem, err := os.ReadFile(filepath.Join(s.secrets, "tls_cert"))
	if err != nil {
		return "", "", err
	}
	ca := filepath.Join(s.t.TempDir(), "tls_cert")
	if err := os.WriteFile(ca, pem, 0o644); err != nil {
		return "", "", err
	}
	full := []string{"run", "--rm", "--network", s.project + "_management", "-v", ca + ":/ca/tls_cert:ro", "-v", s.project + "_keys:/home/nonroot",
		"-e", "PANDOKOS_CLI_SERVER=https://" + lbService + ":8081", "-e", "PANDOKOS_CLI_CA_FILE=/ca/tls_cert", "-e", "PANDOKOS_CLI_KEY_FILE=" + keyFile,
		"--entrypoint", "/pandokos", os.Getenv("PANDOKOS_TEST_IMAGE")}
	return run(s.t, "", "", 60*time.Second, "docker", append(full, args...)...)
}

// checkAdminFrontend is T-1211: the administration API answers on its entry point only, that entry
// point is on the internal network only.
func checkAdminFrontend(t *testing.T, s *replicaStack) {
	// Not on the inference entry point.
	req, _ := http.NewRequest(http.MethodGet, s.inferURL+"/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == 200 {
		t.Error("the administration API answered on the inference entry point")
	}
	// The entry point is on the internal network only.
	out, errs, err := run(t, "", "", 30*time.Second, "docker", "network", "inspect", s.project+"_management", "--format", "{{.Internal}}")
	if err != nil || strings.TrimSpace(out) != "true" {
		t.Errorf("the management network is not internal: %q %v %s", out, err, errs)
	}
	ps := s.mustCompose("", 30*time.Second, "ps", "--format", "json", lbService)
	if strings.Contains(ps, `"PublishedPort":8081`) {
		t.Errorf("the administration entry point is published on the host:\n%s", ps)
	}
	// And it answers, to a client on that network.
	if stdout, stderr, err := s.oneShot(s.admin, "whoami"); err != nil {
		t.Fatalf("the administration entry point does not answer on the management network: %v\n%s\n%s", err, stdout, stderr)
	}
	// Whether the replicas believe X-Forwarded-For from the load balancer is not seen here: no audit row stores an
	// address (the sign-in guide says so), the address is only the source a sign-in's throttle counts against.
}

// checkRevocation is T-1212: a key revoked through the administration entry point is refused through
// the inference one by every replica within 2 s.
func checkRevocation(t *testing.T, s *replicaStack) {
	sa := regexp.MustCompile(`(?m)^id: ([0-9a-f-]{36})$`).FindStringSubmatch(s.pdkOn("pandokos-1", s.admin, "", "service-account", "create", "--role", "inference", "revocable"))[1]
	out := s.pdkOn("pandokos-1", s.admin, "", "key", "create", "--service-account", sa)
	idm := regexp.MustCompile(`(?m)^(?:key )?id: (\S+)$`).FindStringSubmatch(out)
	km := regexp.MustCompile(`(?m)^key:\s+(pdk_\S+)$`).FindStringSubmatch(out)
	if idm == nil || km == nil {
		t.Fatal("key create printed no id or no key line")
	}
	keyID, key := idm[1], km[1]
	callWith := func() int {
		req, _ := http.NewRequest(http.MethodPost, s.inferURL+"/openai/v1/chat/completions", strings.NewReader(`{"model":"`+fakeprovider.ModelBasic+`","messages":[{"role":"user","content":"call"}]}`))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.client.Do(req)
		if err != nil {
			return 0
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for range 6 { // every replica has it cached
		if callWith() != 200 {
			t.Fatal("the new key was not accepted")
		}
	}
	if _, stderr, err := s.oneShot(s.admin, "key", "revoke", "--tenant", s.tenantID, "--reason", "test", keyID); err != nil {
		t.Fatalf("revoke through the administration entry point: %v %s", err, stderr)
	}
	start := time.Now()
	for time.Since(start) < 2*time.Second {
		callWith()
	}
	for range 12 { // all three replicas, however the requests are balanced
		if code := callWith(); code != 401 && code != 403 {
			t.Errorf("a call with the revoked key answered %d 2 s after the revocation", code)
		}
	}
}

// checkCanary is T-1213: no secret in the output of any container, the load balancer's included.
func checkCanary(t *testing.T, s *replicaStack) {
	logs := s.mustCompose("", 120*time.Second, "logs", "--no-color")
	secrets := append(testutil.KeyForms(s.apiKey), testutil.SecretForms(fixtures.CanaryCredential)...)
	for _, name := range []string{"db_superuser", "db_owner", "db_gateway", "db_admin", "db_worker", "pandokos_kek", "valkey_password"} {
		if b, err := os.ReadFile(filepath.Join(s.secrets, name)); err == nil && len(strings.TrimSpace(string(b))) >= 8 {
			secrets = append(secrets, testutil.SecretForms(strings.TrimSpace(string(b)))...)
		}
	}
	testutil.AssertAbsent(t, "docker compose logs ("+s.lb+")", logs, secrets...)
}
