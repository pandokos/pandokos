package pseudonymization_test

import (
	"testing"
)

// The scopes of a group can keep their values differently. An erasure by people or by tokens reaches the values in
// all of them: each scope derives the keys as it keeps them.
func TestEraseAcrossRestoreModes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		what         string
		from, to     string // the restore modes of the retired scope and of the named one
		byToken      bool
		declaredHere string // where the person is declared
	}{
		{"people, normalized into an exact scope", "exact", "normalized", false, "named"},
		{"tokens, normalized into an exact scope", "exact", "normalized", true, "named"},
		{"people, exact into a normalized scope", "normalized", "exact", false, "named"},
		{"tokens, exact into a normalized scope", "normalized", "exact", true, "named"},
	} {
		w := newWorld(t).detecting(t)
		w.rec.people("Mario Zanetti")
		w.must(t, "/scopes/configure", obj{"scope": "old", "restore": c.from}, nil)
		w.must(t, "/scopes/configure", obj{"scope": "new", "restore": c.to}, nil)
		kept := w.protected(t, "old", "scrive Mario Zanetti")
		w.register(t, "new", person("c1", "Mario Zanetti"))
		named := w.protected(t, "new", "scrive Mario Zanetti")
		w.retire(t, "old", "new")

		selector := obj{"people": []string{"c1"}}
		if c.byToken {
			// The token of a declared person is that of its words.
			selector = obj{"tokens": tokensIn(named)}
		}
		out := w.erase(t, "new", selector)
		if len(out.Scopes) != 2 || len(out.Unmatched) != 0 {
			t.Errorf("%s: %d scopes lost something, unmatched %v; want both scopes", c.what, len(out.Scopes), out.Unmatched)
		}
		for _, one := range []struct{ scope, text string }{{"new", named}, {"old", kept}} {
			if got := w.restored(t, one.scope, one.text); got != one.text {
				t.Errorf("%s: a value of the scope %s is still restored", c.what, one.scope)
			}
		}
	}
}
