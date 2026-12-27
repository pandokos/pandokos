package psadmin

import (
	"context"
	"slices"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// maxErasedValue bounds a value to erase, in bytes.
const maxErasedValue = 512

// selection checks the selector of an erasure: exactly one of its four.
func selection(in adminapi.EraseRequest) (sel scope.Selector, kind string, err error) {
	sel.Holding = detect.Holding
	n := 0
	if len(in.People) > 0 {
		sel.People, kind, n = in.People, "people", n+1
	}
	if len(in.Values) > 0 {
		for i, v := range in.Values {
			if len(v.Text) > maxErasedValue {
				return sel, "", invalid("values["+strconv.Itoa(i)+"].text", "length must be at most 512 bytes")
			}
			sel.Values = append(sel.Values, scope.Value{Kind: canon.Kind(v.Kind), Text: v.Text})
		}
		kind, n = "values", n+1
	}
	if len(in.Tokens) > 0 {
		sel.Tokens, kind, n = in.Tokens, "tokens", n+1
	}
	if in.All {
		sel.All, kind, n = true, "all", n+1
	}
	if n != 1 {
		return sel, "", invalid("body", "needs exactly one of people, values, tokens and all")
	}
	return sel, kind, nil
}

// plan computes an erasure by people, values or tokens over the states of the scopes, the named one first. A token
// is read in the named scope alone, since a number means something only there; the values it names are then erased
// in every scope. A person is looked for in each scope, with its values in the others. unmatched are the positions
// that matched nothing in any scope.
// The end of the call is looked at before each scope, since the group is locked meanwhile.
func plan(ctx context.Context, sel scope.Selector, states []*scope.State) (plans []scope.Plan, reports []scope.EraseReport, unmatched []int, err error) {
	var keys []scope.Key
	switch {
	case len(sel.People) > 0:
		// Each key once: the scopes of a group often hold the same values, and each scope reads them all.
		seen := map[scope.Key]bool{}
		for _, st := range states {
			for _, k := range st.Keys(sel) {
				if !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
	case len(sel.Tokens) > 0:
		keys = states[0].Keys(sel)
	}
	missed := map[int]int{}
	asked := 0
	for i, st := range states {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		one := sel
		switch {
		case len(sel.People) > 0:
			one.Keys = keys
		case len(sel.Tokens) > 0 && i > 0:
			one = scope.Selector{Keys: keys, Holding: sel.Holding}
		}
		p, rep, err := st.Erase(one)
		if err != nil {
			return nil, nil, nil, err
		}
		plans, reports = append(plans, p), append(reports, rep)
		if len(sel.Tokens) == 0 || i == 0 {
			asked++
			for _, at := range rep.Unmatched {
				missed[at]++
			}
		}
	}
	unmatched = []int{}
	for at := range max(len(sel.People), len(sel.Values), len(sel.Tokens)) {
		if missed[at] == asked {
			unmatched = append(unmatched, at)
		}
	}
	return plans, reports, unmatched, nil
}

// members are the scopes of a group with the named one first.
func members(g *psstore.Group) []psstore.Meta {
	out := []psstore.Meta{g.Named(0)}
	for _, m := range g.Members() {
		if m.ID != out[0].ID {
			out = append(out, m)
		}
	}
	return out
}

// lost is what one scope lost in an erasure.
type lost struct {
	scope           psstore.Meta
	entries, people int
}

// eraseSelected erases people, values or tokens from every scope of the group.
func eraseSelected(ctx context.Context, g *psstore.Group, sel scope.Selector) (out []lost, unmatched []int, err error) {
	scopes := members(g)
	states := make([]*scope.State, len(scopes))
	for i, m := range scopes {
		if states[i], err = g.State(ctx, m.ID); err != nil {
			return nil, nil, err
		}
	}
	plans, reports, unmatched, err := plan(ctx, sel, states)
	if err != nil {
		return nil, nil, err
	}
	for i, m := range scopes {
		if err := g.Apply(ctx, m.ID, plans[i]); err != nil {
			return nil, nil, err
		}
		if reports[i].Entries+reports[i].People > 0 {
			out = append(out, lost{m, reports[i].Entries, reports[i].People})
		}
	}
	return out, unmatched, nil
}

// eraseEverything erases the named scope whole, and with a scope that is not retired those retired into it.
func eraseEverything(ctx context.Context, g *psstore.Group) (out []lost, unmatched []int, err error) {
	erased, err := g.EraseAll(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range erased {
		// A scope erased whole loses its name, if it had nothing else to lose.
		if m.Entries+m.People > 0 || !m.Erased {
			out = append(out, lost{m, m.Entries, m.People})
		}
	}
	return out, []int{}, nil
}

// EraseValues serves eraseValues: over the group of the scope, under its locks.
func (s *Server) EraseValues(ctx context.Context, in adminapi.EraseValuesInput) (*adminapi.EraseResponse, error) {
	return run(ctx, s, "erase", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.EraseResponse, error) {
		sel, selector, err := selection(in.Body)
		if err != nil {
			return nil, err
		}
		var out *adminapi.EraseResponse
		err = s.o.Store.Group(ctx, t, []string{in.Body.Scope}, sel.All, func(ctx context.Context, g *psstore.Group) error {
			var scopes []lost
			var unmatched []int
			var err error
			if sel.All {
				scopes, unmatched, err = eraseEverything(ctx, g)
			} else {
				scopes, unmatched, err = eraseSelected(ctx, g, sel)
			}
			if err != nil {
				return err
			}
			out = &adminapi.EraseResponse{Scopes: []adminapi.ErasedScope{}, Unmatched: unmatched}
			named := g.Named(0).ID
			// The named scope leads the answer.
			slices.SortStableFunc(scopes, func(a, b lost) int {
				switch named {
				case a.scope.ID:
					return -1
				case b.scope.ID:
					return 1
				}
				return 0
			})
			for _, x := range scopes {
				name := x.scope.Name
				if x.scope.ID == named {
					name = in.Body.Scope
				}
				out.Scopes = append(out.Scopes, adminapi.ErasedScope{Scope: name, Entries: x.entries, People: x.people})
				g.Record(func(ctx context.Context, tx store.Tx) error {
					return s.record(ctx, tx, t, "pseudonymization.erase", resourceScope, x.scope.ID, map[string]any{
						"selector": selector, "entries": x.entries, "people": x.people, "cause": "requested"})
				})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	})
}
