package psadmin

import (
	"context"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

func declared(in []adminapi.DeclaredPerson) []scope.Person {
	out := make([]scope.Person, len(in))
	for i, p := range in {
		x := scope.Person{ID: p.ID, Phones: p.Phones, Emails: p.Emails, Addresses: p.Addresses, TaxCodes: p.TaxCodes, IBAN: p.Ibans}
		for _, n := range p.Names {
			x.Names = append(x.Names, scope.Name{Text: n.Text, Given: n.Given, Family: n.Family})
		}
		for _, v := range p.Others {
			x.Others = append(x.Others, scope.Value{Label: v.Label, Text: v.Value})
		}
		out[i] = x
	}
	return out
}

// personNames are people as an audit row names them.
func personNames(numbers []int) []string {
	out := make([]string, len(numbers))
	for i, n := range numbers {
		out[i] = "PERSON_" + strconv.Itoa(n)
	}
	return out
}

// RegisterPeople serves registerPeople.
func (s *Server) RegisterPeople(ctx context.Context, in adminapi.RegisterPeopleInput) (*adminapi.RegisterResponse, error) {
	return run(ctx, s, "register", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.RegisterResponse, error) {
		people := declared(in.Body.People)
		// The rules of a declared person need no stored scope: an empty one refuses before anything is read.
		if _, _, err := (&scope.State{Lists: s.lists()}).Register(people); err != nil {
			return nil, err
		}
		name := in.Body.Scope
		var report scope.RegisterReport
		err := again(func() error {
			state, meta, err := s.o.Store.Read(ctx, t, name)
			if err != nil {
				return err
			}
			takenFor := map[int]int{} // of the similar words the declaration ends
			compute := func(state *scope.State, meta psstore.Meta) (scope.Plan, error) {
				if err := meta.Retired(); err != nil {
					return scope.Plan{}, err
				}
				state.Lists = s.lists()
				plan, rep, err := state.Register(people)
				if err != nil {
					return scope.Plan{}, err
				}
				report = rep
				clear(takenFor)
				for _, n := range plan.Cleared {
					takenFor[n] = state.TakenFor(n)
				}
				return plan, nil
			}
			p, err := compute(state, meta)
			if err != nil {
				return err
			}
			if !p.Changes() {
				if len(p.Used) == 0 {
					return nil
				}
				return s.o.Store.TouchUsed(ctx, t, meta, p.Used)
			}
			_, _, err = s.o.Store.Write(ctx, t, name, meta, true, compute, func(ctx context.Context, tx store.Tx, m psstore.Meta, p scope.Plan) error {
				numbers := make([]int, len(report.People))
				for i, x := range report.People {
					numbers[i] = x.Number
				}
				if err := s.record(ctx, tx, t, "pseudonymization.register", resourceScope, m.ID, map[string]any{
					"people": personNames(numbers), "entries_created": report.EntriesCreated}); err != nil {
					return err
				}
				for _, n := range p.Cleared {
					if err := s.record(ctx, tx, t, "pseudonymization.similar_word", resourceScope, m.ID,
						map[string]any{"word": n, "taken_for": takenFor[n], "cause": "declared"}); err != nil {
						return err
					}
				}
				return nil
			})
			return err
		})
		if err != nil {
			return nil, err
		}
		out := &adminapi.RegisterResponse{Scope: name, People: []adminapi.RegisteredPerson{}, EntriesCreated: report.EntriesCreated}
		for _, p := range report.People {
			out.People = append(out.People, adminapi.RegisteredPerson{ID: p.ID, Person: p.Number, Created: p.Created})
		}
		return out, nil
	})
}

// RemovePeople serves removePeople.
func (s *Server) RemovePeople(ctx context.Context, in adminapi.RemovePeopleInput) (*adminapi.RemoveResponse, error) {
	return run(ctx, s, "remove", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.RemoveResponse, error) {
		name := in.Body.Scope
		removed := 0
		err := again(func() error {
			state, meta, err := s.o.Store.Read(ctx, t, name)
			if err != nil {
				return err
			}
			if !meta.Exists {
				return psstore.ErrNotFound
			}
			var numbers []int
			compute := func(state *scope.State, meta psstore.Meta) (scope.Plan, error) {
				if err := meta.Retired(); err != nil {
					return scope.Plan{}, err
				}
				plan, n := state.Remove(in.Body.People)
				removed = n
				numbers = numbers[:0]
				for _, id := range plan.Removed {
					numbers = append(numbers, state.PersonNumber(id))
				}
				return plan, nil
			}
			p, err := compute(state, meta)
			if err != nil || !p.Changes() {
				return err
			}
			_, _, err = s.o.Store.Write(ctx, t, name, meta, false, compute, func(ctx context.Context, tx store.Tx, m psstore.Meta, _ scope.Plan) error {
				return s.record(ctx, tx, t, "pseudonymization.remove", resourceScope, m.ID,
					map[string]any{"people": personNames(numbers), "entries_created": 0})
			})
			return err
		})
		if err != nil {
			return nil, err
		}
		return &adminapi.RemoveResponse{Removed: removed}, nil
	})
}
