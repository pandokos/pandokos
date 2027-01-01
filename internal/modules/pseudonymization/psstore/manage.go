package psstore

// The scopes and the settings as the administration reads and changes them: no value and no counter.

import (
	"context"
	"errors"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
)

// Scope is a scope as it is shown.
type Scope struct {
	ID           string
	Name         *string // nil for an erased scope
	Restore      canon.Mode
	SimilarWords bool
	RetiredInto  *string // the name of the successor
	Entries      int
	People       int
	CreatedAt    time.Time
	ErasedAt     *time.Time
}

func scopeOf(r scopeRow) Scope {
	return Scope{ID: r.ID.String(), Name: r.Name, Restore: modeOf(r.Restore), SimilarWords: r.SimilarWords,
		RetiredInto: r.Successor, Entries: int(r.Entries), People: int(r.People), CreatedAt: r.CreatedAt, ErasedAt: r.ErasedAt}
}

// RestoreName is the word for a restore mode, as the database and the API write it.
func RestoreName(m canon.Mode) string { return restoreOf(m) }

// Describe gives the scope of a name, ErrNotFound when there is none.
func (s *Store) Describe(ctx context.Context, t tenant.ID, name string) (out Scope, err error) {
	for range tries {
		k, err := s.nameKey(ctx, t, name)
		if err != nil {
			return Scope{}, translate(err)
		}
		err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
			row, err := find(ctx, queries.New(tx), k)
			if err == nil && row == nil {
				err = ErrNotFound
			}
			if err != nil {
				return err
			}
			out = scopeOf(*row)
			return nil
		})
		if !errors.Is(err, errStale) {
			return out, translate(err)
		}
	}
	return Scope{}, ErrBusy
}

// List gives at most limit scopes after the one with the identifier after, "" for the first, in the order of id.
func (s *Store) List(ctx context.Context, t tenant.ID, after string, limit int) (out []Scope, err error) {
	var from queries.UUID
	if after != "" {
		from = uuidOf(after)
	}
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		list, err := queries.New(tx).ListScopes(ctx, queries.ListScopesParams{After: from, PageSize: int32(limit)}) //nolint:gosec // bounded by the API
		for _, r := range list {
			out = append(out, Scope{ID: r.ID.String(), Name: r.Name, Restore: modeOf(r.Restore), SimilarWords: r.SimilarWords,
				RetiredInto: r.Successor, Entries: int(r.Entries), People: int(r.People), CreatedAt: r.CreatedAt, ErasedAt: r.ErasedAt})
		}
		return err
	})
	return out, translate(err)
}

// Configure sets the options of the scope of a name, those that are not nil, and creates the scope when there is
// none. The restore mode changes only while the scope holds no entry and no person, and similar words are refused
// with the exact mode: ErrInvalidState. A scope erased whole takes its clear name back. audit is called only when
// the scope was created or an option changed.
func (s *Store) Configure(ctx context.Context, t tenant.ID, name string, similarWords *bool, restore *canon.Mode,
	audit func(ctx context.Context, tx store.Tx, before, after Scope, created bool) error,
) (out Scope, err error) {
	err = s.writing(ctx, t, name, true, func(ctx context.Context, tx store.Tx, row scopeRow, created bool) error {
		if err := metaOf(row).Retired(); err != nil {
			return err
		}
		before := scopeOf(row)
		after := before
		if similarWords != nil {
			after.SimilarWords = *similarWords
		}
		if restore != nil {
			after.Restore = *restore
		}
		if after.Restore != before.Restore && (before.Entries != 0 || before.People != 0) ||
			after.Restore == canon.Exact && after.SimilarWords {
			return ErrInvalidState
		}
		changed := after.Restore != before.Restore || after.SimilarWords != before.SimilarWords
		q := queries.New(tx)
		// A scope erased whole has no clear name until it is written, and this call counts as a write.
		if row.Name == nil {
			if err := q.NameScope(ctx, queries.NameScopeParams{ID: row.ID, Name: name}); err != nil {
				return err
			}
			after.Name = &name
		}
		out = after
		if !changed && !created {
			return nil
		}
		if changed {
			if err := q.ConfigureScope(ctx, queries.ConfigureScopeParams{ID: row.ID, Restore: restoreOf(after.Restore), SimilarWords: after.SimilarWords}); err != nil {
				return err
			}
		}
		if audit != nil {
			return audit(ctx, tx, before, after, created)
		}
		return nil
	})
	if err != nil {
		return Scope{}, err
	}
	return out, nil
}

// Settings are those of a tenant.
type Settings struct {
	DefaultRestore      canon.Mode
	DefaultSimilarWords bool
	UnusedRetentionDays *int   // nil: never
	Language, Country   string // "" for none
	Export              Export
}

// SettingsChange holds the members that change: a nil one stays. With SetRetention the retention becomes
// UnusedRetentionDays, nil included. A language or a country of "" clears it.
type SettingsChange struct {
	DefaultRestore      *canon.Mode
	DefaultSimilarWords *bool
	SetRetention        bool
	UnusedRetentionDays *int
	Language, Country   *string
	Export              ExportChange
}

func publicSettings(r queries.GetSettingsRow) Settings {
	out := Settings{DefaultRestore: modeOf(r.DefaultRestore), DefaultSimilarWords: r.DefaultSimilarWords,
		Language: deref(r.Language), Country: deref(r.Country)}
	if r.UnusedRetentionDays != nil {
		days := int(*r.UnusedRetentionDays)
		out.UnusedRetentionDays = &days
	}
	return out
}

// Settings gives the settings of a tenant, the defaults when it never changed them and has no scope.
func (s *Store) Settings(ctx context.Context, t tenant.ID) (out Settings, err error) {
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		row, err := settingsOf(ctx, q)
		if err != nil {
			return err
		}
		out = publicSettings(row)
		export, err := q.GetExportSettings(ctx)
		out.Export = exportOf(export)
		return err
	})
	return out, translate(err)
}

// optional is a text as a column holds it: none for "".
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func same(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// UpdateSettings changes the settings under the lock of their row. Similar words by default with the exact mode by
// default are ErrInvalidState. A change that changes nothing writes nothing and does not call audit.
func (s *Store) UpdateSettings(ctx context.Context, t tenant.ID, c SettingsChange,
	audit func(ctx context.Context, tx store.Tx, before, after Settings) error,
) (out Settings, err error) {
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		if err := queries.New(tx).SetLockTimeout(ctx); err != nil {
			return err
		}
		q := queries.New(tx)
		row, err := q.LockSettings(ctx, uuidOf(t.String()))
		if err != nil {
			return err
		}
		before := publicSettings(queries.GetSettingsRow(row))
		export, err := q.GetExportSettings(ctx)
		if err != nil {
			return err
		}
		before.Export = exportOf(export)
		after := before
		if c.DefaultRestore != nil {
			after.DefaultRestore = *c.DefaultRestore
		}
		if c.DefaultSimilarWords != nil {
			after.DefaultSimilarWords = *c.DefaultSimilarWords
		}
		if c.SetRetention {
			after.UnusedRetentionDays = c.UnusedRetentionDays
		}
		if c.Language != nil {
			after.Language = *c.Language
		}
		if c.Country != nil {
			after.Country = *c.Country
		}
		if after.DefaultRestore == canon.Exact && after.DefaultSimilarWords {
			return ErrInvalidState
		}
		if after.Export, err = c.Export.apply(before.Export); err != nil {
			return err
		}
		out = after
		if after.DefaultRestore == before.DefaultRestore && after.DefaultSimilarWords == before.DefaultSimilarWords &&
			same(after.UnusedRetentionDays, before.UnusedRetentionDays) &&
			after.Language == before.Language && after.Country == before.Country && !after.Export.changed(before.Export) {
			return errNothing // and the row that the lock made is not kept
		}
		params := queries.UpdateSettingsParams{DefaultRestore: restoreOf(after.DefaultRestore), DefaultSimilarWords: after.DefaultSimilarWords,
			Language: optional(after.Language), Country: optional(after.Country)}
		if after.UnusedRetentionDays != nil {
			days := int32(*after.UnusedRetentionDays) //nolint:gosec // bounded by the API and by the table
			params.UnusedRetentionDays = &days
		}
		if err := q.UpdateSettings(ctx, params); err != nil {
			return err
		}
		if after.Export.changed(before.Export) {
			if err := s.writeExport(ctx, tx, t, c.Export, &after.Export); err != nil {
				return err
			}
			out.Export = after.Export
		}
		if audit != nil {
			return audit(ctx, tx, before, after)
		}
		return nil
	})
	if errors.Is(err, errNothing) {
		err = nil
	}
	if err != nil {
		return Settings{}, translate(err)
	}
	return out, nil
}
