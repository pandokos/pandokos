//go:build compose

package compose

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
)

var reUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// everyDetail are the settings of the processes of this test: the debug level and every trace.
const everyDetail = `services:
  pandokos:
    environment:
      PANDOKOS_LOG_LEVEL: debug
      PANDOKOS_TELEMETRY_TRACES_SAMPLE_RATIO: "1"
`

// TestRecognizerPersonalCanary is T-2092: invented personal values go through the gateway and the direct API of the
// reference deployment with the recognizer's image and the observability stack. No value is in what the collector
// received, in /metrics or the log of Pandokos, or in the log and the answers of the recognizer.
func TestRecognizerPersonalCanary(t *testing.T) {
	image, recognizer := os.Getenv("PANDOKOS_TEST_IMAGE"), os.Getenv("PANDOKOS_TEST_RECOGNIZER_IMAGE")
	if image == "" || recognizer == "" {
		t.Fatal("PANDOKOS_TEST_IMAGE and PANDOKOS_TEST_RECOGNIZER_IMAGE must name the built images; this test fails, it does not skip")
	}
	repo := testutil.RepoRoot(t)
	tmp := t.TempDir()
	copyTree(t, filepath.Join(repo, "deploy", "compose"), filepath.Join(tmp, "deploy", "compose"))
	copyTree(t, filepath.Join(repo, "deploy", "postgres"), filepath.Join(tmp, "deploy", "postgres"))
	dir := filepath.Join(tmp, "deploy", "compose")
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("override.yaml", read(filepath.Join(repo, "test", "compose", "override.yaml")))
	write("images.yaml", read(filepath.Join(repo, "test", "compose", "recognizer-override.yaml")))
	write("detail.yaml", everyDetail)
	// The collector of the example writes a count of what it receives; here it writes all of it.
	collector := filepath.Join("observability", "otel-collector.yaml")
	detailed := strings.Replace(read(filepath.Join(dir, collector)), "verbosity: basic", "verbosity: detailed", 1)
	detailed = strings.Replace(detailed, "exporters: [otlphttp/prometheus]", "exporters: [otlphttp/prometheus, debug]", 1)
	if strings.Count(detailed, "debug]") != 2 || !strings.Contains(detailed, "verbosity: detailed") {
		t.Fatal("the collector's configuration is not the one this test changes")
	}
	write(collector, detailed)

	var nonce [4]byte
	_, _ = rand.Read(nonce[:])
	s := &stack{t: t, dir: dir, project: "pdk-canary-" + hex.EncodeToString(nonce[:])}
	compose := func(stdin string, bound time.Duration, args ...string) (string, string, error) {
		full := []string{"compose", "-p", s.project}
		for _, f := range []string{"compose.yaml", "override.yaml", "observability/compose.yaml", "recognizer/compose.yaml", "images.yaml", "detail.yaml"} {
			full = append(full, "-f", f)
		}
		return run(t, dir, stdin, bound, "docker", append(full, args...)...)
	}
	must := func(stdin string, bound time.Duration, args ...string) string {
		t.Helper()
		out, errs, err := compose(stdin, bound, args...)
		if err != nil {
			t.Fatalf("docker compose %s: %v\n%s\n%s", args[0], err, out, errs)
		}
		return out
	}
	if out, errs, err := run(t, dir, "", time.Minute, "./setup.sh"); err != nil {
		t.Fatalf("setup.sh: %v %s %s", err, out, errs)
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _, _ := compose("", time.Minute, "logs", "--no-color", "--tail", "50")
			t.Logf("docker compose logs:\n%s", out)
		}
		_, _, _ = compose("", 2*time.Minute, "down", "-v", "--remove-orphans")
	})
	must("", 10*time.Minute, "up", "-d", "--wait", "--wait-timeout", "240")
	testutil.Eventually(t, time.Minute, "pandokos logs that the recognizer is available", func() bool {
		return strings.Contains(must("", time.Minute, "logs", "--no-color", "pandokos"), "recognizer available")
	})

	// The installation: a tenant, the model that answers with the tokens it received, a key.
	fake := fakeprovider.NewOn(t, "0.0.0.0:0")
	fake.Accept(fixtures.CanaryCredential)
	const orgKey = "/home/nonroot/org.key"
	pdk := func(keyFile, stdin string, args ...string) string {
		t.Helper()
		return must(stdin, time.Minute, append([]string{"exec", "-T", "-e", "PANDOKOS_CLI_KEY_FILE=" + keyFile, "pandokos", "/pandokos"}, args...)...)
	}
	must("", time.Minute, "exec", "-T", "pandokos", "/pandokos", "init", "--key-out", obsBoot)
	pdk(obsBoot, "", "organization", "create", "--max-tenants", "10", "--administrator-key-out", orgKey, "demo-org")
	tenantID := reUUID.FindString(pdk(orgKey, "", "tenant", "create", "--organization", "demo-org", "demo", "--admin-key-out", obsDemo))
	pdk(obsBoot, "", "endpoint", "update", "--base-url", fmt.Sprintf("http://host.docker.internal:%d", fake.Port()), "--private", "openai", "default")
	pdk(obsBoot, "", "model", "create", "--availability", "all", "openai/"+fakeprovider.ModelTokens)
	pdk(obsDemo, fixtures.CanaryCredential, "credential", "create", "--provider", "openai", "--secret-file", "/dev/stdin", "openai-main")
	pdk(obsDemo, "", "service-account", "create", "--role", "inference", "app")
	pdk(obsDemo, "", "key", "create", "--service-account", "app", "--key-out", "/home/nonroot/app.key")
	key := func(name, path string) string {
		must("", time.Minute, "cp", "pandokos:"+path, filepath.Join(tmp, name))
		return strings.TrimSpace(read(filepath.Join(tmp, name)))
	}
	platform, admin, inference := key("platform.key", obsBoot), key("admin.key", obsDemo), key("app.key", "/home/nonroot/app.key")
	if tenantID == "" {
		t.Fatal("tenant create names no tenant")
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(read(filepath.Join(dir, "secrets", "tls_cert")))) {
		t.Fatal("secrets/tls_cert holds no certificate")
	}
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "localhost"}}}
	send := func(method, target, bearer, body string, header map[string]string) (int, http.Header, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range header {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.Header, string(b)
	}

	c := personal.NewCanary()
	set, second := personal.For("demo", "call"), personal.For("demo", "direct")
	// The address of the call through the gateway is a fixed invented one: the model finds most addresses and not all
	// (96.8% measured), so one made at random would fail some runs with no defect. This one it finds.
	address := personal.Value{Kind: personal.Address, Text: "via delle " + "Betulle 47, Montefiorito"}
	// The call through the gateway holds address, the direct API the one of its set.
	values := []personal.Value{address}
	for _, x := range []personal.Set{set, second} {
		for _, kind := range []personal.Kind{personal.Name, personal.Unknown, personal.Email, personal.Phone, personal.TaxCode, personal.IBAN} {
			values = append(values, x.Value(kind))
		}
	}
	values = append(values, second.Value(personal.Address))
	c.Plant(values...)
	said := func(x personal.Set, where personal.Value) string {
		return "Sono " + x.Value(personal.Name).Text + ", abito in " + where.Text + ". Scrivetemi a " +
			x.Value(personal.Email).Text + ", telefono " + x.Value(personal.Phone).Text + ", codice fiscale " +
			x.Value(personal.TaxCode).Text + ", IBAN " + x.Value(personal.IBAN).Text + ". Saluti da " + x.Value(personal.Unknown).Text + "."
	}
	quoted := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	base := "https://localhost:8081/v1/tenants/" + tenantID + "/pseudonymization"
	ok := func(method, sub, body string) string {
		t.Helper()
		status, _, answer := send(method, base+sub, admin, body, nil)
		if status >= 300 {
			t.Fatalf("%s %s answered %d", method, sub, status)
		}
		return answer
	}
	// The tax code is a national kind.
	ok(http.MethodPatch, "/settings", `{"language":"it","country":"IT"}`)
	ok(http.MethodPut, "/policies/canary", `{"default":true,"kinds":["person","address","email","phone","tax_code","bank_account"]}`)
	pdk(obsDemo, "", "pseudonymization", "account", "bind", "--policy", "canary", "app")

	// The gateway: the provider receives no value that a rule verifies, nor the address, which the model finds.
	var callID string
	testutil.Eventually(t, 30*time.Second, "a protected call", func() bool {
		status, head, _ := send(http.MethodPost, "https://localhost:8080/openai/v1/chat/completions", inference,
			quoted(map[string]any{"model": fakeprovider.ModelTokens, "messages": []any{map[string]string{"role": "user", "content": said(set, address)}}}),
			map[string]string{"X-Pandokos-Scope": "call", "User-Agent": fakeprovider.ModelTokens})
		callID = head.Get("X-Pandokos-Request-Id")
		return status == http.StatusOK && head.Get("X-Pandokos-Protection") == "protected"
	})
	requests := fake.Requests()
	if len(requests) == 0 {
		t.Fatal("the provider received nothing")
	}
	held := []personal.Value{address, set.Value(personal.Email), set.Value(personal.Phone),
		set.Value(personal.TaxCode), set.Value(personal.IBAN)}
	for _, hit := range personal.Search(requests[len(requests)-1].Body, held) {
		t.Errorf("the provider received a %s", held[hit.Value].Kind)
	}

	// The direct API, with values also where they do not belong.
	var protected struct{ Texts []struct{ Text string } }
	if err := json.Unmarshal([]byte(ok(http.MethodPost, "/protect", quoted(map[string]any{"scope": "direct", "texts": []any{map[string]string{"text": said(second, second.Value(personal.Address))}}}))), &protected); err != nil || len(protected.Texts) != 1 {
		t.Fatalf("protect answers no text: %v", err)
	}
	ok(http.MethodPost, "/restore", quoted(map[string]any{"scope": "direct", "texts": []string{protected.Texts[0].Text}}))
	name, unknown := second.Value(personal.Name).Text, second.Value(personal.Unknown).Text
	for _, bad := range [][3]string{
		{http.MethodPost, "/protect", quoted(map[string]any{"scope": "direct", "texts": []any{}, unknown: name})},
		{http.MethodPost, "/protect", quoted(map[string]any{"scope": name, "texts": []any{map[string]string{"text": name}}})},
		{http.MethodPost, "/protect", `{"scope":"direct","texts":[{"text":"` + name + `"`},
		{http.MethodGet, "/policies/" + url.PathEscape(name), ""},
		{http.MethodGet, "/scopes?cursor=" + url.QueryEscape(unknown), ""},
	} {
		if status, _, _ := send(bad[0], base+bad[1], admin, bad[2], nil); status < 400 {
			t.Errorf("a wrong request answered %d", status)
		}
	}

	const span = "pandokos.protection: Str(protected)"

	// Output 2: the collector, after the last export, and /metrics. Output 15: the recognizer.
	testutil.Eventually(t, time.Minute, "the collector to hold the metrics of the module and the span of the call", func() bool {
		out := must("", time.Minute, "logs", "--no-color", "otel-collector")
		return strings.Contains(out, "pandokos.pseudonymization.requests") && strings.Contains(out, span)
	})
	c.Collect(personal.OutTelemetry, "the collector", []byte(must("", time.Minute, "logs", "--no-color", "otel-collector")))
	status, _, metrics := send(http.MethodGet, "https://localhost:8081/metrics", platform, "", nil)
	if status != http.StatusOK {
		t.Fatalf("/metrics answered %d", status)
	}
	c.Collect(personal.OutTelemetry, "/metrics", []byte(metrics))
	c.Control(personal.OutTelemetry, span)
	c.Control(personal.OutTelemetry, "pandokos.pseudonymization.requests")
	leak := personal.For("leak", "compose")
	inSpan := leak.Value(personal.Name)
	c.WriteLeak(personal.OutTelemetry, inSpan, []byte("     -> pandokos.leak: Str("+inSpan.Text+")"))

	out, errs, err := compose("", time.Minute, "logs", "--no-color", "pandokos")
	if err != nil {
		t.Fatal(err)
	}
	c.Collect(personal.OutLogs, "the log of pandokos", []byte(out+errs))
	c.Control(personal.OutLogs, callID)
	inLog := leak.Value(personal.Email)
	c.WriteLeak(personal.OutLogs, inLog, []byte(`{"msg":"a leak written by the test","value":"`+inLog.Text+`"}`))

	c.Collect(personal.OutRecognizer, "the log of the recognizer", []byte(must("", time.Minute, "logs", "--no-color", "recognizer")))
	// The recognizer has no port outside its network: it is asked from inside. It serves no /metrics today; what
	// it answers there is read too.
	answers := must("", time.Minute, "exec", "-T", "recognizer", "python3", "-I", "-c", `
import urllib.request as u, urllib.error as e
for port, path in ((8090, "/v2/info"), (8090, "/metrics"), (8091, "/metrics"), (8091, "/healthz"), (8091, "/readyz")):
    try:
        r = u.urlopen("http://127.0.0.1:%d%s" % (port, path), timeout=5)
    except e.HTTPError as error:
        r = error
    print(path, r.status, r.read().decode())
`)
	c.Collect(personal.OutRecognizer, "the answers of the recognizer", []byte(answers))
	var info string
	if m := regexp.MustCompile(`(?m)^/v2/info 200 .*"model"`).FindString(answers); m != "" {
		info = `"model"`
	}
	if info == "" {
		t.Fatalf("/v2/info does not name its model")
	}
	c.Control(personal.OutRecognizer, info)
	c.Control(personal.OutRecognizer, `"msg": "request"`)
	inRecognizer := leak.Value(personal.Address)
	c.WriteLeak(personal.OutRecognizer, inRecognizer, []byte(`{"level": "info", "msg": "a leak written by the test", "value": "`+inRecognizer.Text+`"}`))

	for _, problem := range c.Verify(personal.OutLogs, personal.OutTelemetry, personal.OutRecognizer) {
		t.Error(problem)
	}
}
