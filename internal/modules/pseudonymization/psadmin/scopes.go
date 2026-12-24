package psadmin

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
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

func described(x psstore.Scope) *adminapi.PseudonymizationScope {
	out := &adminapi.PseudonymizationScope{ID: x.ID, Restore: modeName(x.Restore), SimilarWords: x.SimilarWords,
		Entries: x.Entries, People: x.People, CreatedAt: x.CreatedAt.UTC(), ErasedAt: admin.UTCPtr(x.ErasedAt)}
	if x.Name != nil {
		out.Name = *x.Name
	}
	if x.RetiredInto != nil {
		out.RetiredInto = *x.RetiredInto
	}
	return out
}

// RetireScope serves retireScope.
func (s *Server) RetireScope(ctx context.Context, in adminapi.RetireScopeInput) (*adminapi.PseudonymizationScope, error) {
	return run(ctx, s, "retire", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationScope, error) {
		from, into := in.Body.Scope, in.Body.Into
		if from == into {
			return nil, invalid("into", "must be another scope")
		}
		err := s.o.Store.Group(ctx, t, []string{from, into}, false, func(ctx context.Context, g *psstore.Group) error {
			moved, err := g.Retire(ctx)
			if err != nil {
				return err
			}
			retiredID, successorID := g.Named(0).ID, g.Named(1).ID
			g.Record(func(ctx context.Context, tx store.Tx) error {
				return s.record(ctx, tx, t, "pseudonymization.retire", resourceScope, retiredID,
					map[string]any{"into": successorID, "moved": moved})
			})
			return nil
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
		var similar *bool
		var restore *canon.Mode
		if in.Body.SimilarWords.Set {
			similar = &in.Body.SimilarWords.Value
		}
		if in.Body.Restore.Set {
			m := modeOf(in.Body.Restore.Value)
			restore = &m
		}
		info, err := s.o.Store.Configure(ctx, t, in.Body.Scope, similar, restore,
			func(ctx context.Context, tx store.Tx, before, after psstore.Scope, _ bool) error {
				detail := map[string]any{}
				if before.Restore != after.Restore {
					detail["restore"] = admin.Change(modeName(before.Restore), modeName(after.Restore))
				}
				if before.SimilarWords != after.SimilarWords {
					detail["similar_words"] = admin.Change(before.SimilarWords, after.SimilarWords)
				}
				return s.record(ctx, tx, t, "pseudonymization_scope.configure", resourceScope, before.ID, detail)
			})
		if errors.Is(err, psstore.ErrInvalidState) {
			// The words that are asked for need the normalized restoration; a scope with content keeps its own.
			if similar != nil && *similar {
				return nil, invalidState("similar_words", "needs the normalized restoration")
			}
			return nil, invalidState("restore", "cannot change while the scope has entries or people, or similar words")
		}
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
