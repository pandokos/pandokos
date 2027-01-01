package apitest

import "github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"

// RecognizerCatalogue stands for the recognizer in use as the administration API knows it: what it lists, and whether any
// catalogue was read. A test sets it before the server is asked.
type RecognizerCatalogue struct {
	Value recognizer.Catalogue
	Held  bool
}

// Catalogue gives what is held.
func (c *RecognizerCatalogue) Catalogue() (recognizer.Catalogue, bool) {
	if !c.Held {
		return recognizer.Catalogue{}, false
	}
	return c.Value, true
}

// NewRecognizerCatalogue is a catalogue that was read: every kind of the contract, in five languages and five countries; the
// tax code and the VAT number are national, each in its own countries.
func NewRecognizerCatalogue() *RecognizerCatalogue {
	kinds := map[string]recognizer.KindInfo{}
	for _, k := range []string{"account", "address", "bank_account", "card", "coordinates", "date", "email", "id_code",
		"identity_document", "network_address", "organization", "person", "phone", "place", "secret", "tax_code", "url",
		"vat", "vehicle"} {
		kinds[k] = recognizer.KindInfo{Level: "declared"}
	}
	kinds["person"] = recognizer.KindInfo{Level: "measured", Measured: []recognizer.Pair{{Language: "it", Country: "IT"}}}
	kinds["tax_code"] = recognizer.KindInfo{Level: "declared", Countries: []string{"DE", "ES", "FR", "IT", "US"}}
	kinds["vat"] = recognizer.KindInfo{Level: "declared", Countries: []string{"DE", "ES", "FR", "IT"}}
	return &RecognizerCatalogue{Held: true, Value: recognizer.Catalogue{Digest: "sha256:invented",
		Languages: map[string]recognizer.Language{"de": {}, "en": {}, "es": {}, "fr": {}, "it": {Roles: true, Similar: true}}, Countries: []string{"DE", "ES", "FR", "IT", "US"}, Kinds: kinds}}
}
