package cells

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

// TestSiloRejectsAnotherTenantsCredential is T-1293, the exit criterion "a silo cell rejects a valid
// credential of another tenant": tenant B is brought into the silo's database by an import run without the
// pin (the tool takes no pin of the running process); the silo, started pinned to A before it, answers B's
// valid key, B's valid token and B's valid client certificate with 401 and writes nothing for B: no audit
// row, no usage record. A's key still works, and the cell turns not ready, as a cell that holds another
// tenant must (section 5.2).
//
// The same credentials are accepted at the pool before the move, so the refusal at the silo is the pin and
// nothing else: the token of B's registration of the issuer and the certificate of B's mapping.
func TestSiloRejectsAnotherTenantsCredential(t *testing.T) {
	p := NewPair(t)
	idp := fakeidp.Start(t, fakeidp.Options{})
	clientCA, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(t.TempDir(), "client-ca.pem")
	if err := os.WriteFile(caFile, clientCA.CertPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	serverCA, serverCert, serverKey := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	roots := x509.NewCertPool()
	if pem, err := os.ReadFile(serverCA); err != nil || !roots.AppendCertsFromPEM(pem) {
		t.Fatalf("the server authority: %v", err)
	}
	// Both cells accept the fake issuer's tokens and client certificates of the authority, on a TLS inference
	// listener; the edge speaks https to them.
	env := append(jobEnv, "PANDOKOS_UPSTREAM_TLS_CA_FILE="+idp.CAFile(),
		"PANDOKOS_LISTENERS_INFERENCE_TLS_CERT_FILE="+serverCert, "PANDOKOS_LISTENERS_INFERENCE_TLS_KEY_FILE="+serverKey,
		"PANDOKOS_LISTENERS_INFERENCE_TLS_CLIENT_CA_FILE="+caFile)
	p.UseInferenceTLS(p.Pool, roots)
	p.UseInferenceTLS(p.Silo, roots)
	p.Pool.Stop(p.Pool.Admin())
	p.Pool.Start("gateway,admin,worker", env...)

	// A is made in the silo unpinned, then the silo restarts pinned to it.
	first := p.StartSilo(tenant.ID{}, env...)
	p.ShareCatalogue()
	a := p.Silo.AddTenant("alpha")
	p.Silo.Stop(first)
	silo := p.StartSilo(a.UUID, append(env, topology.CellCheckIntervalEnv+"=1s")...)
	b := p.Pool.AddTenant("bravo")
	p.accept(a, b)

	// B's token and certificate, registered at the pool, through the tool of the cell and its API.
	const audience, subject, identity = "pandokos-cells", "workload-b", "spiffe://cluster.example.test/ns/payments/sa/checkout"
	out := p.Pool.CLI(b.Admin, "token-issuer", "create", "--tenant", b.ID, "--name", "idp", "--issuer", idp.Issuer(), "--audience", audience)
	issuer := reUUID.FindString(out)
	p.Pool.CLI(b.Admin, "subject-mapping", "create", "--tenant", b.ID, "--issuer", issuer, "--subject", subject, "--service-account", b.SA)
	token := idp.Sign("ES256", idp.Standard(subject, audience, 10*time.Minute).With("iss", idp.Issuer()))
	platform := secret(p.Pool.Inst.PlatformKey)
	code, body := api(t, p, PoolHost, http.MethodPost, "/v1/certificate-scopes", platform,
		map[string]any{"tenant_id": b.ID, "kind": "uri", "pattern": "spiffe://cluster.example.test/ns/payments/"})
	var scope map[string]any
	_ = json.Unmarshal(body, &scope)
	if code != http.StatusCreated {
		t.Fatalf("certificate scope: %d %s", code, body)
	}
	if code, body := api(t, p, PoolHost, http.MethodPost, "/v1/tenants/"+b.ID+"/certificate-mappings", secret(b.Admin),
		map[string]any{"scope_id": scope["id"], "identity": identity, "service_account_id": b.SA}); code != http.StatusCreated {
		t.Fatalf("certificate mapping: %d %s", code, body)
	}
	certPEM, keyPEM, err := clientCA.IssueClient([]string{identity}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.Pool.Inst.Canaries.Add(string(keyPEM))
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	withCert := topology.NewSchemeClient(&tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}})
	certChat := func(w *topology.World) int {
		t.Helper()
		gws := w.Gateways()
		req, _ := http.NewRequest(http.MethodPost, "https://"+gws[0].Inference+openaiPath, strings.NewReader(
			`{"model":"`+topology.Models[0]+`","messages":[{"role":"user","content":"hello"}]}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := withCert.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}

	if code, body := chat(t, p, SiloHost, a.Key); code != http.StatusOK {
		t.Fatalf("the pinned tenant's own key: status %d\n%s", code, body)
	}
	// The credentials are good: the pool serves each of them.
	if code, body := chat(t, p, PoolHost, b.Key); code != http.StatusOK {
		t.Fatalf("B's key at the pool: status %d\n%s", code, body)
	}
	if code, body := chat(t, p, PoolHost, token); code != http.StatusOK {
		t.Fatalf("B's token at the pool: status %d\n%s", code, body)
	}
	if code := certChat(p.Pool); code != http.StatusOK {
		t.Fatalf("B's certificate at the pool: status %d", code)
	}

	// B arrives as an import does: through the tool, which is not pinned. The silo's process runs on.
	p.Pool.CLI(p.Pool.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", b.ID)
	Move(t, p.Pool, p.Silo, b.ID)
	before := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, b.ID)
	usageBefore := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, b.ID)
	p.Pool.CLI(p.Pool.Inst.PlatformKey, "tenant", "reactivate", "--reason", "move", b.ID)
	// The silo's administration refuses B's routes, so the tenant is made active in the silo's database
	// directly: were the cell not pinned, B would be served from here on.
	p.Silo.DB.SuperExecReplica(t, "make the imported tenant active", "UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid", b.ID)

	// The cell is not ready on any listener while it holds another tenant.
	siloGW := silo
	client := topology.NewSchemeClient(&tls.Config{RootCAs: roots})
	testutil.Eventually(t, 15*time.Second, "every listener of the silo turns not ready", func() bool {
		for _, addr := range []string{siloGW.Inference, siloGW.Admin, siloGW.Health} {
			resp, err := client.Get("http://" + addr + "/readyz")
			if err != nil {
				return false
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusServiceUnavailable {
				return false
			}
		}
		return true
	})

	for i := 0; i < 3; i++ {
		if code, body := chat(t, p, SiloHost, b.Key); code != http.StatusUnauthorized {
			t.Fatalf("B's valid key at the silo: status %d, want 401\n%s", code, body)
		}
	}
	if code, body := chat(t, p, SiloHost, token); code != http.StatusUnauthorized {
		t.Fatalf("B's valid token at the silo: status %d, want 401\n%s", code, body)
	}
	if code := certChat(p.Silo); code != http.StatusUnauthorized {
		t.Fatalf("B's valid certificate at the silo: status %d, want 401", code)
	}
	if code, body := api(t, p, SiloHost, http.MethodGet, "/v1/tenants/"+b.ID, secret(b.Admin), nil); code != http.StatusUnauthorized {
		t.Errorf("B's administrator key at the silo: status %d, want 401\n%s", code, body)
	}
	if n := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, b.ID); n != before {
		t.Errorf("B's audit log gained %d rows at the silo", n-before)
	}
	if n := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, b.ID); n != usageBefore {
		t.Errorf("%d usage records of B were written at the silo", n-usageBefore)
	}
	// The refusal costs the pinned tenant nothing: its own key works while the cell says it is not ready.
	if code, body := chat(t, p, SiloHost, a.Key); code != http.StatusOK {
		t.Errorf("A's key beside the refusal: status %d, want 200\n%s", code, body)
	}
	p.Silo.Inst.Canaries.Scan(t, "the silo's logs", []byte(silo.Stdout.String()), []byte(silo.Stderr.String()))
}

// TestSameContractInEveryTier is T-1294: the script of T-1243 runs through the edge against the pool and
// against the silo and the two transcripts are equal, but for createTenant, which the pool does (201) and
// the pinned silo refuses (409 cell_pinned).
func TestSameContractInEveryTier(t *testing.T) {
	p := NewPair(t)
	// The pool's process of NewPair runs with the default intervals; the script needs the short ones.
	p.Pool.Stop(p.Pool.Admin())
	p.Pool.Start("gateway,admin,worker", jobEnv...)

	first := p.StartSilo(tenant.ID{}, jobEnv...)
	p.Silo.Catalogue()
	st := p.Silo.AddTenant("contract")
	p.Silo.Stop(first)
	p.StartSilo(st.UUID, jobEnv...)
	pt := p.Pool.AddTenant("contract")
	p.accept(st, pt)

	run := func(host string, w *topology.World, tn *topology.Tenant) topology.Transcript {
		hook, received := webhook(t)
		keys := map[string]string{"platform": secret(w.Inst.PlatformKey), "admin": secret(tn.Admin), "inference": tn.Key}
		segs, waits := parseScript(t, map[string]string{"tenant": tn.ID, "sa": tn.SA, "keyid": tn.KeyID, "cred": tn.CredentialID,
			"month": time.Now().UTC().Format("2006-01"), "admin_user": w.AdminUser, "admin_password": w.AdminPassword, "hook": hook})
		var out topology.Transcript
		for i, s := range segs {
			if i > 0 {
				time.Sleep(waits[i])
			}
			out = append(out, p.Run(host, s, keys)...)
		}
		out = append(out, p.Run(host, topology.Script{{Method: "POST", Path: "/v1/tenants", Key: "platform", Body: map[string]any{"name": "another"}}}, keys)...)
		testutil.Eventually(t, 90*time.Second, "an event reaches the destination", func() bool { return received() > 0 })
		return out
	}
	pool := run(PoolHost, p.Pool, pt)
	silo := run(SiloHost, p.Silo, st)
	if len(pool) != len(silo) || len(pool) < 55 {
		t.Fatalf("the transcripts have %d and %d entries", len(pool), len(silo))
	}
	last := len(pool) - 1
	for i := 0; i < last; i++ {
		a, b := pool[i], silo[i]
		if a.Status != b.Status || a.Code != b.Code || !equalShape(a.Shape, b.Shape) {
			t.Errorf("call %d (%s %s) differs: pool %d %s, silo %d %s", i, a.Method, a.Path, a.Status, a.Code, b.Status, b.Code)
		}
	}
	if pool[last].Status != http.StatusCreated {
		t.Errorf("createTenant at the pool: %d, want 201", pool[last].Status)
	}
	if silo[last].Status != http.StatusConflict || silo[last].Code != "cell_pinned" {
		t.Errorf("createTenant at the silo: %d %q, want 409 cell_pinned", silo[last].Status, silo[last].Code)
	}
}

var reUUID = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func equalShape(a, b any) bool { return strings.TrimSpace(toJSON(a)) == strings.TrimSpace(toJSON(b)) }

// seedHistory gives the tenant usage over three months, an event destination and a limit rule, as T-1312 asks.
func seedHistory(t *testing.T, w *topology.World, tn *topology.Tenant) (hook string, received func() int) {
	t.Helper()
	hook, received = webhook(t)
	w.DB.SeedEventDestination(t, tn.UUID, hook)
	w.SetLimit(tn, "requests_per_day", 1000)
	now := time.Now().UTC()
	var rows []dbtest.UsageRow
	for m := 1; m <= 3; m++ {
		rows = append(rows, dbtest.UsageRow{StartedAt: time.Date(now.Year(), now.Month()-time.Month(m), 10, 12, 0, 0, 0, time.UTC),
			PrincipalID: tn.SA, KeyID: tn.KeyID, Provider: "openai", Model: topology.Models[0], InputTokens: 100 * int64(m), OutputTokens: 10 * int64(m),
			Cost: "0.5", Currency: "USD"})
	}
	w.DB.SeedUsage(t, tn.UUID, rows...)
	return hook, received
}

// report returns what the tenant reads of itself at the cell that serves host, for comparison across a move.
func report(t *testing.T, p *Pair, host string, tn *topology.Tenant) map[string]string {
	t.Helper()
	out := map[string]string{}
	for name, path := range map[string]string{
		"usage": "/v1/tenants/" + tn.ID + "/usage-report?period=total&group_by=provider,model&from=" +
			time.Now().UTC().AddDate(0, -5, 0).Format("2006-01-02") + "&to=" + time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02"),
		"limits": "/v1/tenants/" + tn.ID + "/limits",
		"keys":   "/v1/tenants/" + tn.ID + "/virtual-keys",
		"audit":  "/v1/tenants/" + tn.ID + "/audit-head",
	} {
		code, b := api(t, p, host, http.MethodGet, path, secret(tn.Admin), nil)
		if code != http.StatusOK {
			t.Fatalf("%s at %s: status %d: %s", name, host, code, b)
		}
		out[name] = string(b)
	}
	return out
}

func moveOut(t *testing.T, p *Pair, tn *topology.Tenant, from, to *topology.World, _ string, opts ...MoveOption) *MoveResult {
	t.Helper()
	from.CLI(from.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	waitLedger()            // the guide's order: the ledger's flush before the export
	p.shareCatalogue(false) // the silo's own endpoint would call the provider on the internet
	return Move(t, from, to, tn.ID, opts...)
}

// resume reactivates the tenant at the cell that now holds it, through the administration API as the guide
// says, once a process of the cell runs.
func resume(w *topology.World, tn *topology.Tenant) {
	w.CLI(w.Inst.PlatformKey, "tenant", "reactivate", "--reason", "move", tn.ID)
}

// waitLedger waits for the ledger of the cell to write what is in memory: a usage record lands about 100 ms
// after its response (ledger.flush_interval is 50 ms), and the guide tells the operator to wait for it
// before exporting.
func waitLedger() { time.Sleep(500 * time.Millisecond) }

// TestMovePoolToSilo is T-1312 (the exit criterion that a moved tenant keeps its identifiers, configuration,
// history and credentials): a tenant with keys, a credential, a rule, a destination, usage over three months
// and an audit log moves to a silo with another key-encryption key; through the edge the same virtual key
// answers, the provider is called with the same credential, the usage report, the limits and the audit head
// equal the ones taken before, and an event reaches the destination from the moved cursor.
func TestMovePoolToSilo(t *testing.T) {
	p := NewPair(t)
	tn := p.Pool.AddTenant("mover")
	_, received := seedHistory(t, p.Pool, tn)
	if code, _ := chat(t, p, PoolHost, tn.Key); code != http.StatusOK {
		t.Fatalf("before the move: status %d", code)
	}
	waitLedger()
	before := report(t, p, PoolHost, tn)
	calls := len(p.Provider.Requests())

	// The silo is not running: the tool needs only its database. It starts pinned to the tenant afterwards.
	// The pool releases the tenant, so nothing the pool sends can be taken for the silo's delivery.
	moveOut(t, p, tn, p.Pool, p.Silo, PoolHost, WithRelease(tn.Name))
	time.Sleep(time.Second) // a delivery of the pool that was in flight at the release
	delivered := received()
	p.StartSilo(tn.UUID, jobEnv...)
	resume(p.Silo, tn)
	p.SetRoute(PoolHost, p.Silo)

	// The report is taken before the first call to the silo: that call is usage of the silo's own.
	after := report(t, p, PoolHost, tn)
	if code, body := chat(t, p, PoolHost, tn.Key); code != http.StatusOK {
		t.Fatalf("the same virtual key after the move: status %d\n%s", code, body)
	}
	if len(p.Provider.Requests()) <= calls {
		t.Error("the provider was not called")
	}
	if last := p.Provider.Requests(); !strings.Contains(last[len(last)-1].Header.Get("Authorization"), tn.Credential) {
		t.Error("the provider was not called with the tenant's credential")
	}
	for k := range before {
		if k == "usage" || k == "limits" || k == "keys" || k == "audit" {
			if k == "audit" {
				continue // the head moves: tenant.move_in is the next row; the chain is verified below
			}
			if before[k] != after[k] {
				t.Errorf("%s differs after the move\nbefore: %s\nafter:  %s", k, before[k], after[k])
			}
		}
	}
	if code, out, errs := p.Silo.Admin().CLI(t, tn.Admin, "audit", "verify", "--tenant", tn.ID); code != 0 {
		t.Errorf("the audit verification at the silo: exit %d\n%s%s", code, out, errs)
	}
	testutil.Eventually(t, 90*time.Second, "an event is delivered by the silo from the moved cursor", func() bool { return received() > delivered })
}

// TestMoveBackToPool is T-1313: the same tenant returns to the pool it was released from, with the usage made
// in the silo.
func TestMoveBackToPool(t *testing.T) {
	p := NewPair(t)
	tn := p.Pool.AddTenant("mover")
	seedHistory(t, p.Pool, tn)
	moveOut(t, p, tn, p.Pool, p.Silo, PoolHost, WithRelease(tn.Name))
	p.StartSilo(tn.UUID, jobEnv...)
	resume(p.Silo, tn)
	p.SetRoute(PoolHost, p.Silo)
	for i := 0; i < 2; i++ {
		if code, body := chat(t, p, PoolHost, tn.Key); code != http.StatusOK {
			t.Fatalf("in the silo: status %d\n%s", code, body)
		}
	}
	inSilo := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tn.ID)
	siloReport := report(t, p, PoolHost, tn)

	moveOut(t, p, tn, p.Silo, p.Pool, PoolHost, WithRelease(tn.Name))
	resume(p.Pool, tn)
	p.SetRoute(PoolHost, p.Pool)
	if code, body := chat(t, p, PoolHost, tn.Key); code != http.StatusOK {
		t.Fatalf("back in the pool: status %d\n%s", code, body)
	}
	if n := p.Pool.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tn.ID); n < inSilo {
		t.Errorf("the pool holds %d usage records, the silo had %d", n, inSilo)
	}
	back := report(t, p, PoolHost, tn)
	if back["limits"] != siloReport["limits"] || back["keys"] != siloReport["keys"] {
		t.Error("the configuration changed across the move back")
	}
	if n := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("the released silo still holds the tenant")
	}
}

// TestMoveCanary is T-1314: the bundle, the receipts, every output of the commands and both cells' logs hold
// no canary: no key, no provider credential, no key-encryption key, no transfer password.
func TestMoveCanary(t *testing.T) {
	p := NewPair(t)
	tn := p.Pool.AddTenant("mover")
	seedHistory(t, p.Pool, tn)
	if code, _ := chat(t, p, PoolHost, tn.Key); code != http.StatusOK {
		t.Fatalf("before the move: status %d", code)
	}
	res := moveOut(t, p, tn, p.Pool, p.Silo, PoolHost, WithRelease(tn.Name))
	silo := p.StartSilo(tn.UUID, jobEnv...)
	resume(p.Silo, tn)
	p.SetRoute(PoolHost, p.Silo)
	chat(t, p, PoolHost, tn.Key)
	files := bundleFiles(t, res.Bundle)
	if len(files) < 5 {
		t.Fatalf("the bundle holds %d files", len(files))
	}
	p.Pool.Inst.Canaries.Scan(t, "the bundle and the outputs of the move (pool canaries)", append(files, res.Outputs...)...)
	p.Silo.Inst.Canaries.Scan(t, "the bundle and the outputs of the move (silo canaries)", append(files, res.Outputs...)...)
	p.Silo.Inst.Canaries.Scan(t, "the silo's logs", []byte(silo.Stdout.String()), []byte(silo.Stderr.String()))
	for _, pr := range p.Pool.Gateways() {
		p.Pool.Inst.Canaries.Scan(t, "the pool's logs", []byte(pr.Stdout.String()), []byte(pr.Stderr.String()))
	}
}
