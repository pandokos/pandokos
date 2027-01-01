package token_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

var languages = []token.Language{"en", "it", "fr", "de", "es"}

// cells is the table of the labels: one row for each kind, with a person written as the person, the given name and
// the family name, and one column for each language, in the order of languages.
var cells = []struct {
	kind   string
	family bool
	labels [5]string
}{
	{"person", false, [5]string{"PERSON", "PERSONA", "PERSONNE", "PERSON", "PERSONA"}},
	{"name", false, [5]string{"NAME", "NOME", "PRENOM", "VORNAME", "NOMBRE"}},
	{"name", true, [5]string{"SURNAME", "COGNOME", "NOM", "NACHNAME", "APELLIDO"}},
	{"address", false, [5]string{"ADDRESS", "INDIRIZZO", "ADRESSE", "ADRESSE", "DIRECCION"}},
	{"place", false, [5]string{"PLACE", "LUOGO", "LIEU", "ORT", "LUGAR"}},
	{"email", false, [5]string{"EMAIL", "EMAIL", "EMAIL", "EMAIL", "EMAIL"}},
	{"phone", false, [5]string{"PHONE", "TELEFONO", "TELEPHONE", "TELEFON", "TELEFONO"}},
	{"card", false, [5]string{"CARD", "CARTA", "CARTE", "KARTE", "TARJETA"}},
	{"bank_account", false, [5]string{"BANKACCOUNT", "CONTO", "COMPTE", "KONTO", "CUENTA"}},
	{"tax_code", false, [5]string{"TAXCODE", "CODICEFISCALE", "NUMEROFISCAL", "STEUERNUMMER", "NUMEROFISCAL"}},
	{"vat", false, [5]string{"VAT", "PARTITAIVA", "TVA", "USTID", "IVA"}},
	{"identity_document", false, [5]string{"DOCUMENT", "DOCUMENTO", "DOCUMENT", "AUSWEIS", "DOCUMENTO"}},
	{"id_code", false, [5]string{"IDCODE", "CODICE", "CODE", "KENNZAHL", "CODIGO"}},
	{"date", false, [5]string{"DATE", "DATA", "DATE", "DATUM", "FECHA"}},
	{"organization", false, [5]string{"ORGANIZATION", "ORGANIZZAZIONE", "ORGANISATION", "ORGANISATION", "ORGANIZACION"}}, //nolint:misspell // words of other languages
	{"account", false, [5]string{"ACCOUNT", "UTENZA", "IDENTIFIANT", "KENNUNG", "USUARIO"}},
	{"secret", false, [5]string{"SECRET", "SEGRETO", "SECRET", "GEHEIMNIS", "SECRETO"}},
	{"network_address", false, [5]string{"NETADDRESS", "INDIRIZZORETE", "ADRESSERESEAU", "NETZADRESSE", "DIRECCIONRED"}},
	{"url", false, [5]string{"URL", "URL", "URL", "URL", "URL"}},
	{"coordinates", false, [5]string{"COORDINATES", "COORDINATE", "COORDONNEES", "KOORDINATEN", "COORDENADAS"}},
	{"vehicle", false, [5]string{"VEHICLE", "VEICOLO", "VEHICULE", "FAHRZEUG", "VEHICULO"}}, //nolint:misspell // words of other languages
}

// TestLabelsOfEveryLanguage is T-2756: each cell of the table is the label written for its kind, is read back to it,
// whole and streamed, and no word stands for two kinds.
func TestLabelsOfEveryLanguage(t *testing.T) {
	if !slices.Equal(token.Languages(), languages) {
		t.Errorf("Languages() = %v, want %v", token.Languages(), languages)
	}
	kinds := map[string]string{"IBAN": "iban", "TEXT": "text", "TESTO": "text"}
	for _, c := range cells {
		for i, language := range languages {
			label := c.labels[i]
			if other, ok := kinds[label]; ok && other != c.kind {
				t.Errorf("%s is the word of %s and of %s", label, other, c.kind)
			}
			kinds[label] = c.kind
			if got := token.Label(c.kind, c.family, language); got != label {
				t.Errorf("Label(%s, %v, %s) = %q, want %q", c.kind, c.family, language, got, label)
			}
		}
	}
	if len(kinds) != 90 {
		t.Errorf("%d reserved words in the table, want 90", len(kinds))
	}
	near := token.NearOf(nil)
	for label, kind := range kinds {
		if got, ok := token.Reserved(label); !ok || got != kind {
			t.Errorf("Reserved(%s) = %q, %v, want %q", label, got, ok, kind)
		}
		text := "<" + label + "_7>"
		s, ok := whole(text)
		switch {
		case !ok:
			t.Errorf("%s is not read as one token", text)
		case kind == "person" && (s.Token.Person != 7 || len(s.Token.Words) != 0):
			t.Errorf("%s is not read as a person: %+v", text, s.Token)
		case kind != "person" && (s.Token.Person != 0 || !slices.Equal(s.Token.Words, []token.Word{word(label, 7)})):
			t.Errorf("%s is read as %+v", text, s.Token)
		}
		for i := 1; i < len(text); i++ {
			if !token.Viable(text[:i]) {
				t.Errorf("%q can still be a token", text[:i])
			}
		}
		if !token.LabelLike(label+"_7") || !near(label) {
			t.Errorf("%s does not look like a label", label)
		}
	}
	// A streamed person of each language.
	for i, language := range languages {
		person, given, family := cells[0].labels[i], cells[1].labels[i], cells[2].labels[i]
		tk := token.Token{Person: 3, Language: language, Words: []token.Word{word(given, 1), word(family, 2)}}
		text := "<" + person + "_3:" + given + "_1 " + family + "_2>"
		if got := tk.String(); got != text {
			t.Errorf("written %q, want %q", got, text)
		}
		got, n, ok := token.At(text + " and more")
		if !ok || n != len(text) || got.Person != 3 || !slices.Equal(got.Words, tk.Words) {
			t.Errorf("%s is read as %+v", text, got)
		}
		for j := 1; j < len(text); j++ {
			if !token.Viable(text[:j]) {
				t.Errorf("%q can still be a token", text[:j])
			}
		}
		// Name words of one language stand together without their person.
		if s, ok := whole("<" + given + "_1 " + family + "_2>"); !ok || !slices.Equal(s.Token.Words, tk.Words) {
			t.Errorf("the name words of %s do not stand together", language)
		}
	}
}

// TestLabelFallback is T-2756: no language, and one with no column, write English; the labels that have no word in a
// language write the English one.
func TestLabelFallback(t *testing.T) {
	for _, language := range []token.Language{"", "pt", "EN"} {
		for _, c := range cells {
			if got := token.Label(c.kind, c.family, language); got != c.labels[0] {
				t.Errorf("Label(%s, %v, %q) = %q, want %q", c.kind, c.family, language, got, c.labels[0])
			}
		}
		if got := token.Person(language); got != "PERSON" {
			t.Errorf("Person(%q) = %q", language, got)
		}
	}
	for _, language := range languages {
		text := "TEXT"
		if language == "it" {
			text = "TESTO"
		}
		if got := token.Label("iban", false, language); got != "IBAN" {
			t.Errorf("Label(iban, %s) = %q", language, got)
		}
		if got := token.Label("text", false, language); got != text {
			t.Errorf("Label(text, %s) = %q, want %q", language, got, text)
		}
		if got := token.Label("other", false, language); got != "" {
			t.Errorf("a value of the kind other has the label %q", got)
		}
	}
}

// TestKinds is T-2756: the kinds of a stored value, sorted; a person is no stored kind.
func TestKinds(t *testing.T) {
	want := []string{"account", "address", "bank_account", "card", "coordinates", "date", "email", "iban",
		"id_code", "identity_document", "name", "network_address", "organization", "other", "phone", "place",
		"secret", "tax_code", "text", "url", "vat", "vehicle"}
	if got := token.Kinds(); !slices.Equal(got, want) {
		t.Errorf("Kinds() = %v, want %v", got, want)
	}
}

// TestTokensOfEarlierRelease is T-2756: tokens as release 0.7 wrote them are read to the values they named.
func TestTokensOfEarlierRelease(t *testing.T) {
	for _, c := range []struct {
		text   string
		person int
		kinds  []string
		number []int
	}{
		{"<NAME_1>", 0, []string{"name"}, []int{1}},
		{"<SURNAME_2>", 0, []string{"name"}, []int{2}},
		{"<NOME_1>", 0, []string{"name"}, []int{1}},
		{"<COGNOME_2>", 0, []string{"name"}, []int{2}},
		{"<PERSON_3>", 3, nil, nil},
		{"<PERSONA_4>", 4, nil, nil},
		{"<PERSON_3:NAME_1 SURNAME_2>", 3, []string{"name", "name"}, []int{1, 2}},
		{"<PERSONA_4:NOME_5 COGNOME_6>", 4, []string{"name", "name"}, []int{5, 6}},
		{"<ADDRESS_1>", 0, []string{"address"}, []int{1}},
		{"<INDIRIZZO_2>", 0, []string{"address"}, []int{2}},
		{"<EMAIL_1>", 0, []string{"email"}, []int{1}},
		{"<PHONE_1>", 0, []string{"phone"}, []int{1}},
		{"<TELEFONO_2>", 0, []string{"phone"}, []int{2}},
		{"<TAXCODE_1>", 0, []string{"tax_code"}, []int{1}},
		{"<CODICEFISCALE_2>", 0, []string{"tax_code"}, []int{2}},
		{"<IBAN_1>", 0, []string{"iban"}, []int{1}},
		{"<CARD_1>", 0, []string{"card"}, []int{1}},
		{"<CARTA_2>", 0, []string{"card"}, []int{2}},
		{"<VAT_1>", 0, []string{"vat"}, []int{1}},
		{"<PARTITAIVA_2>", 0, []string{"vat"}, []int{2}},
		{"<TEXT_1>", 0, []string{"text"}, []int{1}},
		{"<TESTO_2>", 0, []string{"text"}, []int{2}},
	} {
		s, ok := whole(c.text)
		if !ok || s.Token.Person != c.person || len(s.Token.Words) != len(c.kinds) {
			t.Errorf("%s is read as %+v", c.text, s.Token)
			continue
		}
		for i, w := range s.Token.Words {
			if kind, ok := token.Reserved(w.Label); !ok || kind != c.kinds[i] || w.Number != c.number[i] {
				t.Errorf("%s: word %d names the %s %d", c.text, i, kind, w.Number)
			}
		}
	}
}
