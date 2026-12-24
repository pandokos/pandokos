package psdeclare

import "testing"

// A document that says nothing of the scope asks for one, and what is exported says it either way.
func TestScopeRequiredInDocuments(t *testing.T) {
	t.Parallel()
	off := false
	for _, c := range []struct {
		written *bool
		want    bool
	}{{nil, true}, {&off, false}} {
		p := Policy{Name: "a", ScopeRequired: c.written}.policy()
		if p.ScopeRequired != c.want {
			t.Errorf("read as %v, want %v", p.ScopeRequired, c.want)
		}
		if out := written(&p); out.ScopeRequired == nil || *out.ScopeRequired != c.want {
			t.Errorf("written as %v, want %v", out.ScopeRequired, c.want)
		}
	}
}
