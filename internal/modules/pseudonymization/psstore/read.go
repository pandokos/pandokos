package psstore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/role"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// nameKey is how the scope of a name is looked for: by the clear name, and, in a tenant that erased a scope, by
// the fingerprint of the name under the data key of that version. It is made outside any transaction.
type nameKey struct {
	name    string
	version int32 // 0: the tenant erased no scope
	lookup  []byte
}

// defaults are the settings of a tenant that has none.
func defaults() queries.GetSettingsRow {
	return queries.GetSettingsRow{DefaultRestore: "normalized"}
}

func settingsOf(ctx context.Context, q *queries.Queries) (queries.GetSettingsRow, error) {
	row, err := q.GetSettings(ctx)
	if errors.Is(err, store.ErrNoRows) {
		return defaults(), nil
	}
	return row, err
}

func versionOf(s queries.GetSettingsRow) int32 {
	if s.NameKeyVersion == nil {
		return 0
	}
	return *s.NameKeyVersion
}

func (s *Store) nameKey(ctx context.Context, t tenant.ID, name string) (nameKey, error) {
	k := nameKey{name: name}
	if err := s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		settings, err := settingsOf(ctx, queries.New(tx))
		k.version = versionOf(settings)
		return err
	}); err != nil || k.version == 0 {
		return k, err
	}
	if s.keysErr != nil {
		return k, s.keysErr
	}
	fp, err := s.unsealer.Fingerprint(ctx, t, k.version, secret.New(string(nameMessage(name))))
	if err != nil {
		return k, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if k.lookup, err = fromHex(fp); err != nil {
		return k, err
	}
	return k, nil
}

// current reports whether the settings are still those the key of a name was made with: errStale when not.
func current(ctx context.Context, q *queries.Queries, k nameKey) error {
	settings, err := settingsOf(ctx, q)
	if err == nil && versionOf(settings) != k.version {
		err = errStale
	}
	return err
}

// find gives the scope row of a name, nil when there is none.
func find(ctx context.Context, q *queries.Queries, k nameKey) (*scopeRow, error) {
	if err := current(ctx, q, k); err != nil {
		return nil, err
	}
	rows, err := q.FindScopes(ctx, queries.FindScopesParams{Name: k.name, Lookup: k.lookup})
	switch {
	case err != nil:
		return nil, err
	case len(rows) > 1: // two scopes answering to one name: nothing is guessed
		return nil, fmt.Errorf("%w: two scopes have one name", ErrIntegrity)
	case len(rows) == 1:
		return &rows[0], nil
	}
	// A scope erased whole after the settings were read has no clear name any more.
	return nil, current(ctx, q, k)
}

// stored is what a row of an entry says besides the content of the State.
type stored struct {
	id       queries.UUID
	lastUsed time.Time
}

// loaded is a scope as one moment holds it.
type loaded struct {
	state   *scope.State
	entries map[scope.Ref]stored
	people  map[string]queries.UUID // by the caller's identifier
	today   time.Time
}

// rows are the rows of a scope, not yet opened.
type rows struct {
	scope    scopeRow
	entries  []queries.ListEntriesRow
	people   []queries.ListPeopleRow
	links    []queries.ListLinksRow
	counters []queries.ListCountersRow
}

func readRows(ctx context.Context, q *queries.Queries, row scopeRow) (r rows, err error) {
	r.scope = row
	if r.entries, err = q.ListEntries(ctx, row.ID); err != nil {
		return r, err
	}
	if r.people, err = q.ListPeople(ctx, row.ID); err != nil {
		return r, err
	}
	if r.links, err = q.ListLinks(ctx, row.ID); err != nil {
		return r, err
	}
	r.counters, err = q.ListCounters(ctx, row.ID)
	return r, err
}

// emptyState is the state of a scope that does not exist.
func (s *Store) emptyState(restore string, similarWords bool) *scope.State {
	lists := s.lists
	if lists == nil {
		lists = names.Load()
	}
	return &scope.State{Lists: lists, Options: scope.Options{Restore: modeOf(restore), SimilarWords: similarWords}}
}

// entryShape is an entry as a State takes it, with the columns that tie it to the others.
type entryShape struct {
	id      queries.UUID
	aliasOf queries.UUID
	entry   scope.NewEntry
}

// stateOf builds the plan that fills an empty State with a scope.
func stateOf(entries []entryShape, people []queries.ListPeopleRow, links []queries.ListLinksRow) (scope.Plan, error) {
	var p scope.Plan
	refs := make(map[queries.UUID]scope.Ref, len(entries))
	for _, e := range entries {
		refs[e.id] = scope.Ref{Kind: e.entry.Kind, Label: e.entry.Label, Number: e.entry.Number}
	}
	for _, e := range entries {
		n := e.entry
		if e.aliasOf.Valid {
			n.AliasOf = refs[e.aliasOf].Number
		}
		p.Entries = append(p.Entries, n)
	}
	// The order of a State does not depend on that of the rows.
	slices.SortFunc(p.Entries, func(a, b scope.NewEntry) int { return a.Number - b.Number })
	ids := make(map[queries.UUID]string, len(people))
	for _, x := range people {
		ids[x.ID] = x.ExternalID
		p.People = append(p.People, scope.NewPerson{ID: x.ExternalID, Number: int(x.Number), Removed: !x.Active})
	}
	for _, l := range links {
		ref, ok := refs[l.EntryID]
		id, known := ids[l.PersonID]
		if !ok || !known {
			return p, errStale
		}
		p.Links = append(p.Links, scope.Link{Person: id, Form: int(l.Form), Position: int(l.Position), Ref: ref})
	}
	return p, nil
}

// build opens the values of the rows of a scope and fills its State.
func (s *Store) build(ctx context.Context, t tenant.ID, r rows) (*loaded, error) {
	mode := modeOf(r.scope.Restore)
	l := &loaded{state: s.emptyState(r.scope.Restore, r.scope.SimilarWords), today: r.scope.Today,
		entries: make(map[scope.Ref]stored, len(r.entries)), people: make(map[string]queries.UUID, len(r.people))}
	shapes := make([]entryShape, 0, len(r.entries))
	for _, e := range r.entries {
		ref := scope.Ref{Kind: canon.Kind(e.Kind), Label: e.Label, Number: int(e.Number)}
		key, shown, err := s.open(ctx, t, e.ID.String(), e.KeyVersion, e.Sealed, tokenOf(ref, e.AsNumber, e.Part), mode)
		if err != nil {
			return nil, err
		}
		n := scope.NewEntry{Kind: ref.Kind, Label: ref.Label, Number: ref.Number, AsNumber: e.AsNumber, Part: e.Part,
			Key: key, Shown: shown, LastUsed: e.LastUsedOn}
		if e.Role != nil {
			n.Role = roleOf(*e.Role)
		}
		shapes = append(shapes, entryShape{id: e.ID, aliasOf: e.AliasOf, entry: n})
		l.entries[ref] = stored{id: e.ID, lastUsed: e.LastUsedOn}
	}
	for _, x := range r.people {
		l.people[x.ExternalID] = x.ID
	}
	p, err := stateOf(shapes, r.people, r.links)
	if err != nil {
		return nil, err
	}
	p.Counters = make(map[string]int, len(r.counters))
	for _, c := range r.counters {
		p.Counters[c.Series] = int(c.Last)
	}
	l.state.Apply(p)
	return l, nil
}

func roleOf(s string) role.Role {
	if s == "family" {
		return role.Family
	}
	return role.Given
}

func roleName(r role.Role) string {
	if r == role.Family {
		return "family"
	}
	return "given"
}

// Read is the read of a scope without its lock: the scope row, what it holds, and the version again, so that the
// State is of one moment. A name with no scope gives an empty State with the defaults of the tenant and Meta.Exists
// false. A retired scope gives its Meta and an empty State: nothing is computed under its name.
func (s *Store) Read(ctx context.Context, t tenant.ID, name string) (*scope.State, Meta, error) {
	for range tries {
		var (
			r      rows
			absent *scope.State
			meta   Meta
		)
		k, err := s.nameKey(ctx, t, name)
		if err != nil {
			return nil, Meta{}, translate(err)
		}
		err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
			q := queries.New(tx)
			row, err := find(ctx, q, k)
			if err != nil {
				return err
			}
			if row == nil {
				settings, err := settingsOf(ctx, q)
				absent = s.emptyState(settings.DefaultRestore, settings.DefaultSimilarWords)
				return err
			}
			meta = metaOf(*row)
			if meta.RetiredInto != "" {
				absent = s.emptyState(row.Restore, row.SimilarWords)
				return nil
			}
			if r, err = readRows(ctx, q, *row); err != nil {
				return err
			}
			if s.afterRows != nil {
				s.afterRows()
			}
			version, err := q.ScopeVersion(ctx, row.ID)
			if errors.Is(err, store.ErrNoRows) || err == nil && version != row.Version {
				return errStale
			}
			return err
		})
		if errors.Is(err, errStale) {
			continue
		}
		if err != nil {
			return nil, Meta{}, translate(err)
		}
		if absent != nil {
			return absent, meta, nil
		}
		l, err := s.build(ctx, t, r)
		if errors.Is(err, errStale) {
			continue
		}
		if err != nil {
			return nil, Meta{}, err
		}
		meta.loaded = l
		return l.state, meta, nil
	}
	return nil, Meta{}, ErrBusy
}
