//go:build kind

package kind

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/traffic"
)

const (
	release     = "pandokos"
	inferenceHT = "api.example.test"
	adminHT     = "admin.example.test"
)

// site is one installation of the chart in one namespace of one cluster: the prerequisites, the secrets of the
// chart, the fake provider on the host, and the ways in (the ingress and the admin Service by port-forward).
type site struct {
	t        *testing.T
	c        *Cluster
	ns       string
	svc      *Services
	fake     *fakeprovider.Server
	canaries *instance.Canaries
	caFile   string
	bin      instance.Binary // this tree's binary, for the command line against the admin Service
	platform string          // the platform key, read from the output of init
	adminURL string
	chart    string
	secrets  []string // every secret value made here, for the canary scans
	tenants  *fixture.Tenants

	followMu sync.Mutex
	followed bytes.Buffer // the logs of every pod of the release as they were written, including pods since replaced
}

func (s *site) canary(v string) { s.canaries.Add(v); s.secrets = append(s.secrets, v) }

// hostGateway is the address of the host as the pods see it: the gateway of the IPv4 entry of the Docker network
// of the node; an entry without a Gateway gives the first host address of its subnet.
func hostGateway(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("docker", "network", "inspect", "kind", "-f", "{{json .IPAM.Config}}").Output()
	if err != nil {
		t.Fatalf("docker network inspect kind: %v", err)
	}
	var cfg []struct{ Subnet, Gateway string }
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("the IPAM config of the kind network is not JSON: %v\n%s", err, out)
	}
	for _, e := range cfg {
		if ip := net.ParseIP(e.Gateway); ip != nil && ip.To4() != nil {
			return e.Gateway
		}
	}
	for _, e := range cfg {
		if _, n, err := net.ParseCIDR(e.Subnet); err == nil && n.IP.To4() != nil {
			ip := n.IP.To4()
			return net.IPv4(ip[0], ip[1], ip[2], ip[3]+1).String()
		}
	}
	t.Fatalf("the kind network has no IPv4 gateway or subnet; IPAM config: %s", out)
	return ""
}

// newSite makes a cluster, the prerequisites, the ingress controller and the secrets of the chart, and
// returns the site; nothing of the chart is installed yet.
func newSite(t *testing.T) *site {
	t.Helper()
	c := New(t)
	ns := c.Namespace(t)
	s := &site{t: t, c: c, ns: ns, canaries: &instance.Canaries{}, chart: filepath.Join(testutil.RepoRoot(t), "deploy", "helm", "pandokos")}
	c.Canaries = s.canaries
	s.svc = c.Prerequisites(t, ns)
	for _, p := range s.svc.Passwords {
		s.canary(p)
	}
	c.Ingress(t)
	s.followLogs()
	s.fake = fakeprovider.NewOn(t, "0.0.0.0:0")
	s.bin = instance.Build(t).WithCanaries(s.canaries)

	kekValue := fixture.ReadTrim(testutil.WriteKEK(t))
	s.canary(kekValue)
	c.secret(ns, "pandokos-kek", map[string]string{"kek": kekValue})
	token := "scrape-" + randHex(t, 16)
	s.canary(token)
	c.secret(ns, "pandokos-scrape", map[string]string{"token": token})

	hosts := []string{release, release + "-inference", release + "-admin", inferenceHT, adminHT}
	var dns []string
	for _, h := range hosts {
		dns = append(dns, h, h+"."+ns, h+"."+ns+".svc")
	}
	// The certificate of both listeners names every way the suite (and the cluster) reaches them: the Service
	// and ingress names, and the loopback address of the kubectl port-forward the command line goes through
	// (https://127.0.0.1:<port>), which verifies the certificate against that address, never skipped.
	dns = append(dns, "localhost")
	ca, cert, key := testcert.Files(t, dns, []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback})
	s.caFile = ca
	for _, name := range []string{"pandokos-tls-inference", "pandokos-tls-admin"} {
		c.Kubectl("create", "secret", "tls", name, "-n", ns, "--cert="+cert, "--key="+key)
	}
	s.canary(fixture.ReadTrim(key))
	return s
}

// values writes the values of the installation (topology and extra lines of YAML appended) and returns the
// file. The configuration reaches the pods as the chart's config value, never as a Secret.
func (s *site) values(topology string, extra string) string {
	s.t.Helper()
	// The policies are off unless the extra lines set them: a key given twice is not a valid values file.
	policy := "networkPolicy:\n  enabled: false"
	if strings.Contains(extra, "\nnetworkPolicy:") || strings.HasPrefix(extra, "networkPolicy:") {
		policy = "# networkPolicy: set below"
	}
	v := fmt.Sprintf(`topology: %[1]s
image:
  repository: %[2]s
  tag: %[3]s
  pullPolicy: Never
database:
  passwords:
    gateway: {secret: %[4]s, key: password}
    admin: {secret: %[5]s, key: password}
    worker: {secret: %[6]s, key: password}
    owner: {secret: %[7]s, key: password}
  ca: {secret: %[8]s, key: ca.crt}
kek:
  local: {secret: pandokos-kek, key: kek}
counterStore:
  password: {secret: %[9]s, key: password}
  ca: {secret: %[10]s, key: ca.crt}
tls:
  inference: {secret: pandokos-tls-inference}
  admin: {secret: pandokos-tls-admin}
telemetry:
  scrapeToken: {secret: pandokos-scrape, key: token}
%[20]s
migration:
  activeDeadlineSeconds: 240
config:
  database:
    address: %[11]s
    name: %[12]s
    gateway: {user: %[15]s}
    admin: {user: %[16]s}
    worker: {user: %[17]s}
    owner: {user: %[18]s}
  limits:
    store:
      kind: valkey
      valkey: {addresses: ["%[13]s"], username: %[19]s}
%[14]s`, topology, imageRepo(s.t, "PANDOKOS_TEST_IMAGE"), imageTag(s.t, "PANDOKOS_TEST_IMAGE"),
		s.svc.DatabaseSecrets["gateway"], s.svc.DatabaseSecrets["admin"], s.svc.DatabaseSecrets["worker"], s.svc.DatabaseSecrets["owner"],
		s.svc.DatabaseCASecret, s.svc.ValkeySecret, s.svc.ValkeyCASecret, s.svc.DatabaseAddress, s.svc.DatabaseName, s.svc.ValkeyAddress, extra,
		s.svc.DatabaseUsers["gateway"], s.svc.DatabaseUsers["admin"], s.svc.DatabaseUsers["worker"], s.svc.DatabaseUsers["owner"], s.svc.ValkeyUser, policy)
	file := filepath.Join(s.t.TempDir(), "values.yaml")
	if err := os.WriteFile(file, []byte(v), 0o600); err != nil {
		s.t.Fatal(err)
	}
	return file
}

var reInitKey = regexp.MustCompile(`(?m)^key:[ \t]+(\S+)[ \t]*$`)

var reImageRef = regexp.MustCompile(`^(.+):([^:/]+)$`)

func imageRepo(t *testing.T, env string) string { t.Helper(); return splitImage(t, env)[0] }
func imageTag(t *testing.T, env string) string  { t.Helper(); return splitImage(t, env)[1] }
func splitImage(t *testing.T, env string) []string {
	t.Helper()
	m := reImageRef.FindStringSubmatch(os.Getenv(env))
	if m == nil {
		t.Fatalf("%s=%q is not repository:tag", env, os.Getenv(env))
	}
	return m[1:]
}

// verbose is instance.VerboseEnv as values of the chart: what the canaries of the site read.
var verbose = []string{"--set", "config.log.level=debug", "--set", "config.telemetry.traces.sample_ratio=1"}

// install loads the images, installs the chart with --wait and returns the output. The migration Job is a
// pre-install hook: it runs before any Deployment exists.
func (s *site) install(valuesFile string) {
	s.t.Helper()
	for _, e := range requiredImages {
		s.c.Load(os.Getenv(e))
	}
	out, err := s.c.Helm(append([]string{"install", release, s.chart, "-n", s.ns, "-f", valuesFile, "--wait", "--timeout", "8m"}, verbose...)...)
	if err != nil {
		s.t.Fatalf("helm install: %v\n%s", err, out)
	}
}

// upgrade runs helm upgrade to the image of the environment variable and returns the output and the error.
func (s *site) upgrade(valuesFile, imageEnv string, flags ...string) (string, error) {
	s.t.Helper()
	return s.c.Helm(append(append([]string{"upgrade", release, s.chart, "-n", s.ns, "-f", valuesFile, "--wait", "--timeout", "8m",
		"--set", "image.repository=" + imageRepo(s.t, imageEnv), "--set", "image.tag=" + imageTag(s.t, imageEnv)}, verbose...), flags...)...)
}

// forward keeps a kubectl port-forward to a Service and returns the local address; it ends with the test.
func (s *site) forward(namespace, target string, port int) string {
	s.t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.t.Fatal(err)
	}
	local := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, filepath.Join(s.c.Tools, "kubectl"), "port-forward", "-n", namespace, target, fmt.Sprintf("%d:%d", local, port))
	cmd.Env = append(os.Environ(), "KUBECONFIG="+s.c.Kubeconfig)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		cancel()
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	addr := fmt.Sprintf("127.0.0.1:%d", local)
	WaitFor(s.t, 30*time.Second, "port-forward to "+target, func() bool {
		cn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			return false
		}
		_ = cn.Close()
		return true
	})
	return addr
}

// initAndCatalogue runs init by exec in a pod of the administration role, records the platform key and makes
// the catalogue (the fake provider on the host as the endpoint of openai, the basic, timed and gated-stream models).
func (s *site) initAndCatalogue(adminDeploy string) {
	s.t.Helper()
	out := s.c.Kubectl("exec", "-n", s.ns, "deploy/"+adminDeploy, "--", "/pandokos", "init")
	// init prints "key:     <key>" on its standard output, then warnings and hints on its standard error, which
	// the output here includes: the labelled line is the key, never the last word.
	m := reInitKey.FindStringSubmatch(out)
	if m == nil {
		s.t.Fatal("init printed no \"key:\" line") // the output is not shown: it may hold the key
	}
	key := m[1]
	s.canary(key)
	file := filepath.Join(s.t.TempDir(), "platform.key")
	if err := os.WriteFile(file, []byte(key+"\n"), 0o600); err != nil {
		s.t.Fatal(err)
	}
	s.platform = file
	s.adminURL = s.forward(s.ns, "svc/"+release+"-admin", 8081)
	s.cli(s.platform, "endpoint", "update", "--base-url", fmt.Sprintf("http://%s:%d", hostGateway(s.t), s.fake.Port()), "--private", "openai", "default")
	for _, m := range []string{fakeprovider.ModelBasic, fakeprovider.ModelTimed, fakeprovider.ModelGatedStream} {
		s.cli(s.platform, "model", "create", "--availability", "all", "openai/"+m)
	}
}

// cli runs a command of the command line of this tree against the administration Service.
func (s *site) cli(keyFile string, args ...string) string {
	s.t.Helper()
	code, out, errs := s.bin.Run(s.t, []string{"PANDOKOS_CLI_SERVER=https://" + s.adminURL, "PANDOKOS_CLI_KEY_FILE=" + keyFile, "PANDOKOS_CLI_CA_FILE=" + s.caFile}, args...)
	if code != 0 {
		s.t.Fatalf("%s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

// tenant makes a tenant. One Tenants serves the whole site: it gives the fake provider every credential made so
// far each time (Accept replaces the set), so a second Tenants would make the first tenant's calls 401.
func (s *site) tenant(name string) *fixture.Tenant {
	s.t.Helper()
	if s.tenants == nil {
		s.tenants = &fixture.Tenants{TB: s.t, Prefix: "kind-", Canaries: s.canaries, Provider: s.fake,
			PlatformKey: func() string { return s.platform }, CLI: s.cli}
	}
	return s.tenants.Add(name)
}

// ingressClient is an HTTP client that reaches the ingress controller through a port-forward whatever the host
// of the URL: the Host header and the TLS server name carry the routing.
func (s *site) ingressClient() (*http.Client, string) {
	s.t.Helper()
	// The controller publishes port 80 on the node (hostPort): the node's address on the kind network is the way in.
	// Where that address is not reachable from here, a port-forward to the Service is.
	addr := ""
	if ip := s.c.NodeAddress(); ip != "" {
		if cn, err := net.DialTimeout("tcp", ip+":80", 3*time.Second); err == nil {
			_ = cn.Close()
			addr = ip + ":80"
		}
	}
	if addr == "" {
		s.t.Log("the node's published port 80 is not reachable from here: the ingress controller is reached by port-forward")
		addr = s.forward("traefik", "svc/traefik", 80)
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // the ingress of a throwaway cluster; the controller does not verify the pods' certificates either (serversTransport insecureSkipVerify)
	}
	return &http.Client{Transport: tr, Timeout: 40 * time.Second}, "http://" + inferenceHT
}

// traffic returns a traffic generator through the ingress.
func (s *site) traffic() *traffic.Traffic {
	s.t.Helper()
	cl, base := s.ingressClient()
	tr := traffic.NewTraffic(func() string { return base })
	tr.HTTP = cl
	return tr
}

// logs returns the logs of every pod of the release: those followed from the pod's start, so that the pods a
// rolling upgrade replaced are in them, and those of the pods that exist now (every container).
func (s *site) logs() []byte {
	s.t.Helper()
	out, _ := s.c.run("", "kubectl", "logs", "-n", s.ns, "--all-containers", "--prefix", "--ignore-errors", "--tail=-1", "-l", "app.kubernetes.io/instance="+release)
	s.followMu.Lock()
	defer s.followMu.Unlock()
	return append(bytes.Clone(s.followed.Bytes()), out...)
}

// followLogs follows (kubectl logs -f) every pod of the release from the moment it runs until it ends, for the
// whole test: a pod that a rolling upgrade replaces is gone when the upgrade returns, and its logs are what
// tells that it saw the schema ahead.
func (s *site) followLogs() {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	s.t.Cleanup(func() { cancel(); wg.Wait() })
	started := map[string]bool{}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			out, _ := s.c.run("", "kubectl", "get", "pods", "-n", s.ns, "-l", "app.kubernetes.io/instance="+release,
				"-o", `jsonpath={range .items[*]}{.metadata.name}={.status.phase}{"\n"}{end}`)
			for _, l := range strings.Fields(out) {
				name, phase, _ := strings.Cut(l, "=")
				if started[name] || phase == "Pending" || phase == "" {
					continue
				}
				started[name] = true
				wg.Add(1)
				go func() {
					defer wg.Done()
					cmd := exec.CommandContext(ctx, filepath.Join(s.c.Tools, "kubectl"), "logs", "-f", "-n", s.ns, name, "--all-containers", "--prefix", "--tail=-1")
					cmd.Env = append(os.Environ(), "KUBECONFIG="+s.c.Kubeconfig)
					cmd.Stdout = &lockedWriter{mu: &s.followMu, w: &s.followed}
					_ = cmd.Run()
				}()
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()
}

type lockedWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// inferenceValues puts the inference API behind the ingress. The Service's annotation tells Traefik to speak
// TLS to the pods (reference/routing-configuration/kubernetes/ingress.md, "On Service").
const inferenceValues = `service:
  inference:
    annotations:
      traefik.ingress.kubernetes.io/service.serversscheme: https
ingress:
  inference:
    enabled: true
    className: traefik
    hosts:
      - host: ` + inferenceHT + `
        paths: [{path: /, pathType: Prefix}]
  admin:
    enabled: false
`

// scrape reads /metrics of the first pod of a Deployment with the scrape token and returns the text; without the
// token the answer must be 401.
func (s *site) scrape(deploy string) string {
	s.t.Helper()
	addr := s.forward(s.ns, "deploy/"+deploy, 8082)
	token := fixture.ReadTrim(s.tokenFile())
	get := func(auth string) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/metrics", nil)
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
		if err != nil {
			s.t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, _ := get(""); code != http.StatusUnauthorized {
		s.t.Errorf("/metrics of %s without a token: %d, want 401", deploy, code)
	}
	code, body := get(token)
	if code != http.StatusOK {
		s.t.Fatalf("/metrics of %s with the token: %d", deploy, code)
	}
	return body
}

// tokenFile returns a file with the scrape token of the cluster's Secret.
func (s *site) tokenFile() string {
	s.t.Helper()
	out := s.c.Kubectl("get", "secret", "pandokos-scrape", "-n", s.ns, "-o", "go-template={{.data.token | base64decode}}")
	file := filepath.Join(s.t.TempDir(), "token")
	if err := os.WriteFile(file, []byte(out), 0o600); err != nil {
		s.t.Fatal(err)
	}
	return file
}

// smoke is the exit smoke of the chart: init, a tenant with a credential and a key, a plain and a streamed call
// through the ingress, a scrape with the token and, with the worker role in the topology, the evidence that
// the worker serves the load (the gauge of workers a gateway sees and the served loads).
func (s *site) smoke(deploys []string, gateway, admin string, withWorker bool) *fixture.Tenant {
	s.t.Helper()
	s.initAndCatalogue(admin)
	tn := s.tenant("a")
	if withWorker {
		// A period limit makes the gateway ask a worker to load its counters: the worker's job is the evidence.
		s.cli(tn.Admin, "limit", "create", "--tenant", tn.ID, "--metric", "requests_per_day", "--limit", "1000000")
	}
	cl, base := s.ingressClient()
	call := func(stream bool) {
		body := `{"model":"fake-basic","messages":[{"role":"user","content":"call"}]}`
		if stream {
			body = `{"model":"fake-basic","stream":true,"messages":[{"role":"user","content":"call"}]}`
		}
		req, _ := http.NewRequest(http.MethodPost, base+"/openai/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tn.Key)
		req.Header.Set("Content-Type", "application/json")
		var resp *http.Response
		var err error
		WaitFor(s.t, 60*time.Second, "an answer through the ingress", func() bool {
			if resp, err = cl.Do(req.Clone(req.Context())); err != nil {
				return false
			}
			if resp.StatusCode == http.StatusOK {
				return true
			}
			_ = resp.Body.Close()
			return false
		})
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if stream && !strings.Contains(string(b), "[DONE]") {
			s.t.Errorf("the stream ended without its final marker: %q", b)
		}
	}
	call(false)
	call(true)
	for _, d := range deploys {
		if m := s.scrape(d); !strings.Contains(m, "pandokos_") {
			s.t.Errorf("/metrics of %s has no pandokos metric", d)
		}
	}
	if withWorker {
		m := s.scrape(gateway)
		if !regexp.MustCompile(`(?m)^pandokos_limits_workers(\{[^}]*\})? [1-9]`).MatchString(m) {
			s.t.Errorf("the gateway sees no worker (pandokos_limits_workers):\n%s", grepLines(m, "limits_workers"))
		}
		// A worker's job: it served the load request the period limit caused.
		var wm string
		WaitFor(s.t, 30*time.Second, "the worker to have served a counter load", func() bool {
			wm = s.scrape(release + "-worker")
			return regexp.MustCompile(`(?m)^pandokos_limits_load_served_total(\{[^}]*\})? [1-9]`).MatchString(wm)
		})
	}
	return tn
}

func grepLines(text, sub string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, sub) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// pods returns the names of the pods of the namespace that carry the selector.
func (s *site) pods(selector string) []string {
	s.t.Helper()
	return strings.Fields(s.c.Kubectl("get", "pods", "-n", s.ns, "-l", selector, "-o", "jsonpath={.items[*].metadata.name}"))
}

// ingressTransportTo is a transport that verifies the server certificate of the cluster's test authority and dials
// addr whatever the host of the URL.
func (s *site) ingressTransportTo(addr string) *http.Transport {
	s.t.Helper()
	pem, err := os.ReadFile(s.caFile)
	if err != nil {
		s.t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	return &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "localhost"},
	}
}
