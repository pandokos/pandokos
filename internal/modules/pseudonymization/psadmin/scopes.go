package psadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

func modeName(m canon.Mode) adminapi.PseudonymizationRestoreMode {
	if m == canon.Exact {
		return adminapi.PseudonymizationRestoreModeExact
	}
	return adminapi.PseudonymizationRestoreModeNormalized
}

func modeOf(name adminapi.PseudonymizationRestoreMode) canon.Mode {
	if name == adminapi.PseudonymizationRestoreModeExact {
		return canon.Exact
	}
	return canon.Normalized
}

func described(i Info) *adminapi.PseudonymizationScope {
	return &adminapi.PseudonymizationScope{ID: i.ID, Name: i.Name, Restore: modeName(i.Options.Restore),
		SimilarWords: i.Options.SimilarWords, RetiredInto: i.RetiredInto, Entries: i.Entries, People: i.People,
		CreatedAt: i.CreatedAt.UTC(), ErasedAt: admin.UTCPtr(i.ErasedAt)}
}

// RetireScope serves retireScope.
func (s *Server) RetireScope(ctx context.Context, in adminapi.RetireScopeInput) (*adminapi.PseudonymizationScope, error) {
	return run(ctx, s, "retire", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationScope, error) {
		from, into := in.Body.Scope, in.Body.Into
		if from == into {
			return nil, invalid("into", "must be another scope")
		}
		err := s.o.Store.Group(ctx, t, []string{from, into}, false, func(tx store.Tx, group []Meta) error {
			if len(group) < 2 || !group[0].Exists || !group[1].Exists {
				return ErrNotFound
			}
			for _, m := range group[:2] {
				if m.RetiredInto != "" {
					return &RetiredError{Successor: m.Successor}
				}
			}
			moved, err := s.o.Store.Retire(ctx, tx, t, group[0], group[1])
			if err != nil {
				return err
			}
			return s.record(ctx, tx, t, "pseudonymization.retire", resourceScope, group[0].ID,
				map[string]any{"into": group[1].ID, "moved": moved})
		})
		if err != nil {
			return nil, err
		}
		info, err := s.o.Store.Describe(ctx, t, from)
		if err != nil {
			return nil, err
		}
		return described(info), nil
	})
}

// ConfigureScope serves configureScope.
func (s *Server) ConfigureScope(ctx context.Context, in adminapi.ConfigureScopeInput) (*adminapi.PseudonymizationScope, error) {
	return run(ctx, s, "configure", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationScope, error) {
		change := func(m Meta, current scope.Options) (scope.Options, error) {
			if m.RetiredInto != "" {
				return current, &RetiredError{Successor: m.Successor}
			}
			next := current
			if in.Body.Restore.Set {
				next.Restore = modeOf(in.Body.Restore.Value)
			}
			if in.Body.SimilarWords.Set {
				next.SimilarWords = in.Body.SimilarWords.Value
			}
			if next.Restore != current.Restore && m.Entries+m.People > 0 {
				return current, invalidState("restore", "cannot change while the scope has entries or people")
			}
			if next.SimilarWords && next.Restore == canon.Exact {
				field := "restore"
				if in.Body.SimilarWords.Set {
					field = "similar_words"
				}
				return current, invalidState(field, "similar words need the normalized restoration")
			}
			return next, nil
		}
		info, err := s.o.Store.Configure(ctx, t, in.Body.Scope, change,
			func(tx store.Tx, m Meta, before, after scope.Options, _ bool) error {
				detail := map[string]any{}
				if before.Restore != after.Restore {
					detail["restore"] = admin.Change(modeName(before.Restore), modeName(after.Restore))
				}
				if before.SimilarWords != after.SimilarWords {
					detail["similar_words"] = admin.Change(before.SimilarWords, after.SimilarWords)
				}
				return s.record(ctx, tx, t, "pseudonymization_scope.configure", resourceScope, m.ID, detail)
			})
		if err != nil {
			return nil, err
		}
		return described(info), nil
	})
}

// DescribeScope serves describeScope.
func (s *Server) DescribeScope(ctx context.Context, in adminapi.DescribeScopeInput) (*adminapi.PseudonymizationScope, error) {
	return run(ctx, s, "describe", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationScope, error) {
		info, err := s.o.Store.Describe(ctx, t, in.Body.Scope)
		if err != nil {
			return nil, err
		}
		return described(info), nil
	})
}

// ListScopes serves listScopes. The cursor is the identifier of the last scope of the page before.
func (s *Server) ListScopes(ctx context.Context, in adminapi.ListScopesInput) (*adminapi.PseudonymizationScopeList, error) {
	return run(ctx, s, "list", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationScopeList, error) {
		if in.Cursor != "" {
			// An identifier of the platform has the form of a tenant's.
			if _, err := tenant.ParseID(in.Cursor); err != nil {
				return nil, invalid("cursor", "is not a cursor of this collection")
			}
		}
		limit, ask := admin.LimitOf(in.Limit)
		found, err := s.o.Store.List(ctx, t, in.Cursor, int(ask))
		if err != nil {
			return nil, err
		}
		out := &adminapi.PseudonymizationScopeList{Items: []adminapi.PseudonymizationScope{}}
		if len(found) > limit {
			found = found[:limit]
			out.NextCursor = found[limit-1].ID
		}
		for _, i := range found {
			out.Items = append(out.Items, *described(i))
		}
		return out, nil
	})
}
