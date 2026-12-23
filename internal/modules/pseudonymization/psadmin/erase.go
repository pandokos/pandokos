package psadmin

import (
	"context"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// maxErasedValue bounds a value to erase, in bytes.
const maxErasedValue = 512

// selection checks the selector of an erasure: exactly one of its four.
func selection(in adminapi.EraseRequest) (sel scope.Selector, kind string, err error) {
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

// erasure is what one erasure does to each scope it looks into.
type erasure struct {
	scopes    []Meta
	plans     []scope.Plan
	reports   []scope.EraseReport
	unmatched []int // the positions that matched nothing in any scope
}

// plan computes an erasure over the states of the scopes, the named one first. A token is read in the named scope
// alone, since a number means something only there; the values it names are then erased in every scope. A person is
// looked for in each scope, with its values in the others.
func plan(sel scope.Selector, scopes []Meta, states []*scope.State) (erasure, error) {
	out := erasure{scopes: scopes, unmatched: []int{}}
	var keys []scope.Key
	switch {
	case len(sel.People) > 0:
		for _, st := range states {
			keys = append(keys, st.Keys(sel)...)
		}
	case len(sel.Tokens) > 0:
		keys = states[0].Keys(sel)
	}
	missed := map[int]int{}
	asked := 0
	for i, st := range states {
		one := sel
		switch {
		case len(sel.People) > 0:
			one.Keys = keys
		case len(sel.Tokens) > 0 && i > 0:
			one = scope.Selector{Keys: keys}
		}
		p, rep, err := st.Erase(one)
		if err != nil {
			return erasure{}, err
		}
		out.plans, out.reports = append(out.plans, p), append(out.reports, rep)
		if len(sel.Tokens) == 0 || i == 0 {
			asked++
			for _, at := range rep.Unmatched {
				missed[at]++
			}
		}
	}
	for at := range max(len(sel.People), len(sel.Values), len(sel.Tokens)) {
		if missed[at] == asked {
			out.unmatched = append(out.unmatched, at)
		}
	}
	return out, nil
}

// EraseValues serves eraseValues: over the group of the scope, under its locks.
func (s *Server) EraseValues(ctx context.Context, in adminapi.EraseValuesInput) (*adminapi.EraseResponse, error) {
	return run(ctx, s, "erase", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.EraseResponse, error) {
		sel, selector, err := selection(in.Body)
		if err != nil {
			return nil, err
		}
		var out *adminapi.EraseResponse
		err = s.o.Store.Group(ctx, t, []string{in.Body.Scope}, sel.All, func(tx store.Tx, group []Meta) error {
			out = &adminapi.EraseResponse{Scopes: []adminapi.ErasedScope{}}
			if len(group) == 0 || !group[0].Exists {
				return ErrNotFound
			}
			scopes := group
			// Everything, under a retired name, is what that scope issued and no more.
			if sel.All && group[0].RetiredInto != "" {
				scopes = group[:1]
			}
			states := make([]*scope.State, len(scopes))
			for i, m := range scopes {
				st, err := s.o.Store.Load(ctx, tx, t, m)
				if err != nil {
					return err
				}
				st.Lists = s.o.Lists
				states[i] = st
			}
			e, err := plan(sel, scopes, states)
			if err != nil {
				return err
			}
			out.Unmatched = e.unmatched
			for i, m := range e.scopes {
				rep, p := e.reports[i], e.plans[i]
				if changes(p) {
					if err := s.o.Store.Save(ctx, tx, t, m, p); err != nil {
						return err
					}
				}
				// A scope erased whole loses its name, if it had nothing else to lose.
				if rep.Entries+rep.People == 0 && (!sel.All || m.Erased) {
					continue
				}
				name := m.Name
				if i == 0 {
					name = in.Body.Scope
				}
				out.Scopes = append(out.Scopes, adminapi.ErasedScope{Scope: name, Entries: rep.Entries, People: rep.People})
				if err := s.record(ctx, tx, t, "pseudonymization.erase", resourceScope, m.ID, map[string]any{
					"selector": selector, "entries": rep.Entries, "people": rep.People, "cause": "requested"}); err != nil {
					return err
				}
			}
			if sel.All {
				return s.o.Store.EraseNames(ctx, tx, t, e.scopes)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	})
}
