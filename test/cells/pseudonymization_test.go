package cells

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/topology"
	"github.com/pandokos/pandokos/test/vaultseed"
)

// TestOrganizationMoveWithVaults is T-2084: two tenants of an organization, each with a vault of every shape,
// policies and bindings, move between cells. At the destination, with no write to the vault or to a policy, the
// tokens of the source restore, a known value has its old token, a new one takes the next number and the accounts
// have their policies; a changed bundle is refused; the source holds nothing.
func TestOrganizationMoveWithVaults(t *testing.T) {
	rec := vaultseed.NewRecognizer(t)
	p := NewPair(t, rec.Env())
	p.Pool.DB.CompleteUpgrade(t)
	alpha := p.Pool.AddTenant("alpha")
	beta := p.Pool.AddTenantIn(alpha, "beta")
	orgID := organizationOf(t, p.Pool, alpha)
	tables := vaultseed.TenantTables(t)
	orgKey := filepath.Join(t.TempDir(), "organization.key")
	p.Pool.CLI(p.Pool.Inst.PlatformKey, "organization", "administrator", orgID, "--name", "exporter", "--key-out", orgKey)
	organizationHeader := vaultseed.SetOrganizationExport(t, p.Pool.CLI, orgKey, orgID)

	type source struct {
		vault         *vaultseed.Vault
		content       string
		bound, exempt string
		last          int // the last number of a name of the live scope
	}
	contentOf := func(w *topology.World, v *vaultseed.Vault) string {
		return w.CLI(v.Admin, "pseudonymization", "policy", "content", "--tenant", v.TenantID, v.Policy)
	}
	accountOf := func(w *topology.World, v *vaultseed.Vault, account string) string {
		return w.CLI(v.Admin, "pseudonymization", "account", "get", "--tenant", v.TenantID, "-o", "json", account)
	}
	var sources []source
	var values []personal.Value
	for _, tn := range []*topology.Tenant{alpha, beta} {
		v := vaultseed.Build(t, p.Pool.CLI, rec, tn.ID, tn.Admin)
		p.Pool.DB.SeedExemptDay(t, tn.ID, v.Exempt)
		s := source{vault: v, content: contentOf(p.Pool, v), bound: accountOf(p.Pool, v, v.Bound), exempt: accountOf(p.Pool, v, v.Exempt)}
		p.Pool.DB.QueryRow(t, `SELECT c.last FROM pandokos.pseudonymization_counter c
			JOIN pandokos.pseudonymization_scope s ON s.tenant_id = c.tenant_id AND s.id = c.scope_id
			WHERE c.tenant_id = $1::uuid AND s.name = $2 AND c.series = 'name'`, &s.last, tn.ID, v.Live)
		for _, table := range tables {
			if p.Pool.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, tn.ID) == 0 {
				t.Fatalf("no row of %s before the move", table)
			}
		}
		sources = append(sources, s)
		values = append(values, v.Values...)
	}
	// What the outputs of the move must not hold, and what they must: the identifier of a tenant, and a value of the
	// shape of a personal one, with its accent and its apostrophe, in the description of a service account, which is
	// free text that the bundle carries in clear.
	canary := personal.NewCanary()
	canary.Plant(values...)
	canary.Control(personal.OutMove, alpha.ID)
	leak := personal.For(alpha.ID, "leak").Value(personal.Address)
	p.Pool.CLI(alpha.Admin, "service-account", "update", "--tenant", alpha.ID, "--description", leak.Text, alpha.SA)
	canary.Leak(personal.OutMove, leak)
	sealed := p.Pool.DB.Count(t, `SELECT (SELECT count(*) FROM pandokos.pseudonymization_entry WHERE tenant_id IN ($1::uuid, $2::uuid))::int
		+ (SELECT count(*) FROM pandokos.pseudonymization_policy WHERE tenant_id IN ($1::uuid, $2::uuid) AND sealed IS NOT NULL)::int`, alpha.ID, beta.ID)

	suspendOrganization(p.Pool, alpha, alpha, beta)
	waitLedger()
	p.shareCatalogue(false)
	pin := topology.OrganizationPinEnv(orgID, "silo")
	m := newOrganizationMove(t, p.Pool, p.Silo, pin)
	m.export(orgID)

	// One changed byte in a sealed value of an entry, and one in a sealed content of a policy: rewrap opens them
	// and refuses. The manifest of the copy is made to agree, or the digest of the file would refuse it first.
	for table, want := range map[string]string{
		"pseudonymization_entry":  "a sealed value of pseudonymization of the bundle does not open",
		"pseudonymization_policy": "the content of a policy of pseudonymization of the bundle does not open",
	} {
		bundle, digest := changedBundle(t, m.bundle, alpha.ID, table)
		code, out, errs := m.run(p.Silo, nil, "rewrap", "--from-config", p.Pool.ConfigFile(), "--config", p.Silo.ConfigFile(),
			"--bundle", bundle, "--manifest-sha256", digest)
		if code == 0 || !strings.Contains(errs, want) {
			t.Errorf("rewrap of a changed %s: exit %d\n%s%s", table, code, out, errs)
		}
		canary.Collect(personal.OutMove, "the refusal of a changed "+table, []byte(out+errs))
	}

	opened := regexp.MustCompile(`(\d+) secrets opened`).FindStringSubmatch(m.rewrap())
	if opened == nil {
		t.Fatal("rewrap does not say what it opened")
	}
	if n, _ := strconv.Atoi(opened[1]); n < sealed {
		t.Errorf("rewrap opened %d secrets, want at least the %d of the module", n, sealed)
	}
	for name, content := range bundleFiles(t, m.bundle) {
		canary.Collect(personal.OutMove, fmt.Sprintf("the file %v of the bundle", name), content)
		for _, header := range []string{organizationHeader, sources[0].vault.Header, sources[1].vault.Header} {
			if bytes.Contains(content, []byte(header)) {
				t.Errorf("the file %v of the bundle holds a header in clear", name)
			}
		}
	}
	// A destination whose upgrade is not complete is refused, and takes nothing.
	if code, out, errs := m.importIn(); code == 0 || !strings.Contains(out+errs, "the upgrade is not complete") {
		t.Errorf("import into a cell whose upgrade is not complete: exit %d\n%s%s", code, out, errs)
	}
	p.Silo.DB.CompleteUpgrade(t)
	if code, out, errs := m.importIn(); code != 0 {
		t.Fatalf("import: exit %d\n%s%s", code, out, errs)
	}
	m.release(alpha.Organization)
	for _, output := range m.outputs {
		canary.Collect(personal.OutMove, "an output of a command of the move", output)
	}
	for _, problem := range canary.Verify(personal.OutMove) {
		t.Error(problem)
	}
	for _, table := range tables {
		if n := p.Pool.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id IN ($1::uuid, $2::uuid)`, alpha.ID, beta.ID); n != 0 {
			t.Errorf("the source holds %d rows of %s", n, table)
		}
	}

	p.StartSilo(organization.ID{}, append(append(slices.Clone(jobEnv), pin...), rec.Env())...)
	resumeOrganization(p.Silo, alpha, alpha, beta)
	// The provider of the destination answers with what it is sent: a restored answer is the text of the caller.
	var sent [][]byte
	var mu sync.Mutex
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct{ Messages []struct{ Content string } }
		if json.Unmarshal(body, &req) != nil || len(req.Messages) == 0 {
			_, _ = io.WriteString(w, `{"object":"list","data":[]}`)
			return
		}
		mu.Lock()
		sent = append(sent, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "chatcmpl-1", "object": "chat.completion", "created": 1, "model": "fake-basic",
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": req.Messages[0].Content}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
	}))
	t.Cleanup(echo.Close)
	p.Silo.CLI(p.Silo.Inst.PlatformKey, "endpoint", "update", "--base-url", echo.URL, "--private", "openai", "default")
	p.Silo.Tenants.ReenterCredential(alpha)
	p.Silo.Tenants.ReenterCredential(beta)
	// From here on the commands of each vault go to the destination.
	if n := p.Pool.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+vaultseed.OrganizationTable); n != 0 {
		t.Errorf("the source holds %d destinations of organizations", n)
	}
	if n := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+vaultseed.OrganizationTable+` WHERE headers_set`); n != 1 {
		t.Errorf("the destination has %d destinations of the organization, want 1", n)
	}
	for _, s := range sources {
		v := s.vault
		// The export is as it was: on, with the address and its headers.
		settings := p.Silo.CLI(v.Admin, "pseudonymization", "settings", "get", "--tenant", v.TenantID, "-o", "json")
		for _, want := range []string{`"export_enabled": true`, `"export_headers_set": true`, vaultseed.Destination} {
			if !strings.Contains(settings, want) {
				t.Errorf("the settings at the destination lack %s: %s", want, settings)
			}
		}
		moved := v.On(t, p.Silo.CLI)
		if got := contentOf(p.Silo, v); got != s.content {
			t.Error("the content of the policy is another at the destination")
		}
		if got := accountOf(p.Silo, v, v.Bound); got != s.bound || !strings.Contains(got, v.Policy) {
			t.Errorf("the bound account at the destination: %s", got)
		}
		var exempt struct {
			Applies struct{ Source string }
		}
		got := accountOf(p.Silo, v, v.Exempt)
		if err := json.Unmarshal([]byte(got), &exempt); err != nil || got != s.exempt || exempt.Applies.Source != "exempt" {
			t.Errorf("the exempt account at the destination: %s", got)
		}
		for i, x := range v.Texts {
			if moved.Restore(x.Scope, x.Protected) != x.Plain {
				t.Errorf("text %d of scope %s does not restore at the destination", i, x.Scope)
			}
			if x.Scope == v.Live {
				if again, _ := moved.Protect(x.Scope, x.Plain); again != x.Protected {
					t.Errorf("text %d has other tokens at the destination: %s, were %s", i, again, x.Protected)
				}
			}
		}
		// The bound account calls the gateway of the destination: its text is protected with the tokens of the source
		// and the answer is restored.
		keyFile := filepath.Join(t.TempDir(), "bound.key")
		p.Silo.CLI(v.Admin, "key", "create", "--tenant", v.TenantID, "--service-account", v.Bound, "--key-out", keyFile)
		for _, x := range v.Texts {
			if x.Scope != v.Live {
				continue
			}
			before := len(sent)
			got := gatewayCall(t, p.Silo, keyFile, x.Scope, x.Plain)
			mu.Lock()
			if len(sent) != before+1 || !strings.Contains(strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(sent[len(sent)-1])), x.Protected) ||
				len(personal.Search(sent[len(sent)-1], v.Values)) > 0 {
				t.Errorf("the call of the bound account of scope %s did not reach the provider protected", x.Scope)
			}
			mu.Unlock()
			if got != x.Plain {
				t.Errorf("the answer to the bound account of scope %s is not restored", x.Scope)
			}
			break
		}
		if again, _ := moved.Protect(v.Alias.Scope, v.Alias.Plain); again != v.Alias.Protected {
			t.Errorf("the similar word has another token at the destination: %s, was %s", again, v.Alias.Protected)
		}
		fresh := vaultseed.Word("Zw")
		rec.Know(fresh)
		protected, _ := moved.Protect(v.Live, fresh)
		number := regexp.MustCompile(`^<[^<>]*_(\d+)>$`).FindStringSubmatch(protected)
		if number == nil || number[1] != strconv.Itoa(s.last+1) {
			t.Errorf("a new value is %q at the destination, want the number %d", protected, s.last+1)
		}
	}
}

// gatewayCall makes one call of chat completions at a gateway of w and returns the text of the answer.
func gatewayCall(t *testing.T, w *topology.World, keyFile, scope, content string) string {
	t.Helper()
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"model": "fake-basic", "messages": []any{map[string]any{"role": "user", "content": content}}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+w.Gateways()[0].Inference+"/openai/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Pandokos-Scope", scope)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Choices []struct{ Message struct{ Content string } }
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil || len(out.Choices) == 0 {
		t.Fatalf("the call of the bound account: status %d", resp.StatusCode)
	}
	return out.Choices[0].Message.Content
}

// changedBundle is a copy of the bundle in which one hexadecimal digit of the first sealed value of the table of the
// tenant is another one, with a manifest that names the digest of the changed file; it returns the copy and the
// digest of its manifest.
func changedBundle(t *testing.T, bundle, tenantID, table string) (dir, manifestDigest string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "changed")
	if err := os.CopyFS(dir, os.DirFS(bundle)); err != nil {
		t.Fatal(err)
	}
	// The files of a bundle are the operator's alone.
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		mode := os.FileMode(0o600)
		if info.IsDir() {
			mode = 0o700
		}
		return os.Chmod(path, mode)
	})
	if err != nil {
		t.Fatal(err)
	}
	name := move.TenantTablePath(tenantID, table)
	path := filepath.Join(dir, filepath.FromSlash(name))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// A bytea of a copy in text form is \\x and its digits; a sealed value is the longest of a row.
	found := regexp.MustCompile(`\\\\x[0-9a-f]{80,}`).FindIndex(b)
	if found == nil {
		t.Fatalf("no sealed value in %s", table)
	}
	last := found[1] - 1
	changed := bytes.Clone(b)
	changed[last] = '0'
	if b[last] == '0' {
		changed[last] = '1'
	}
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest, _, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(changed)
	named := 0
	for _, tn := range manifest.Tenants {
		for i := range tn.Files {
			if tn.Files[i].File == name {
				tn.Files[i].SHA256 = hex.EncodeToString(sum[:])
				named++
			}
		}
	}
	if named != 1 {
		t.Fatalf("the manifest names %s %d times", name, named)
	}
	manifestDigest, err = move.WriteManifest(dir, manifest)
	if err != nil {
		t.Fatal(err)
	}
	return dir, manifestDigest
}
