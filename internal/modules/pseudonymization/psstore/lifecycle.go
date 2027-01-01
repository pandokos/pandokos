package psstore

// What the module's lifecycle asks of the store: the deletion of a tenant, and the removal of unused entries. Both
// run with the worker's role, which reads no sealed value.

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// ExpireBatch is the most entries one pass over a scope deletes, the words taken for them apart.
const ExpireBatch = 1000

// EraseTenant deletes at most batch rows of the vault of the tenant of the session, in the order in which no key is
// left pointing at nothing, and returns how many are left, counted no further than batch in each table. It is the
// module's Lifecycle.Erase.
func EraseTenant(ctx context.Context, tx store.Tx, batch int) (int64, error) {
	q := queries.New(tx)
	left := int64(min(max(batch, 0), math.MaxInt32))
	// A step runs only when the one before has nothing left: it deleted fewer rows than it could.
	for _, step := range []func(context.Context, int32) (int64, error){
		q.EraseBindings, q.ErasePolicies, q.EraseExemptDays, q.EraseLinks, q.EraseAliases, q.EraseEntries, q.ErasePeople, q.EraseCounters, q.EraseRetiredScopes, q.EraseScopes,
		func(ctx context.Context, _ int32) (int64, error) { return q.EraseSettings(ctx) },
	} {
		if left <= 0 {
			break
		}
		n, err := step(ctx, int32(left)) //nolint:gosec // bounded above
		if err != nil {
			return 0, err
		}
		left -= n
	}
	return q.CountVaultUpTo(ctx, int32(min(max(batch, 0), math.MaxInt32))) //nolint:gosec // bounded above
}

// RetentionDays is after how many days without use the entries of a tenant are removed; 0 is never.
func (s *Store) RetentionDays(ctx context.Context, t tenant.ID) (days int, err error) {
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		n, err := queries.New(tx).GetRetention(ctx)
		if errors.Is(err, store.ErrNoRows) {
			return nil
		}
		if n != nil {
			days = int(*n)
		}
		return err
	})
	return days, err
}

// UnusedScopes are the identifiers of the scopes with an entry not used for more than days.
func (s *Store) UnusedScopes(ctx context.Context, t tenant.ID, days int) (out []string, err error) {
	if days < 1 {
		return nil, nil
	}
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		ids, err := queries.New(tx).ListUnusedScopes(ctx, int32(days)) //nolint:gosec // bounded by the table
		for _, id := range ids {
			out = append(out, id.String())
		}
		return err
	})
	return out, err
}

// Expire removes at most a batch of the unused entries of a scope, under its lock, with what a deleted entry takes
// with it: a declared name that loses a word stops being a name and its other words stay with the person, and the
// words taken for a deleted word go too. It returns how many entries it deleted; ErrBusy leaves the scope for the
// next pass.
func (s *Store) Expire(ctx context.Context, t tenant.ID, scopeID string, days int) (deleted int, err error) {
	if days < 1 {
		return 0, nil
	}
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		if err := queries.New(tx).SetLockTimeout(ctx); err != nil {
			return err
		}
		q := queries.New(tx)
		id := uuidOf(scopeID)
		if _, err := q.LockScope(ctx, id); errors.Is(err, store.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		n := int32(days) //nolint:gosec // bounded by the table
		candidates, err := q.ListUnusedEntries(ctx, queries.ListUnusedEntriesParams{ScopeID: id, Days: n, Batch: ExpireBatch})
		if err != nil || len(candidates) == 0 {
			return err
		}
		locked, err := q.LockExpiring(ctx, queries.LockExpiringParams{ScopeID: id, Days: n, ID: candidates})
		if err != nil {
			return err
		}
		var unused []queries.UUID
		for _, e := range locked {
			if e.Unused && slices.Contains(candidates, e.ID) {
				unused = append(unused, e.ID)
			}
		}
		deleted, err = expire(ctx, q, id, n, unused)
		return err
	})
	if err != nil {
		return 0, translate(err)
	}
	return deleted, nil
}

// expire deletes these entries of a locked scope as an erasure does. The rules are those of an erasure: they are
// given the scope with the identifier of each entry in the place of its value, which the worker cannot read.
func expire(ctx context.Context, q *queries.Queries, scopeID queries.UUID, days int32, unused []queries.UUID) (int, error) {
	if len(unused) == 0 {
		return 0, nil
	}
	list, err := q.ListEntryShapes(ctx, scopeID)
	if err != nil {
		return 0, err
	}
	people, err := q.ListPeople(ctx, scopeID)
	if err != nil {
		return 0, err
	}
	links, err := q.ListLinks(ctx, scopeID)
	if err != nil {
		return 0, err
	}
	shapes := make([]entryShape, len(list))
	ids := make(map[scope.Ref]queries.UUID, len(list))
	kinds := make(map[queries.UUID]scope.Key, len(list))
	for i, e := range list {
		ref := scope.Ref{Kind: canon.Kind(e.Kind), Label: e.Label, Number: int(e.Number)}
		key := e.ID.String()
		shapes[i] = entryShape{id: e.ID, aliasOf: e.AliasOf, entry: scope.NewEntry{Kind: ref.Kind, Label: ref.Label,
			Number: ref.Number, AsNumber: e.AsNumber, Part: e.Part, Key: key}}
		ids[ref], kinds[e.ID] = e.ID, scope.Key{Kind: ref.Kind, Label: ref.Label, Key: key}
	}
	fill, err := stateOf(shapes, people, links)
	if err != nil {
		return 0, err
	}
	state := &scope.State{}
	state.Apply(fill)
	var selector scope.Selector
	for _, id := range unused {
		selector.Keys = append(selector.Keys, kinds[id])
	}
	plan, _, err := state.Erase(selector)
	if err != nil {
		return 0, err
	}

	person := make(map[string]queries.UUID, len(people))
	for _, x := range people {
		person[x.ExternalID] = x.ID
	}
	// A word that stays becomes a value of the person by moving one of its rows: the worker inserts none.
	moved := make([]bool, len(plan.Deleted.Links))
	var moves []queries.MoveLinkParams
	for _, to := range plan.Links {
		at := slices.IndexFunc(plan.Deleted.Links, func(from scope.Link) bool {
			return from.Person == to.Person && from.Ref == to.Ref && from.Form > 0
		})
		if at < 0 {
			return 0, errors.New("psstore: a word that stays has no row to move")
		}
		from := plan.Deleted.Links[at]
		moved[at] = true
		moves = append(moves, queries.MoveLinkParams{PersonID: person[from.Person], Form: int16(from.Form), //nolint:gosec // at most 16
			Position: int16(from.Position), NewPosition: int16(to.Position)}) //nolint:gosec // at most 255
	}
	var emptied queries.DeleteLinksParams
	for i, l := range plan.Deleted.Links {
		if moved[i] {
			continue
		}
		emptied.PersonID = append(emptied.PersonID, person[l.Person])
		emptied.Form = append(emptied.Form, int16(l.Form))             //nolint:gosec // at most 16
		emptied.Position = append(emptied.Position, int16(l.Position)) //nolint:gosec // at most 255
	}
	if len(emptied.PersonID) > 0 {
		if err := q.DeleteLinks(ctx, emptied); err != nil {
			return 0, err
		}
	}
	for _, m := range moves {
		if err := q.MoveLink(ctx, m); err != nil {
			return 0, err
		}
	}
	gone := make([]queries.UUID, len(plan.Deleted.Entries))
	for i, ref := range plan.Deleted.Entries {
		gone[i] = ids[ref]
	}
	n, err := q.DeleteExpiredEntries(ctx, queries.DeleteExpiredEntriesParams{ID: gone, Days: days})
	if err != nil {
		return 0, err
	}
	return int(n), q.ScopeExpired(ctx, queries.ScopeExpiredParams{ID: scopeID, Entries: int32(n)}) //nolint:gosec // bounded by a scope
}
