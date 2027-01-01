//go:build recognizer

// Pandokos and the recognizer in the Compose reference deployment (PANDOKOS_TEST_IMAGE beside the image of the
// recognizer), with the fake provider in the place of the providers.

package recognizer_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

const productVar = "PANDOKOS_TEST_IMAGE"

// deployment is one running Compose project with a tenant, a key for models and one for the administration.
type deployment struct {
	t        *testing.T
	dir      string
	project  string
	files    []string
	client   *http.Client
	admin    string // the base address of the pseudonymization of the tenant
	adminKey string
	models   string // the address of the chat completions
	modelKey string
	provider *fakeprovider.Server
}

// compose runs docker compose for the project and returns its standard output.
func (d *deployment) compose(bound time.Duration, args ...string) (string, error) {
	d.t.Helper()
	full := []string{"compose", "-p", d.project}
	for _, f := range d.files {
		full = append(full, "-f", f)
	}
	ctx, cancel := context.WithTimeout(context.Background(), bound)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append(full, args...)...)
	cmd.Dir = d.dir
	var out, errs strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker compose %s: %w\n%s", args[0], err, errs.String())
	}
	return out.String(), nil
}

func (d *deployment) must(bound time.Duration, args ...string) string {
	d.t.Helper()
	out, err := d.compose(bound, args...)
	if err != nil {
		d.t.Fatal(err)
	}
	return out
}

func (d *deployment) write(name, content string) {
	d.t.Helper()
	if err := os.WriteFile(filepath.Join(d.dir, name), []byte(content), 0o644); err != nil { //nolint:gosec // read by a container
		d.t.Fatal(err)
	}
}

// deploy brings up the reference deployment with the recognizer and creates a tenant with a model that answers with
// the tokens it received and one that answers a fixed text. override holds further members of the services. The listeners are
// published on ports of their own, and the network of the recognizer has a subnet of its own, so that the project
// runs beside another one.
func deploy(t *testing.T, override string) *deployment {
	t.Helper()
	product := os.Getenv(productVar)
	if product == "" {
		t.Fatal(productVar + " is not set: build the image with make image and name it; this test fails, it does not skip")
	}
	recognizer := image(t)
	repo := testutil.RepoRoot(t)
	tmp := t.TempDir()
	for _, tree := range []string{"compose", "postgres"} {
		if err := os.CopyFS(filepath.Join(tmp, "deploy", tree), noSecrets{os.DirFS(filepath.Join(repo, "deploy", tree))}); err != nil {
			t.Fatal(err)
		}
	}
	// os.CopyFS keeps the permission to execute and no more: the containers read these files as another user.
	if err := filepath.WalkDir(tmp, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		return os.Chmod(path, info.Mode().Perm()|0o444)
	}); err != nil {
		t.Fatal(err)
	}
	d := &deployment{t: t, dir: filepath.Join(tmp, "deploy", "compose"), project: unique(t, "pdk-x")}
	d.write(".env", "PANDOKOS_TEST_IMAGE="+product+"\nPANDOKOS_TEST_RECOGNIZER_IMAGE="+recognizer+
		"\nPANDOKOS_RECOGNIZER_SUBNET=172.31.251.0/29\n")
	for name, from := range map[string]string{"override.yaml": "override.yaml", "images.yaml": "recognizer-override.yaml"} {
		b, err := os.ReadFile(filepath.Join(repo, "test", "compose", from))
		if err != nil {
			t.Fatal(err)
		}
		d.write(name, string(b))
	}
	d.write("ports.yaml", "services:\n  pandokos:\n    ports: !override [\"127.0.0.1::8080\", \"127.0.0.1::8081\"]\n")
	d.files = []string{"compose.yaml", "override.yaml", "recognizer/compose.yaml", "images.yaml", "ports.yaml"}
	if override != "" {
		d.write("further.yaml", "services:\n"+override)
		d.files = append(d.files, "further.yaml")
	}

	setup := exec.Command("./setup.sh")
	setup.Dir = d.dir
	if out, err := setup.CombinedOutput(); err != nil {
		t.Fatalf("setup.sh: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := d.compose(time.Minute, "logs", "--no-color", "--tail", "40", "pandokos", "recognizer")
			t.Logf("docker compose logs:\n%s", out)
		}
		if _, err := d.compose(2*time.Minute, "down", "-v", "--remove-orphans"); err != nil {
			t.Error(err)
		}
	})
	d.must(10*time.Minute, "up", "-d", "--wait", "--wait-timeout", "240")
	// A test that takes the address of the recognizer away has none to wait for.
	if !strings.Contains(override, `PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS: ""`) {
		testutil.Eventually(t, time.Minute, "pandokos logs that the recognizer is available", func() bool {
			return strings.Contains(d.must(time.Minute, "logs", "--no-color", "pandokos"), "recognizer available")
		})
	}

	d.provider = fakeprovider.NewOn(t, "0.0.0.0:0")
	d.provider.Accept(fixtures.CanaryCredential)
	pdk := func(keyFile, stdin string, args ...string) string {
		t.Helper()
		full := append([]string{"compose", "-p", d.project, "-f", "compose.yaml", "-f", "override.yaml", "exec", "-T",
			"-e", "PANDOKOS_CLI_KEY_FILE=" + keyFile, "pandokos", "/pandokos"}, args...)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", full...)
		cmd.Dir, cmd.Stdin = d.dir, strings.NewReader(stdin)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("pandokos %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	const boot, org, admin, app = "/home/nonroot/bootstrap.key", "/home/nonroot/org.key", "/home/nonroot/admin.key", "/home/nonroot/app.key"
	d.must(time.Minute, "exec", "-T", "pandokos", "/pandokos", "init", "--key-out", boot)
	pdk(boot, "", "organization", "create", "--max-tenants", "5", "--administrator-key-out", org, "demo-org")
	tenant := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`).
		FindString(pdk(org, "", "tenant", "create", "--organization", "demo-org", "demo", "--admin-key-out", admin))
	if tenant == "" {
		t.Fatal("tenant create names no tenant")
	}
	pdk(boot, "", "endpoint", "update", "--base-url", fmt.Sprintf("http://host.docker.internal:%d", d.provider.Port()), "--private", "openai", "default")
	for _, model := range []string{fakeprovider.ModelTokens, fakeprovider.ModelBasic} {
		pdk(boot, "", "model", "create", "--availability", "all", "openai/"+model)
	}
	pdk(admin, fixtures.CanaryCredential, "credential", "create", "--provider", "openai", "--secret-file", "/dev/stdin", "openai-main")
	pdk(admin, "", "service-account", "create", "--role", "inference", "app")
	pdk(admin, "", "key", "create", "--service-account", "app", "--key-out", app)
	key := func(name, path string) string {
		d.must(time.Minute, "cp", "pandokos:"+path, filepath.Join(tmp, name))
		b, err := os.ReadFile(filepath.Join(tmp, name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	d.adminKey, d.modelKey = key("admin.key", admin), key("app.key", app)

	pem, err := os.ReadFile(filepath.Join(d.dir, "secrets", "tls_cert"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("secrets/tls_cert holds no certificate")
	}
	d.client = &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12}}}
	published := func(port string) string {
		return "https://" + strings.TrimSpace(d.must(time.Minute, "port", "pandokos", port))
	}
	d.models = published("8080") + "/openai/v1/chat/completions"
	d.admin = published("8081") + "/v1/tenants/" + tenant + "/pseudonymization"
	return d
}

// noSecrets leaves out the directory of secrets that a manual quick-start may have left: setup.sh makes one.
type noSecrets struct{ fs.FS }

func (n noSecrets) ReadDir(name string) ([]fs.DirEntry, error) {
	all, err := fs.ReadDir(n.FS, name)
	out := all[:0]
	for _, e := range all {
		if !e.IsDir() || e.Name() != "secrets" {
			out = append(out, e)
		}
	}
	return out, err
}

// send sends a JSON body and returns the status, the headers and the answer.
func (d *deployment) send(method, url, key string, body any, headers map[string]string) (int, http.Header, string) {
	d.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		d.t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(d.t.Context(), method, url, strings.NewReader(string(b)))
	if err != nil {
		d.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		d.t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, string(out)
}

// policy writes the default policy of the tenant with the kinds.
func (d *deployment) policy(kinds []string) {
	d.t.Helper()
	status, _, body := d.send(http.MethodPut, d.admin+"/policies/standard", d.adminKey, map[string]any{"default": true, "kinds": kinds}, nil)
	if status >= 300 {
		d.t.Fatalf("the policy: %d %s", status, body)
	}
}

// protect protects one text in the scope and returns the status and the protected text, or the answer of a refusal.
func (d *deployment) protect(scope, text, language, country string) (int, string) {
	d.t.Helper()
	in := map[string]any{"scope": scope, "texts": []any{map[string]string{"text": text}}}
	if language != "" {
		in["language"], in["country"] = language, country
	}
	status, _, body := d.send(http.MethodPost, d.admin+"/protect", d.adminKey, in, nil)
	if status != http.StatusOK {
		return status, body
	}
	var out struct{ Texts []struct{ Text string } }
	if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Texts) != 1 {
		d.t.Fatalf("protect answers no text: %v", err)
	}
	return status, out.Texts[0].Text
}

// call makes one call of a model with the text as the message of the user.
func (d *deployment) call(model, text string, headers map[string]string) (int, http.Header, string) {
	d.t.Helper()
	all := map[string]string{"User-Agent": model}
	for k, v := range headers {
		all[k] = v
	}
	return d.send(http.MethodPost, d.models, d.modelKey,
		map[string]any{"model": model, "messages": []any{map[string]string{"role": "user", "content": text}}}, all)
}
