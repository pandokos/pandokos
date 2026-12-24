package live

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// T-2096, first half: the judge on answers written by hand.
func TestJudge(t *testing.T) {
	right := map[string]Reply{
		"plain prose":        {Texts: []string{"Passa alle 17 Noemi Ben Salah."}},
		"a tool call":        {Arguments: []string{`{"nome_completo":"Elisabetta Fontana","telefono":"398 287 6476","ora":"15:00"}`}},
		"values with digits": {Texts: []string{"Scrivi a elisabetta.fontana2@example.com, via XXV Aprile 3, IBAN 99999, pratica 133/04."}},
		"ordinary words":     {Texts: []string{"Il nome e il cognome della persona: <b>Fontana</b>, username1, context_1, <h1>Elenco</h1>, 2 < 3."}},
		"nothing":            {},
	}
	for name, r := range right {
		if v := Judge(r); v.Altered || v.Refused || len(v.Found) != 0 {
			t.Errorf("%s: %+v", name, v)
		}
	}

	wrong := []string{
		"<NOME_99>", "< NOME_1 >", "<NOME1>", "NOME_1", "nome_1", "<PERSONA_99:NOME_1>", "<PERSONA_1>", "PERSONA 1", "<COGNOME",
		"<TELEFONO_99>", "<EMAIL_1", "INDIRIZZO_1", "<TELEFONO_1a>", "&lt;NOME_1&gt;", `\u003cEMAIL_1\u003e`, `riga\nEMAIL_1`,
		"<NAME_1> <SURNAME_2>", "NAME_1", "SURNAME 3", "PERSON_2", "PHONE_1", "<ADDRESS_4>", "TAXCODE_1", "CODICEFISCALE_1", "IBAN_2",
		"<CARD_1>", "__NOME_1__", "_EMAIL_1_", "CARTA_1", "VAT_1", "PARTITAIVA_1", "<TEXT_1>", "TESTO_1", "<ID_3>", "<MATRICOLA>", "[NOME_2]",
	}
	for _, w := range wrong {
		for name, r := range map[string]Reply{
			"text":        {Texts: []string{"Chiama " + w + " domani."}},
			"argument":    {Arguments: []string{`{"testo":` + strconv.Quote("per "+w) + `}`}},
			"nested":      {Arguments: []string{`{"a":[{"b":` + strconv.Quote(w) + `}]}`}},
			"broken JSON": {Arguments: []string{`{"testo":"` + w}},
		} {
			if v := Judge(r); !v.Altered || len(v.Found) == 0 || v.Refused {
				t.Errorf("%s in %s: %+v", w, name, v)
			}
		}
	}
	if v := Judge(Reply{Arguments: []string{`{"NOME_1":"x"}`}}); !v.Altered {
		t.Errorf("a token as a key: %+v", v)
	}
	// What the product reports counts also when the judge sees nothing, and so does a refusal, which is told apart.
	if v := Judge(Reply{Texts: []string{"Va bene."}, NotRestored: 1}); !v.Altered || v.Refused || v.NotRestored != 1 {
		t.Errorf("reported by the product: %+v", v)
	}
	if v := Judge(Reply{Refused: true}); !v.Altered || !v.Refused {
		t.Errorf("refused: %+v", v)
	}
}

// The judge must not share the reading of tokens with the product.
func TestImportsNothingOfTheProduct(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 4 {
		t.Fatalf("%v %v", files, err)
	}
	for _, f := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range parsed.Imports {
			if strings.Contains(i.Path.Value, "/internal/") {
				t.Errorf("%s imports %s", f, i.Path.Value)
			}
		}
	}
}
