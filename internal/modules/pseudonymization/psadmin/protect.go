package psadmin

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// maxCharacters bounds all the texts of a call together; the document of the API bounds each and their number.
const maxCharacters = 60000

// decode gives the views of the texts of a call. strict refuses a document inside too many strings.
func decode(texts []string, strict bool) ([]jsontext.View, error) {
	total := 0
	for _, t := range texts {
		total += utf8.RuneCountInString(t)
	}
	if total > maxCharacters {
		return nil, invalid("texts", "hold more than 60000 characters together")
	}
	views := make([]jsontext.View, len(texts))
	for i, t := range texts {
		v, err := jsontext.Decode(t, strict)
		if err != nil {
			return nil, notPreserved(i)
		}
		views[i] = v
	}
	return views, nil
}

func notPreserved(text int) error {
	return refusal(http.StatusUnprocessableEntity, adminapi.ProblemCodeJsonNotPreserved,
		adminapi.FieldError{Field: textField(text), Message: "is a document that cannot be kept as it is"})
}

// rewrite puts the replacements into the texts.
func rewrite(views []jsontext.View, repl [][]jsontext.Replacement) ([]string, error) {
	out, err := jsontext.RewriteAll(views, repl)
	var at *jsontext.TextError
	if errors.As(err, &at) && errors.Is(err, jsontext.ErrNotPreserved) {
		return nil, notPreserved(at.Text)
	}
	return out, err
}

// protection is what one computation of a call of protect gives.
type protection struct {
	texts  []string
	report scope.ProtectReport
	found  detect.Report
	plan   scope.Plan
}

// ProtectTexts serves protectTexts.
func (s *Server) ProtectTexts(ctx context.Context, in adminapi.ProtectTextsInput) (*adminapi.ProtectResponse, error) {
	return run(ctx, s, "protect", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.ProtectResponse, error) {
		written := make([]string, len(in.Body.Texts))
		for i, x := range in.Body.Texts {
			written[i] = x.Text
		}
		views, err := decode(written, true)
		if err != nil {
			return nil, err
		}
		texts := make([]scope.Text, len(views))
		for i, v := range views {
			texts[i] = scope.Text{View: v, Protected: in.Body.Texts[i].Protected}
		}
		applied, rules, err := s.rulesOfTheCaller(ctx, t)
		if err != nil {
			return nil, err
		}
		pair, err := s.placed(ctx, applied, rules, in.Body.Language, in.Body.Country)
		if err != nil {
			return nil, err
		}
		var spans detect.Spans
		var scanned detect.Scanned
		asked := false
		var out protection
		pipeline := s.pipeline(t)
		name := in.Body.Scope
		err = again(func() error {
			state, meta, err := s.o.Store.Read(ctx, t, name)
			if err != nil {
				return err
			}
			if err := meta.Retired(); err != nil {
				return err
			}
			// The recognizer is asked once, whatever is computed again.
			if !asked {
				// What the texts and the rules give alone is found once too, and under no lock of the scope. A call
				// that would be too much to scan is refused before the recognizer is asked.
				if scanned, err = pipeline.Scan(views, rules); err != nil {
					return err
				}
				_, catalogue := s.installation()
				spans, err = pipeline.Recognize(ctx, "all", views, detect.Request{Kinds: rules.Kinds,
					Of: slices.Repeat([]detect.Pair{pair}, len(views)), Known: state.Known(), State: state,
					Languages: catalogue.Languages, Scanned: scanned},
					recognizer.WithRequestID(admin.RequestID(ctx)))
				if err != nil {
					return err
				}
				asked = true
			}
			compute := func(state *scope.State, meta psstore.Meta) (scope.Plan, error) {
				if err := meta.Retired(); err != nil {
					return scope.Plan{}, err
				}
				out, err = s.protect(pipeline, state, token.Language(pair.Language), texts, spans, scanned)
				return out.plan, err
			}
			p, err := compute(state, meta)
			if err != nil {
				return err
			}
			if !p.Changes() {
				if len(p.Used) == 0 {
					return nil
				}
				return s.o.Store.TouchUsed(ctx, t, meta, p.Used)
			}
			_, _, err = s.o.Store.Write(ctx, t, name, meta, true, compute, func(ctx context.Context, tx store.Tx, m psstore.Meta, p scope.Plan) error {
				for _, e := range p.Entries {
					if e.AliasOf == 0 {
						continue
					}
					if err := s.record(ctx, tx, t, "pseudonymization.similar_word", resourceScope, m.ID,
						map[string]any{"word": e.Number, "taken_for": e.AliasOf, "cause": "one_slip"}); err != nil {
						return err
					}
				}
				return nil
			})
			return err
		})
		if err != nil {
			return nil, err
		}
		answer := protectAnswer(name, out)
		if applied.Policy != nil {
			answer.Policy = applied.Policy.Name
		}
		for _, c := range answer.Counts {
			s.o.Metrics().PseudonymizationValues(string(c.Kind), c.Known, c.Created)
		}
		s.o.Metrics().PseudonymizationFindings(out.found.Stages, out.found.Allowed)
		return answer, nil
	})
}

// rulesOfTheCaller reads the policy that applies to the caller and compiles it; with none they are the rules of a
// call with no policy. Only a service account has a binding of its own.
func (s *Server) rulesOfTheCaller(ctx context.Context, t tenant.ID) (psstore.Applied, *policy.Compiled, error) {
	account := ""
	if p := admin.PrincipalOf(ctx); p.Kind == authz.KindServiceAccount && p.TenantID == t {
		account = p.ID
	}
	applied, err := s.o.Store.AppliedPolicy(ctx, t, account)
	if err != nil {
		return psstore.Applied{}, nil, err
	}
	if applied.Policy == nil {
		return applied, policy.Baseline(), nil
	}
	rules, err := policy.Compile(applied.Policy)
	if err != nil {
		// The error may hold the expression: it goes neither into the line nor into the answer.
		s.o.Logger.ErrorContext(ctx, "pseudonymization policy unusable", "request_id", admin.RequestID(ctx), "cause", "expression")
		return psstore.Applied{}, nil, unusable()
	}
	return applied, rules, nil
}

// placed gives the language and the country of the texts, those of the request, else those of the tenant, when the
// recognizer lists what the request gives and the policy can be applied with them.
func (s *Server) placed(ctx context.Context, applied psstore.Applied, rules *policy.Compiled, language,
	country string) (detect.Pair, error) {
	for _, m := range [][2]string{{"language", language}, {"country", country}} {
		if m[1] == "" {
			continue
		}
		if err := s.listed(m[0], m[1]); err != nil {
			return detect.Pair{}, err
		}
	}
	pair := detect.Pair{Language: cmp.Or(language, applied.Language), Country: cmp.Or(country, applied.Country)}
	inst, _ := s.installation()
	switch reason := policy.Usable(rules, inst, pair.Country); reason {
	case "":
		// What the request gives is listed: what is not is the tenant's.
		for _, m := range [][2]string{{"language", pair.Language}, {"country", pair.Country}} {
			if inst.Held && m[1] != "" && s.listed(m[0], m[1]) != nil {
				s.o.Logger.ErrorContext(ctx, "pseudonymization policy unusable", "request_id", admin.RequestID(ctx), "cause", m[0])
				return pair, unusable()
			}
		}
		return pair, nil
	case "recognizer_not_configured":
		return pair, refusal(http.StatusConflict, adminapi.ProblemCodeRecognizerNotConfigured)
	case "recognizer_unavailable":
		return pair, refusal(http.StatusServiceUnavailable, adminapi.ProblemCodeRecognizerUnavailable)
	default:
		s.o.Logger.ErrorContext(ctx, "pseudonymization policy unusable", "request_id", admin.RequestID(ctx), "cause", reason)
		return pair, unusable()
	}
}

// protect computes one call on one state of its scope, whose tokens are written in the language of the labels.
func (s *Server) protect(pipeline finder, state *scope.State, labels token.Language, texts []scope.Text, spans detect.Spans,
	scanned detect.Scanned) (protection, error) {
	state.Options.Labels = labels
	p, err := detect.Protect(pipeline, state, texts, spans, scanned, state.Known())
	if err != nil {
		return protection{}, err
	}
	// The texts are rewritten before anything is written: a call that is refused writes nothing.
	rewritten, err := rewrite(p.Views, p.Replacements)
	if err != nil {
		return protection{}, err
	}
	return protection{texts: rewritten, report: p.Scope, found: p.Report, plan: p.Plan}, nil
}

// kinds is the order of the counts of an answer.
var kinds = []scope.Kind{scope.KindName, scope.KindAddress, scope.KindPlace, scope.KindEmail, scope.KindPhone, scope.KindCard, scope.KindBankAccount,
	scope.KindTaxCode, scope.KindVAT, scope.KindIdentityDocument, scope.KindIDCode, scope.KindDate, scope.KindOrganization, scope.KindAccount,
	scope.KindSecret, scope.KindNetworkAddress, scope.KindURL, scope.KindCoordinates, scope.KindVehicle, scope.KindIBAN, scope.KindText, scope.KindOther}

// counts says for each kind how many distinct values the answer holds that the scope knew, and how many it made.
func counts(p scope.Plan) []adminapi.ValueCount {
	known, created := map[scope.Kind]map[scope.Ref]bool{}, map[scope.Kind]int{}
	for _, ref := range p.Used {
		if known[ref.Kind] == nil {
			known[ref.Kind] = map[scope.Ref]bool{}
		}
		known[ref.Kind][ref] = true
	}
	for _, e := range p.Entries {
		created[e.Kind]++
		delete(known[e.Kind], scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number})
	}
	out := []adminapi.ValueCount{}
	for _, k := range kinds {
		if len(known[k])+created[k] > 0 {
			out = append(out, adminapi.ValueCount{Kind: adminapi.PseudonymizationKind(k), Known: len(known[k]), Created: created[k]})
		}
	}
	return out
}

func protectAnswer(name string, p protection) *adminapi.ProtectResponse {
	out := &adminapi.ProtectResponse{Scope: name, Texts: []adminapi.ProtectedText{}, Counts: counts(p.plan),
		SimilarWords: []adminapi.SimilarWord{}, UnknownTokens: nonNil(slices.Clone(p.report.Unknown)),
		OrdinaryLeft: p.found.OrdinaryLeft, Allowed: p.found.Allowed}
	for _, t := range p.texts {
		out.Texts = append(out.Texts, adminapi.ProtectedText{Text: t})
	}
	for _, w := range p.report.SimilarWords {
		out.SimilarWords = append(out.SimilarWords, adminapi.SimilarWord{Given: w.Given, TakenFor: w.TakenFor})
	}
	return out
}
