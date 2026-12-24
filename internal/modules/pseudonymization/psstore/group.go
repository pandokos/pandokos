package psstore

// The transactions that change several scopes at once: erasing and retiring lock the whole group of the scopes they
// name, which is those scopes, the successor of a retired one, and every scope retired into any of them.

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// MaxGroup is the most scopes of a group, the successor included: erasing and retiring change all of it in one
// transaction, under the time of an operation.
const MaxGroup = 1000

// Group is a set of scopes that one transaction holds locked. It lives as long as the function it is given to.
type Group struct {
	s        *Store
	tx       store.Tx
	q        *queries.Queries
	t        tenant.ID
	settings bool
	names    []string
	named    []string // the identifiers of the scopes of names, in their order
	rows     map[string]scopeRow
	order    []string
	loaded   map[string]*loaded
	records  []func(context.Context, store.Tx) error
}

// Named is the scope of the i-th name of the group.
func (g *Group) Named(i int) Meta { return metaOf(g.rows[g.named[i]]) }

// Members are every scope the group holds, in the order of id.
func (g *Group) Members() []Meta {
	out := make([]Meta, len(g.order))
	for i, id := range g.order {
		out[i] = metaOf(g.rows[id])
	}
	return out
}

// State is what a scope of the group holds, read under the locks.
func (g *Group) State(ctx context.Context, id string) (*scope.State, error) {
	l, err := g.load(ctx, id)
	if err != nil {
		return nil, err
	}
	return l.state, nil
}

func (g *Group) load(ctx context.Context, id string) (*loaded, error) {
	if l := g.loaded[id]; l != nil {
		return l, nil
	}
	row, ok := g.rows[id]
	if !ok {
		return nil, ErrNotFound
	}
	r, err := readRows(ctx, g.q, row)
	if err != nil {
		return nil, err
	}
	l, err := g.s.build(ctx, g.t, r)
	if err != nil {
		return nil, err
	}
	g.loaded[id] = l
	return l, nil
}

// Apply writes a plan made from the State of a scope of the group. A plan that changes nothing writes nothing.
func (g *Group) Apply(ctx context.Context, id string, p scope.Plan) error {
	if empty(p) {
		return nil
	}
	l, err := g.load(ctx, id)
	if err != nil {
		return err
	}
	delete(g.loaded, id) // a second plan is made from what this one left
	row := g.rows[id]
	if row.Name == nil { // an erased scope holds nothing, and only its own name may put it back
		return errStale
	}
	return g.s.apply(ctx, g.tx, g.t, row, *row.Name, l, p)
}

// Record adds what writes the audit rows of the change. It runs after every write of the group, so that the
// tenant's audit log is the last thing the transaction locks.
func (g *Group) Record(fn func(context.Context, store.Tx) error) { g.records = append(g.records, fn) }

// EraseAll erases whole the first scope named, and with it, when it is not retired, every scope retired into it,
// which takes the group apart. A scope that issued a number, and a retired one erased alone, keeps its row and the
// fingerprint of its name; another is deleted. It returns the scopes it erased as they were. The group must have
// been made with the settings row locked.
func (g *Group) EraseAll(ctx context.Context) ([]Meta, error) {
	if !g.settings {
		return nil, errors.New("psstore: a scope is erased whole with the settings locked")
	}
	target := g.rows[g.named[0]]
	ids := []string{g.named[0]}
	whole := !target.RetiredInto.Valid
	if whole {
		for _, id := range g.order {
			if g.rows[id].RetiredInto == target.ID {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
	}
	erased := make([]Meta, 0, len(ids))
	var retired []queries.UUID
	for _, id := range ids {
		row := g.rows[id]
		erased = append(erased, metaOf(row))
		if whole && row.RetiredInto.Valid {
			retired = append(retired, row.ID)
		}
		if _, err := g.q.LockScopeEntries(ctx, row.ID); err != nil {
			return nil, err
		}
		if err := g.q.DeleteScopeLinks(ctx, row.ID); err != nil {
			return nil, err
		}
		if err := g.q.DeleteScopeEntries(ctx, row.ID); err != nil {
			return nil, err
		}
		if err := g.q.DeleteScopePeople(ctx, row.ID); err != nil {
			return nil, err
		}
		delete(g.loaded, id)
	}
	if len(retired) > 0 {
		if err := g.q.LeaveGroup(ctx, retired); err != nil {
			return nil, err
		}
	}

	var keep []scopeRow
	var names []vault.Value
	for _, id := range ids {
		row := g.rows[id]
		counted, err := g.q.HasCounter(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		if !counted && (whole || !row.RetiredInto.Valid) {
			if err := g.q.DeleteScope(ctx, row.ID); err != nil {
				return nil, err
			}
			if err := g.q.UncountScope(ctx); err != nil {
				return nil, err
			}
			continue
		}
		keep = append(keep, row)
		if row.Name != nil {
			names = append(names, vault.Value{Index: nameMessage(*row.Name)})
		}
	}
	var lookups []vault.SealedValue
	if len(names) > 0 {
		batch, err := g.s.seal(ctx, g.tx, g.t, names)
		if err != nil {
			return nil, err
		}
		lookups = batch.Values
		if err := g.q.SetNameKeyVersion(ctx, batch.KeyVersion); err != nil {
			return nil, err
		}
	}
	for _, row := range keep {
		var lookup []byte
		if row.Name != nil {
			lookup, lookups = lookups[0].Fingerprint, lookups[1:]
		}
		if err := g.q.EraseScope(ctx, queries.EraseScopeParams{ID: row.ID, Lookup: lookup}); err != nil {
			return nil, err
		}
	}
	return erased, nil
}

// Retire retires the first scope named into the second: the first and every scope retired into it answer for the
// second from then on. A successor that was erased whole takes back the name of the request. It returns how many
// scopes were pointed at the successor. Either scope being retired is a RetiredError, and both being one is
// ErrInvalidState; a group of more than MaxGroup scopes is ErrGroupLimit.
func (g *Group) Retire(ctx context.Context) (moved int, err error) {
	from, into := g.rows[g.named[0]], g.rows[g.named[1]]
	for _, i := range []int{0, 1} {
		if err := g.Named(i).Retired(); err != nil {
			return 0, err
		}
	}
	if from.ID == into.ID {
		return 0, ErrInvalidState
	}
	// Neither scope is retired, so what the locks hold is the group that results.
	if len(g.order) > MaxGroup {
		return 0, ErrGroupLimit
	}
	ids := []queries.UUID{from.ID}
	for _, id := range g.order {
		if g.rows[id].RetiredInto == from.ID {
			ids = append(ids, g.rows[id].ID)
		}
	}
	if err := g.q.RetireScopes(ctx, queries.RetireScopesParams{RetiredInto: into.ID, ID: ids}); err != nil {
		return 0, err
	}
	if into.Name == nil {
		return len(ids), g.q.NameScope(ctx, queries.NameScopeParams{ID: into.ID, Name: g.names[1]})
	}
	return len(ids), g.q.RaiseScopeVersion(ctx, into.ID)
}

// members finds the scopes named and their group, as one moment holds it.
func members(ctx context.Context, q *queries.Queries, keys []nameKey) (named []string, rows map[string]scopeRow, order []string, err error) {
	rows = map[string]scopeRow{}
	roots := map[queries.UUID]bool{}
	for _, k := range keys {
		row, err := find(ctx, q, k)
		if err != nil {
			return nil, nil, nil, err
		}
		if row == nil {
			return nil, nil, nil, ErrNotFound
		}
		named = append(named, row.ID.String())
		roots[row.ID] = true
		if row.RetiredInto.Valid {
			roots[row.RetiredInto] = true
		}
	}
	group, err := q.ScopeGroup(ctx, slices.Collect(maps.Keys(roots)))
	if err != nil {
		return nil, nil, nil, err
	}
	for _, m := range group {
		got, err := q.GetScope(ctx, m.ID)
		if errors.Is(err, store.ErrNoRows) {
			return nil, nil, nil, errStale
		}
		if err != nil {
			return nil, nil, nil, err
		}
		id := m.ID.String()
		rows[id], order = scopeRow(got), append(order, id)
	}
	for _, id := range named {
		if _, ok := rows[id]; !ok {
			return nil, nil, nil, errStale
		}
	}
	return named, rows, order, nil
}

// Group runs fn in a transaction that holds the locks of the whole group of the scopes named, taken in the order of
// id, and reads the set again: a set that changed rolls the transaction back and a new one tries, then ErrBusy.
// With settings the tenant's settings row is locked before any scope. A name with no scope is ErrNotFound. fn may
// run more than once.
func (s *Store) Group(ctx context.Context, t tenant.ID, names []string, settings bool, fn func(context.Context, *Group) error) error {
	s.Warm(ctx, t)
	return s.repeatedly(ctx, func() error {
		keys := make([]nameKey, len(names))
		for i, name := range names {
			k, err := s.nameKey(ctx, t, name)
			if err != nil {
				return err
			}
			keys[i] = k
		}
		return s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
			if err := queries.New(tx).SetLockTimeout(ctx); err != nil {
				return err
			}
			q := queries.New(tx)
			if settings {
				if _, err := q.LockSettings(ctx, uuidOf(t.String())); err != nil {
					return err
				}
			}
			_, _, before, err := members(ctx, q, keys)
			if err != nil {
				return err
			}
			ids := make([]queries.UUID, len(before))
			for i, id := range before {
				ids[i] = uuidOf(id)
			}
			start := time.Now()
			locked, err := q.LockScopes(ctx, ids)
			if s.lockWait != nil {
				s.lockWait(ctx, time.Since(start))
			}
			if err != nil {
				return err
			}
			if len(locked) != len(ids) {
				return errStale
			}
			named, rows, order, err := members(ctx, q, keys)
			if err != nil {
				return err
			}
			if !slices.Equal(before, order) {
				return errStale
			}
			g := &Group{s: s, tx: tx, q: q, t: t, settings: settings, names: names, named: named, rows: rows,
				order: order, loaded: map[string]*loaded{}}
			if err := fn(ctx, g); err != nil {
				return err
			}
			for _, record := range g.records {
				if err := record(ctx, tx); err != nil {
					return err
				}
			}
			return nil
		})
	})
}
