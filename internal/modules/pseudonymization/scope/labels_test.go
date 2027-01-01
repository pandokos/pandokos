package scope_test

// The language of the labels (sprint.md §6.13): T-1990.

import (
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// TestLanguageOfTheLabels: a call with Italian labels writes them for names, people, structured values and
// token-shaped input; a text with labels of both languages restores; the language is in no stored row, so another
// call of the same scope writes the same numbers in its own.
func TestLanguageOfTheLabels(t *testing.T) {
	b := newBox(t, options(token.Italian))
	number := b.declare("person-1", "Mario Rossi")
	if number != 1 {
		t.Fatalf("the person has number %d", number)
	}
	const text = "Ciao Mario Rossi, scrivi a casella@example.com o chiama Enrico."
	at := func(part string) (int, int) { i := strings.Index(text, part); return i, i + len(part) }
	spots := func() []spot {
		out := b.detect(text)
		from, to := at("casella@example.com")
		return append(out, spot{start: from, end: to, kind: "email"})
	}
	a := b.protect(input{text: text, spots: spots()})
	if a.err != nil {
		t.Fatal(a.err)
	}
	// The numbers are the scope's: they are read in the Italian text, and every later text must have the same.
	m := regexp.MustCompile(`^Ciao <PERSONA_1:NOME_(\d+) COGNOME_(\d+)>, scrivi a <EMAIL_1> o chiama <NOME_(\d+)>\.$`).FindStringSubmatch(a.out[0])
	if m == nil {
		t.Fatalf("written %q with Italian labels", a.out[0])
	}
	given, family, other := m[1], m[2], m[3]
	for _, e := range a.plan.Entries {
		if e.Label != "" {
			t.Errorf("a new entry of kind %s stores the label %q", e.Kind, e.Label)
		}
	}

	b.s.Options.Labels = token.English
	english := b.protect(input{text: text, spots: spots()})
	want := "Ciao <PERSON_1:NAME_" + given + " SURNAME_" + family + ">, scrivi a <EMAIL_1> o chiama <NAME_" + other + ">."
	if english.err != nil || english.out[0] != want {
		t.Errorf("in English %q (%v), want %q", english.out, english.err, want)
	}
	if len(english.plan.Entries) != 0 {
		t.Errorf("a change of language creates %d entries", len(english.plan.Entries))
	}

	mixed := "<PERSONA_1:NOME_" + given + " SURNAME_" + family + ">, <PERSON_1:NAME_" + given + " COGNOME_" + family +
		"> e <NOME_" + other + ">: <EMAIL_1>"
	const restored = "Mario Rossi, Mario Rossi e Enrico: casella@example.com"
	if got, rep := b.restore(mixed); got != restored || len(rep.Unknown) != 0 {
		t.Errorf("restored %q with %d unknown, want %q", got, len(rep.Unknown), restored)
	}

	// Token-shaped input takes the word of the call too, and comes back as written.
	b.s.Options.Labels = token.Italian
	const shaped = "Il codice <BADGE_7> resta."
	out := b.say(shaped)
	if !strings.Contains(out, "<TESTO_1>") {
		t.Errorf("written %q, want a token TESTO_1", out)
	}
	if got, _ := b.restore(out); got != shaped {
		t.Errorf("restored %q, want %q", got, shaped)
	}
}

// Every structured kind, and the address, takes the Italian label.
func TestItalianLabelsOfTheKinds(t *testing.T) {
	b := newBox(t, options(token.Italian))
	for kind, label := range map[scope.Kind]string{
		scope.KindAddress: "INDIRIZZO", scope.KindPhone: "TELEFONO", scope.KindTaxCode: "CODICEFISCALE", scope.KindBankAccount: "CONTO",
		scope.KindCard: "CARTA", scope.KindVAT: "PARTITAIVA", scope.KindEmail: "EMAIL",
	} {
		const text = "valore 1234567"
		a := b.protect(input{text: text, spots: []spot{{start: 7, end: len(text), kind: string(kind)}}})
		if a.err != nil || a.out[0] != "valore <"+label+"_1>" {
			t.Errorf("%s: %q (%v)", kind, a.out, a.err)
		}
	}
}

// options are those of a scope that keeps values normalized, for a call with these labels.
func options(l token.Language) scope.Options {
	return scope.Options{Restore: canon.Normalized, Labels: l}
}
