package migrations_test

import (
	"context"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0055: the function that records a restoration accepts and refuses the same tokens before the migration and
// after it, one by one and in any list, and keeps its rights; the file rolls from schema 48.
func TestUpgrade0055(t *testing.T) {
	t.Parallel()
	d := dbtest.New(t)
	d.MigrateTo(t, 54)
	tn := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up55")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	conn := d.Connect(t, "gateway")
	// accepted says whether the function records the tokens. Nothing is kept.
	accepted := func(tokens any) bool {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tn.String()); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `SELECT pandokos.pseudonymization_record_gateway_restoration($1::uuid, 'request-1', 'account-1', NULL, 'messages', $2::text[])`, tn.String(), tokens)
		if err != nil && !strings.Contains(err.Error(), "invalid restoration record") {
			t.Fatalf("%q: %v", tokens, err)
		}
		return err == nil
	}
	many := func(n int, last ...string) []string {
		out := make([]string, 0, n+len(last))
		for range n {
			out = append(out, "<PERSON_1:NAME_1>")
		}
		return append(out, last...)
	}
	label := func(n int) string { return "<" + strings.Repeat("A", n) + "_1>" }
	words := func(n int) string { return strings.TrimSuffix(strings.Repeat("NAME_1 ", n), " ") }
	long := "<PERSON_1:NAME_2 " // filled up to the length that is asked for
	sized := func(n int) string {
		s := long + strings.Repeat("ABCDEFGHIJKLMNO_1 ", 5)
		s = s[:len(s)-1]
		return s + " " + strings.Repeat("A", n-len(s)-4) + "_1>"
	}
	null := (*string)(nil)
	good := "<PERSON_1:NAME_2 SURNAME_3>"
	cases := []struct {
		name   string
		tokens any
		want   bool
	}{
		{"one word", []string{"<NAME_1>"}, true},
		{"a person with words", []string{good}, true},
		{"eight words", []string{"<" + words(8) + ">"}, true},
		{"a person with eight words", []string{"<PERSON_1:" + words(8) + ">"}, true},
		{"nine words", []string{"<" + words(9) + ">"}, false},
		{"a person with nine words", []string{"<PERSON_1:" + words(9) + ">"}, false},
		{"six digits", []string{"<NAME_123456>"}, true},
		{"seven digits", []string{"<NAME_1234567>"}, false},
		{"number 0", []string{"<NAME_0>"}, false},
		{"a number that starts with 0", []string{"<NAME_01>"}, false},
		{"a label of 2 letters", []string{label(2)}, true},
		{"a label of 16 letters", []string{label(16)}, true},
		{"a label of 1 letter", []string{label(1)}, false},
		{"a label of 17 letters", []string{label(17)}, false},
		{"a label in small letters", []string{"<name_1>"}, false},
		{"a label with an accent", []string{"<CITTÀ_1>"}, false},
		{"120 characters", []string{sized(120)}, true},
		{"121 characters", []string{sized(121)}, false},
		{"two tokens", []string{good, "<NAME_1>"}, true},
		{"200 tokens", many(200), true},
		{"201 tokens", many(201), false},
		{"no token", []string{}, false},
		{"a null list", nil, false},
		{"a null", []*string{null}, false},
		{"a null after a good one", []*string{&good, null}, false},
		{"a null before a good one", []*string{null, &good}, false},
		{"an empty text", []string{""}, false},
		{"an empty text first", []string{"", good}, false},
		{"an empty text last", []string{good, ""}, false},
		{"two good tokens in one text on two lines", []string{good + "\n" + good}, false},
		{"a line end after the last token", []string{good + "\n"}, false},
		{"a line end after a token before another", []string{good + "\n", good}, false},
		{"a line end before a token", []string{"\n" + good}, false},
		{"one token in two texts", []string{"<PERSON_1:NAME_2", "SURNAME_3>"}, false},
		{"a line end in place of a space", []string{"<PERSON_1:NAME_2\nSURNAME_3>"}, false},
		{"two tokens in one text", []string{good + good}, false},
		{"a space after a token", []string{good + " "}, false},
		{"a carriage return after a token", []string{good + "\r"}, false},
		{"text around a token", []string{"a " + good + " b"}, false},
		{"a value after a good token", []string{good, "Mario"}, false},
		{"a value before a good token", []string{"Mario", good}, false},
		{"a value after 150 good ones", many(150, "Mario"), false},
		{"two persons", []string{"<PERSON_1:PERSON_2:NAME_1>"}, false},
		{"two spaces", []string{"<PERSON_1:NAME_1  NAME_2>"}, false},
		{"a person without words", []string{"<PERSON_1:>"}, false},
		{"no bracket", []string{"NAME_1"}, false},
		{"nothing in the brackets", []string{"<>"}, false},
	}
	// Lists of one to three texts made of pieces of tokens, the same on both sides.
	random := rand.New(rand.NewPCG(55, 1)) //nolint:gosec // not a secret: a repeatable sequence
	pieces := []string{"<", ">", "NAME_1", "PERSON_12", ":", " ", "\n", "<NAME_1>", "<PERSON_1:NAME_2>", "A_1", "NAME_0", ""}
	var lists [][]string
	for range 500 {
		list := make([]string, 1+random.IntN(3))
		for i := range list {
			if random.IntN(2) == 0 {
				list[i] = "<NAME_1>"
				continue
			}
			for range random.IntN(5) {
				list[i] += pieces[random.IntN(len(pieces))]
			}
		}
		lists = append(lists, list)
	}
	const facts = `SELECT prosecdef::text || ' ' || proacl::text || ' ' || proconfig::text || ' ' || pg_get_function_result(oid)
		FROM pg_proc WHERE proname = 'pseudonymization_record_gateway_restoration' AND pronamespace = 'pandokos'::regnamespace`
	var before, after string
	d.SuperQueryRow(t, facts, &before)
	was := make([]bool, len(lists))
	some := map[bool]int{}
	for i, list := range lists {
		was[i] = accepted(list)
		some[was[i]]++
	}
	if some[true] < 50 || some[false] < 50 {
		t.Fatalf("the lists prove little: %v", some)
	}
	for _, version := range []int{54, 55} {
		d.MigrateTo(t, version)
		for _, c := range cases {
			if got := accepted(c.tokens); got != c.want {
				t.Errorf("schema %d, %s: accepted %v, want %v", version, c.name, got, c.want)
			}
		}
	}
	for i, list := range lists {
		if got := accepted(list); got != was[i] {
			t.Errorf("%q was accepted %v and is now %v", list, was[i], got)
		}
	}
	d.SuperQueryRow(t, facts, &after)
	if before == "" || after != before {
		t.Errorf("the function was %q and is %q", before, after)
	}

	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	var earlier []string
	for _, e := range all[:54] {
		earlier = append(earlier, e.SQL)
	}
	if all[54].CompatibleFrom != 48 {
		t.Errorf("0055 declares compatible-from %d, want 48", all[54].CompatibleFrom)
	}
	for _, f := range isolation.LintRollingMigration(55, all[54].CompatibleFrom, all[54].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
