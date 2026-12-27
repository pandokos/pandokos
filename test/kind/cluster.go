//go:build kind

// Package kind is the cluster suite (sprint 8.2, build tag kind, make test-kind): it creates a throw-away
// kind cluster, installs PostgreSQL and Valkey in it, installs the chart and drives the result from outside.
// This file is the scaffolding the tests share. It never reads a kubeconfig of the environment: the cluster
// has one of its own, written into the test's directory. The tools are those of local/tools (make
// chart-tools), the node images those of tools.lock.
package kind

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// Lock reads test/kind/tools.lock: name=version lines.
func Lock(tb testing.TB) map[string]string {
	tb.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(tb), "test", "kind", "tools.lock"))
	if err != nil {
		tb.Fatal(err)
	}
	out := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if ok {
			out[k] = v
		}
	}
	return out
}

// NodeImage returns the node image of the Kubernetes version the run is for: PANDOKOS_TEST_K8S (or K8S)
// "oldest" or "newest", newest by default.
func NodeImage(tb testing.TB) string {
	tb.Helper()
	which := os.Getenv("PANDOKOS_TEST_K8S")
	if which == "" {
		which = "newest"
	}
	if which != "oldest" && which != "newest" {
		tb.Fatalf("PANDOKOS_TEST_K8S must be oldest or newest, not %q", which)
	}
	img := Lock(tb)["node."+which]
	if img == "" {
		tb.Fatalf("tools.lock has no node.%s", which)
	}
	return img
}

// Cluster is one kind cluster of a test.
type Cluster struct {
	tb         testing.TB
	Name       string
	Kubeconfig string
	Tools      string // local/tools
	dir        string
	namespaces []string
	// Canaries, when set, is what the collected logs are scanned for: a log that holds one is withheld.
	Canaries *instance.Canaries
}

func randHex(tb testing.TB, n int) string {
	tb.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		tb.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// New creates the cluster pandokos-<random> with the node image of the lock and writes its kubeconfig into the
// test's directory. At cleanup it collects the logs of every pod of the namespaces the test made and deletes
// the cluster. It fails, never skips, when kind is missing: run make chart-tools.
func New(tb testing.TB) *Cluster {
	tb.Helper()
	root := testutil.RepoRoot(tb)
	c := &Cluster{tb: tb, Name: "pandokos-" + randHex(tb, 4), Tools: filepath.Join(root, "local", "tools"), dir: tb.TempDir()}
	for _, t := range []string{"kind", "kubectl", "helm"} {
		if _, err := os.Stat(filepath.Join(c.Tools, t)); err != nil {
			tb.Fatalf("%s is not installed: run make chart-tools", t)
		}
	}
	c.Kubeconfig = filepath.Join(c.dir, "kubeconfig")
	// Cleanups run last in, first out: the cluster is deleted after its logs are collected.
	tb.Cleanup(func() {
		_, _ = c.run("", "kind", "delete", "cluster", "--name", c.Name, "--kubeconfig", c.Kubeconfig)
	})
	tb.Cleanup(c.collectLogs)
	if out, err := c.run("", "kind", "create", "cluster", "--name", c.Name, "--image", NodeImage(tb),
		"--kubeconfig", c.Kubeconfig, "--wait", "180s"); err != nil {
		tb.Fatalf("kind create cluster: %v\n%s", err, out)
	}
	return c
}

// run runs a tool of local/tools with the cluster's kubeconfig (never the user's) and returns its combined
// output.
func (c *Cluster) run(stdin, tool string, args ...string) (string, error) {
	cmd := exec.Command(filepath.Join(c.Tools, tool), args...)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+c.Kubeconfig, "HELM_KUBECONTEXT=kind-"+c.Name)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// Kubectl runs kubectl against the cluster and fails the test on a non-zero exit.
func (c *Cluster) Kubectl(args ...string) string {
	c.tb.Helper()
	out, err := c.run("", "kubectl", args...)
	if err != nil {
		c.tb.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// KubectlStdin is Kubectl with standard input (kubectl apply -f -, kubectl exec -i).
func (c *Cluster) KubectlStdin(stdin string, args ...string) string {
	c.tb.Helper()
	out, err := c.run(stdin, "kubectl", args...)
	if err != nil {
		c.tb.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// Helm runs Helm 4 against the cluster and returns the output and the error: an upgrade that must fail is
// a result, not a failure of the test.
func (c *Cluster) Helm(args ...string) (string, error) {
	c.tb.Helper()
	return c.run("", "helm", args...)
}

// Load loads an image of the local Docker daemon into the cluster's node.
func (c *Cluster) Load(image string) {
	c.tb.Helper()
	if out, err := c.run("", "kind", "load", "docker-image", image, "--name", c.Name); err != nil {
		c.tb.Fatalf("kind load docker-image %s: %v\n%s", image, err, out)
	}
}

// thirdParty returns the name under which the node of the cluster holds an image that a compose file pins. The machine
// downloads it once and every cluster takes it from there: a download for each cluster of the suite meets the limit
// of the registry. When that does not work the pinned name is returned, and the node downloads it itself.
func (c *Cluster) thirdParty(tb testing.TB, rel string) string {
	tb.Helper()
	pinned := ComposeImage(tb, rel)
	local, err := c.loadPinned(pinned)
	if err != nil {
		tb.Logf("the cluster downloads %s itself: %v", pinned, err)
		return pinned
	}
	return local
}

// loadPinned downloads an image that is pinned by digest and loads it into the node under a local name, which it
// returns.
func (c *Cluster) loadPinned(pinned string) (string, error) {
	local := "pandokos-kind:" + sha256Hex(pinned)[:16]
	docker := func(args ...string) (string, error) {
		out, err := exec.Command("docker", args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := docker("image", "inspect", local); err != nil {
		var out string
		for try := range 6 {
			if out, err = docker("pull", "--quiet", pinned); err == nil {
				break
			}
			time.Sleep(time.Duration(try+1) * 10 * time.Second)
		}
		// Committed from a container never started, the image is of this platform alone: kind loads no other.
		if err == nil {
			if out, err = docker("create", pinned); err == nil {
				id := out
				out, err = docker("commit", id, local)
				_, _ = docker("rm", id)
			}
		}
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, out)
		}
	}
	if out, err := c.run("", "kind", "load", "docker-image", local, "--name", c.Name); err != nil {
		return "", fmt.Errorf("%w: %s", err, out)
	}
	return local, nil
}

// Namespace creates a namespace for one test and returns its name; its pods' logs are collected at cleanup.
func (c *Cluster) Namespace(tb testing.TB) string {
	tb.Helper()
	ns := "t-" + randHex(tb, 4)
	c.Kubectl("create", "namespace", ns)
	c.namespaces = append(c.namespaces, ns)
	return ns
}

// collectLogs writes `kubectl logs` of every container of every pod of the test's namespaces, and the
// events, into PANDOKOS_TEST_KIND_LOGS (the directory CI uploads) when it is set, else into the test's
// directory. Each file is scanned for the canaries first and withheld, with a note that says so, when it holds
// one: what CI prints afterwards has been scanned.
func (c *Cluster) collectLogs() {
	dir := os.Getenv("PANDOKOS_TEST_KIND_LOGS")
	if dir == "" {
		dir = filepath.Join(c.dir, "logs")
	}
	_ = os.MkdirAll(dir, 0o750)
	for _, ns := range c.namespaces {
		pods, err := c.run("", "kubectl", "get", "pods", "-n", ns, "-o", "name")
		if err != nil {
			continue
		}
		for _, p := range strings.Fields(pods) {
			out, _ := c.run("", "kubectl", "logs", "-n", ns, p, "--all-containers", "--prefix", "--tail=-1")
			c.write(filepath.Join(dir, ns+"-"+strings.ReplaceAll(p, "/", "-")+".log"), out)
		}
		ev, _ := c.run("", "kubectl", "get", "events", "-n", ns)
		c.write(filepath.Join(dir, ns+"-events.txt"), ev)
	}
}

// write stores a collected output, or says that it was withheld when it holds a canary.
func (c *Cluster) write(file, text string) {
	if c.Canaries.Has([]byte(text)) {
		text = "withheld: this output holds a canary (a value the suite made secret); the test that scans it fails\n"
	}
	_ = os.WriteFile(file, []byte(text), 0o600)
}

var reImage = regexp.MustCompile(`(?m)^\s*image:\s*(\S+)`)

// ComposeImage reads the image pinned in a compose file of the repository (a path relative to the root), so
// that the cluster runs the images the other suites run and no second pin exists.
func ComposeImage(tb testing.TB, rel string) string {
	tb.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(tb), filepath.FromSlash(rel)))
	if err != nil {
		tb.Fatal(err)
	}
	m := reImage.FindSubmatch(b)
	if m == nil {
		tb.Fatalf("%s names no image", rel)
	}
	return string(m[1])
}

// Services is what Prerequisites made: where PostgreSQL and Valkey are and which Secrets of the namespace
// hold their passwords and certificates, in the shape the chart's values use.
type Services struct {
	Namespace                    string
	DatabaseAddress              string            // host:port of the Service
	DatabaseName                 string            // "pandokos"
	DatabaseUsers                map[string]string // role (gateway, admin, worker, owner) to login name
	DatabaseSecrets              map[string]string // role to the Secret that holds its password under the key "password"
	DatabaseCASecret             string            // Secret with the CA under "ca.crt"
	ValkeyAddress                string
	ValkeyUser                   string
	ValkeySecret, ValkeyCASecret string
	// Passwords are every password generated, for the canary set of the suite.
	Passwords []string
}

func (c *Cluster) secret(ns, name string, data map[string]string) {
	c.tb.Helper()
	args := []string{"create", "secret", "generic", name, "-n", ns}
	for k, v := range data {
		args = append(args, "--from-literal="+k+"="+v)
	}
	c.Kubectl(args...)
}

// waitReady waits for a Deployment of the namespace.
func (c *Cluster) waitReady(ns, deploy string) {
	c.tb.Helper()
	c.Kubectl("rollout", "status", "deployment/"+deploy, "-n", ns, "--timeout=240s")
}

// Prerequisites renders and applies PostgreSQL and Valkey in the namespace: the images are those of
// test/db/latest/compose.yaml and test/valkey/compose.yaml, the certificates come from test/testcert, the
// roles from deploy/postgres/roles.sql, and every password is generated now and stored as a Secret.
func (c *Cluster) Prerequisites(tb testing.TB, ns string) *Services {
	tb.Helper()
	root := testutil.RepoRoot(tb)
	s := &Services{Namespace: ns, DatabaseName: "pandokos", DatabaseUsers: map[string]string{}, DatabaseSecrets: map[string]string{},
		ValkeyUser: "pandokos", DatabaseCASecret: "pg-ca", ValkeyCASecret: "valkey-ca", ValkeySecret: "valkey-password"}
	newPassword := func() string { p := randHex(tb, 16); s.Passwords = append(s.Passwords, p); return p }

	// PostgreSQL.
	pgCA, pgCert, pgKey := testcert.Files(tb, []string{"postgres", "postgres." + ns, "postgres." + ns + ".svc"}, []net.IP{})
	c.Kubectl("create", "secret", "generic", "pg-tls", "-n", ns, "--from-file=tls.crt="+pgCert, "--from-file=tls.key="+pgKey)
	c.Kubectl("create", "secret", "generic", s.DatabaseCASecret, "-n", ns, "--from-file=ca.crt="+pgCA)
	super := newPassword()
	c.secret(ns, "pg-superuser", map[string]string{"password": super})
	c.KubectlStdin(postgresManifest(c.thirdParty(tb, "test/db/latest/compose.yaml")), "apply", "-n", ns, "-f", "-")
	c.waitReady(ns, "postgres")
	roles, err := os.ReadFile(filepath.Join(root, "deploy", "postgres", "roles.sql"))
	if err != nil {
		tb.Fatal(err)
	}
	psql := func(sql string) {
		c.KubectlStdin(sql, "exec", "-i", "-n", ns, "deploy/postgres", "--", "psql", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", s.DatabaseName)
	}
	psql(string(roles))
	psql("ALTER DATABASE pandokos OWNER TO pandokos_owner;\n" +
		"REVOKE ALL ON DATABASE pandokos FROM PUBLIC;\n" +
		"GRANT CONNECT ON DATABASE pandokos TO pandokos_gateway, pandokos_admin, pandokos_worker;\n")
	for _, r := range []string{"gateway", "admin", "worker", "owner"} {
		user, pw := "pdk_"+r, newPassword()
		psql(fmt.Sprintf("CREATE ROLE %s LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '%s' IN ROLE pandokos_%s;\n", user, pw, r))
		name := "db-" + r
		c.secret(ns, name, map[string]string{"password": pw})
		s.DatabaseUsers[r], s.DatabaseSecrets[r] = user, name
	}
	s.DatabaseAddress = "postgres." + ns + ".svc:5432"

	// Valkey, with the ACL of the test server (test/valkey/up.sh) and TLS.
	vCA, vCert, vKey := testcert.Files(tb, []string{"valkey", "valkey." + ns, "valkey." + ns + ".svc"}, []net.IP{})
	c.Kubectl("create", "secret", "generic", "valkey-tls", "-n", ns, "--from-file=server.pem="+vCert, "--from-file=server.key="+vKey, "--from-file=ca.pem="+vCA)
	c.Kubectl("create", "secret", "generic", s.ValkeyCASecret, "-n", ns, "--from-file=ca.crt="+vCA)
	vpw := newPassword()
	c.secret(ns, s.ValkeySecret, map[string]string{"password": vpw})
	acl := fmt.Sprintf("user default off\nuser %s on #%s ~* resetchannels -@all %s\n", s.ValkeyUser, sha256Hex(vpw), valkeyCommands(tb))
	c.secret(ns, "valkey-acl", map[string]string{"users.acl": acl})
	c.KubectlStdin(valkeyManifest(c.thirdParty(tb, "test/valkey/compose.yaml")), "apply", "-n", ns, "-f", "-")
	c.waitReady(ns, "valkey")
	s.ValkeyAddress = "valkey." + ns + ".svc:6379"
	return s
}

var reACLCommands = regexp.MustCompile(`(?m)^\s*'(\+evalsha [^']*)'`)

// valkeyCommands is the command list of the user of the test server (test/valkey/up.sh), read from the script:
// the cluster's Valkey runs with the documented ACL and no second copy of it exists.
func valkeyCommands(tb testing.TB) string {
	tb.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(tb), "test", "valkey", "up.sh"))
	if err != nil {
		tb.Fatal(err)
	}
	m := reACLCommands.FindSubmatch(b)
	if m == nil {
		tb.Fatal("test/valkey/up.sh has no command list for the user of the test server")
	}
	return string(m[1])
}

// NodeAddress is the IPv4 address of the cluster's node on the kind Docker network: the ingress controller's
// hostPort 80 is published there. "" when it cannot be found.
func (c *Cluster) NodeAddress() string {
	out, err := exec.Command("docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", c.Name+"-control-plane").Output()
	if err != nil {
		return ""
	}
	for _, f := range strings.Fields(string(out)) {
		if ip := net.ParseIP(f); ip != nil && ip.To4() != nil {
			return f
		}
	}
	return ""
}

// Ingress applies the ingress controller of the suite, test/kind/ingress/ (Traefik with the image the Compose
// reference pins), and waits for it.
func (c *Cluster) Ingress(tb testing.TB) {
	tb.Helper()
	dir := filepath.Join(testutil.RepoRoot(tb), "test", "kind", "ingress")
	if _, err := os.Stat(dir); err != nil {
		tb.Fatalf("test/kind/ingress is missing (%v): the ingress controller's manifests are part D3 of the sprint", err)
	}
	// The image is the one the Compose reference of the load balancers pins: the manifest holds a %s for it.
	image := c.thirdParty(tb, "deploy/compose/replicas/compose.traefik.yaml")
	entries, err := os.ReadDir(dir)
	if err != nil {
		tb.Fatal(err)
	}
	var docs []string
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			tb.Fatal(err)
		}
		docs = append(docs, strings.ReplaceAll(string(b), "%s", image))
	}
	c.KubectlStdin(strings.Join(docs, "\n---\n"), "apply", "-f", "-")
	c.namespaces = append(c.namespaces, "traefik") // its logs and events are collected too
	c.Kubectl("rollout", "status", "daemonset/traefik", "-n", "traefik", "--timeout=240s")
}

// WaitFor polls cond every second until it is true or the time is out.
func WaitFor(tb testing.TB, d time.Duration, what string, cond func() bool) {
	tb.Helper()
	testutil.Eventually(tb, d, what, cond)
}
