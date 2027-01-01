//go:build drill

package drill

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/vaultseed"
)

// This file is what the module pseudonymization holds in the worlds of the drill: every tenant has the vault of
// test/vaultseed (scopes, one of them retired and one erased, policies with terms, a bound account and an exempt
// one), a default policy, and a scope of its own with a declared person whose values are those of test/personal. All
// of it is written before the first backup.

const drillPolicy = "drill-default"

var reNameToken = regexp.MustCompile(`<NAME_([0-9]+)>`)

// drillVault is the vault of one tenant of a world.
type drillVault struct {
	*vaultseed.Vault
	// scope and person are the name of the scope of the drill and the identifier of its person. The product keeps both
	// in clear: they have the shape of personal values, and are not among the planted ones.
	scope, person string
	// policy is the document of the default policy, which its owner keeps outside the product.
	policy map[string]any
	// values are the planted values of the scope of the drill.
	values []personal.Value
	// text is a text of the person and of the other values, as given and as protected.
	text vaultseed.Text
	// number is the last number that a name of the scope was given.
	number int
}

// planted are the personal values of the tenant that no backup may hold in clear.
func (d *drillVault) planted() []personal.Value {
	return append(append([]personal.Value(nil), d.Values...), d.values...)
}

func (w *World) addVault(name string) {
	t := w.T
	t.Helper()
	tn := w.Tenants[name]
	run := func(keyFile string, args ...string) string { return w.mustCLI(keyFile, args...) }
	d := &drillVault{Vault: vaultseed.Build(t, run, w.recognizer, tn.ID, tn.AdminKeyFile)}
	set, names := personal.For(tn.ID, "drill"), personal.For(tn.ID, "names")
	d.scope, d.person = names.Value(personal.Match).Text, names.Value(personal.Labeled).Text
	of := func(k personal.Kind) string { return set.Value(k).Text }
	w.recognizer.Know(of(personal.Unknown))

	d.policy = map[string]any{
		"name": drillPolicy, "default": true,
		// The recognizer of the drill is asked for the people alone: the name that it is told, and the new names. The
		// other values are the scope's, or those of the policy.
		"kinds": []string{"person"},
		// The calls of the drill name no scope.
		"scope_required": false,
		"patterns":       []map[string]any{{"label": "PRACTICE", "expression": set.Literal + "-[0-9]{6}"}},
		"terms":          []map[string]any{{"label": "PROJECT", "values": []string{of(personal.Term)}}},
		"allow":          []string{of(personal.Allowed)},
	}
	w.mustCLI(tn.AdminKeyFile, "pseudonymization", "policy", "apply", "--tenant", tn.ID, "--file", w.requestFile(d.policy))
	var others []map[string]any
	for _, k := range []personal.Kind{personal.Address, personal.Labeled, personal.TaxCode, personal.IBAN, personal.Card, personal.VAT} {
		others = append(others, map[string]any{"label": "TICKET", "value": of(k)})
	}
	d.Call(nil, map[string]any{"scope": d.scope, "people": []map[string]any{{"id": d.person,
		"names": []map[string]any{{"text": of(personal.Name)}}, "phones": []string{of(personal.Phone)},
		"emails": []string{of(personal.Email)}, "others": others}}}, "register")

	d.values = set.Values()
	var hidden []personal.Value
	parts := []string{"scrive"}
	for _, v := range d.values {
		if v.Kind == personal.Allowed {
			continue // the policy leaves it in clear
		}
		hidden = append(hidden, v)
		parts = append(parts, v.Text)
	}
	plain := strings.Join(parts, " ; ")
	protected, _ := d.Protect(d.scope, plain)
	for _, h := range personal.Search([]byte(protected), hidden) {
		t.Fatalf("the value of kind %s stays in the protected text", hidden[h.Value].Kind)
	}
	d.text = vaultseed.Text{Scope: d.scope, Plain: plain, Protected: protected}
	d.number = w.nextName(d.Vault, d.scope)
	w.vaults[name] = d
}

// nextName protects a name that the scope does not have and returns the number of its token.
func (w *World) nextName(v *vaultseed.Vault, scope string) int {
	w.T.Helper()
	word := vaultseed.Word("Zz")
	w.recognizer.Know(word)
	protected, _ := v.Protect(scope, "nota su "+word)
	m := reNameToken.FindStringSubmatch(protected)
	if m == nil {
		w.T.Fatal("a new name has no token of a name")
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		w.T.Fatal(err)
	}
	return n
}

// vaultOf is the vault of the tenant as the restored installation serves it.
func (r *Restored) vaultOf(t *testing.T, tenant string) *vaultseed.Vault {
	t.Helper()
	return r.W.vaults[tenant].On(t, func(keyFile string, args ...string) string {
		return r.W.mustCLIOn(r.mustProc(), keyFile, args...)
	})
}

// assertPersonal holds, for each tenant that should work: the tokens issued before the backup restore to their
// values, the policy of the tenant applies to a new call, its accounts have their policy, and a new name takes the
// next number.
func assertPersonal(t *testing.T, r *Restored, working ...string) {
	t.Helper()
	w := r.W
	for _, name := range working {
		d, v := w.vaults[name], r.vaultOf(t, name)
		for i, x := range append(append([]vaultseed.Text(nil), d.Texts...), d.text) {
			if got := v.Restore(x.Scope, x.Protected); got != x.Plain {
				t.Errorf("tenant %s: the tokens of text %d, issued before the backup, do not restore to their values", name, i)
			}
		}
		term := personal.For(w.Tenants[name].ID, "drill").Value(personal.Term)
		protected, out := v.Protect("after-restore", "il "+term.Text+" parte")
		if out.Policy != drillPolicy || len(personal.Search([]byte(protected), []personal.Value{term})) > 0 {
			t.Errorf("tenant %s: the policy does not apply: the call is under %q", name, out.Policy)
		}
		if got := v.Policies("account", "get", v.Bound); !strings.Contains(got, `"`+v.Policy+`"`) {
			t.Errorf("tenant %s: the bound account has lost its policy", name)
		}
		if got := w.nextName(v, d.scope); got != d.number+1 {
			t.Errorf("tenant %s: a new name takes the number %d, want %d", name, got, d.number+1)
		}
	}
}

// logStatements makes a server log every statement with its parameters at full length, and count the statements,
// those inside functions too.
func (w *World) logStatements(service string) {
	w.T.Helper()
	w.sql(service, "postgres", `ALTER SYSTEM SET log_statement = 'all';
ALTER SYSTEM SET log_parameter_max_length = -1;
ALTER SYSTEM SET log_parameter_max_length_on_error = -1;
ALTER SYSTEM SET pg_stat_statements.track = 'all';
SELECT pg_reload_conf();
CREATE EXTENSION pg_stat_statements;
SELECT pg_stat_statements_reset();`)
}

// columns reads every column of every table of the schema of a restored database, as text and, for bytes, in
// hexadecimal, keyed by table.column.
func (w *World) columns(service string) map[string]string {
	w.T.Helper()
	script := w.sql(service, w.db, `SELECT format(E'\\echo ==%s.%s\nSELECT %s FROM pandokos.%I;', table_name, column_name,
		CASE WHEN data_type = 'bytea' THEN format('encode(%I, ''hex'')', column_name) ELSE format('%I::text', column_name) END, table_name)
		FROM information_schema.columns WHERE table_schema = 'pandokos' ORDER BY table_name, ordinal_position`)
	out := map[string]string{}
	for _, section := range strings.Split("\n"+w.sql(service, w.db, script), "\n==")[1:] {
		column, values, _ := strings.Cut(section, "\n")
		out[column] = values
	}
	if len(out) != strings.Count(script, `\echo ==`) || len(out) == 0 {
		w.T.Fatalf("%d columns were read, the schema has %d", len(out), strings.Count(script, `\echo ==`))
	}
	return out
}

// requestFile writes a request body to a file of the case.
func (w *World) requestFile(body any) string {
	w.T.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		w.T.Fatal(err)
	}
	path := filepath.Join(w.dir, "work", fmt.Sprintf("request-%d.json", callSeq.Add(1)))
	if err := os.WriteFile(path, b, 0o600); err != nil {
		w.T.Fatal(err)
	}
	return path
}

// WritePolicyAgain writes the default policy of the tenant again from the document its owner kept, as after the loss of
// the key that sealed its content.
func (r *Restored) WritePolicyAgain(tenant string) {
	r.W.T.Helper()
	w := r.W
	tn := w.Tenants[tenant]
	w.mustCLIOn(r.mustProc(), tn.AdminKeyFile, "pseudonymization", "policy", "apply", "--tenant", tn.ID, "--file", w.requestFile(w.vaults[tenant].policy))
}
