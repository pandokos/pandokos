package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaultseed"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// TestDeletionOfATenantWithAVault is T-2083: a tenant with a vault of every shape, two policies, a binding and an
// exempt account is deleted through its stages by the binary; no row of the module and no data key stays, a sealed
// value copied before does not open, the other tenant of the organization keeps its tokens, the record completes,
// and no output of the stages holds a planted value.
func TestDeletionOfATenantWithAVault(t *testing.T) {
	t.Parallel()
	rec := vaultseed.NewRecognizer(t)
	up := fakeprovider.New(t)
	p := startBinary(t, opts{level: "debug", gracePeriod: "0s", deletionInterval: "10s", up: up, env: []string{rec.Env()}})
	p.db.CompleteUpgrade(t)
	boot := p.bootstrap(t)
	doomedID, doomedAdmin := p.newTenant(t, boot, "doomed")
	org, orgKey := orgOf(t, doomedID)
	otherAdmin := filepath.Join(t.TempDir(), "other.key")
	out := p.mustCLI(t, orgKey, "tenant", "create", "--organization", org, "--admin-key-out", otherAdmin, "bystander")
	found := reID.FindStringSubmatch(out)
	if found == nil {
		t.Fatal("no tenant ID")
	}
	run := func(keyFile string, args ...string) string { return p.mustCLI(t, keyFile, args...) }
	doomed := vaultseed.Build(t, run, rec, doomedID, doomedAdmin)
	kept := vaultseed.Build(t, run, rec, found[1], otherAdmin)
	p.db.SeedExemptDay(t, kept.TenantID, kept.Exempt)
	// What calls of the gateway leave: the tenant that is deleted gets its row of a day of exempt traffic from a call.
	p.prepareTenant(t, doomedAdmin)
	call := func(account, scope, content, protection string) {
		t.Helper()
		keyFile := filepath.Join(t.TempDir(), "account.key")
		run(doomedAdmin, "key", "create", "--tenant", doomed.TenantID, "--service-account", account, "--key-out", keyFile)
		body, err := json.Marshal(map[string]any{"model": fakeprovider.ModelBasic,
			"messages": []any{map[string]any{"role": "user", "content": content}}})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, p.scheme+"://"+p.addr+"/openai/v1/chat/completions", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		key, err := os.ReadFile(keyFile)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
		req.Header.Set("Content-Type", "application/json")
		if scope != "" {
			req.Header.Set("X-Pandokos-Scope", scope)
		}
		resp, err := p.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Pandokos-Protection") != protection {
			t.Fatalf("the call that wants %q: status %d, protection %q", protection, resp.StatusCode, resp.Header.Get("X-Pandokos-Protection"))
		}
	}
	call(doomed.Bound, doomed.Live, doomed.Texts[0].Plain, "protected")
	if sent := up.Requests(); len(personal.Search(sent[len(sent)-1].Body, doomed.Values)) > 0 {
		t.Error("the protected call reached the provider with a value")
	}
	// Only a model that a policy exempts leaves a row for the day; an exempt account leaves none.
	policy := testutil.WriteSecret(t, "exempting-policy", `{"name":"exempting","kinds":[],"exempt_models":["openai/`+fakeprovider.ModelBasic+`"]}`)
	run(doomedAdmin, "pseudonymization", "policy", "apply", "--tenant", doomed.TenantID, "--file", policy)
	made := run(doomedAdmin, "service-account", "create", "--tenant", doomed.TenantID, "--role", "inference", "-o", "json", "exempting")
	var lenient struct{ ID string }
	if err := json.Unmarshal([]byte(made), &lenient); err != nil || lenient.ID == "" {
		t.Fatalf("no service account: %v", err)
	}
	p.track(lenient.ID)
	run(doomedAdmin, "pseudonymization", "account", "bind", "--tenant", doomed.TenantID, "--policy", "exempting", lenient.ID)
	call(lenient.ID, "", "a call for an exempt model", "exempt-model")

	vaultseed.SetOrganizationExport(t, run, orgKey, org)
	tables := vaultseed.TenantTables(t)
	rows := func(table, tenantID string) int {
		return p.db.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, tenantID)
	}
	keptRows := map[string]int{}
	for _, table := range tables {
		if rows(table, doomed.TenantID) == 0 {
			t.Fatalf("no row of %s before the deletion", table)
		}
		keptRows[table] = rows(table, kept.TenantID)
	}

	// The setting of the export of the text: the tenant that is deleted sends it on, with a sealed header.
	if n := p.db.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_settings
		WHERE tenant_id = $1::uuid AND export_enabled AND export_endpoint IS NOT NULL AND export_headers IS NOT NULL`, doomed.TenantID); n != 1 {
		t.Fatalf("%d settings of the export with a sealed header before the deletion", n)
	}

	// Copies of a sealed value, of a sealed content and of the sealed header, as somebody who read the database would hold them. They
	// open now, and must not once the tenant's data key is gone.
	type sealedCopy struct {
		record  string
		version int
		sealed  []byte
		domain  vault.Domain
		holds   []personal.Value
	}
	var copies []sealedCopy
	for _, table := range []string{"pseudonymization_entry", "pseudonymization_policy"} {
		c := sealedCopy{domain: vaultseed.Domain(t), holds: doomed.Values}
		if err := p.db.Super(t).QueryRow(t.Context(), `SELECT id::text, key_version, sealed FROM pandokos.`+table+`
			WHERE tenant_id = $1::uuid AND sealed IS NOT NULL ORDER BY id LIMIT 1`, doomed.TenantID).Scan(&c.record, &c.version, &c.sealed); err != nil {
			t.Fatal(err)
		}
		copies = append(copies, c)
	}
	headers, err := vault.NewDomain("pseudonymization", "export-headers")
	if err != nil {
		t.Fatal(err)
	}
	header := []personal.Value{{Kind: personal.Labeled, Text: doomed.Header}}
	sealedHeader := sealedCopy{record: doomed.TenantID, domain: headers, holds: header}
	if err := p.db.Super(t).QueryRow(t.Context(), `SELECT export_headers_key_version, export_headers
		FROM pandokos.pseudonymization_settings WHERE tenant_id = $1::uuid`, doomed.TenantID).Scan(&sealedHeader.version, &sealedHeader.sealed); err != nil {
		t.Fatal(err)
	}
	copies = append(copies, sealedHeader)
	tid, err := tenant.ParseID(doomed.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	// A keyring and an unsealer of their own each time: nothing is kept in memory from the time before.
	unseal := func(c sealedCopy) (string, error) {
		db := p.db.Open(t, store.RoleGateway)
		keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, p.db), DB: db})
		if err != nil {
			t.Fatal(err)
		}
		u, err := vault.NewUnsealer(vault.UnsealerOptions{DB: db, Keyring: keys, Logger: slog.New(slog.DiscardHandler),
			DataKeyTTL: time.Minute, Domain: c.domain})
		if err != nil {
			t.Fatal(err)
		}
		v, err := u.Unseal(context.Background(), tid, c.record, int32(c.version), c.sealed) //nolint:gosec // a version is small
		if err != nil {
			return "", err
		}
		return v.Reveal(), nil
	}
	for i, c := range copies {
		if plain, err := unseal(c); err != nil || len(personal.Search([]byte(plain), c.holds)) == 0 {
			t.Fatalf("copy %d before the deletion does not open to what it holds: %v", i, err)
		}
	}

	var stages strings.Builder
	name := cliJSON(t, p, boot, "tenant", "get", doomed.TenantID)["name"].(string)
	stages.WriteString(p.mustCLI(t, boot, "tenant", "delete", doomed.TenantID, "--reason", "end of contract", "--confirm-name", name))
	waitDeleted(t, p.db, tid)

	for _, table := range append(slices.Clone(tables), "tenant_data_key") {
		if n := rows(table, doomed.TenantID); n != 0 {
			t.Errorf("%d rows of %s stay after the deletion", n, table)
		}
	}
	for i, c := range copies {
		if _, err := unseal(c); err == nil {
			t.Errorf("copy %d still opens after the deletion", i)
		}
	}

	// The other tenant of the organization has its rows, its tokens and its values.
	for _, table := range tables {
		if n := rows(table, kept.TenantID); n != keptRows[table] {
			t.Errorf("%d rows of %s of the other tenant, want %d", n, table, keptRows[table])
		}
	}
	for i, x := range kept.Texts {
		if got := kept.Restore(x.Scope, x.Protected); got != x.Plain {
			t.Errorf("text %d of the other tenant does not restore", i)
		}
		if x.Scope != kept.Live {
			continue // a retired scope takes no protect
		}
		if got, _ := kept.Protect(x.Scope, x.Plain); got != x.Protected {
			t.Errorf("text %d of the other tenant has other tokens: %s, were %s", i, got, x.Protected)
		}
	}

	// The destination that the organization gives its tenants is not the deleted tenant's.
	if n := p.db.Count(t, `SELECT count(*)::int FROM pandokos.`+vaultseed.OrganizationTable); n != 1 {
		t.Errorf("%d destinations of organizations after the deletion of a tenant, want 1", n)
	}

	d := cliJSON(t, p, boot, "tenant", "deletion", "get", doomed.TenantID)
	if d["state"] != "completed" || d["step"] != "done" {
		t.Errorf("tenant deletion get: %v", d)
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	stages.Write(b)
	verified := p.mustCLI(t, boot, "tenant", "deletion", "verify", doomed.TenantID)
	if !regexp.MustCompile(`verified: record at seq \d+`).MatchString(verified) {
		t.Errorf("tenant deletion verify: %s", verified)
	}
	stages.WriteString(verified)
	if code := p.stop(t); code != 0 {
		t.Fatalf("exit code %d", code)
	}

	records := p.db.Count(t, `SELECT count(*)::int FROM pandokos.audit_event`)
	var audit string
	if err := p.db.Super(t).QueryRow(t.Context(), `SELECT coalesce(string_agg(to_jsonb(a)::text, E'\n'), '') FROM pandokos.audit_event a`).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if records == 0 || !strings.Contains(p.stdout.String(), `"level":"DEBUG"`) {
		t.Fatal("the search is of nothing: no audit record, or no debug line")
	}
	for where, text := range map[string]string{"the log": p.stdout.String(), "the standard error": p.stderr.String(),
		"the outputs of the stages": stages.String(), "the audit records": audit} {
		if len(personal.Search([]byte(text), append(slices.Clone(doomed.Values), kept.Values...))) > 0 {
			t.Errorf("a planted value is in %s", where)
		}
		if len(personal.Search([]byte(text), header)) > 0 {
			t.Errorf("the sealed header is in %s", where)
		}
	}
}
