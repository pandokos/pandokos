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
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

const (
	// tokensPerRow bounds the tokens of one audit row of a restoration.
	tokensPerRow = 200
	// maxListed bounds each list of tokens of an answer.
	maxListed = 200
)

// lookup is what one reading of the tokens of the texts by their numbers gives.
type lookup struct {
	meta   Meta
	rows   []Row // the rows of the words of the tokens that are restored
	near   func(string) bool
	report scope.RestoreReport
	words  []scope.WrittenWord
	left   int
}

// read finds what the tokens of the views name, in the transaction, and what restoring them would give. Nothing is
// opened: every entry found counts as shown.
func (s *Server) read(ctx context.Context, tx store.Tx, name string, views []jsontext.View, sealed bool) (lookup, error) {
	refs, _ := scope.Refs(views, nearOf(nil))
	meta, rows, err := s.o.Store.ByNumber(ctx, tx, name, refs, sealed)
	if err != nil {
		return lookup{}, err
	}
	l := lookup{meta: meta, near: nearOf(meta.Labels)}
	found := map[scope.Ref]scope.Shown{}
	byRef := map[scope.Ref]Row{}
	for _, r := range rows {
		found[r.Ref], byRef[r.Ref] = scope.Shown{}, r
	}
	_, l.report = scope.Restore(views, found, l.near)
	l.words, l.left = scope.Tally(views, found, l.near)
	for _, w := range l.words {
		l.rows = append(l.rows, byRef[w.Ref])
	}
	return l, nil
}

// RestoreTexts serves restoreTexts: what is restored is recorded and committed before any value is opened.
func (s *Server) RestoreTexts(ctx context.Context, in adminapi.RestoreTextsInput) (*adminapi.RestoreResponse, error) {
	return run(ctx, s, "restore", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.RestoreResponse, error) {
		views, err := decode(in.Body.Texts, false)
		if err != nil {
			return nil, err
		}
		var l lookup
		var refusedTexts []adminapi.FieldError
		err = s.again(ctx, func() error {
			return s.o.InTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
				refusedTexts = nil
				var err error
				if l, err = s.read(ctx, tx, in.Body.Scope, views, true); err != nil {
					return err
				}
				if in.Body.Strict && l.left > 0 {
					refusedTexts = leftIn(views, l)
					l.rows = nil
					// The refusal commits its row. A scope that does not exist has nothing to record.
					if !l.meta.Exists {
						return nil
					}
					e := admin.TenantEvent(ctx, "pseudonymization.restore", resourceScope, l.meta.ID, map[string]any{
						"texts": len(views), "restored": 0, "not_restored": l.left, "row": 1, "rows": 1})
					e.Outcome = "failure"
					return s.o.Record(ctx, tx, t, e)
				}
				if !l.meta.Exists {
					return nil
				}
				if len(l.rows) > 0 {
					ids := make([]string, len(l.rows))
					for i, r := range l.rows {
						ids[i] = r.ID
					}
					if err := s.o.Store.Touch(ctx, tx, ids); err != nil {
						return err
					}
				}
				return s.recordRestoration(ctx, tx, t, len(views), l)
			})
		})
		if err != nil {
			return nil, err
		}
		if refusedTexts != nil {
			return nil, refusal(http.StatusConflict, adminapi.ProblemCodeTokensNotRestored, refusedTexts...)
		}
		shown := map[scope.Ref]scope.Shown{}
		if len(l.rows) > 0 {
			if shown, err = s.o.Store.Open(ctx, t, l.rows); err != nil {
				return nil, err
			}
		}
		repl, rep := scope.Restore(views, shown, l.near)
		texts, err := rewrite(views, repl)
		if err != nil {
			return nil, err
		}
		return &adminapi.RestoreResponse{Texts: texts, Restored: rep.Restored, Unknown: nonNil(rep.Unknown),
			Incomplete: nonNil(rep.Incomplete), Near: nonNil(rep.Near), Nested: nonNil(rep.Nested)}, nil
	})
}

// leftIn gives the positions of the texts that hold something that is not restored.
func leftIn(views []jsontext.View, l lookup) []adminapi.FieldError {
	found := map[scope.Ref]scope.Shown{}
	for _, r := range l.rows {
		found[r.Ref] = scope.Shown{}
	}
	var out []adminapi.FieldError
	for i := range views {
		if _, left := scope.Tally(views[i:i+1], found, l.near); left > 0 {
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
		var l lookup
		if err := s.o.InTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
			l, err = s.read(ctx, tx, in.Body.Scope, views, false)
			return err
		}); err != nil {
			return nil, err
		}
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
