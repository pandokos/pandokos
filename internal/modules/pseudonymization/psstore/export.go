package psstore

// The values of a scope read whole, a piece at a time, for the export of a tenant.

import (
	"context"
	"errors"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/role"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// ExportPieceSize is the number of entries of a piece: what is held in memory, and what one audit row names.
const ExportPieceSize = 200

// ErrTenantInactive is a tenant that is suspended or being deleted.
var ErrTenantInactive = errors.New("psstore: the tenant is not active")

// recordTries is how often a piece is read and recorded before a busy database ends the export.
const recordTries = 5

// Cursor is the entry after which a piece starts; the zero Cursor is the start of a scope.
type Cursor struct {
	kind, label string
	number      int32
}

// Holder is a declared person that holds a value.
type Holder struct {
	ID     string
	Number int
	Active bool
}

// Value is an entry of a scope with what an export says of it.
type Value struct {
	Ref scope.Ref
	// Family is a name word that is a surname, which its token says.
	Family bool
	// Text is what restore puts back for the token. It is empty while the piece is recorded.
	Text      string
	People    []Holder
	CreatedAt time.Time
	LastUsed  time.Time
}

// Active gives ErrTenantInactive for a tenant that is not active. A deletion only starts on a tenant that stopped
// being active, so a tenant that is active after the last piece was read whole.
func (s *Store) Active(ctx context.Context, t tenant.ID) error {
	return translate(s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		return active(ctx, queries.New(tx), t)
	}))
}

func active(ctx context.Context, q *queries.Queries, t tenant.ID) error {
	state, err := q.TenantState(ctx, uuidOf(t.String()))
	if err != nil {
		return err
	}
	if state != string(tenant.StateActive) {
		return ErrTenantInactive
	}
	return nil
}

// ExportPiece reads at most ExportPieceSize entries of a scope after the given one, calls record with them in the
// same transaction, commits, and only then opens their values: no value is given that the record does not hold. It
// writes no day of use and takes no lock of the scope. An empty piece is the end of the scope, and records nothing.
func (s *Store) ExportPiece(ctx context.Context, t tenant.ID, scopeID string, after Cursor,
	record func(context.Context, store.Tx, []Value) error) ([]Value, Cursor, error) {
	var list []queries.ListEntriesAfterRow
	var out []Value
	piece := func(ctx context.Context, tx store.Tx) error {
		list, out = nil, nil
		q := queries.New(tx)
		if err := active(ctx, q, t); err != nil {
			return err
		}
		var err error
		if list, err = q.ListEntriesAfter(ctx, queries.ListEntriesAfterParams{ScopeID: uuidOf(scopeID),
			Kind: after.kind, Label: after.label, Number: after.number, PageSize: ExportPieceSize}); err != nil || len(list) == 0 {
			return err
		}
		ids := make([]queries.UUID, len(list))
		for i, e := range list {
			ids[i] = e.ID
		}
		holders, err := q.ListHolders(ctx, queries.ListHoldersParams{ScopeID: uuidOf(scopeID), EntryID: ids})
		if err != nil {
			return err
		}
		people := map[queries.UUID][]Holder{}
		for _, h := range holders {
			people[h.EntryID] = append(people[h.EntryID], Holder{ID: h.ExternalID, Number: int(h.Number), Active: h.Active})
		}
		out = make([]Value, len(list))
		for i, e := range list {
			out[i] = Value{Ref: scope.Ref{Kind: canon.Kind(e.Kind), Label: e.Label, Number: int(e.Number)},
				Family: e.Role != nil && roleOf(*e.Role) == role.Family, People: people[e.ID],
				CreatedAt: e.CreatedAt, LastUsed: e.LastUsedOn}
		}
		// The record takes the head of the audit log, as every write does.
		if err := q.SetLockTimeout(ctx); err != nil {
			return err
		}
		return record(ctx, tx, out)
	}
	err := s.db.WithTenant(ctx, t, piece)
	// The head of the audit log was busy: nothing was committed and nothing of the piece has been sent.
	for try := 1; try < recordTries && errors.Is(translate(err), ErrBusy); try++ {
		err = s.db.WithTenant(ctx, t, piece)
	}
	if err != nil {
		return nil, after, translate(err)
	}
	for i, e := range list {
		// The mode changes a key, never the text to restore.
		_, text, err := s.open(ctx, t, e.ID.String(), e.KeyVersion, e.Sealed, tokenOf(out[i].Ref, e.AsNumber, e.Part), canon.Normalized)
		if err != nil {
			return nil, after, err
		}
		out[i].Text = text
		after = Cursor{kind: e.Kind, label: e.Label, number: e.Number}
	}
	return out, after, nil
}
