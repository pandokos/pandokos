package psstore

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

func fromHex(s string) ([]byte, error) { return hex.DecodeString(s) }

var errNothing = errors.New("psstore: nothing to write")

// Plan computes what a call changes on the state that holds under the lock. It may run more than once, so what the
// caller keeps of it is what its last run gave.
type Plan func(*scope.State, Meta) (scope.Plan, error)

// Audit writes the audit rows of a write, in its transaction, after everything else.
type Audit func(context.Context, store.Tx, Meta, scope.Plan) error

// lock finds the scope of a name and locks its row; with create it makes the scope when there is none.
func (s *Store) lock(ctx context.Context, q *queries.Queries, t tenant.ID, k nameKey, create bool) (row scopeRow, created bool, err error) {
	found, err := find(ctx, q, k)
	if err != nil {
		return row, false, err
	}
	var id queries.UUID
	switch {
	case found != nil:
		id = found.ID
	case !create:
		return row, false, ErrNotFound
	default:
		// The settings row first: whoever creates a scope or erases one whole holds it, so that the name is looked
		// for again with nobody changing names.
		settings, err := q.LockSettings(ctx, uuidOf(t.String()))
		if err != nil {
			return row, false, err
		}
		if found, err = find(ctx, q, k); err != nil {
			return row, false, err
		}
		if found != nil {
			id = found.ID
			break
		}
		counted, err := q.CountScope(ctx, maxScopes)
		if err != nil {
			return row, false, err
		}
		if counted == 0 {
			return row, false, ErrTenantLimit
		}
		if id, err = q.InsertScope(ctx, queries.InsertScopeParams{TenantID: uuidOf(t.String()), Name: k.name,
			Restore: settings.DefaultRestore, SimilarWords: settings.DefaultSimilarWords}); err != nil {
			return row, false, err
		}
		created = true
	}
	if !s.noLock {
		start := time.Now()
		_, err = q.LockScope(ctx, id)
		if s.lockWait != nil {
			s.lockWait(ctx, time.Since(start))
		}
		if errors.Is(err, store.ErrNoRows) {
			return row, false, errStale
		}
		if err != nil {
			return row, false, err
		}
	}
	// Read after the lock: what a transaction that held it committed is seen.
	got, err := q.GetScope(ctx, id)
	if errors.Is(err, store.ErrNoRows) {
		return row, false, errStale
	}
	return scopeRow(got), created, err
}

// writing runs fn in a transaction that holds the lock of the scope of a name.
func (s *Store) writing(ctx context.Context, t tenant.ID, name string, create bool,
	fn func(ctx context.Context, tx store.Tx, row scopeRow, created bool) error,
) error {
	s.Warm(ctx, t)
	return s.repeatedly(ctx, func() error {
		k, err := s.nameKey(ctx, t, name)
		if err != nil {
			return err
		}
		return s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
			if err := queries.New(tx).SetLockTimeout(ctx); err != nil {
				return err
			}
			row, created, err := s.lock(ctx, queries.New(tx), t, k, create)
			if err != nil {
				return err
			}
			return fn(ctx, tx, row, created)
		})
	})
}

func empty(p scope.Plan) bool {
	return len(p.Entries) == 0 && len(p.People) == 0 && len(p.Links) == 0 && len(p.Removed) == 0 && len(p.Restored) == 0 &&
		len(p.Cleared) == 0 && len(p.Roles) == 0 && len(p.Deleted.Entries) == 0 && len(p.Deleted.People) == 0 &&
		len(p.Deleted.Links) == 0
}

// Write is the writing transaction of a scope. read is what Read gave for the same name: when the scope is still
// that one at that version, plan is given its State, and otherwise the state read again under the lock. With create
// the scope is made when the name has none, and only if the plan writes something. A retired scope is a
// RetiredError and nothing is written; audit is called only when something was.
func (s *Store) Write(ctx context.Context, t tenant.ID, name string, read Meta, create bool, plan Plan, audit Audit) (scope.Plan, Meta, error) {
	var (
		out  scope.Plan
		meta Meta
		runs int
	)
	err := s.writing(ctx, t, name, create, func(ctx context.Context, tx store.Tx, row scopeRow, created bool) error {
		q := queries.New(tx)
		meta, out = metaOf(row), scope.Plan{}
		if err := meta.Retired(); err != nil {
			return err
		}
		l := read.loaded
		// A second run does not trust the first read.
		if runs++; runs > 1 || created || l == nil || read.ID != meta.ID || read.Version != meta.Version {
			r, err := readRows(ctx, q, row)
			if err != nil {
				return err
			}
			if l, err = s.build(ctx, t, r); err != nil {
				return err
			}
		}
		l.today = row.Today
		meta.loaded = l
		p, err := plan(l.state, meta)
		if err != nil {
			return err
		}
		out = p
		if empty(p) {
			if created {
				return errNothing // a scope is made only by a call that writes
			}
			return s.touch(ctx, q, l.stale(p.Used))
		}
		if err := s.apply(ctx, tx, t, row, name, l, p); err != nil {
			return err
		}
		if audit != nil {
			return audit(ctx, tx, meta, p)
		}
		return nil
	})
	if errors.Is(err, errNothing) {
		return out, Meta{}, nil
	}
	if err != nil {
		return scope.Plan{}, Meta{}, err
	}
	meta.loaded = nil
	return out, meta, nil
}

// stale are the identifiers of the entries among used whose last use is older than today.
func (l *loaded) stale(used []scope.Ref) (ids []queries.UUID) {
	seen := map[scope.Ref]bool{}
	for _, ref := range used {
		if e, ok := l.entries[ref]; ok && !seen[ref] && e.lastUsed.Before(l.today) {
			seen[ref] = true
			ids = append(ids, e.id)
		}
	}
	return ids
}

// touch locks the entries in the order of id and sets the date of their last use.
func (s *Store) touch(ctx context.Context, q *queries.Queries, ids []queries.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	locked, err := q.LockEntries(ctx, ids)
	if err != nil {
		return err
	}
	if len(locked) != len(ids) {
		return ErrChanged
	}
	return q.TouchEntries(ctx, ids)
}

// TouchUsed records the use of the entries of an answer that writes nothing else: read is what Read gave.
// ErrChanged means that one of them was deleted meanwhile, and that the call is computed again from the read.
func (s *Store) TouchUsed(ctx context.Context, t tenant.ID, read Meta, used []scope.Ref) error {
	if read.loaded == nil {
		return nil
	}
	ids := read.loaded.stale(used)
	if len(ids) == 0 {
		return nil
	}
	return translate(s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		if err := queries.New(tx).SetLockTimeout(ctx); err != nil {
			return err
		}
		return s.touch(ctx, queries.New(tx), ids)
	}))
}

// writer collects what a plan changes, by identifier.
type writer struct {
	l      *loaded
	ids    map[scope.Ref]queries.UUID // the entries the scope has and those the plan creates
	people map[string]queries.UUID
	locks  map[queries.UUID]bool // the stored entries the write changes, deletes or names
	bad    bool                  // the plan names something that is not there
}

func (w *writer) entry(ref scope.Ref) queries.UUID {
	if e, ok := w.l.entries[ref]; ok {
		w.locks[e.id] = true
		return e.id
	}
	id, ok := w.ids[ref]
	w.bad = w.bad || !ok
	return id
}

func (w *writer) person(external string) queries.UUID {
	id, ok := w.people[external]
	w.bad = w.bad || !ok
	return id
}

type links struct {
	person, entry  []queries.UUID
	form, position []int16
}

func (w *writer) links(list []scope.Link, entries bool) (out links) {
	for _, l := range list {
		out.person = append(out.person, w.person(l.Person))
		out.form = append(out.form, int16(l.Form))             //nolint:gosec // at most 16
		out.position = append(out.position, int16(l.Position)) //nolint:gosec // at most 255
		if entries {
			out.entry = append(out.entry, w.entry(l.Ref))
		}
	}
	return out
}

// apply writes the plan of a scope that is locked: what is deleted, then what is new or changes.
func (s *Store) apply(ctx context.Context, tx store.Tx, t tenant.ID, row scopeRow, name string, l *loaded, p scope.Plan) error {
	q := queries.New(tx)
	tid := uuidOf(t.String())
	w := &writer{l: l, ids: map[scope.Ref]queries.UUID{}, people: map[string]queries.UUID{}, locks: map[queries.UUID]bool{}}
	for external, id := range l.people {
		w.people[external] = id
	}
	var fresh []queries.UUID
	if n := len(p.Entries) + len(p.People); n > 0 {
		var err error
		if fresh, err = q.NewIDs(ctx, int32(n)); err != nil { //nolint:gosec // bounded by the limits of a scope
			return err
		}
	}
	for i, e := range p.Entries {
		w.ids[scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}] = fresh[i]
	}
	for i, x := range p.People {
		w.people[x.ID] = fresh[len(p.Entries)+i]
	}

	var deleted, cleared, roleIDs, targets, aliased, gone []queries.UUID
	var roles []string
	for _, ref := range p.Deleted.Entries {
		deleted = append(deleted, w.entry(ref))
	}
	for _, x := range p.Deleted.People {
		gone = append(gone, w.person(x))
	}
	for _, n := range p.Cleared {
		cleared = append(cleared, w.entry(scope.Ref{Kind: canon.Name, Number: n}))
	}
	for _, c := range p.Roles {
		roleIDs, roles = append(roleIDs, w.entry(c.Ref)), append(roles, roleName(c.Role))
	}
	for _, e := range p.Entries {
		if e.AliasOf != 0 {
			aliased = append(aliased, w.ids[scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}])
			targets = append(targets, w.entry(scope.Ref{Kind: canon.Name, Number: e.AliasOf}))
		}
	}
	// A slot is emptied before it is filled.
	emptied := w.links(append(slices.Clone(p.Deleted.Links), p.Links...), false)
	for _, x := range p.Deleted.Links {
		w.entry(x.Ref)
	}
	added := w.links(p.Links, true)
	touched := l.stale(p.Used)
	for _, id := range touched {
		w.locks[id] = true
	}
	if w.bad {
		return errStale
	}

	// Every stored entry the write touches, locked together in the order of id.
	if len(w.locks) > 0 {
		ids := make([]queries.UUID, 0, len(w.locks))
		for id := range w.locks {
			ids = append(ids, id)
		}
		locked, err := q.LockEntries(ctx, ids)
		if err != nil {
			return err
		}
		if len(locked) != len(ids) {
			return errStale
		}
	}

	if len(emptied.person) > 0 {
		if err := q.DeleteLinks(ctx, queries.DeleteLinksParams{PersonID: emptied.person, Form: emptied.form, Position: emptied.position}); err != nil {
			return err
		}
	}
	if len(gone) > 0 {
		if err := q.DeletePeopleLinks(ctx, gone); err != nil {
			return err
		}
	}
	if len(deleted) > 0 {
		n, err := q.DeleteEntries(ctx, deleted)
		if err != nil {
			return err
		}
		if n != int64(len(deleted)) {
			return errStale
		}
	}
	if len(gone) > 0 {
		if _, err := q.DeletePeople(ctx, gone); err != nil {
			return err
		}
	}

	if len(p.People) > 0 {
		params := queries.InsertPeopleParams{TenantID: tid, ScopeID: row.ID}
		for i, x := range p.People {
			params.ID = append(params.ID, fresh[len(p.Entries)+i])
			params.ExternalID = append(params.ExternalID, x.ID)
			params.Number = append(params.Number, int32(x.Number)) //nolint:gosec // at most 999999
			params.Active = append(params.Active, !x.Removed)
		}
		if err := q.InsertPeople(ctx, params); err != nil {
			return err
		}
	}
	if len(p.Entries) > 0 {
		if err := s.insertEntries(ctx, tx, t, row, fresh[:len(p.Entries)], p.Entries); err != nil {
			return err
		}
	}
	if len(aliased) > 0 {
		if err := q.SetAliases(ctx, queries.SetAliasesParams{ID: aliased, Target: targets}); err != nil {
			return err
		}
	}
	if len(cleared) > 0 {
		if err := q.ClearAliases(ctx, cleared); err != nil {
			return err
		}
	}
	if len(roleIDs) > 0 {
		if err := q.SetRoles(ctx, queries.SetRolesParams{ID: roleIDs, Role: roles}); err != nil {
			return err
		}
	}
	if len(added.person) > 0 {
		if err := q.InsertLinks(ctx, queries.InsertLinksParams{TenantID: tid, PersonID: added.person, Form: added.form,
			Position: added.position, EntryID: added.entry}); err != nil {
			return err
		}
	}
	for _, set := range []struct {
		external []string
		active   bool
	}{{p.Removed, false}, {p.Restored, true}} {
		if len(set.external) == 0 {
			continue
		}
		var ids []queries.UUID
		for _, x := range set.external {
			ids = append(ids, w.person(x))
		}
		if w.bad {
			return errStale
		}
		if err := q.SetPeopleActive(ctx, queries.SetPeopleActiveParams{ID: ids, Active: set.active}); err != nil {
			return err
		}
	}
	if len(p.Counters) > 0 {
		params := queries.RaiseCountersParams{TenantID: tid, ScopeID: row.ID}
		for series, last := range p.Counters {
			params.Series = append(params.Series, series)
			params.Last = append(params.Last, int32(last)) //nolint:gosec // at most 999999
		}
		if err := q.RaiseCounters(ctx, params); err != nil {
			return err
		}
	}
	if row.Name != nil {
		name = *row.Name
	}
	if err := q.ScopeWritten(ctx, queries.ScopeWrittenParams{ID: row.ID, Name: name,
		Entries: int32(len(p.Entries) - len(deleted)), //nolint:gosec // bounded by the limits of a scope
		People:  int32(len(p.People) - len(gone)),     //nolint:gosec // bounded by the limits of a scope
	}); err != nil {
		return err
	}
	if len(touched) > 0 {
		return q.TouchEntries(ctx, touched)
	}
	return nil
}

// insertEntries seals the values of the new entries with one use of the data key, and inserts them.
func (s *Store) insertEntries(ctx context.Context, tx store.Tx, t tenant.ID, row scopeRow, ids []queries.UUID, entries []scope.NewEntry) error {
	mode := modeOf(row.Restore)
	values := make([]vault.Value, len(entries))
	defer func() {
		for _, v := range values {
			clear(v.Plaintext)
			clear(v.Index)
		}
	}()
	params := queries.InsertEntriesParams{TenantID: uuidOf(t.String()), ScopeID: row.ID, ID: ids}
	for i, e := range entries {
		tk := tokenOf(scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}, e.AsNumber, e.Part)
		plain := plaintext(tk, mode, e.AsWritten, e.Key, e.Shown)
		if len(plain) > maxPlaintext {
			return &scope.Error{Code: "invalid_request", Field: "texts"}
		}
		values[i] = vault.Value{RecordID: ids[i].String(), Plaintext: plain, Index: lookupMessage(row.ID.Bytes, tk, e.AsWritten, e.Key)}
		role := ""
		if e.Kind == canon.Name {
			role = roleName(e.Role)
		}
		params.Kind = append(params.Kind, string(e.Kind))
		params.Label = append(params.Label, e.Label)
		params.Number = append(params.Number, int32(e.Number)) //nolint:gosec // at most 999999
		params.Role = append(params.Role, role)
		params.AsNumber = append(params.AsNumber, e.AsNumber)
		params.Part = append(params.Part, e.Part)
	}
	batch, err := s.seal(ctx, tx, t, values)
	if err != nil {
		return err
	}
	params.KeyVersion = batch.KeyVersion
	for _, v := range batch.Values {
		params.Lookup = append(params.Lookup, v.Fingerprint)
		params.Sealed = append(params.Sealed, v.Sealed)
	}
	return queries.New(tx).InsertEntries(ctx, params)
}

// seal is SealMany with the audit row of the data key it may create.
func (s *Store) seal(ctx context.Context, tx store.Tx, t tenant.ID, values []vault.Value) (vault.Batch, error) {
	if s.keysErr != nil {
		return vault.Batch{}, s.keysErr
	}
	batch, err := s.sealer.SealMany(ctx, tx, t, values)
	if err != nil {
		if errors.Is(err, vault.ErrUnavailable) {
			err = errors.Join(ErrUnavailable, err)
		}
		return batch, err
	}
	return batch, admin.RecordDataKey(ctx, tx, t, vault.Sealed{DataKeyCreated: batch.DataKeyCreated,
		KeyVersion: batch.KeyVersion, KEKVersion: batch.KEKVersion})
}
