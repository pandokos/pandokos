package gateway

import "testing"

// TestEveryRouteHasATreatment is T-2031: a route added later cannot pass in clear by being forgotten.
func TestEveryRouteHasATreatment(t *testing.T) {
	seen := map[string]bool{}
	for name, adapter := range Families() {
		for _, op := range adapter.Operations() {
			seen[op.Name] = true
			switch row, ok := treatments[op.Name]; {
			case !ok:
				t.Errorf("%s %s has no row", name, op.Name)
			case row != treatProtect && row != treatRefuse:
				t.Errorf("%s: a row can protect or refuse, nothing else", op.Name)
			}
		}
	}
	for name := range treatments {
		if !seen[name] {
			t.Errorf("a row for %s, which no route has", name)
		}
	}
}
