package main

import (
	"strings"
	"testing"
)

// valuesDoc is the minimal document with operations whose bodies are schemas with the given mark.
func valuesDoc(t *testing.T, mark string) string {
	t.Helper()
	schemas := strings.Replace(thingSchemas, "    ThingCreate:\n      type: object\n", "    ThingCreate:\n      type: object\n"+mark, 1)
	return withSchemas(t, schemas)
}

// TestCarriesValuesGenerated is the generator's half of T-1926: a request body schema marked x-pandokos-values
// gives its operation CarriesValues and its type the marker the router reads; every other one is as before; the
// mark anywhere else is refused.
func TestCarriesValuesGenerated(t *testing.T) {
	plain, err := generate(writeSpec(t, valuesDoc(t, "")))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "CarriesValues: true") || strings.Contains(string(plain), "carriesValues()") {
		t.Error("a document without the mark has it in its code")
	}
	marked, err := generate(writeSpec(t, valuesDoc(t, "      x-pandokos-values: true\n")))
	if err != nil {
		t.Fatal(err)
	}
	text := string(marked)
	if strings.Count(text, "CarriesValues: true") != 1 || !strings.Contains(text, `{ID: "createThing",`) {
		t.Error("not exactly one operation carries values")
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, `ID: "createThing"`) && !strings.Contains(line, "CarriesValues: true") {
			t.Error("createThing does not carry values")
		}
	}
	if !strings.Contains(text, "func (*ThingCreate) carriesValues()") || strings.Count(text, ") carriesValues()") != 1 {
		t.Error("the marker is not on the marked body alone")
	}

	for name, doc := range map[string]string{
		"a schema that is no request body": replaceOnce(t, valuesDoc(t, ""), "    Rate:\n      type: object\n", "    Rate:\n      type: object\n      x-pandokos-values: true\n"),
		"a member":                         replaceOnce(t, valuesDoc(t, ""), "name: {type: string, minLength: 1}\n        note: {type: string, maxLength: 5, x-pandokos-not-empty: true}", "name: {type: string, minLength: 1, x-pandokos-values: true}\n        note: {type: string, maxLength: 5, x-pandokos-not-empty: true}"),
	} {
		if _, err := generate(writeSpec(t, doc)); err == nil || !strings.Contains(err.Error(), "x-pandokos-values") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
