package psstore

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Use decides what a restoration does with what was found. held has a member for every token asked for that the
// scope holds, with no text yet. used are those the answer puts back: they alone are touched and opened. record
// writes what is recorded of the restoration, in its transaction; it is not called for a name with no scope.
type Use func(m Meta, held map[scope.Ref]scope.Shown) (used []scope.Ref, record func(context.Context, store.Tx) error)

type found struct {
	meta    Meta
	today   *queries.FindTokensRow
	entries map[scope.Ref]queries.FindTokensRow
}

// findTokens is the one statement that reads the scope of a name with its entries of these numbers.
func findTokens(ctx context.Context, q *queries.Queries, k nameKey, refs []scope.Ref) (found, error) {
	f := found{entries: map[scope.Ref]queries.FindTokensRow{}}
	if err := current(ctx, q, k); err != nil {
		return f, err
	}
	params := queries.FindTokensParams{Name: k.name, Lookup: k.lookup, Kind: []string{}, Label: []string{}, Number: []int32{}}
	for _, ref := range refs {
		params.Kind = append(params.Kind, string(ref.Kind))
		params.Label = append(params.Label, ref.Label)
		params.Number = append(params.Number, int32(ref.Number)) //nolint:gosec // at most six digits
	}
	list, err := q.FindTokens(ctx, params)
	if err != nil {
		return f, err
	}
	if len(list) == 0 {
		return f, current(ctx, q, k)
	}
	f.meta = Meta{ID: list[0].ScopeID.String(), Exists: true, Labels: list[0].Labels}
	if list[0].RetiredInto.Valid {
		f.meta.RetiredInto = list[0].RetiredInto.String()
	}
	for _, r := range list {
		if r.ScopeID != list[0].ScopeID { // two scopes answering to one name: nothing is guessed
			return f, errTwoScopes
		}
		if r.ID.Valid {
			f.entries[scope.Ref{Kind: canon.Kind(r.Kind), Label: r.Label, Number: int(r.Number)}] = r
		}
	}
	f.today = &list[0]
	return f, nil
}

var errTwoScopes = errors.Join(ErrIntegrity, errors.New("psstore: two scopes have one name"))

// Restore reads the entries that the tokens name, records their use and what is restored, commits, and only then
// opens the values. A name with no scope, and a token the scope does not hold, give nothing. The entries of a
// retired scope are its own. An entry deleted meanwhile starts the restoration again.
func (s *Store) Restore(ctx context.Context, t tenant.ID, name string, refs []scope.Ref, use Use) (Meta, map[scope.Ref]scope.Shown, error) {
	for range tries {
		var f found
		var used []scope.Ref
		k, err := s.nameKey(ctx, t, name)
		if err != nil {
			return Meta{}, nil, translate(err)
		}
		err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
			q := queries.New(tx)
			var err error
			if f, err = findTokens(ctx, q, k, refs); err != nil {
				return err
			}
			held := make(map[scope.Ref]scope.Shown, len(f.entries))
			for ref := range f.entries {
				held[ref] = scope.Shown{}
			}
			var record func(context.Context, store.Tx) error
			used, record = use(f.meta, held)
			var stale []queries.UUID
			seen := map[scope.Ref]bool{}
			for _, ref := range used {
				if e, ok := f.entries[ref]; ok && !seen[ref] && e.LastUsedOn.Before(f.today.Today) {
					seen[ref] = true
					stale = append(stale, e.ID)
				}
			}
			// The entries before the audit log, the order of every write. Only a restoration that has entries to
			// lock waits for a lock as a write does; the read ends with the time of the operation.
			if len(stale) > 0 {
				if err := q.SetLockTimeout(ctx); err != nil {
					return err
				}
				if err := s.touch(ctx, q, stale); err != nil {
					return err
				}
			}
			if f.meta.Exists && record != nil {
				return record(ctx, tx)
			}
			return nil
		})
		if errors.Is(err, errStale) || errors.Is(err, ErrChanged) {
			continue
		}
		if err != nil {
			return Meta{}, nil, translate(err)
		}
		shown, err := s.openTokens(ctx, t, f, used)
		if err != nil {
			return Meta{}, nil, err
		}
		return f.meta, shown, nil
	}
	return Meta{}, nil, ErrBusy
}

func (s *Store) openTokens(ctx context.Context, t tenant.ID, f found, used []scope.Ref) (map[scope.Ref]scope.Shown, error) {
	out := make(map[scope.Ref]scope.Shown, len(used))
	for _, ref := range used {
		e, ok := f.entries[ref]
		if !ok {
			continue
		}
		if _, done := out[ref]; done {
			continue
		}
		// The mode changes a key, never the text to restore.
		_, text, _, err := s.open(ctx, t, e.ID.String(), e.KeyVersion, e.Sealed, tokenOf(ref, e.AsNumber, e.Part), canon.Normalized)
		if err != nil {
			return nil, err
		}
		out[ref] = scope.Shown{Text: text, AsNumber: e.AsNumber}
	}
	return out, nil
}

// Check gives the tokens among those asked for that the scope of a name holds, with no value: nothing is opened,
// touched or recorded.
func (s *Store) Check(ctx context.Context, t tenant.ID, name string, refs []scope.Ref) (Meta, map[scope.Ref]scope.Shown, error) {
	for range tries {
		var f found
		k, err := s.nameKey(ctx, t, name)
		if err != nil {
			return Meta{}, nil, translate(err)
		}
		err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
			var err error
			f, err = findTokens(ctx, queries.New(tx), k, refs)
			return err
		})
		if errors.Is(err, errStale) {
			continue
		}
		if err != nil {
			return Meta{}, nil, translate(err)
		}
		held := make(map[scope.Ref]scope.Shown, len(f.entries))
		for ref := range f.entries {
			held[ref] = scope.Shown{}
		}
		return f.meta, held, nil
	}
	return Meta{}, nil, ErrBusy
}
