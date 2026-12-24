package topology

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	collectorpb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/requestid"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// canaryRun is one installation in its three roles that the canary of personal values goes through.
type canaryRun struct {
	t      *testing.T
	w      *World
	c      *personal.Canary
	client *http.Client
	// adminURL is the address of the administration process once it runs.
	adminURL string
}

func (r *canaryRun) request(method, url, bearer string, header map[string]string, body string) (int, http.Header, []byte) {
	r.t.Helper()
	var in io.Reader
	if body != "" {
		in = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, in)
	if err != nil {
		r.t.Fatal(err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		r.t.Fatalf("%s: %v", method, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, b
}

// answer is the headers and the body of one answer, as bytes of an output.
func answer(h http.Header, body []byte) []byte {
	var b bytes.Buffer
	_ = h.Write(&b)
	b.Write(body)
	b.WriteByte('\n')
	return b.Bytes()
}

// cli runs a command of the line with the key file and returns its standard output. The canaries of the harness
// scan it.
func (r *canaryRun) cli(keyFile string, args ...string) []byte {
	r.t.Helper()
	return []byte(r.w.CLI(keyFile, args...))
}

func leaked(name string) personal.Set { return personal.For("leak", name) }

func jsonLine(v personal.Value) []byte {
	b, _ := json.Marshal(map[string]string{"msg": "a leak written by the test", "value": v.Text})
	return append(b, '\n')
}

// TestPersonalCanary is T-2087, the first half: invented personal values go through every operation of the direct API
// of one installation in three roles, and every output of the installation is decoded and searched for them. Each
// output shows a control that the product wrote there and a leak of the shape of a value, so that a search that does
// not see fails. It is not parallel: it has a PostgreSQL of its own, which logs every statement.
func TestPersonalCanary(t *testing.T) {
	dbtest.Require(t) // before Docker: without a database this test is skipped, as the others are
	url_, statementLog := loggedPostgres(t)
	t.Setenv(dbtest.EnvDatabaseURL, url_)
	db := dbtest.New(t)

	keys := transittest.New(t)
	kek := vaulttest.Transit(t, keys, vaulttest.TransitSetup{})
	collector := otlptest.New(t)
	recognizer := personal.NewRecognizer(t)
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	scrapeToken := "scrape-" + hex.EncodeToString(random)
	env := append(recognizer.Env(),
		"PANDOKOS_VAULT_KEK_PROVIDER=transit", "PANDOKOS_VAULT_KEK_TRANSIT_ADDRESS="+keys.URL(),
		"PANDOKOS_VAULT_KEK_TRANSIT_MOUNT="+kek.Mount, "PANDOKOS_VAULT_KEK_TRANSIT_KEY_NAME="+kek.Key,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_METHOD=token", "PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE="+kek.TokenFile,
		"PANDOKOS_TELEMETRY_OTLP_ENDPOINT="+collector.URL().String(), "PANDOKOS_TELEMETRY_METRICS_OTLP=true",
		"PANDOKOS_TELEMETRY_METRICS_EXPORT_INTERVAL=5s", "PANDOKOS_TELEMETRY_OTLP_TIMEOUT=2s",
		"PANDOKOS_LISTENERS_HEALTH_METRICS_TOKEN_FILE="+testutil.WriteSecret(t, "scrape-token", scrapeToken))
	w := NewCustom(t, Custom{Database: db, Env: env})
	r := &canaryRun{t: t, w: w, c: personal.NewCanary(), client: &http.Client{Timeout: 30 * time.Second}}
	c := r.c
	w.Inst.Canaries.AddSearch(c)
	w.Inst.Canaries.Add(scrapeToken)
	w.Inst.Canaries.Add(kek.Token)

	adm := w.Start("admin")
	w.Catalogue()
	wk := w.Start("worker")
	gw := w.Start("gateway")
	adminURL, gatewayURL := "http://"+adm.Admin, "http://"+gw.Inference
	r.adminURL = adminURL
	tenants := []*Tenant{w.AddTenant("canary-a"), w.AddTenant("canary-b")}
	a := tenants[0]
	adminKey := fixture.ReadTrim(a.Admin)
	w.SetLimit(a, "requests_per_day", 100)

	// A destination of events, before anything happens.
	var mu sync.Mutex
	var delivered bytes.Buffer
	hook := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		mu.Lock()
		delivered.Write(answer(req.Header, body))
		mu.Unlock()
		rw.WriteHeader(http.StatusNoContent)
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hook.Listener = ln
	hook.Start()
	t.Cleanup(hook.Close)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	destination := fixture.IDOf(t, string(r.cli(a.Admin, "event-destination", "create", "--tenant", a.ID,
		"--url", "http://localhost:"+port+"/hook", "canary")))

	// The scenario of the direct API.
	var direct []personal.Tenant
	for _, tn := range tenants {
		direct = append(direct, personal.Tenant{Name: tn.Name, ID: tn.ID, Key: fixture.ReadTrim(tn.Admin), KeyFile: tn.Admin})
	}
	var commandErrors bytes.Buffer
	planted := personal.PlantDirect(t, personal.Installation{
		Client: r.client, Admin: adminURL, Recognizer: recognizer, Tenants: direct,
		Plant:    c.Plant,
		Restrict: func(v personal.Value) { c.Restrict(v, personal.OutColumns, personal.OutStatements) },
		Command: func(tb testing.TB, keyFile string, args ...string) ([]byte, []byte) {
			tb.Helper()
			// The standard output is the answer of the caller: it is scanned for secrets alone.
			bin := instance.Binary{Path: w.Inst.Bin.Path}
			code, out, errs := bin.Run(tb, []string{"PANDOKOS_CLI_SERVER=" + adminURL, "PANDOKOS_CLI_KEY_FILE=" + keyFile}, args...)
			if code != 0 {
				tb.Fatalf("%s: exit %d", strings.Join(args[:2], " "), code)
			}
			w.Inst.Canaries.ScanSecrets(tb, "output of a command of pseudonymization", []byte(out), []byte(errs))
			commandErrors.WriteString(errs)
			return []byte(out), []byte(errs)
		},
	})

	// The gateway: a value through every place of a request, for every operation, in a tenant of its own.
	g := w.AddTenant("canary-g")
	exported := exportTheText(r, adminURL, g)
	sent9 := plantGateway(r, c, personal.Installation{Client: r.client, Admin: adminURL, Recognizer: recognizer, Plant: c.Plant,
		Restrict: func(v personal.Value) { c.Restrict(v, personal.OutColumns, personal.OutStatements) }}, g, gatewayURL)

	// P-1: a successful answer holds the values of its own request and no other; an error answer holds none.
	var errorAnswers bytes.Buffer
	for _, ans := range planted.Answers {
		if ans.Status >= 400 {
			errorAnswers.Write(ans.Body)
			errorAnswers.WriteByte('\n')
			continue
		}
		strangers := slices.DeleteFunc(planted.Values(), func(v personal.Value) bool { return slices.Contains(ans.Own, v) })
		for _, hit := range personal.Search(ans.Body, strangers) {
			t.Errorf("the answer of %s holds a %s that is not its own", ans.Source, strangers[hit.Value].Kind)
		}
	}

	// A description is free text: what is written in one reaches the audit log, the exports, the database and its
	// statement log. It is the leak of those outputs.
	sent := leaked("description").Value(personal.Address)
	body, _ := json.Marshal(map[string]string{"description": sent.Text})
	status, head, _ := r.request(http.MethodPatch, adminURL+"/v1/tenants/"+a.ID+"/service-accounts/"+a.SA, adminKey, nil, string(body))
	if status != http.StatusOK {
		t.Fatalf("the description of the service account: %d", status)
	}
	updateID := head.Get(requestid.Header)

	// A call of the gateway, with a value of the shape of an address of e-mail in a metadata header: the leak of the
	// usage records. The account is exempt, or the default policy would refuse the call.
	status, _, _ = r.request(http.MethodPut, adminURL+"/v1/tenants/"+a.ID+"/pseudonymization/accounts/"+a.SA, adminKey, nil, `{"exempt":true}`)
	if status != http.StatusOK {
		t.Fatalf("the exemption of the service account: %d", status)
	}
	metadata := leaked("metadata").Value(personal.Email)
	chat := `{"model":"` + fakeprovider.ModelBasic + `","messages":[{"role":"user","content":"call"}]}`
	status, head, _ = r.request(http.MethodPost, gatewayURL+"/openai/v1/chat/completions", a.Key,
		map[string]string{"X-Pandokos-Metadata-Canary": metadata.Text}, chat)
	if status != http.StatusOK {
		t.Fatalf("a call of the gateway: %d", status)
	}
	callID := head.Get(family.HeaderRequestID)

	// 9, the export of the text: one span for each call of a protected account that reached the provider. The
	// processes are still up: what they send while they stop would be the same.
	testutil.Eventually(t, time.Minute, "a span for each protected call at the destination", func() bool {
		return len(exported.collector.Spans()) >= len(sent9.Provider)
	})
	exported.judge(r, sent9)

	for _, ans := range sent9.Refusals {
		errorAnswers.Write(ans.Body)
		errorAnswers.WriteByte('\n')
	}

	// Errors of the inference listener, with values where they do not belong.
	name := planted.Sets[0].Value(personal.Name).Text
	phone := planted.Sets[0].Value(personal.Phone).Text
	var errorID string
	for _, bad := range []struct {
		method, url, key, body string
		header                 map[string]string
	}{
		{http.MethodPost, gatewayURL + "/openai/v1/chat/completions", a.Key, `{"model":"` + fakeprovider.ModelBasic + `","messages":[{"role":"user","content":"` + name + `"`, nil},
		{http.MethodPost, gatewayURL + "/openai/v1/chat/completions", "wrong", chat, map[string]string{"X-Pandokos-Scope": phone}},
		{http.MethodGet, gatewayURL + "/openai/v1/" + url.PathEscape(name), a.Key, "", nil},
		{http.MethodGet, gatewayURL + "/openai/v1/models?after=" + url.QueryEscape(name), "wrong", "", nil},
		{http.MethodDelete, gatewayURL + "/openai/v1/chat/completions", a.Key, "", nil},
		{http.MethodGet, adminURL + "/v1/auth/oidc/callback?state=" + url.QueryEscape(name) + "&code=" + url.QueryEscape(phone), "", "", nil},
		{http.MethodGet, adminURL + "/" + url.PathEscape(name), "", "", nil},
		{http.MethodGet, "http://" + gw.Health + "/" + url.PathEscape(name), "", "", nil},
	} {
		status, head, got := r.request(bad.method, bad.url, bad.key, bad.header, bad.body)
		if status < 300 {
			t.Errorf("a request with a value in a wrong place answers %d", status)
		}
		errorAnswers.Write(answer(head, got))
		if id := head.Get(requestid.Header); id != "" {
			errorID = id
		}
	}

	// Events.
	r.cli(a.Admin, "event-destination", "test", "--tenant", a.ID, "--wait", destination)

	// The database, before the processes stop: the usage record, then every column.
	ctx := context.Background()
	super := db.Super(t)
	testutil.Eventually(t, time.Minute, "the usage record of the call", func() bool {
		var n int
		if err := super.QueryRow(ctx, `SELECT count(*) FROM pandokos.usage_record`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	})

	// The controls taken from headers: an empty one is in every output.
	for name, id := range map[string]string{"the change": updateID, "the call": callID, "an error": errorID} {
		if id == "" {
			t.Fatalf("the answer of %s names no request", name)
		}
	}

	// 3, usage.
	for _, args := range [][]string{
		{"usage", "list", "--tenant", a.ID, "-o", "json"},
		{"usage", "export", "--tenant", a.ID},
		{"usage", "report", "--tenant", a.ID, "--group-by", "model,caller,key", "-o", "json"},
	} {
		c.Collect(personal.OutUsage, args[1], r.cli(a.Admin, args...))
	}
	// A value of a metadata header that only the recognizer knows is in the usage records of its call, as its row says.
	var usage []byte
	testutil.Eventually(t, time.Minute, "the usage records of the calls of the gateway", func() bool {
		usage = r.cli(g.Admin, "usage", "export", "--tenant", g.ID)
		return allFound(usage, sent9.Usage)
	})
	c.Collect(personal.OutUsage, "usage export of the tenant of the gateway", usage)
	c.Collect(personal.OutAudit, "audit export of the tenant of the gateway", r.cli(g.Admin, "audit", "export", "--tenant", g.ID))
	c.Collect(personal.OutEvents, "event export of the tenant of the gateway", r.cli(g.Admin, "event", "export", "--tenant", g.ID))
	c.Control(personal.OutUsage, callID)
	c.Leak(personal.OutUsage, metadata)

	// 4, audit.
	c.Collect(personal.OutAudit, "audit export", r.cli(a.Admin, "audit", "export", "--tenant", a.ID))
	c.Collect(personal.OutAudit, "organization audit export", r.cli(a.OrgKey, "organization", "audit", "export", "--organization", a.Organization))
	c.Collect(personal.OutAudit, "platform-audit export", r.cli(w.Inst.PlatformKey, "platform-audit", "export"))
	c.Control(personal.OutAudit, updateID)
	c.Leak(personal.OutAudit, sent)

	// 5, events.
	c.Collect(personal.OutEvents, "event export", r.cli(a.Admin, "event", "export", "--tenant", a.ID))
	c.Collect(personal.OutEvents, "platform-event export", r.cli(w.Inst.PlatformKey, "platform-event", "export"))
	mu.Lock()
	c.Collect(personal.OutEvents, "deliveries to the webhook", slices.Clone(delivered.Bytes()))
	mu.Unlock()
	c.Control(personal.OutEvents, "destination.test")
	c.WriteLeak(personal.OutEvents, leaked("events").Value(personal.Name), jsonLine(leaked("events").Value(personal.Name)))

	// 6, the counter store.
	var counters bytes.Buffer
	for k, v := range w.Valkey.Keys(t) {
		fmt.Fprintf(&counters, "%s %s\n", k, v)
	}
	c.Collect(personal.OutCounters, "the keys and values of Valkey", counters.Bytes())
	c.Control(personal.OutCounters, a.ID)
	c.WriteLeak(personal.OutCounters, leaked("counters").Value(personal.Email), []byte(leaked("counters").Value(personal.Email).Text))

	// 7, the tenant export.
	dir := filepath.Join(t.TempDir(), "export")
	c.Collect(personal.OutTenantExport, "stdout of tenant-export", r.cli(a.Admin, "tenant-export", "--tenant", a.ID, "--out", dir))
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		c.Collect(personal.OutTenantExport, d.Name(), b)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.Control(personal.OutTenantExport, a.ID)
	c.Leak(personal.OutTenantExport, sent)

	// 8, the declarative export by an account that may not read the content of a policy, a plan and an apply.
	auditor := fixture.IDOf(t, string(r.cli(a.Admin, "service-account", "create", "--tenant", a.ID, "--role", "read-only", "reader")))
	auditorKey := filepath.Join(t.TempDir(), "auditor.key")
	r.cli(a.Admin, "key", "create", "--tenant", a.ID, "--service-account", auditor, "--key-out", auditorKey)
	w.Inst.Canaries.Add(fixture.ReadTrim(auditorKey))
	document := r.cli(auditorKey, "export", "--tenant", a.ID)
	c.Collect(personal.OutDeclarative, "export by a reader", document)
	file := filepath.Join(t.TempDir(), "document.yaml")
	if err := os.WriteFile(file, document, 0o600); err != nil {
		t.Fatal(err)
	}
	c.Collect(personal.OutDeclarative, "plan", r.cli(a.Admin, "apply", "--tenant", a.ID, "--file", file, "--dry-run"))
	c.Collect(personal.OutDeclarative, "apply", r.cli(a.Admin, "apply", "--tenant", a.ID, "--file", file))
	c.Control(personal.OutDeclarative, "workload")
	c.Leak(personal.OutDeclarative, sent)

	// 20, the export with the vault. Its file of values is what it is asked for (P-2): it holds values of its tenant
	// and none of another. Everything else that the command writes holds none.
	withVault := filepath.Join(t.TempDir(), "with-vault")
	cmd := instance.Binary{Path: w.Inst.Bin.Path}
	code, out, errs := cmd.Run(t, []string{"PANDOKOS_CLI_SERVER=" + adminURL, "PANDOKOS_CLI_KEY_FILE=" + a.Admin},
		"tenant-export", "--tenant", a.ID, "--out", withVault, "--with", "vault")
	if code != 0 {
		t.Fatalf("tenant-export with the vault: exit %d", code)
	}
	w.Inst.Canaries.ScanSecrets(t, "output of tenant-export with the vault", []byte(out), []byte(errs))
	c.Collect(personal.OutVaultExport, "stdout of tenant-export --with vault", []byte(out))
	c.Collect(personal.OutVaultExport, "stderr of tenant-export --with vault", []byte(errs))
	var values []byte
	if err := filepath.WalkDir(withVault, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if d.Name() == "pseudonymization_values.ndjson" {
			values = b
			return err
		}
		// The scopes are listed with their names, as listScopes answers them (P-7); they hold no personal value.
		if d.Name() == "pseudonymization_scopes.ndjson" {
			if hits := personal.Search(b, planted.Values()); len(hits) > 0 {
				t.Errorf("the file of scopes holds %d personal values", len(hits))
			}
			return err
		}
		c.Collect(personal.OutVaultExport, d.Name(), b)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var mine []personal.Value
	for _, set := range planted.Sets[:2] {
		mine = append(mine, set.Values()...)
	}
	if len(personal.Search(values, mine)) == 0 {
		t.Error("the file of values holds no value of its tenant")
	}
	strangers := planted.Values()[len(mine):]
	for _, hit := range personal.Search(values, strangers) {
		t.Errorf("the file of values holds a %s of another tenant", strangers[hit.Value].Kind)
	}
	status, head, refusal := r.request(http.MethodPost, adminURL+"/v1/tenants/"+a.ID+"/pseudonymization/values/export",
		fixture.ReadTrim(auditorKey), nil, "{}")
	if status != http.StatusForbidden {
		t.Errorf("an export of the values without the permission answers %d", status)
	}
	c.Collect(personal.OutVaultExport, "a refusal of exportVaultValues", answer(head, refusal))
	errorAnswers.Write(answer(head, refusal))
	c.Control(personal.OutVaultExport, a.ID)
	c.Leak(personal.OutVaultExport, sent)

	// 11, error answers.
	c.Collect(personal.OutErrors, "error answers", errorAnswers.Bytes())
	c.Control(personal.OutErrors, errorID)
	wrong := leaked("errors").Value(personal.Name)
	c.WriteLeak(personal.OutErrors, wrong, jsonLine(wrong))

	// 17, the health listeners, and /metrics with them.
	var scrapes bytes.Buffer
	for _, p := range []*instance.Process{adm, wk, gw} {
		for _, path := range []string{"/healthz", "/readyz"} {
			_, head, got := r.request(http.MethodGet, "http://"+p.Health+path, "", nil, "")
			c.Collect(personal.OutHealth, path, answer(head, got))
		}
		status, head, got := r.request(http.MethodGet, "http://"+p.Health+"/metrics", scrapeToken, nil, "")
		if status != http.StatusOK {
			t.Fatalf("/metrics: %d", status)
		}
		scrapes.Write(answer(head, got))
	}
	c.Control(personal.OutHealth, `"status":"ready"`)
	health := leaked("health").Value(personal.Name)
	c.WriteLeak(personal.OutHealth, health, jsonLine(health))

	// 12, every column of every table.
	columns, held := everyColumn(t, super, planted.Scopes, planted.People)
	c.Collect(personal.OutColumns, "the columns of the database", columns)
	c.Control(personal.OutColumns, updateID)
	c.Leak(personal.OutColumns, sent)
	// The names of the scopes and the identifiers of the people are in their two columns and nowhere else.
	if want := []string{"pseudonymization_scope.name"}; !slices.Equal(held.scopes, want) {
		t.Errorf("the names of the scopes are in %v, want %v", held.scopes, want)
	}
	if want := []string{"pseudonymization_person.external_id"}; !slices.Equal(held.people, want) {
		t.Errorf("the identifiers of the people are in %v, want %v", held.people, want)
	}

	// 14, the statement log and pg_stat_statements.
	if _, err := super.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_stat_statements`); err != nil {
		t.Fatal(err)
	}
	var statements bytes.Buffer
	rows, err := super.Query(ctx, `SELECT query FROM pg_stat_statements`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var q string
		if err := rows.Scan(&q); err != nil {
			t.Fatal(err)
		}
		statements.WriteString(q + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statements.String(), "pseudonymization_entry") {
		t.Error("pg_stat_statements holds no statement of the module")
	}
	c.Collect(personal.OutStatements, "pg_stat_statements", statements.Bytes())
	c.Collect(personal.OutStatements, "the statement log", statementLog())
	c.Control(personal.OutStatements, "pseudonymization_entry")
	c.Leak(personal.OutStatements, sent)

	// The processes stop, and send what they still hold.
	for _, p := range []*instance.Process{gw, wk, adm} {
		if code := w.Stop(p); code != 0 {
			t.Errorf("a process exited %d", code)
		}
	}

	// 1, standard output and error of the processes. The commands are scanned by the canaries as they run.
	for i, p := range []*instance.Process{adm, wk, gw} {
		c.Collect(personal.OutLogs, []string{"admin", "worker", "gateway"}[i]+" stdout", []byte(p.Stdout.String()))
		c.Collect(personal.OutLogs, []string{"admin", "worker", "gateway"}[i]+" stderr", []byte(p.Stderr.String()))
	}
	c.Collect(personal.OutLogs, "standard error of the commands of pseudonymization", commandErrors.Bytes())
	if !strings.Contains(adm.Stdout.String(), `"level":"DEBUG"`) && !strings.Contains(gw.Stdout.String(), `"level":"DEBUG"`) {
		t.Error("no line of level debug: the canary reads too little")
	}
	c.Control(personal.OutLogs, updateID)
	c.Control(personal.OutLogs, callID)
	logged := leaked("logs").Value(personal.Name)
	c.WriteLeak(personal.OutLogs, logged, jsonLine(logged))

	// 2, telemetry.
	if len(collector.Spans()) == 0 {
		t.Error("the collector received no span")
	}
	for _, req := range collector.Requests() {
		c.Collect(personal.OutTelemetry, "OTLP "+req.Path, answer(req.Header, req.Body))
	}
	c.Collect(personal.OutTelemetry, "/metrics", scrapes.Bytes())
	// T-2071 for what a call sends: the operator's collector gets none of the text a tenant exports.
	for _, req := range collector.Requests() {
		if bytes.Contains(req.Body, []byte("gen_ai.input.messages")) {
			t.Error("the operator's telemetry holds the export of the text")
		}
	}
	c.Control(personal.OutTelemetry, "pandokos.pseudonymization.requests")
	c.Control(personal.OutTelemetry, "pandokos_pseudonymization_requests")
	spanned := leaked("telemetry").Value(personal.Name)
	value := &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: spanned.Text}}
	leak := &tracepb.Span{Name: "leak", Attributes: []*commonpb.KeyValue{{Key: "value", Value: value}}}
	span, err := proto.Marshal(&collectorpb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{leak}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c.WriteLeak(personal.OutTelemetry, spanned, span)

	// 18, what the key service receives.
	var received bytes.Buffer
	for _, req := range keys.Requests() {
		fmt.Fprintf(&received, "%s %s\n", req.Method, req.Path)
		received.Write(answer(req.Header, req.Body))
	}
	c.Collect(personal.OutKeyService, "the requests of the key service", received.Bytes())
	c.Control(personal.OutKeyService, "/"+kek.Mount+"/decrypt/"+kek.Key)
	wrapped := leaked("key").Value(personal.Name)
	c.WriteLeak(personal.OutKeyService, wrapped, []byte(`{"plaintext":"`+base64.StdEncoding.EncodeToString([]byte(wrapped.Text))+`"}`))

	// 10, what the provider received from the protected accounts. The leak is a value inside the definition of a tool,
	// which leaves in clear as its row says.
	for _, req := range sent9.Provider {
		c.Collect(personal.OutProvider, "a request to the provider", req)
	}
	c.Control(personal.OutProvider, sent9.Token)
	c.Leak(personal.OutProvider, sent9.Tool)

	size, source, largest := c.Largest()
	start := time.Now()
	personal.Search(largest, c.Planted())
	t.Logf("the search of the largest output (%s, %d kB) takes %s", source, size/1024, time.Since(start))

	if n := len(exported.collector.Spans()); n != len(sent9.Provider) {
		t.Errorf("%d spans at the destination for %d calls of protected accounts", n, len(sent9.Provider))
	}

	for _, problem := range c.Verify(personal.OutLogs, personal.OutTelemetry, personal.OutUsage, personal.OutAudit, personal.OutEvents,
		personal.OutCounters, personal.OutTenantExport, personal.OutDeclarative, personal.OutErrors, personal.OutColumns,
		personal.OutStatements, personal.OutHealth, personal.OutKeyService, personal.OutVaultExport, personal.OutProvider,
		personal.OutTextExport) {
		t.Error(problem)
	}
}

type heldIn struct{ scopes, people []string }

// everyColumn reads every column of every table of the product as PostgreSQL writes it (bytes in hexadecimal, which
// the search decodes), and says which columns hold a name of a scope or an identifier of a person.
func everyColumn(t *testing.T, conn *pgx.Conn, scopes, people []string) ([]byte, heldIn) {
	t.Helper()
	ctx := context.Background()
	list := func(q string) []string {
		rows, err := conn.Query(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	var all bytes.Buffer
	var held heldIn
	note := func(to *[]string, names []string, column string, value []byte) {
		for _, n := range names {
			if bytes.Contains(value, []byte(n)) && !slices.Contains(*to, column) {
				*to = append(*to, column)
			}
		}
	}
	for _, table := range list(`SELECT tablename::text FROM pg_catalog.pg_tables WHERE schemaname = 'pandokos' ORDER BY 1`) {
		rows, err := conn.Query(ctx, "SELECT * FROM "+pgx.Identifier{"pandokos", table}.Sanitize(), pgx.QueryExecModeSimpleProtocol)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			for i, v := range rows.RawValues() {
				column := table + "." + rows.FieldDescriptions()[i].Name
				fmt.Fprintf(&all, "%s %s\n", column, v)
				note(&held.scopes, scopes, column, v)
				note(&held.people, people, column, v)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	return all.Bytes(), held
}

// plantGateway makes what the gateway part needs: the endpoint and the model of anthropic, a second model to exempt
// and a credential, then runs it.
func plantGateway(r *canaryRun, c *personal.Canary, in personal.Installation, g *Tenant, gatewayURL string) personal.Sent {
	t, w := r.t, r.w
	t.Helper()
	w.CLI(w.Inst.PlatformKey, "endpoint", "update", "--base-url", w.Provider.URL(), "--private", "anthropic", "default")
	for _, model := range []string{"anthropic/" + fakeprovider.ModelBasic, "openai/" + fakeprovider.ModelCache} {
		w.CLI(w.Inst.PlatformKey, "model", "create", "--availability", "all", model)
	}
	w.CLI(g.Admin, "credential", "create", "--tenant", g.ID, "--provider", "anthropic",
		"--secret-file", testutil.WriteSecret(t, "anthropic-credential", g.Credential), "anthropic")
	tenant := personal.Tenant{Name: g.Name, ID: g.ID, Key: fixture.ReadTrim(g.Admin), KeyFile: g.Admin}
	return personal.PlantGateway(t, in, personal.Gateway{
		Address: gatewayURL, OpenAI: fakeprovider.ModelBasic, Anthropic: fakeprovider.ModelBasic, Exempt: fakeprovider.ModelCache,
		Account: func(name string) (string, string) {
			id := fixture.IDOf(t, string(r.cli(g.Admin, "service-account", "create", "--tenant", g.ID, "--role", "inference", name)))
			file := filepath.Join(t.TempDir(), name+".key")
			r.cli(g.Admin, "key", "create", "--tenant", g.ID, "--service-account", id, "--key-out", file)
			key := fixture.ReadTrim(file)
			w.Inst.Canaries.Add(key)
			return id, key
		},
		Allow: c.Restrict,
		Received: func() []personal.Received {
			var out []personal.Received
			for _, req := range w.Provider.Requests() {
				if req.Method == http.MethodPost {
					out = append(out, personal.Received{Path: req.Path, Header: req.Header, Body: req.Body})
				}
			}
			return out
		},
	}, tenant)
}

// textExportOf is the collector of one tenant and the header that was sealed for it.
type textExportOf struct {
	collector *otlptest.Collector
	tenant    *Tenant
	header    string
}

// exportTheText turns the export of the text on for the tenant, to a collector of its own with a sealed header.
func exportTheText(r *canaryRun, adminURL string, g *Tenant) textExportOf {
	t := r.t
	t.Helper()
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	out := textExportOf{collector: otlptest.New(t), tenant: g, header: "sealed-" + hex.EncodeToString(secret)}
	r.w.Inst.Canaries.Add(out.header)
	endpoint := "http://localhost:" + out.collector.URL().Port()
	body, _ := json.Marshal(map[string]any{"export_enabled": true, "export_endpoint": endpoint,
		"export_headers": map[string]string{"Authorization": out.header}})
	status, _, _ := r.request(http.MethodPatch, adminURL+"/v1/tenants/"+g.ID+"/pseudonymization/settings",
		fixture.ReadTrim(g.Admin), nil, string(body))
	if status != http.StatusOK {
		t.Fatalf("turning the export of the text on: %d", status)
	}
	return out
}

// judge collects the export of the text for output 9 and asserts what is in it and what is not, then that the
// sealed header is in no export of the tenant.
func (x textExportOf) judge(r *canaryRun, sent personal.Sent) {
	t, c := r.t, r.c
	t.Helper()
	var spans bytes.Buffer
	for _, req := range x.collector.Requests() {
		if req.Header.Get("Authorization") != x.header {
			t.Error("a request without the sealed header")
		}
		spans.Write(req.Body)
		spans.WriteByte('\n')
	}
	c.Collect(personal.OutTextExport, "the requests of the tenant's collector", spans.Bytes())
	token := regexp.MustCompile(`<[A-Z]+_[0-9]+>`).Find(spans.Bytes())
	if token == nil {
		t.Fatal("no token in the export of the text")
	}
	c.Control(personal.OutTextExport, string(token))
	if len(sent.Unmarked) == 0 {
		t.Fatal("no value was left outside a marker")
	}
	c.Leak(personal.OutTextExport, sent.Unmarked[0])
	// P-5: what was not marked leaves in clear to the collector too.
	for i, v := range sent.Unmarked {
		if len(personal.Search(spans.Bytes(), []personal.Value{v})) == 0 {
			t.Errorf("unmarked value %d (%s) is not in the export of the text", i, v.Kind)
		}
	}
	// No value of the residual is in a span: the export holds the texts, and none of the places of the residual is one.
	for i := range personal.Residual {
		id := personal.Residual[i].ID
		if len(sent.Residual[id]) == 0 {
			t.Errorf("%s: no value was sent", id)
		}
		if n := len(personal.Search(spans.Bytes(), sent.Residual[id])); n != 0 {
			t.Errorf("%s: %d values are in the export of the text", id, n)
		}
	}
	for _, marker := range []string{"<<pandokos:", "Qm4x"} {
		if bytes.Contains(spans.Bytes(), []byte(marker)) {
			t.Errorf("the export of the text holds %q", marker)
		}
	}

	// The sealed header is in no file of an export of the tenant, with the vault or without.
	header := []personal.Value{{Kind: personal.Labeled, Text: x.header}}
	for _, with := range [][]string{nil, {"--with", "vault"}} {
		dir := filepath.Join(t.TempDir(), "export-of-the-exporting-tenant")
		bin := instance.Binary{Path: r.w.Inst.Bin.Path}
		code, _, _ := bin.Run(t, []string{"PANDOKOS_CLI_SERVER=" + r.adminURL, "PANDOKOS_CLI_KEY_FILE=" + x.tenant.Admin},
			append([]string{"tenant-export", "--tenant", x.tenant.ID, "--out", dir}, with...)...)
		if code != 0 {
			t.Fatalf("tenant-export of the tenant that exports its text: exit %d", code)
		}
		endpoints := 0
		if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if len(personal.Search(b, header)) != 0 {
				t.Errorf("%s of the tenant export (%v) holds the sealed header", d.Name(), with)
			}
			endpoints += bytes.Count(b, []byte("localhost:"+x.collector.URL().Port()))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		// The control: the setting of the export is in the export with the vault, address and all.
		if with != nil && endpoints == 0 {
			t.Error("the tenant export with the vault does not hold the settings of the export of the text")
		}
	}
}

func allFound(data []byte, values []personal.Value) bool {
	found := map[int]bool{}
	for _, h := range personal.Search(data, values) {
		found[h.Value] = true
	}
	return len(found) == len(values)
}
