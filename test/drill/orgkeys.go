//go:build drill

package drill

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/testutil"
)

// This file is what the worlds with a transit key for each organization need (the external key guide's section 13),
// and the destinations of the export of the text of protected calls.

// ScriptOrganizationKeysLost is the command of the external key guide's "lost organization keys": the recovery
// script told that the organizations' own keys are lost too. Like the unpacking of a base backup it has no step of
// its own in the backup guide, so it has no Cmd prefix.
const ScriptOrganizationKeysLost = `psql -U postgres -d <database> -v kek_version=<transit-version> -v organization_keys_lost=yes -f deploy/postgres/recover-lost-kek.sql`

// organizationKeyPrefix is the default of vault.kek.transit.organization_keys.prefix, which the two policies name.
const organizationKeyPrefix = "pandokos-org-"

// gatewayTokenFile is where the gateway's token is kept, next to the one of the administration and the worker.
func gatewayTokenFile(tokenFile string) string { return tokenFile + "-gateway" }

// ---- two processes, two tokens

// startSplit starts the administration with the worker, and then the gateway with the decrypt-only token, as two
// processes. The process returned is the first, with the inference address of the gateway, so that the command line
// and the calls of the drill go where they belong. A refusal of the first is returned as for one process.
func (w *World) startSplit(env []string) (*instance.Process, int, string) {
	w.T.Helper()
	const tokenVariable = "PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE="
	var tokenFile string
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, tokenVariable); ok {
			tokenFile = v
		}
	}
	if w.metricsToken == "" {
		w.metricsToken = filepath.Join(w.dir, "secrets", "metrics-token")
		if err := os.WriteFile(w.metricsToken, []byte(w.reg(randomHex(w.T, 16))), 0o600); err != nil {
			w.T.Fatal(err)
		}
	}
	first := w.Bin.Serve(w.T, append(append([]string(nil), env...), "PANDOKOS_LISTENERS_HEALTH_ADDRESS=127.0.0.1:0",
		"PANDOKOS_LISTENERS_HEALTH_METRICS_TOKEN_FILE="+w.metricsToken, "PANDOKOS_TELEMETRY_METRICS_PROMETHEUS=true"),
		"--role", "admin", "--role", "worker")
	if code, log, up := w.awaitListener(first, "admin"); !up {
		return nil, code, log
	}
	gateway := w.Bin.Serve(w.T, append(append([]string(nil), env...), tokenVariable+gatewayTokenFile(tokenFile)), "--role", "gateway")
	if code, log, up := w.awaitListener(gateway, "inference"); !up {
		w.T.Fatalf("the gateway exited with %d beside a running administration:\n%s", code, w.redact(tail(log)))
	}
	first.Inference = gateway.Inference
	w.gateways[first] = gateway
	return first, 0, ""
}

// awaitListener waits until the process listens on the listener and /readyz there answers 200, or has ended. For
// the administration it also reads the address of the health listener.
func (w *World) awaitListener(p *instance.Process, listener string) (code int, log string, up bool) {
	w.T.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-p.Exited():
			return p.Code(), p.Stdout.String() + p.Stderr.String(), false
		default:
		}
		for _, l := range logLines(p.Stdout.String(), "listening") {
			addr, _ := l["address"].(string)
			switch l["listener"] {
			case "inference":
				p.Inference = addr
			case "admin":
				p.Admin = addr
			case "health":
				p.Health = addr
			}
		}
		addr := p.Admin
		if listener == "inference" {
			addr = p.Inference
		}
		if addr != "" {
			if resp, err := p.Client.Get(p.Scheme + "://" + addr + "/readyz"); err == nil {
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return 0, "", true
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.T.Fatalf("serve was not ready within 2 minutes:\n%s", w.redact(tail(p.Stdout.String())))
	return 0, "", false
}

// stopServe stops a process and the gateway that goes with it, and returns the first exit code that is not zero.
func (w *World) stopServe(p *instance.Process) int {
	w.T.Helper()
	code := 0
	if g := w.gateways[p]; g != nil {
		delete(w.gateways, p)
		code = g.Stop(w.T)
	}
	if c := p.Stop(w.T); c != 0 {
		return c
	}
	return code
}

// gatewayLog is what the gateway of a process printed.
func (w *World) gatewayLog(p *instance.Process) string {
	if g := w.gateways[p]; g != nil {
		return g.Stdout.String()
	}
	return p.Stdout.String()
}

// ---- the keys of the organizations

var rePending = regexp.MustCompile(`(?m)^pandokos_vault_organization_keys_pending(?:\{[^}]*\})? (\S+)$`)

// organizationKeysPending reads the metric pandokos.vault.organization_keys_pending of the process that runs the
// worker; "" while no pass of the worker has recorded it.
func (w *World) organizationKeysPending(p *instance.Process) string {
	w.T.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+p.Health+"/metrics", nil)
	if err != nil {
		w.T.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+readTrim(w.metricsToken))
	resp, err := p.Client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	if m := rePending.FindSubmatch(text); m != nil {
		return string(m[1])
	}
	return ""
}

// awaitOrganizationKeys waits for the metric to say that no organization key is left to convert, and then holds that
// every tenant's keys are what the cases assume: no data key in the installation form, and an organization key
// under the organization's own transit key, which the service has.
func (w *World) awaitOrganizationKeys() {
	w.T.Helper()
	testutil.Eventually(w.T, 3*time.Minute, "pandokos.vault.organization_keys_pending to be 0", func() bool {
		return w.organizationKeysPending(w.proc) == "0"
	})
	if n := w.count(Source, w.db, `SELECT count(*) FROM pandokos.tenant_data_key WHERE pandokos.data_key_organization_version(wrapped_key) IS NULL`); n != 0 {
		w.T.Fatalf("%d data keys are still wrapped by the installation's key", n)
	}
	for _, name := range w.names {
		id := w.organizationID(Source, name)
		if n := w.count(Source, w.db, fmt.Sprintf(`SELECT count(*) FROM pandokos.organization_kek WHERE organization_id = '%s'::uuid AND substring(wrapped_key FROM 1 FOR 1) = '\x05'::bytea`, id)); n != 1 {
			w.T.Fatalf("tenant %s: %d organization keys in the transit form, want 1", name, n)
		}
		if !w.service.hasOrganizationKey(id) {
			w.T.Fatalf("tenant %s: the key service has no key for its organization", name)
		}
	}
}

// organizationID is the ID of the organization of a tenant.
func (w *World) organizationID(service, tenant string) string {
	w.T.Helper()
	return w.sql(service, w.db, fmt.Sprintf(`SELECT organization_id FROM pandokos.organization_tenant WHERE tenant_id = '%s'::uuid`, w.Tenants[tenant].ID))
}

func (s *service) hasOrganizationKey(organizationID string) bool {
	status, _ := s.call(http.MethodGet, "transit/keys/"+organizationKeyPrefix+organizationID, s.root, nil)
	return status == http.StatusOK
}

// ---- the export of the text

// textExports are the two destinations of the export of the text and the secret header of each.
type textExports struct {
	tenant, organization             *otlptest.Collector
	tenantHeader, organizationHeader string
}

// addTextExports gives tenant a a destination of its own and the organization of tenant b one for its tenants, each
// with a header that is a secret, turns the export of both tenants on and holds that both deliver.
func (w *World) addTextExports() {
	t := w.T
	t.Helper()
	x := &textExports{tenant: otlptest.New(t), organization: otlptest.New(t),
		tenantHeader: w.reg("synthetic-drill-export-a-" + randomHex(t, 6)), organizationHeader: w.reg("synthetic-drill-export-b-" + randomHex(t, 6))}
	b := w.Tenants[TenantB]
	w.textExports = x
	w.mustCLI(b.OrgKeyFile, "organization", "pseudonymization-export", "set", "--file", w.requestFile(map[string]any{
		"endpoint": localhost(x.organization), "headers": map[string]string{"X-Drill": x.organizationHeader}}))
	w.writeTenantExport(w.proc)
	w.mustCLI(b.AdminKeyFile, "pseudonymization", "settings", "update", "--tenant", b.ID, "--file", w.requestFile(map[string]any{
		"export_enabled": true, "export_endpoint": ""})) // an endpoint of its own, which the vault of the world has, would be used first
	w.awaitExport(w.proc, TenantA, x.tenant, x.tenantHeader)
	w.awaitExport(w.proc, TenantB, x.organization, x.organizationHeader)
}

// writeTenantExport writes the destination of tenant a with its header and turns its export on.
func (w *World) writeTenantExport(p *instance.Process) {
	w.T.Helper()
	a, x := w.Tenants[TenantA], w.textExports
	w.mustCLIOn(p, a.AdminKeyFile, "pseudonymization", "settings", "update", "--tenant", a.ID, "--file", w.requestFile(map[string]any{
		"export_enabled": true, "export_endpoint": localhost(x.tenant), "export_headers": map[string]string{"X-Drill": x.tenantHeader}}))
}

func localhost(c *otlptest.Collector) string { return "http://localhost:" + c.URL().Port() }

// awaitExport makes a call of the tenant and waits until the collector receives an export with the header.
func (w *World) awaitExport(p *instance.Process, tenant string, c *otlptest.Collector, header string) {
	w.T.Helper()
	before := len(c.Requests())
	// A change of the settings holds within 30 seconds: a call is made every five seconds until one is exported, few
	// enough for the daily quota of the tenant.
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		if status, _ := w.call(p, tenant); status != http.StatusOK {
			w.T.Fatalf("tenant %s: a call gives %d", tenant, status)
		}
		for wait := time.Now().Add(5 * time.Second); time.Now().Before(wait); time.Sleep(200 * time.Millisecond) {
			for _, r := range c.Requests()[before:] {
				if r.Header.Get("X-Drill") == header {
					return
				}
			}
		}
	}
	w.T.Fatalf("the text of no call of tenant %s reached its collector with the header", tenant)
}

// exportSettings are the settings of the export of a tenant as the administration shows them.
func (r *Restored) exportSettings(tenant string) (enabled, headersSet bool, endpoint string) {
	r.W.T.Helper()
	tn := r.W.Tenants[tenant]
	var s struct {
		Enabled  bool   `json:"export_enabled"`
		Headers  bool   `json:"export_headers_set"`
		Endpoint string `json:"export_endpoint"`
	}
	r.W.decode(r.W.mustCLIOn(r.mustProc(), tn.AdminKeyFile, "pseudonymization", "settings", "get", "--tenant", tn.ID, "-o", "json"), &s)
	return s.Enabled, s.Headers, s.Endpoint
}

// decode reads the JSON that a command printed.
func (w *World) decode(out string, v any) {
	w.T.Helper()
	if err := json.Unmarshal([]byte(out), v); err != nil {
		w.T.Fatalf("a command printed no JSON: %v\n%s", err, w.redact(tail(out)))
	}
}

// callCode is call with the error code of Pandokos.
func (w *World) callCode(p *instance.Process, tenant string) (status int, code, seen string) {
	w.T.Helper()
	tn := w.Tenants[tenant]
	id := fmt.Sprintf("drill-call-%d", callSeq.Add(1))
	body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":%q}]}`, fakeprovider.ModelBasic, id)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, p.Scheme+"://"+p.Inference+"/openai/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		w.T.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tn.InferenceKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.Client.Do(req)
	if err != nil {
		w.T.Fatalf("a call of tenant %s: %v", tenant, err)
	}
	text, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	w.Canaries.Scan(w.T, "an answer of the gateway", text)
	return resp.StatusCode, resp.Header.Get("X-Pandokos-Error"), w.seenBy(id)
}

// metrics are the lines of GET /metrics of the administration and worker process that start with prefix.
func (w *World) metrics(p *instance.Process, prefix string) string {
	w.T.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+p.Health+"/metrics", nil)
	if err != nil {
		w.T.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+readTrim(w.metricsToken))
	resp, err := p.Client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	var out []string
	for _, line := range strings.Split(string(text), "\n") {
		if strings.HasPrefix(line, prefix) {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
