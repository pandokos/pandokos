package psadmin

import (
	"context"
	"net/http"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
	"github.com/pandokos/pandokos/internal/telemetry"
)

const (
	// tokensPerRow bounds the tokens of one audit row of a restoration.
	tokensPerRow = 200
	// maxListed bounds each list of tokens of an answer.
	maxListed = 200
)

// lookup is what the tokens of the texts give against what the scope holds, with no value.
type lookup struct {
	meta   psstore.Meta
	near   func(string) bool
	report scope.RestoreReport
	words  []scope.WrittenWord // of the tokens that are restored
	left   int
}

// look reads the tokens of the views against the entries the scope holds.
func look(views []jsontext.View, meta psstore.Meta, held map[scope.Ref]scope.Shown) lookup {
	l := lookup{meta: meta, near: token.NearOf(meta.Labels)}
	_, l.report = scope.Restore(views, held, l.near)
	l.words, l.left = scope.Tally(views, held, l.near)
	return l
}

// RestoreTexts serves restoreTexts. The storage records and commits what is restored before it opens any value.
func (s *Server) RestoreTexts(ctx context.Context, in adminapi.RestoreTextsInput) (*adminapi.RestoreResponse, error) {
	return run(ctx, s, "restore", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.RestoreResponse, error) {
		views, err := decode(in.Body.Texts, false)
		if err != nil {
			return nil, err
		}
		refs, _ := scope.Refs(views, token.NearOf(nil))
		var l lookup
		var refusedTexts []adminapi.FieldError
		meta, shown, err := s.o.Store.Restore(ctx, t, in.Body.Scope, refs,
			func(m psstore.Meta, held map[scope.Ref]scope.Shown) ([]scope.Ref, func(context.Context, store.Tx) error) {
				l, refusedTexts = look(views, m, held), nil
				if in.Body.Strict && l.left > 0 {
					refusedTexts = leftIn(views, held, l.near)
					// The refusal is recorded: the counts and no token.
					return nil, func(ctx context.Context, tx store.Tx) error {
						e := admin.TenantEvent(ctx, "pseudonymization.restore", resourceScope, m.ID, map[string]any{
							"texts": len(views), "restored": 0, "not_restored": l.left, "row": 1, "rows": 1})
						e.Outcome = "failure"
						return s.o.Record(ctx, tx, t, e)
					}
				}
				used := make([]scope.Ref, len(l.words))
				for i, w := range l.words {
					used[i] = w.Ref
				}
				return used, func(ctx context.Context, tx store.Tx) error {
					return s.recordRestoration(ctx, tx, t, len(views), l)
				}
			})
		if err != nil {
			return nil, err
		}
		if refusedTexts != nil {
			s.countTokens(0, l.report) // nothing was restored
			return nil, refusal(http.StatusConflict, adminapi.ProblemCodeTokensNotRestored, refusedTexts...)
		}
		repl, rep := scope.Restore(views, shown, token.NearOf(meta.Labels))
		texts, err := rewrite(views, repl)
		if err != nil {
			return nil, err
		}
		s.countTokens(rep.Restored, rep)
		return &adminapi.RestoreResponse{Texts: texts, Restored: rep.Restored, Unknown: nonNil(rep.Unknown),
			Incomplete: nonNil(rep.Incomplete), Near: nonNil(rep.Near), Nested: nonNil(rep.Nested)}, nil
	})
}

// countTokens records what a call of restore found of its tokens.
func (s *Server) countTokens(restored int, r scope.RestoreReport) {
	m := s.o.Metrics()
	for i, n := range []int{restored, len(r.Unknown), len(r.Incomplete), len(r.Near), len(r.Nested)} {
		m.PseudonymizationTokens(telemetry.PseudonymizationTokenKinds[i], n)
	}
}

// leftIn gives the positions of the texts that hold something that is not restored.
func leftIn(views []jsontext.View, held map[scope.Ref]scope.Shown, near func(string) bool) []adminapi.FieldError {
	var out []adminapi.FieldError
	for i := range views {
		if _, left := scope.Tally(views[i:i+1], held, near); left > 0 {
			out = append(out, adminapi.FieldError{Field: textField(i), Message: "holds a token that is not restored"})
		}
	}
	return out
}

// recordRestoration writes the rows of a restoration: as many as hold all the tokens, none cut.
func (s *Server) recordRestoration(ctx context.Context, tx store.Tx, t tenant.ID, texts int, l lookup) error {
	tokens := make([]string, len(l.words))
	for i, w := range l.words {
		tokens[i] = w.Written
	}
	parts := slices.Collect(slices.Chunk(tokens, tokensPerRow))
	if len(parts) == 0 {
		parts = [][]string{{}}
	}
	for i, part := range parts {
		if err := s.record(ctx, tx, t, "pseudonymization.restore", resourceScope, l.meta.ID, map[string]any{
			"texts": texts, "restored": l.report.Restored, "not_restored": l.left, "tokens": part,
			"row": i + 1, "rows": len(parts)}); err != nil {
			return err
		}
	}
	return nil
}

// CheckTexts serves checkTexts: no value is read.
func (s *Server) CheckTexts(ctx context.Context, in adminapi.CheckTextsInput) (*adminapi.CheckResponse, error) {
	return run(ctx, s, "check", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.CheckResponse, error) {
		views, err := decode(in.Body.Texts, false)
		if err != nil {
			return nil, err
		}
		refs, _ := scope.Refs(views, token.NearOf(nil))
		meta, held, err := s.o.Store.Check(ctx, t, in.Body.Scope, refs)
		if err != nil {
			return nil, err
		}
		l := look(views, meta, held)
		near := slices.Clone(l.report.Near)
		for _, w := range scope.Bare(views, l.near) {
			if len(near) < maxListed && !slices.Contains(near, w) {
				near = append(near, w)
			}
		}
		return &adminapi.CheckResponse{Known: len(l.words), Unknown: nonNil(l.report.Unknown),
			Incomplete: nonNil(l.report.Incomplete), Near: nonNil(near), Nested: nonNil(l.report.Nested)}, nil
	})
}
