package repo

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// TestOneListOfKinds is T-R279: the API, the labels, the two checks of migration 0056 and the modules of the
// recognizer name the same nineteen kinds of personal data.
func TestOneListOfKinds(t *testing.T) {
	// group is the first group of the expression in the file.
	group := func(file, expression string) string {
		m := regexp.MustCompile(expression).FindStringSubmatch(read(t, file))
		if m == nil {
			t.Fatalf("%s has no %s", file, expression)
		}
		return m[1]
	}
	// quoted are the words in quotes of s, sorted, but those that are not kinds of a policy.
	quoted := func(s string, but ...string) []string {
		var out []string
		for _, m := range regexp.MustCompile(`['"]([a-z_]+)['"]`).FindAllStringSubmatch(s, -1) {
			if !slices.Contains(but, m[1]) {
				out = append(out, m[1])
			}
		}
		slices.Sort(out)
		return out
	}

	var api []string
	for _, k := range strings.Split(group("api/openapi/admin.v1.yaml", `PseudonymizationPolicyKind: \{type: string, enum: \[([^\]]*)\]`), ",") {
		api = append(api, strings.TrimSpace(k))
	}
	slices.Sort(api)
	if len(api) != 19 {
		t.Fatalf("the API names %d kinds: %v", len(api), api)
	}

	// A stored value is a name word where a finding is a person; iban and text are stored and never found, and a
	// value of the kind other has a label of its own.
	stored := []string{"iban", "text", "other"}
	var labels []string
	for _, k := range token.Kinds() {
		if k != "name" && !slices.Contains(stored, k) {
			labels = append(labels, k)
		}
	}
	if token.Label("person", false, token.English) != "" {
		labels = append(labels, "person")
	}
	slices.Sort(labels)

	const migration = "internal/modules/pseudonymization/migrations/sql/0056_recognition_kinds.sql"
	entry := quoted(group(migration, `pseudonymization_entry_kind_valid CHECK \(kind IN \(([^)]*)\)`), append(stored, "name")...)
	entry = append(entry, "person")
	slices.Sort(entry)

	// The recognizer declares its kinds and, apart, those that exist only with a country.
	modules := append(quoted(group("recognizer/app/model.py", `(?ms)^KINDS = \{(.*?)^\}`)), // the keys are in lower case
		quoted(group("recognizer/app/modules.py", `(?m)^NATIONAL = \(([^)]*)\)`))...)
	slices.Sort(modules)

	for where, kinds := range map[string][]string{
		"the rows of token":             labels,
		"the check of a policy":         quoted(group(migration, `kinds <@ ARRAY\[([^\]]*)\]`), "name", "iban"),
		"the check of a stored value":   entry,
		"the modules of the recognizer": modules,
	} {
		if !slices.Equal(kinds, api) {
			t.Errorf("%s: %v, the API: %v", where, kinds, api)
		}
	}
}
