package psgateway

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/rules"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// The words of a policy and of where it comes from.
const (
	sourceExempt, sourceNone = psstore.SourceExempt, psstore.SourceNone
	analyseMarked            = "marked"
	unreadableAllowed        = "allow"
)

// maxScopeHops bounds the successors of retired scopes that a call follows.
const maxScopeHops = 4

// attempts is how often a call is computed again when an entry it used was deleted meanwhile.
const attempts = 3

// call is the protection of one call while it is made.
type call struct {
	g        *Gateway
	c        Call
	pipeline *detect.Pipeline

	inputs [][]segment     // of each text of the request
	views  []jsontext.View // of the segments that are protected, in order
	spans  detect.Spans
	found  detect.Scanned
	rules  *policy.Compiled

	// What is searched and never changed, and what Scan found in it.
	searched        []jsontext.View
	searchedScanned detect.Scanned

	out computed
}

// computed is what one computation on a state of the scope gives.
type computed struct {
	texts    []string // the segments that are protected, rewritten
	issued   map[scope.Ref]scope.Shown
	replaced int
	plan     scope.Plan
}

// protect makes a protected call: the views of its texts, what the rules and the recognizer find, the tokens of
// its scope, and the check of what is searched.
func (g *Gateway) protect(ctx context.Context, c Call, k known) (*Session, error) {
	x := &call{g: g, c: c, rules: k.rules, pipeline: g.pipeline(c.Tenant)}
	if err := x.divide(k.applied.Policy.Analyse == analyseMarked); err != nil {
		return nil, err
	}
	// The bound comes first: what follows costs as much as the texts are long.
	if err := x.bound(); err != nil {
		return nil, err
	}
	if err := x.decode(); err != nil {
		return nil, err
	}
	var err error
	if x.found, err = x.pipeline.ScanEach(ctx, x.views, k.rules); err != nil {
		return nil, err
	}
	if x.searchedScanned, err = x.pipeline.ScanEach(ctx, x.searched, k.rules); err != nil {
		return nil, err
	}
	// A policy with no kind that the recognizer finds does not ask it.
	mode := detect.ModeKnown
	if k.rules.Names || k.rules.Address {
		mode = "all"
	}
	if x.spans, err = x.pipeline.Recognize(ctx, mode, x.views, recognizer.WithRequestID(c.RequestID)); err != nil {
		return nil, err
	}
	if err := x.identifiers(); err != nil {
		return nil, err
	}
	scopeID, err := x.apply(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := newSession(x.out.issued)
	s.state, s.texts = StateProtected, x.rebuild()
	s.report.ValuesProtected = x.out.replaced
	s.record = &record{store: g.store, tenant: c.Tenant, requestID: c.RequestID, account: c.Account, scope: scopeID,
		operation: c.Operation}
	return s, nil
}

// divide cuts each text into what is protected and what is left: the whole of it, or its marked parts.
func (x *call) divide(marking bool) error {
	x.inputs = make([][]segment, len(x.c.Texts))
	if !marking {
		for i, t := range x.c.Texts {
			x.inputs[i] = []segment{{text: t.Value, protect: true}}
		}
		return nil
	}
	if x.c.Marker == "" {
		return refuse(codeNotProtectable, "marker")
	}
	found := false
	for i, t := range x.c.Texts {
		segments, ok := marked(t.Value, x.c.Marker)
		if !ok {
			return refuse(codeNotProtectable, "marker")
		}
		found = found || slices.ContainsFunc(segments, func(s segment) bool { return s.protect })
		x.inputs[i] = segments
	}
	if !found {
		return refuse(codeNotProtectable, "marker")
	}
	// What is not marked is the caller's, its reasoning blocks included.
	x.c.Searched = nil
	return nil
}

func (x *call) bound() error {
	left := x.g.maxCharacters
	count := func(s string) { left -= utf8.RuneCountInString(s) }
	for _, segments := range x.inputs {
		for _, s := range segments {
			if s.protect {
				count(s.text)
			}
		}
	}
	for _, s := range slices.Concat(x.c.Searched, x.c.Metadata) {
		count(s)
	}
	if left < 0 {
		return refuse(codeLimit, reasonText)
	}
	return nil
}

func (x *call) decode() error {
	add := func(to *[]jsontext.View, text string) error {
		v, err := jsontext.Decode(text, true)
		if err != nil {
			return refuse(codeNotProtectable, "document")
		}
		*to = append(*to, v)
		return nil
	}
	for _, segments := range x.inputs {
		for _, s := range segments {
			if !s.protect {
				continue
			}
			if err := add(&x.views, s.text); err != nil {
				return err
			}
		}
	}
	for _, s := range slices.Concat(x.c.Searched, x.c.Metadata) {
		if err := add(&x.searched, s); err != nil {
			return err
		}
	}
	return nil
}

// rebuild puts the protected segments back between what was left of each text.
func (x *call) rebuild() []string {
	next := 0
	out := make([]string, len(x.inputs))
	for i, segments := range x.inputs {
		var b strings.Builder
		for _, s := range segments {
			if s.protect {
				s.text = x.out.texts[next]
				next++
			}
			b.WriteString(s.text)
		}
		out[i] = b.String()
	}
	return out
}

// apply computes the call on the state of its scope and writes what is new, and gives the identifier of the
// scope. Without a scope the state is one of the memory, and nothing is read or written.
func (x *call) apply(ctx context.Context) (string, error) {
	if x.c.Scope == "" {
		// As a scope does by default: a value is known whatever its capitals and spaces.
		state := &scope.State{Lists: x.g.lists, Options: scope.Options{Restore: canon.Normalized}}
		return "", x.compute(state)
	}
	name, hops := x.c.Scope, 0
	// follow goes to the successor of a retired scope.
	follow := func(successor string) error {
		// A reasoning block keeps the tokens of the scope that was retired, and its numbers may name others here.
		if x.c.Reasoning {
			return refuse(codeNotProtectable, "successor")
		}
		if hops++; successor == "" || hops > maxScopeHops {
			return refuse(codeUnavailable, reasonVault)
		}
		name = successor
		return nil
	}
	for tried := 0; ; {
		id, err := x.write(ctx, name)
		var retired *psstore.RetiredError
		switch {
		case errors.As(err, &retired):
			if err := follow(retired.Successor); err != nil {
				return "", err
			}
		case errors.Is(err, psstore.ErrChanged):
			if tried++; tried == attempts {
				return "", err
			}
		default:
			return id, err
		}
	}
}

// write reads the scope of a name, computes the call on it and writes what it adds.
func (x *call) write(ctx context.Context, name string) (string, error) {
	store, t := x.g.store, x.c.Tenant
	state, meta, err := store.Read(ctx, t, name)
	if err != nil {
		return "", err
	}
	if err := meta.Retired(); err != nil {
		return "", err
	}
	limited := func(state *scope.State, meta psstore.Meta) (scope.Plan, error) {
		if err := meta.Retired(); err != nil {
			return scope.Plan{}, err
		}
		if err := ctx.Err(); err != nil {
			return scope.Plan{}, err
		}
		if err := x.compute(state); err != nil {
			return scope.Plan{}, err
		}
		if len(x.out.plan.Entries) > x.g.maxNewValues {
			return scope.Plan{}, refuse(codeLimit, reasonNewValues)
		}
		return x.out.plan, nil
	}
	p, err := limited(state, meta)
	if err != nil {
		return "", err
	}
	if !changes(p) {
		if len(p.Used) == 0 {
			return meta.ID, nil
		}
		return meta.ID, store.TouchUsed(ctx, t, meta, p.Used)
	}
	// Protecting writes no audit row.
	_, written, err := store.Write(ctx, t, name, meta, true, limited, nil)
	if written.ID == "" {
		written = meta
	}
	return written.ID, err
}

// changes reports whether a plan writes anything but the day of use of what was used.
func changes(p scope.Plan) bool {
	return len(p.Entries)+len(p.People)+len(p.Links)+len(p.Removed)+len(p.Restored)+len(p.Cleared)+len(p.Roles)+
		len(p.Deleted.Entries)+len(p.Deleted.People)+len(p.Deleted.Links) > 0
}

// nearOf says which labels make a near miss of a token: the reserved ones and those the scope has.
func nearOf(known scope.Known) func(string) bool {
	own := map[string]bool{}
	for _, v := range known.Values {
		if v.Ref.Kind == canon.Other {
			own[v.Ref.Label] = true
		}
	}
	return func(label string) bool {
		_, reserved := token.Reserved(label)
		return reserved || own[label]
	}
}

// compute gives each value of the texts its token on one state of the scope, which it does not change, and checks
// what is searched against it.
func (x *call) compute(state *scope.State) error {
	state.Lists, state.Options.Labels = x.g.lists, x.rules.Labels
	known := state.Known()
	read, repl, plan, err := x.find(state, known)
	if err != nil {
		return err
	}
	// A value that was found at one place is from now on looked for in every text, as it will be in the next call:
	// what is found late must not leave in clear where it stands earlier.
	if len(plan.Entries) > 0 {
		fresh := &scope.State{Lists: x.g.lists, Options: state.Options}
		fresh.Apply(scope.Plan{Entries: plan.Entries})
		known = known.With(fresh.Known())
		if read, repl, plan, err = x.find(state, known); err != nil {
			return err
		}
	}
	out := computed{texts: make([]string, len(read)), issued: map[scope.Ref]scope.Shown{}, plan: plan}
	made := map[scope.Ref]scope.Shown{}
	for _, e := range plan.Entries {
		made[scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}] = scope.Shown{Text: e.Shown, AsNumber: e.AsNumber}
	}
	for i, v := range read {
		if out.texts[i], err = v.Rewrite(repl[i]); err != nil {
			return err
		}
		for _, r := range repl[i] {
			out.replaced++
			written, _, ok := token.At(r.With)
			if !ok {
				return refuse(codeUnavailable, "internal")
			}
			for _, w := range written.Words {
				ref := scope.RefOf(w)
				value, ok := made[ref]
				if !ok {
					value, ok = state.Shown(ref)
				}
				if !ok {
					return refuse(codeUnavailable, "internal")
				}
				out.issued[ref] = value
			}
		}
	}
	if x.holdsValue(x.searched, x.searchedScanned, known) {
		return refuse(codeNotProtectable, "searched")
	}
	for _, id := range x.c.Identifiers {
		v, err := jsontext.Decode(id.Value, false)
		if err != nil {
			return refuse(codeNotProtectable, "document")
		}
		scanned, err := x.pipeline.Scan([]jsontext.View{v}, x.rules)
		if err != nil {
			return err
		}
		if x.holdsValue([]jsontext.View{v}, scanned, known) {
			return &Refusal{Code: codeNotProtectable, Reason: "identifier", Member: id.Member}
		}
	}
	x.out = out
	return nil
}

// find gives the values of the texts for what is known, and the tokens that the state gives them.
func (x *call) find(state *scope.State, known scope.Known) ([]jsontext.View, [][]jsontext.Replacement, scope.Plan, error) {
	found, read, _ := x.pipeline.Find(x.views, x.spans, x.found, known, nearOf(known))
	texts := make([]scope.Text, len(read))
	for i, v := range read {
		texts[i] = scope.Text{View: v}
	}
	repl, plan, _, err := state.Protect(texts, found)
	return read, repl, plan, err
}

// holdsValue reports whether the views hold a known value or what the rules find, without the recognizer. A token
// is no value.
func (x *call) holdsValue(views []jsontext.View, scanned detect.Scanned, known scope.Known) bool {
	found, _, _ := x.pipeline.Find(views, detect.Spans{}, scanned, known, nearOf(known))
	return slices.ContainsFunc(found, func(list []scope.Found) bool {
		return slices.ContainsFunc(list, func(f scope.Found) bool { return f.Kind != canon.Text })
	})
}

// identifiers refuses a call where an identifier holds a name of the lists, or an address where the policy
// protects those.
func (x *call) identifiers() error {
	if !x.rules.Names {
		return nil
	}
	for _, id := range x.c.Identifiers {
		// An identifier joins words with signs: the lists read words.
		words := strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) || r == '\'' {
				return r
			}
			return ' '
		}, id.Value)
		for _, f := range rules.Find(words, nil, x.g.lists) {
			if f.Kind == rules.Name || x.rules.Address {
				return &Refusal{Code: codeNotProtectable, Reason: "identifier", Member: id.Member}
			}
		}
	}
	return nil
}
