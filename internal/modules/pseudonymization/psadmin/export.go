package psadmin

// The values of the vault read whole, for the export of a tenant: a stream of lines, a piece of a scope at a time.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

const (
	exportOperation = "export"
	// scopesPerPage is how many scopes are listed at a time.
	scopesPerPage = 200
)

// ExportVaultValues serves exportVaultValues. What can be refused is refused here, before the first byte of the
// answer; the stream then reads, records and writes one piece after the other.
func (s *Server) ExportVaultValues(ctx context.Context, in adminapi.ExportVaultValuesInput) (*adminapi.Stream, error) {
	start := time.Now()
	finish := func(ctx context.Context, err error) error {
		if err != nil {
			err = s.refused(ctx, exportOperation, err)
		}
		s.o.Metrics().ObservePseudonymizationRequest(exportOperation, outcomeOf(err), time.Since(start))
		return err
	}
	var t tenant.ID
	var chosen []psstore.Scope
	err := func() error {
		ctx, cancel := context.WithTimeout(ctx, operationTimeout)
		defer cancel()
		if err := s.gate(ctx, GateSchema, &s.complete); err != nil {
			return err
		}
		var err error
		if t, err = admin.TenantID(in.Tenant); err != nil {
			return err
		}
		for _, name := range in.Body.Scopes {
			x, err := s.o.Store.Describe(ctx, t, name)
			if err != nil {
				return err
			}
			// A scope that was erased whole keeps no name and holds nothing.
			if x.Name != nil {
				chosen = append(chosen, x)
			}
		}
		// The order of creation, each scope once.
		slices.SortFunc(chosen, func(a, b psstore.Scope) int { return strings.Compare(a.ID, b.ID) })
		chosen = slices.CompactFunc(chosen, func(a, b psstore.Scope) bool { return a.ID == b.ID })
		return nil
	}()
	if err != nil {
		return nil, finish(ctx, err)
	}
	all := len(in.Body.Scopes) == 0
	return &adminapi.Stream{ContentType: "application/x-ndjson", Filename: "pseudonymization-values.ndjson",
		Write: func(ctx context.Context, w io.Writer) error {
			err := s.writeValues(ctx, t, all, chosen, w)
			if err != nil {
				// The line says where the stream stopped and nothing of what it read.
				s.o.Logger.WarnContext(ctx, "pseudonymization export stopped", "request_id", admin.RequestID(ctx))
			}
			return finish(ctx, err)
		}}, nil
}

// writeValues writes the lines of the chosen scopes, or of every scope of the tenant.
func (s *Server) writeValues(ctx context.Context, t tenant.ID, all bool, chosen []psstore.Scope, w io.Writer) error {
	if all {
		after := ""
		for {
			list, err := s.o.Store.List(ctx, t, after, scopesPerPage)
			if err != nil {
				return err
			}
			for _, x := range list {
				if x.Name == nil {
					continue
				}
				if err := s.writeScope(ctx, t, x.ID, *x.Name, w); err != nil {
					return err
				}
			}
			if len(list) < scopesPerPage {
				break
			}
			after = list[len(list)-1].ID
		}
	}
	for _, x := range chosen {
		if err := s.writeScope(ctx, t, x.ID, *x.Name, w); err != nil {
			return err
		}
	}
	// A deletion empties the vault: a list that it cut short would read as a whole one.
	return s.o.Store.Active(ctx, t)
}

// writeScope writes the lines of a scope. Each piece is recorded, and the record committed, before its lines.
func (s *Server) writeScope(ctx context.Context, t tenant.ID, id, name string, w io.Writer) error {
	var after psstore.Cursor
	for {
		values, next, err := s.exportPiece(ctx, t, id, after)
		if err != nil || len(values) == 0 {
			return err
		}
		var buf bytes.Buffer
		lines := json.NewEncoder(&buf)
		lines.SetEscapeHTML(false)
		for _, v := range values {
			if err := lines.Encode(lineOf(id, name, v)); err != nil {
				return errors.New("psadmin: a line of the export could not be written")
			}
		}
		if _, err := w.Write(buf.Bytes()); err != nil {
			return err
		}
		if f, ok := w.(interface{ Flush() error }); ok {
			if err := f.Flush(); err != nil {
				return err
			}
		}
		if len(values) < psstore.ExportPieceSize {
			return nil
		}
		after = next
	}
}

func (s *Server) exportPiece(ctx context.Context, t tenant.ID, id string, after psstore.Cursor) ([]psstore.Value, psstore.Cursor, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return s.o.Store.ExportPiece(ctx, t, id, after, func(ctx context.Context, tx store.Tx, values []psstore.Value) error {
		tokens := make([]string, len(values))
		for i, v := range values {
			w := wordOf(v)
			tokens[i] = w.Label + "_" + strconv.Itoa(w.Number)
		}
		return s.record(ctx, tx, t, "pseudonymization.export", resourceScope, id,
			map[string]any{"tokens": tokens, "count": len(tokens)})
	})
}

// wordOf is the word of the token of a value, with its label in English.
func wordOf(v psstore.Value) token.Word {
	label := v.Ref.Label
	if v.Ref.Kind != scope.KindOther {
		label = token.Label(string(v.Ref.Kind), v.Family, token.English)
	}
	return token.Word{Label: label, Number: v.Ref.Number}
}

func lineOf(scopeID, name string, v psstore.Value) adminapi.VaultValue {
	created := v.CreatedAt.UTC()
	out := adminapi.VaultValue{ScopeID: scopeID, Scope: name, Token: token.Token{Words: []token.Word{wordOf(v)}}.String(),
		Kind: string(v.Ref.Kind), Value: v.Text, CreatedAt: &created, LastUsedOn: v.LastUsed.Format(time.DateOnly)}
	for _, p := range v.People {
		out.People = append(out.People, adminapi.VaultValuePerson{ID: p.ID, Number: p.Number, Active: p.Active})
	}
	return out
}

// refusedInactive is the answer for a tenant that stopped being active: the same as at the door.
func refusedInactive() *adminapi.RequestError {
	return refusal(http.StatusForbidden, adminapi.ProblemCodeTenantSuspended)
}
