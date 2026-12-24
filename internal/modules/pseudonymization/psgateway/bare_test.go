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
		{`\u00e8COGNOME_6 \u0041COGNOME_6 COGNOME_6\u00e8 COGNOME_6\u0061`, `\u00e8COGNOME_6 \u0041COGNOME_6 COGNOME_6\u00e8 COGNOME_6\u0061`},
		{`\u201cCOGNOME_6\u201d COGNOME_6\n`, `\u201cQuantobelli\u201d Quantobelli\n`},
		{`\u003cCOGNOME_6\u003eNOME_5 <COGNOME_6>NOME_5`, "QuantobelliZelmira QuantobelliZelmira"},
		{"“COGNOME_6”, COGNOME_6… e COGNOME_6😀", "“Quantobelli”, Quantobelli… e Quantobelli😀"},
		// An escape after a word that was not issued is read too, wherever it is cut.
		{`AB_1\u003cNOME_5\u003e CNOME_5\nNOME_5`, `AB_1Zelmira CNOME_5\nZelmira`},
		// A '<' that starts no token takes nothing with it.
		{"se x < 10 allora COGNOME_6 paga, NOME_5 <- COGNOME_6", "se x < 10 allora Quantobelli paga, Zelmira <- Quantobelli"},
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

// Texts of what makes a word go on, cut at every byte, give what they give whole, and the same report.
func TestBareInPiecesAsWhole(t *testing.T) {
	parts := []string{"COGNOME_6", "AB_1", "CNOME_5", "XYZ_12", "PHONE_6", "<nome 5", "NOME_5", "NOME_", "COGN", "TELEFONO_2", "<COGNOME_6>", "<NOME_5 COGNOME_6>", "<NOME_5 TELEFONO_2>",
		"<", ">", " ", "1", "a", "B", "_", "è", "“", "…", "😀", "\xe2", "\u0301", `\`, `\n`, `\u00e8`, `\u201c`, `\u003c`, `\u003e`, `\u00`, `\C`, ":", "{", `"`}
	random := rand.New(rand.NewPCG(9, 10))
	for range 60_000 {
		var b strings.Builder
		for range random.IntN(9) {
			b.WriteString(parts[random.IntN(len(parts))])
		}
		in := b.String()
		whole, cut := joinedSession(), joinedSession()
		want := whole.NewText(false).Whole(in)
		if got := inPieces(t, cut.NewText(false), in, random); got != want {
			t.Fatalf("%q in pieces gives %q, whole %q", in, got, want)
		}
		if w, c := whole.Report(), cut.Report(); w.Bare != c.Bare || w.Restored != c.Restored {
			t.Fatalf("%q in pieces: %+v, whole %+v", in, c, w)
		}
	}
}

// A backslash is not half an escape where none begins: no near miss that the answer never wrote is told.
func TestNoNearMissWithoutItsBackslash(t *testing.T) {
	for _, in := range []string{`<\COGNOME_6 x>`, `<\TELEFONO_2COGNOME_>`} {
		for _, cut := range []int{0, 3} {
			s := joinedSession()
			x := s.NewText(false)
			_, _ = x.Feed(in[:cut])
			_, _ = x.Feed(in[cut:])
			x.End()
			if r := s.Report(); len(r.NotRestored) != 0 {
				t.Errorf("%q cut at %d tells %q", in, cut, r.NotRestored)
			}
		}
	}
}

// The words of the request are read as those of the answer are, inside documents and escapes.
func TestBareOfTheRequest(t *testing.T) {
	for in, own := range map[string]bool{
		"campo COGNOME_6": true, `{"note":"riga\nCOGNOME_6"}`: true, `{"note":"\u201cCOGNOME_6\u201d"}`: true,
		`{"a":"{\"b\":\"x\\nCOGNOME_6\"}"}`: true, `a\nCOGNOME_6`: true, `{"COGNOME_6":1}`: true,
		"scrive <COGNOME_6>": false, `{"a":"\u003cCOGNOME_6\u003e"}`: false, "COGNOME_61": false, "": false,
	} {
		s := joinedSession()
		s.texts = []string{in}
		want := "Quantobelli"
		if own {
			want = "COGNOME_6"
		}
		for _, form := range []string{"%", `{"a":"%"}`} {
			if got := s.NewText(false).Whole(strings.Replace(form, "%", "COGNOME_6", 1)); got != strings.Replace(form, "%", want, 1) {
				t.Errorf("a request with %q: %q", in, got)
			}
		}
	}
	// A document that repeats the request is the caller's.
	if got := joinedSession().NewText(true).Whole(`{"a":"COGNOME_6 <COGNOME_6>"}`); got != `{"a":"COGNOME_6 Quantobelli"}` {
		t.Errorf("an echoed document gives %q", got)
	}
}
