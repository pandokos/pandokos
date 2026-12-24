package psgateway

// A token that the model wrote without its brackets, in prose.

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func TestBareInProse(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 8))
	for _, c := range []struct{ in, want string }{
		{"Lollo COGNOME_6", "Lollo Quantobelli"},
		{"COGNOME_6", "Quantobelli"},
		{"**COGNOME_6**, NOME_5.", "**Quantobelli**, Zelmira."},
		{"NAME_5 SURNAME_6 NOME_5 COGNOME_6", "Zelmira Quantobelli Zelmira Quantobelli"},
		{`a\nCOGNOME_6\nb`, `a\nQuantobelli\nb`},
		{"(COGNOME_6) l'NOME_5 è", "(Quantobelli) l'Zelmira è"},
		{"<b>COGNOME_6</b>", "<b>Quantobelli</b>"},
		// Not that word, or not one that was issued.
		{"COGNOME_61 COGNOME_9 COGNOME_06 COGNOME_ COGNOME cognome_6 PERSONA_5 TELEFONO_6",
			"COGNOME_61 COGNOME_9 COGNOME_06 COGNOME_ COGNOME cognome_6 PERSONA_5 TELEFONO_6"},
		{"MIO_COGNOME_6 COGNOME_6a COGNOME_6_ xCOGNOME_6 èCOGNOME_6 COGNOME_6è 1COGNOME_6", "MIO_COGNOME_6 COGNOME_6a COGNOME_6_ xCOGNOME_6 èCOGNOME_6 COGNOME_6è 1COGNOME_6"},
		{`\u00e8COGNOME_6 \u0041COGNOME_6`, `\u00e8COGNOME_6 \u0041COGNOME_6`},
		// What stands between angle brackets is one token, altered, and is left whole.
		{"<NOME_5 TELEFONO_2> <COGNOME_6: x> <NOME_5 COGNOME_9>", "<NOME_5 TELEFONO_2> <COGNOME_6: x> <NOME_5 COGNOME_9>"},
	} {
		if got := joinedSession().NewText(false).Whole(c.in); got != c.want {
			t.Errorf("%q gives %q", c.in, got)
		}
		single := joinedSession().NewText(false)
		var out strings.Builder
		for i := range len(c.in) {
			piece, err := single.Feed(c.in[i : i+1])
			if err != nil {
				t.Fatal(err)
			}
			out.WriteString(piece)
		}
		if got := out.String() + single.End(); got != c.want {
			t.Errorf("%q a byte at a time gives %q", c.in, got)
		}
		for range 50 {
			if got := inPieces(t, joinedSession().NewText(false), c.in, random); got != c.want {
				t.Fatalf("%q in pieces gives %q", c.in, got)
			}
		}
	}
}

// The word counts as restored, once, is in the audit row in the form with brackets, and is not listed as left.
func TestBareIsCounted(t *testing.T) {
	s := joinedSession()
	s.NewText(false).Whole("COGNOME_6 e COGNOME_6")
	if r := s.Report(); r.Bare != 1 || r.Restored != 0 || len(r.NotRestored) != 0 || len(s.written) != 1 || s.written[0] != "<COGNOME_6>" && s.written[0] != "<SURNAME_6>" {
		t.Errorf("%+v, %d written", r, len(s.written))
	}
	// What the answer repeats of the request is the caller's.
	if got := joinedSession().NewText(true).Whole("COGNOME_6 <COGNOME_6>"); got != "COGNOME_6 Quantobelli" {
		t.Errorf("an echo gives %q", got)
	}
}

// What cannot become a word that was issued is written at once.
func TestBareHoldsLittle(t *testing.T) {
	for in, want := range map[string]string{
		"ciao ANNA": "ciao ANNA", "ciao C": "ciao ", "ciao COGNOME_": "ciao ", "ciao COGNOME_6": "ciao ", "XYZ_1": "XYZ_1", "ciao COGNOME_6 ": "ciao Quantobelli ",
	} {
		if got, err := joinedSession().NewText(false).Feed(in); err != nil || got != want {
			t.Errorf("%q writes %q at once", in, got)
		}
	}
	if got, _ := newSession(nil).NewText(false).Feed("NOME"); got != "NOME" {
		t.Error("a call that issued nothing holds text")
	}
}
