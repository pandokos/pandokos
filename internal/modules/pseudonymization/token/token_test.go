package token_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// near stands for what a scope tells the scan: the reserved labels of both languages, and the label BADGE of the
// scope's other values.
func near(label string) bool {
	switch label {
	case "PERSON", "NAME", "SURNAME", "ADDRESS", "EMAIL", "PHONE", "TAXCODE", "IBAN", "CARD", "VAT", "TEXT",
		"PERSONA", "NOME", "COGNOME", "INDIRIZZO", "TELEFONO", "CODICEFISCALE", "CARTA", "PARTITAIVA", "TESTO", "BADGE":
		return true
	}
	return false
}

func word(label string, n int) token.Word { return token.Word{Label: label, Number: n} }

// whole reports whether the scan of text is exactly one token-shaped span over all of it, and gives it.
func whole(text string) (token.Span, bool) {
	s := token.Scan(text, near)
	if len(s) != 1 || s[0].Start != 0 || s[0].End != len(text) || s[0].Near {
		return token.Span{}, false
	}
	return s[0], true
}

// TestGrammar is T-1904: the shape of a token as a table: spaces at the brackets, people of 1 to 8 words, the
// limits.
func TestGrammar(t *testing.T) {
	if token.MaxWords != 8 || token.MaxDigits != 6 || token.MaxLen != 120 {
		t.Error("the limits are not 8 words, 6 digits and 120 characters")
	}
	eight := strings.TrimSpace(strings.Repeat("NAME_1 ", 8))
	for _, c := range []struct {
		text   string
		person int
		words  []token.Word
	}{
		{"<NAME_1>", 0, []token.Word{word("NAME", 1)}},
		{"<SURNAME_999999>", 0, []token.Word{word("SURNAME", 999999)}},
		{"< NAME_5 >", 0, []token.Word{word("NAME", 5)}},
		{"<   NAME_5>", 0, []token.Word{word("NAME", 5)}},
		{"<NAME_5   >", 0, []token.Word{word("NAME", 5)}},
		{"<NOME_2>", 0, []token.Word{word("NOME", 2)}},
		{"<BADGE_3>", 0, []token.Word{word("BADGE", 3)}},
		{"<ZZ_3>", 0, []token.Word{word("ZZ", 3)}}, // any label of the shape, known or not
		{"<ABCDEFGHIJKLMNOP_1>", 0, []token.Word{word("ABCDEFGHIJKLMNOP", 1)}},
		{"<PERSON_3:NAME_1>", 3, []token.Word{word("NAME", 1)}},
		{"<PERSON_3:NAME_1 SURNAME_2>", 3, []token.Word{word("NAME", 1), word("SURNAME", 2)}},
		{"< PERSON_3:NAME_1 SURNAME_2 >", 3, []token.Word{word("NAME", 1), word("SURNAME", 2)}},
		{"<PERSONA_4:NOME_1 COGNOME_2>", 4, []token.Word{word("NOME", 1), word("COGNOME", 2)}},
		{"<PERSON_7:" + eight + ">", 7, []token.Word{word("NAME", 1), word("NAME", 1), word("NAME", 1), word("NAME", 1),
			word("NAME", 1), word("NAME", 1), word("NAME", 1), word("NAME", 1)}},
		// Name words that stand together without a person, of one language or both.
		{"<NOME_5 COGNOME_6>", 0, []token.Word{word("NOME", 5), word("COGNOME", 6)}},
		{"< NAME_1 SURNAME_2  >", 0, []token.Word{word("NAME", 1), word("SURNAME", 2)}},
		{"<NOME_5 SURNAME_6 NAME_7>", 0, []token.Word{word("NOME", 5), word("SURNAME", 6), word("NAME", 7)}},
		{"<" + eight + ">", 0, []token.Word{word("NAME", 1), word("NAME", 1), word("NAME", 1), word("NAME", 1),
			word("NAME", 1), word("NAME", 1), word("NAME", 1), word("NAME", 1)}},
	} {
		got, ok := whole(c.text)
		if !ok {
			t.Errorf("%s is not read as one token", c.text)
			continue
		}
		if got.Token.Person != c.person || !reflect.DeepEqual(got.Token.Words, c.words) {
			t.Errorf("%s: person %d, words %v", c.text, got.Token.Person, got.Token.Words)
		}
	}
	// A person without words has the shape of a token too: restoring reports it.
	if _, ok := whole("<PERSON_3>"); !ok {
		t.Error("<PERSON_3> is not read as one token")
	}

	padded := func(n int) string { return "<" + strings.Repeat(" ", n-len("<NAME_5>")) + "NAME_5>" }
	if _, ok := whole(padded(120)); !ok {
		t.Error("a token of 120 characters is not read")
	}
	for i, text := range []string{
		padded(121),
		"<NAME_0>", "<NAME_01>", "<NAME_1234567>", "<A_1>", "<ABCDEFGHIJKLMNOPQ_1>", "<name_1>", "<Name_1>",
		"<NAME 1>", "<NAME-1>", "<NAME__1>", "<NAME_1", "NAME_1>", "<\tNAME_1>", "<NAME_1\n>",
		"<PERSON_3: NAME_1>", "<PERSON_3 NAME_1>", "<PERSON_3:NAME_1  SURNAME_2>", "<PERSON_3:NAME_1,SURNAME_2>",
		"<NAME_3:SURNAME_2>", "<PERSON_3:" + eight + " NAME_1>", "<" + eight + " NAME_1>",
		// Without a person only name words stand together.
		"<NOME_5 TELEFONO_2>", "<TELEFONO_2 NOME_5>", "<BADGE_1 NAME_2>", "<NAME_1 BADGE_2>", "<NAME_1 PERSON_2>",
		"<NAME_1 SURNAME_2 PHONE_3>", "<NAME_1  SURNAME_2>", "<NAME_1,SURNAME_2>", "<NAME_1 SURNAME_2,>",
		"<NAME_1" + strings.Repeat(" ", 104) + "SURNAME_2>",
	} {
		for _, s := range token.Scan(text, near) {
			if !s.Near {
				t.Errorf("case %d (%s): read as a token at %d to %d", i, text, s.Start, s.End)
			}
		}
	}

	// A mixed one is a near miss over all of it, so that it is reported.
	for i, text := range []string{"<NOME_5 TELEFONO_2>", "<NAME_1 SURNAME_2 PHONE_3>", "<TELEFONO_2 NOME_5>"} {
		if s := token.Scan(text, near); len(s) != 1 || !s[0].Near || s[0].Start != 0 || s[0].End != len(text) {
			t.Errorf("mixed case %d: %d spans, want one near miss over the whole", i, len(s))
		}
	}

	// Positions are bytes, in a text with characters of several bytes, and two tokens side by side are two.
	text := "è <NAME_1><SURNAME_2>, città"
	got := token.Scan(text, near)
	if len(got) != 2 || got[0].Start != 3 || got[0].End != 11 || got[1].Start != 11 || got[1].End != 22 {
		t.Errorf("two tokens side by side: %v", got)
	}
}

// The longest token is read with words and no person too.
func TestLongestJoined(t *testing.T) {
	padded := func(n int) string {
		return "<NAME_1" + " SURNAME_2" + strings.Repeat(" ", n-len("<NAME_1 SURNAME_2>")) + ">"
	}
	if got, ok := whole(padded(token.MaxLen)); !ok || len(got.Token.Words) != 2 {
		t.Error("a token of 120 characters and two words is not read")
	}
	if _, ok := whole(padded(token.MaxLen + 1)); ok {
		t.Error("a token of 121 characters is read")
	}
}

// TestFormat is T-1904: writing a token and scanning it is the identity.
func TestFormat(t *testing.T) {
	for i, c := range []struct {
		token token.Token
		text  string
	}{
		{token.Token{Words: []token.Word{word("NAME", 1)}}, "<NAME_1>"},
		{token.Token{Words: []token.Word{word("PHONE", 999999)}}, "<PHONE_999999>"},
		{token.Token{Person: 3, Words: []token.Word{word("NAME", 1), word("SURNAME", 2)}}, "<PERSON_3:NAME_1 SURNAME_2>"},
	} {
		got := c.token.String()
		if got != c.text {
			t.Errorf("case %d: written %q, want %q", i, got, c.text)
			continue
		}
		s, ok := whole(got)
		if !ok || s.Token.Person != c.token.Person || !reflect.DeepEqual(s.Token.Words, c.token.Words) {
			t.Errorf("case %d: %s does not scan back to the same token", i, got)
		}
	}
}

// TestReserved is T-1904: the reserved labels of both languages, their kinds, and the labels written.
func TestReserved(t *testing.T) {
	for label, kind := range map[string]string{
		"NAME": "name", "SURNAME": "name", "NOME": "name", "COGNOME": "name",
		"ADDRESS": "address", "INDIRIZZO": "address", "EMAIL": "email", "PHONE": "phone", "TELEFONO": "phone",
		"TAXCODE": "tax_code", "CODICEFISCALE": "tax_code", "IBAN": "iban", "CARD": "card", "CARTA": "card",
		"VAT": "vat", "PARTITAIVA": "vat", "TEXT": "text", "TESTO": "text",
	} {
		if got, ok := token.Reserved(label); !ok || got != kind {
			t.Errorf("Reserved(%s) = %q, %v, want %q", label, got, ok, kind)
		}
	}
	for _, label := range []string{"PERSON", "PERSONA"} {
		if _, ok := token.Reserved(label); !ok {
			t.Errorf("Reserved(%s) is not reserved", label)
		}
	}
	for _, label := range []string{"BADGE", "NAMES", "TAX_CODE"} {
		if _, ok := token.Reserved(label); ok {
			t.Errorf("Reserved(%s) is reserved", label)
		}
	}
	for _, c := range []struct {
		kind   string
		family bool
		want   string
	}{
		{"name", false, "NAME"}, {"name", true, "SURNAME"}, {"address", false, "ADDRESS"}, {"email", false, "EMAIL"},
		{"phone", false, "PHONE"}, {"tax_code", false, "TAXCODE"}, {"iban", false, "IBAN"}, {"card", false, "CARD"},
		{"vat", false, "VAT"}, {"text", false, "TEXT"},
	} {
		if got := token.Label(c.kind, c.family, token.English); got != c.want {
			t.Errorf("Label(%s, %v) = %q, want %q", c.kind, c.family, got, c.want)
		}
	}
}

// TestNearMisses is T-1905: near misses, with the labels of the scope, and what is none.
func TestNearMisses(t *testing.T) {
	for i, text := range []string{
		"<name_5>", "<Name 5>", "<NAME5>", "<NAME-5>", "<NAME:5>", "<NAME 5 >", "< nome_1>", "<Cognome_12>",
		"<badge 12>", "<NAME_0>", "<NAME_05>", "<NAME_1234567>", "<PERSON_3: NAME_1>", "<PERSON 3>",
		"<NAME 5" + strings.Repeat("x", 100) + ">",
	} {
		s := token.Scan(text, near)
		if len(s) != 1 || s[0].Start != 0 || s[0].End != len(text) || !s[0].Near {
			t.Errorf("case %d (%.20s): not one near miss over the whole: %d spans", i, text, len(s))
			continue
		}
		if s[0].Token.Person != 0 || len(s[0].Token.Words) != 0 {
			t.Errorf("case %d: a near miss has a token", i)
		}
	}
	for i, text := range []string{
		"<h1>", "</h1>", `<a href="https://example.com/1">`, "<name@example.com>", "<NAME>", "<NAME_x>",
		"<NAME__5>", "<NAME _5>", "<NOMINA 5>", "<ticket 5>", "<badges_1>", "<NAME 5", "<NAME 5<b>", "<NAME 5" + strings.Repeat("x", 101) + ">", "NAME_5", "<\tname_5>",
	} {
		if s := token.Scan(text, near); len(s) != 0 {
			t.Errorf("case %d (%.20s): %d spans, want none", i, text, len(s))
		}
	}
	// A near miss with the label of the scope only when the scope has the label.
	if s := token.Scan("<badge 12>", func(string) bool { return false }); len(s) != 0 {
		t.Error("a label that no scope has made a near miss")
	}
	// The scan asks about a label in capitals.
	token.Scan("<badge 12>", func(label string) bool {
		if label != strings.ToUpper(label) {
			t.Errorf("near was asked about %q", label)
		}
		return true
	})
	// Next to what is none, what is one is still found.
	text := `<p>ciao <name_5></p> <NAME_2>`
	s := token.Scan(text, near)
	if len(s) != 2 || !s[0].Near || s[0].Start != 8 || s[0].End != 16 || s[1].Near || s[1].Start != 21 {
		t.Errorf("tags around a near miss and a token: %v", s)
	}
}

// TestBare is T-1905: a token without brackets is found by the scan of check, and by that alone.
func TestBare(t *testing.T) {
	text := "scrivi a NAME_5 e COGNOME_2, badge BADGE_1."
	want := [][2]int{{9, 15}, {18, 27}, {35, 42}}
	got := token.ScanBare(text, near)
	if len(got) != len(want) {
		t.Fatalf("ScanBare found %d, want %d", len(got), len(want))
	}
	for i, s := range got {
		if s.Start != want[i][0] || s.End != want[i][1] {
			t.Errorf("span %d: %d to %d, want %v", i, s.Start, s.End, want[i])
		}
	}
	if s := token.Scan(text, near); len(s) != 0 {
		t.Errorf("Scan found %d tokens without brackets", len(s))
	}
}

// TestLanguages is T-1990: the Italian labels of every kind and of a person, written and read back; no language is
// English; a token of a person is written with the word of its language.
func TestLanguages(t *testing.T) {
	for _, c := range []struct {
		kind             string
		family           bool
		english, italian string
	}{
		{"name", false, "NAME", "NOME"}, {"name", true, "SURNAME", "COGNOME"}, {"address", false, "ADDRESS", "INDIRIZZO"},
		{"email", false, "EMAIL", "EMAIL"}, {"phone", false, "PHONE", "TELEFONO"}, {"tax_code", false, "TAXCODE", "CODICEFISCALE"},
		{"iban", false, "IBAN", "IBAN"}, {"card", false, "CARD", "CARTA"}, {"vat", false, "VAT", "PARTITAIVA"},
		{"text", false, "TEXT", "TESTO"}, {"other", false, "", ""}, {"nothing", false, "", ""},
	} {
		for language, want := range map[token.Language]string{"": c.english, token.English: c.english, token.Italian: c.italian} {
			got := token.Label(c.kind, c.family, language)
			if got != want {
				t.Errorf("Label(%s, %v, %q) = %q, want %q", c.kind, c.family, language, got, want)
			}
			if got == "" {
				continue
			}
			if kind, ok := token.Reserved(got); !ok || kind != c.kind {
				t.Errorf("%s is not the reserved label of %s", got, c.kind)
			}
		}
	}
	if token.English != "en" || token.Italian != "it" {
		t.Error("the languages are not en and it")
	}
	for language, want := range map[token.Language]string{"": "PERSON", token.English: "PERSON", token.Italian: "PERSONA"} {
		if got := token.Person(language); got != want {
			t.Errorf("Person(%q) = %q, want %q", language, got, want)
		}
	}
	italianToken := token.Token{Person: 3, Language: token.Italian, Words: []token.Word{word("NOME", 1), word("COGNOME", 2)}}
	const written = "<PERSONA_3:NOME_1 COGNOME_2>"
	if got := italianToken.String(); got != written {
		t.Errorf("written %q, want %q", got, written)
	}
	if s, ok := whole(written); !ok || s.Token.Person != 3 || !reflect.DeepEqual(s.Token.Words, italianToken.Words) {
		t.Errorf("%s does not scan back", written)
	}
}
