package pseudonymization_test

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

// A group holds at most 1,000 scopes, since erase and retire work on all of it in one transaction; and an erasure
// in a group of that size ends well within the time of an operation. It measures a time, so it runs beside no other
// test of the package.
func TestGroupOfTheMostScopes(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a thousand scopes")
	}
	w := newWorld(t)
	declare := func(name string) {
		p := person("c1", "Mario Rossi")
		p["emails"] = []string{"mario.rossi@example.com"}
		p["phones"] = []string{"333 000 0000"}
		w.register(t, name, p)
	}
	declare("last")
	for i := range 998 {
		declare("old-" + strconv.Itoa(i))
	}
	// What a thousand retirements would leave, without their thousand calls.
	w.exec(t, `UPDATE pandokos.pseudonymization_scope SET retired_into = $2::uuid, version = version + 1
		WHERE tenant_id = $1::uuid AND name LIKE 'old-%'`, w.tid, w.scopeID(t, "last"))

	declare("one")
	declare("more")
	w.retire(t, "one", "last")
	start := time.Now()
	refused(t, "the scope 1,001 of a group", w.post(t, "/scopes/retire", obj{"scope": "more", "into": "last"}),
		http.StatusConflict, "scope_limit_reached")
	t.Logf("retire refused in %v", time.Since(start))
	if d := w.describe(t, "more"); d.RetiredInto != nil {
		t.Error("a refused retirement retired the scope")
	}

	start = time.Now()
	out := w.erase(t, "last", obj{"people": []string{"c1"}})
	took := time.Since(start)
	t.Logf("erase of a person in 1,000 scopes: %v", took)
	if len(out.Scopes) != 1000 {
		t.Errorf("%d scopes lost something, want 1,000", len(out.Scopes))
	}
	if took > 20*time.Second {
		t.Errorf("erase took %v", took)
	}
}
