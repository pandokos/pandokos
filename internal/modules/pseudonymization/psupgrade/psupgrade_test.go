package psupgrade_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psupgrade"
)

// words is a table of reserved words made for the tests.
func words(w string) (string, bool) {
	k, ok := map[string]string{"CODE": "id_code", "DATE": "date"}[w]
	return k, ok
}

var renamed = map[string]string{"name": "person", "iban": "bank_account"}

func catalogue(kinds ...string) *psupgrade.Catalogue {
	return &psupgrade.Catalogue{Contract: "2.0", Digest: "sha256:0", Kinds: kinds}
}

func input(recognizer bool, c *psupgrade.Catalogue, tenants ...psupgrade.Tenant) psupgrade.Input {
	return psupgrade.Input{Schema: 44, Recognizer: recognizer, Catalogue: c, Renamed: renamed, KindOfWord: words, Tenants: tenants}
}

func one(p ...psupgrade.Policy) psupgrade.Tenant {
	return psupgrade.Tenant{ID: "id-a", Name: "a", Policies: p}
}

// T-2808: each reason of an item, and its absence.
func TestItems(t *testing.T) {
	t.Parallel()
	all := catalogue("person", "bank_account", "email")
	held := one()
	held.Held = []psupgrade.Held{{Label: "DATE", Scopes: 2, Values: 5}, {Label: "PROJECT", Scopes: 1, Values: 1}}
	item := func(class, reason, policy string, kinds, w []string) psupgrade.Item {
		return psupgrade.Item{Class: class, Reason: reason, Tenant: "a", TenantID: "id-a", Policy: policy, Kinds: kinds, Words: w}
	}
	heldItem := item("refused", "label_held", "", []string{"date"}, []string{"DATE"})
	heldItem.Scopes, heldItem.Values = 2, 5
	for name, tc := range map[string]struct {
		in   psupgrade.Input
		want []psupgrade.Item
	}{
		"no recognizer, kinds listed": {input(false, nil, one(psupgrade.Policy{Name: "p", Kinds: []string{"email", "name"}})),
			[]psupgrade.Item{item("refused", "recognizer_not_configured", "p", []string{"email", "person"}, nil)}},
		"no recognizer, no kind":   {input(false, nil, one(psupgrade.Policy{Name: "p", Kinds: []string{}, OrdinaryWords: "always"})), nil},
		"old names are translated": {input(true, all, one(psupgrade.Policy{Name: "p", Kinds: []string{"iban", "name"}})), nil},
		"a kind not in the catalogue": {input(true, all, one(psupgrade.Policy{Name: "p", Kinds: []string{"email", "vat", "card"}})),
			[]psupgrade.Item{item("refused", "kind_unknown", "p", []string{"vat", "card"}, nil)}},
		"reserved words written": {input(true, all, one(psupgrade.Policy{Name: "p", Written: []string{"PROJECT", "DATE", "CODE", "DATE"}})),
			[]psupgrade.Item{item("refused", "label_reserved", "p", []string{"id_code"}, []string{"CODE"}),
				item("refused", "label_reserved", "p", []string{"date"}, []string{"DATE"})}},
		"a reserved word held": {input(true, all, held), []psupgrade.Item{heldItem}},
		"content not opened": {input(true, all, one(psupgrade.Policy{Name: "p", Unread: true})),
			[]psupgrade.Item{item("refused", "unread", "p", nil, nil)}},
		"always, with a recognizer": {input(true, all, one(psupgrade.Policy{Name: "p", OrdinaryWords: "always"}, psupgrade.Policy{Name: "q", OrdinaryWords: "second_sign"})),
			[]psupgrade.Item{item("less", "ordinary_words_always", "p", nil, nil)}},
	} {
		r, err := psupgrade.Check(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, want := encode(t, r.Items), encode(t, append([]psupgrade.Item{}, tc.want...)); got != want {
			t.Errorf("%s: items\n got %s\nwant %s", name, got, want)
		}
		code := 0
		if len(tc.want) > 0 {
			code = 3
		}
		if r.ExitCode() != code {
			t.Errorf("%s: exit %d, want %d", name, r.ExitCode(), code)
		}
	}
}

// T-2808: the check answers nothing rather than assume a schema or a catalogue (exit 1).
func TestNoAnswer(t *testing.T) {
	t.Parallel()
	in := input(false, nil)
	in.Schema = 43
	if _, err := psupgrade.Check(in); !errors.Is(err, psupgrade.ErrSchemaTooOld) {
		t.Errorf("schema 43: %v", err)
	}
	// A recognizer of contract version 1 gives no catalogue.
	if _, err := psupgrade.Check(input(true, nil)); !errors.Is(err, psupgrade.ErrNoCatalogue) {
		t.Errorf("no catalogue: %v", err)
	}
	if psupgrade.ExitFailed != 1 || psupgrade.ExitUsage != 2 {
		t.Error("the exit codes are stable")
	}
}

// directNote is the loss that the database cannot show: who calls protect naming no policy.
const directNote = "note: a call of protect that names no policy replaced names and addresses in v0.7 where a recognizer was " +
	"configured; this release replaces there only the values the scope knows\n"

// T-2808: the notes, and that after the upgrade those that no longer apply are left out.
func TestNotesAndText(t *testing.T) {
	t.Parallel()
	a := psupgrade.Tenant{ID: "id-a", Name: "a", Policies: []psupgrade.Policy{
		{Name: "z", Kinds: []string{"name"}, Labels: "en"}, {Name: "b", Kinds: []string{"email"}, Labels: "it", OrdinaryWords: "always"}}}
	b := psupgrade.Tenant{ID: "id-b", Name: "b", HasSettings: true, Held: []psupgrade.Held{{Label: "CODE", Scopes: 1, Values: 3}}}
	c := psupgrade.Tenant{ID: "id-c", Name: "c"}
	in := input(true, catalogue("person", "email"), c, b, a)
	r, err := psupgrade.Check(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := encode(t, r.Notes); got != `{"translated":1,"tenants_language":2,"tenants_labels":1,"direct_protect_known_only":true}` {
		t.Errorf("notes %s", got)
	}
	want := "less ordinary_words_always tenant=a tenant_id=id-a policy=b\n" +
		"refused label_held tenant=b tenant_id=id-b word=CODE kind=id_code scopes=1 values=3\n" +
		"note: schema version 44\n" +
		"note: recognizer: contract 2.0, digest sha256:0\n" +
		"note: policies whose kinds the upgrade renames: 1\n" +
		"note: tenants that the upgrade gives Italian and Italy: 2\n" +
		"note: tenants whose new tokens change from English to Italian labels: 1\n" +
		directNote +
		"refused: 1  less: 1\n"
	if got := r.Text(); got != want {
		t.Errorf("text\n%s\nwant\n%s", got, want)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(encode(t, r)), &doc); err != nil || doc["schema"] != float64(44) {
		t.Errorf("json: %v %v", err, doc)
	}

	in.Schema, in.Recognizer, in.Catalogue = 57, false, nil
	in.Tenants = []psupgrade.Tenant{one(psupgrade.Policy{Name: "p", Kinds: []string{"person"}})}
	if r, err = psupgrade.Check(in); err != nil {
		t.Fatal(err)
	}
	if got := encode(t, r.Notes); got != `{"direct_protect_known_only":true}` {
		t.Errorf("notes after the upgrade %s", got)
	}
	text := r.Text()
	if !strings.Contains(text, "note: recognizer: not configured\n") ||
		!strings.Contains(text, "note: the database is upgraded: what is protected less can no longer be told\n") {
		t.Errorf("text after the upgrade\n%s", text)
	}
	if !strings.Contains(text, directNote) || r.ExitCode() != 3 {
		t.Errorf("the note on protect is printed for every installation and is no item\n%s", text)
	}
	if clean, err := psupgrade.Check(input(false, nil)); err != nil || clean.ExitCode() != 0 || !strings.Contains(clean.Text(), directNote) {
		t.Errorf("an installation with nothing stored: %v %s", err, clean.Text())
	}
	if encode(t, r.Recognizer) != `{"state":"not_configured"}` {
		t.Errorf("recognizer %s", encode(t, r.Recognizer))
	}
}

// Items are sorted by tenant, then policy.
func TestOrder(t *testing.T) {
	t.Parallel()
	p := func(n string) psupgrade.Policy { return psupgrade.Policy{Name: n, Unread: true} }
	r, err := psupgrade.Check(input(false, nil,
		psupgrade.Tenant{ID: "2", Name: "b", Policies: []psupgrade.Policy{p("a")}},
		psupgrade.Tenant{ID: "1", Name: "a", Policies: []psupgrade.Policy{p("y"), p("x")}}))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, i := range r.Items {
		got = append(got, i.Tenant+"/"+i.Policy)
	}
	if !slices.Equal(got, []string{"a/x", "a/y", "b/a"}) {
		t.Errorf("order %v", got)
	}
}

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
