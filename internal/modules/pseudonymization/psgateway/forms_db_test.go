package psgateway

// Every way of writing a token that is restored must give an audit row that the database takes.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
	"github.com/pandokos/pandokos/test/dbtest"
)

// issuedForForms are the values of the words that the forms below name.
func issuedForForms() map[scope.Ref]scope.Shown {
	out := map[scope.Ref]scope.Shown{}
	for n := 1; n <= token.MaxWords; n++ {
		out[scope.RefOf(token.Word{Label: "NAME", Number: n})] = scope.Shown{Text: "Zed" + strconv.Itoa(n)}
	}
	for _, label := range []string{"EMAIL", "AB", "ABCDEFGHIJKLMNOP", "CODICEFISCALE"} {
		for _, n := range []int{1, 999999} {
			out[scope.RefOf(token.Word{Label: label, Number: n})] = scope.Shown{Text: "value"}
		}
	}
	return out
}

// forms are tokens in every way that is read, and in many that are not.
func forms() []string {
	words := []string{"NAME_1", "SURNAME_1", "NOME_1", "COGNOME_1", "EMAIL_999999", "AB_1", "ABCDEFGHIJKLMNOP_999999",
		"CODICEFISCALE_1", "PERSON_1:NAME_1", "PERSONA_999999:NOME_1 COGNOME_2",
		"PERSON_1:NAME_1 NAME_2 NAME_3 NAME_4 NAME_5 NAME_6 NAME_7 NAME_8"}
	var out []string
	pad := []string{"", " ", "   ", strings.Repeat(" ", 40), `\u0020`, "\t", "\n", "\u00a0", "\u2003", "\u3000"}
	for _, w := range words {
		for _, before := range pad {
			out = append(out, "<"+before+w+">", "<"+w+before+">", "<"+before+w+before+">")
		}
		out = append(out, w, "<"+strings.ToLower(w)+">", strings.ToLower(w), "\uff1c"+w+"\uff1e", `\u003c`+w+`\u003e`,
			"<"+strings.Replace(w, "_", "_0", 1)+">", strings.Replace(w, "_", "_0", 1), "<"+w+"0000000>",
			"<"+strings.Replace(w, "_", " ", 1)+">", "<"+strings.Replace(w, "_", "\uff3f", 1)+">",
			"<"+strings.Replace(w, ":", " : ", 1)+">", "<"+strings.ReplaceAll(w, " ", "  ")+">")
	}
	// The longest that is read: spaces up to the bound of a token.
	longest := "<" + strings.Repeat(" ", token.MaxLen-len("<NAME_1>")) + "NAME_1>"
	return append(out, longest, " "+longest, "<ABCDEFGHIJKLMNOPQ_1>", "<NAME_1000000>", "<NAME_１>")
}

// waysBack are the ways a form can come back: prose whole and a byte at a time, and the arguments of a tool. Each
// gives the text that goes to the caller.
var waysBack = map[string]func(s *Session, form string) string{
	"prose": func(s *Session, form string) string { return s.NewText(false).Whole("see " + form + " there") },
	"stream": func(s *Session, form string) string {
		x := s.NewText(false)
		var out strings.Builder
		for _, b := range []byte("see " + form + " there") {
			piece, _ := x.Feed(string([]byte{b}))
			out.WriteString(piece)
		}
		out.WriteString(x.End())
		return out.String()
	},
	"arguments": func(s *Session, form string) string {
		escaped := strings.NewReplacer("\t", `\t`, "\n", `\n`).Replace(form)
		return s.NewText(false).Whole(`{"a":"` + escaped + `"}`)
	},
}

func TestEveryRestoredFormIsAudited(t *testing.T) {
	d := dbtest.NewMigrated(t)
	id := d.SeedTenant(t, "acme")
	audit := Database(psstore.New(psstore.Options{DB: d.Open(t, store.RoleGateway)}))
	session := func() *Session {
		s := newSession(issuedForForms())
		s.record = &record{store: audit, tenant: id, requestID: "r-1", account: "0199a000-0000-7000-8000-000000000001",
			operation: "chat.completions"}
		return s
	}
	restoredForms := 0
	for how, answer := range waysBack {
		for _, form := range forms() {
			s := session()
			out := answer(s, form)
			r := s.Report()
			// Whether a form is restored is read from what goes out, not from the count that is checked.
			if r.Restored+r.Bare == 0 && (strings.Contains(out, "Zed") || strings.Contains(out, "value")) {
				t.Errorf("%s of %q is restored and not counted", how, form)
			}
			if r.Restored+r.Bare == 0 {
				continue
			}
			restoredForms++
			if err := s.End(context.Background(), true); err != nil {
				t.Errorf("%s of %q is restored and its row refused", how, form)
			}
		}
	}
	if restoredForms < 200 {
		t.Errorf("only %d forms are restored", restoredForms)
	}
	if n := d.Count(t, `SELECT count(*) FROM pandokos.audit_event WHERE action = 'pseudonymization.restore_gateway'`); n != restoredForms {
		t.Errorf("%d rows for %d", n, restoredForms)
	}
}

// The audit is given the token written anew from what was read, and two ways of writing one token count once.
func TestCanonicalForms(t *testing.T) {
	s := newSession(issuedForForms())
	x := s.NewText(false)
	x.Whole(`{"a":"< NAME_1 > <NAME_1> NAME_1 <SURNAME_1> <NOME_1  >","b":"<PERSONA_1:NOME_1> < PERSON_1:NAME_1 >"}`)
	s.NewText(false).Whole("<  NAME_1> <NAME_20> < NAME_20 >")
	if r := s.Report(); r.Restored != 2 || r.Bare != 0 || r.Unknown != 1 {
		t.Errorf("%d restored, %d bare, %d unknown", r.Restored, r.Bare, r.Unknown)
	}
	got := slices.Clone(s.written)
	slices.Sort(got)
	if !slices.Equal(got, []string{"<NAME_1>", "<PERSON_1:NOME_1>"}) {
		t.Errorf("audited %q", got)
	}
}

// A token left in one text, because the document would not stay as it is, is still audited where it is restored.
func TestLeftThenRestored(t *testing.T) {
	s := newSession(map[scope.Ref]scope.Shown{scope.RefOf(token.Word{Label: "NAME", Number: 1}): {Text: "k"}})
	s.NewText(false).Whole(`{"<NAME_1>":1,"k":2}`)
	s.NewText(false).Whole("<NAME_1>")
	if r := s.Report(); r.Restored != 1 || !slices.Equal(s.written, []string{"<NAME_1>"}) {
		t.Errorf("%d restored, audited %q", r.Restored, s.written)
	}
}
