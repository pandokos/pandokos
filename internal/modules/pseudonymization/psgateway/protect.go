package psgateway

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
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

	// pair is the language and the country of the call, and the labels of its tokens follow its language.
	pair detect.Pair

	inputs [][]segment     // of each text of the request
	views  []jsontext.View // of the segments that are protected, in order
	pairs  []detect.Pair   // of each view
	asked  bool            // the recognizer is asked once for a call
	spans  detect.Spans
	found  detect.Scanned
	rules  *policy.Compiled

	// What is searched and never changed, and what Scan found in it.
	searched        []jsontext.View
	searchedScanned detect.Scanned
	certain         detect.Spans // what a rule of the recognizer verified in it

	// The identifiers, one view for each, and what Scan found in them.
	named        []jsontext.View
	namedScanned detect.Scanned

	// The names of participants among the identifiers, which are asked about: each name once, with the identifier
	// that first holds it.
	participants       []int
	participantViews   []jsontext.View
	participantScanned detect.Scanned
	participantCertain detect.Spans // what refuses one of them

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
	x := &call{g: g, c: c, rules: k.rules, pipeline: g.pipeline(c.Tenant),
		pair: filled(detect.Pair{Language: c.Language, Country: c.Country},
			detect.Pair{Language: k.applied.Language, Country: k.applied.Country})}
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
	if err := x.usable(); err != nil {
		return nil, err
	}
	var err error
	if x.found, err = x.pipeline.ScanEach(ctx, x.views, k.rules); err != nil {
		return nil, err
	}
	if x.searchedScanned, err = x.pipeline.ScanEach(ctx, x.searched, k.rules); err != nil {
		return nil, err
	}
	if x.namedScanned, err = x.pipeline.ScanEach(ctx, x.named, k.rules); err != nil {
		return nil, err
	}
	if x.participantScanned, err = x.pipeline.ScanEach(ctx, x.participantViews, k.rules); err != nil {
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
	// A marker is looked for as written, in the texts. One that is there once the escapes of JSON are read, at any
	// depth, or that stands in a part that is never changed, says that the caller marked what would be sent as it is.
	ignored := func(s string) bool { return strings.Contains(jsontext.Unescape(s), markerStart(x.c.Marker)) }
	found := false
	for i, t := range x.c.Texts {
		segments, ok := marked(t.Value, x.c.Marker)
		if !ok {
			return refuse(codeNotProtectable, "marker")
		}
		found = found || slices.ContainsFunc(segments, func(s segment) bool { return s.protect })
		if slices.ContainsFunc(segments, func(s segment) bool { return !s.protect && ignored(s.text) }) {
			return refuse(codeNotProtectable, "marker")
		}
		x.inputs[i] = segments
	}
	if !found || slices.ContainsFunc(x.c.Searched, ignored) || slices.ContainsFunc(x.c.Metadata, ignored) ||
		slices.ContainsFunc(x.c.Identifiers, func(id Identifier) bool { return ignored(id.Value) }) {
		return refuse(codeNotProtectable, "marker")
	}
	// What is not marked is the caller's, its reasoning blocks and its numbers included.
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
	for _, id := range x.c.Identifiers {
		count(id.Value)
	}
	if left < 0 {
		return refuse(codeLimit, reasonText)
	}
	return nil
}

// usable refuses the call when its policy cannot be applied now, in the country of any of its texts, or when a text
// would be asked in a language or a country that the recognizer does not list: nothing is asked and nothing is
// written then.
func (x *call) usable() error {
	for _, segments := range x.inputs {
		for _, s := range segments {
			which, err := x.g.unlisted(s.pair)
			if err != nil {
				return err
			}
			if which != "" {
				return refuse(codeNotProtectable, "marker")
			}
		}
	}
	places := slices.Clone(x.pairs)
	// What is searched has the language and the country of the call.
	if len(x.searched) > 0 || len(x.participants) > 0 || len(places) == 0 {
		places = append(places, x.pair)
	}
	in, _ := x.g.installation()
	for _, p := range places {
		if reason := policy.Usable(x.rules, in, p.Country); reason != "" {
			return refuse(codeUnavailable, reason)
		}
		// What the call and its markers give is listed: what is not is the tenant's. With no catalogue held nothing
		// can be said of it.
		if !in.Held {
			continue
		}
		which, err := x.g.unlisted(p)
		if err != nil {
			return err
		}
		if which != "" {
			return refuse(codeUnavailable, which)
		}
	}
	return nil
}

// ask asks the recognizer what the texts, what is searched and the names of participants hold of the kinds of the
// policy, and whether the name words that the scope knows are names where they stand in the texts and in what is
// searched. It asks once for a call, with what the scope held when first read: a word that it holds only later has
// no verdict, and is replaced. With no state, of a scope that was not read, no word is taken for a known one.
func (x *call) ask(ctx context.Context, state *scope.State) error {
	if x.asked {
		return nil
	}
	known := scope.Known{Mode: canon.Normalized}
	if state != nil {
		known = state.Known()
	}
	// A call that an identifier refuses for what is already known sends nothing to the recognizer.
	if err := x.identifiers(ctx, known); err != nil {
		return err
	}
	views := slices.Concat(x.views, x.searched)
	of := append(slices.Clone(x.pairs), slices.Repeat([]detect.Pair{x.pair}, len(x.searched))...)
	// A participant is asked about for what can refuse it, which takes a kind, and no word of its name is judged.
	unjudged := 0
	if len(x.rules.Kinds) > 0 {
		unjudged = len(x.participantViews)
		views = append(views, x.participantViews...)
		of = append(of, slices.Repeat([]detect.Pair{x.pair}, unjudged)...)
	}
	_, catalogue := x.g.installation()
	spans, err := x.pipeline.Recognize(ctx, "all", views, detect.Request{Kinds: x.rules.Kinds, Of: of, Known: known,
		State: state, Languages: catalogue.Languages, Scanned: x.found,
		Searched: len(views) - len(x.views), Unjudged: unjudged}, recognizer.WithRequestID(x.c.RequestID))
	if err != nil {
		return err
	}
	x.spans, x.asked = spans.Part(0, len(x.views)), true
	end := len(x.views) + len(x.searched)
	if len(views) > len(x.views) {
		x.certain = spans.Part(len(x.views), end).Certain()
		// A participant is usually a person, whom no rule verifies.
		x.participantCertain = spans.Part(end, len(views)).Certain(recognizer.KindPerson)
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
			x.pairs = append(x.pairs, filled(s.pair, x.pair))
		}
	}
	for _, s := range slices.Concat(x.c.Searched, x.c.Metadata) {
		if err := add(&x.searched, s); err != nil {
			return err
		}
	}
	asked := map[string]bool{}
	for i, id := range x.c.Identifiers {
		v, err := jsontext.Decode(id.Value, false)
		if err != nil {
			return refuse(codeNotProtectable, "document")
		}
		x.named = append(x.named, v)
		if participant(id.Member) && !asked[id.Value] {
			asked[id.Value] = true
			x.participants, x.participantViews = append(x.participants, i), append(x.participantViews, v)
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
		state := &scope.State{Options: scope.Options{Restore: canon.Normalized}}
		if err := x.ask(ctx, state); err != nil {
			return "", err
		}
		return "", x.compute(ctx, state)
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

// write reads the scope of a name, computes the call on it and writes what it adds. A scope that others changed at
// every try of the read is computed under its lock alone, where the call waits for its turn.
func (x *call) write(ctx context.Context, name string) (string, error) {
	store, t := x.g.store, x.c.Tenant
	limited := func(state *scope.State, meta psstore.Meta) (scope.Plan, error) {
		if err := meta.Retired(); err != nil {
			return scope.Plan{}, err
		}
		if err := ctx.Err(); err != nil {
			return scope.Plan{}, err
		}
		if err := x.compute(ctx, state); err != nil {
			return scope.Plan{}, err
		}
		if len(x.out.plan.Entries) > x.g.maxNewValues {
			return scope.Plan{}, refuse(codeLimit, reasonNewValues)
		}
		return x.out.plan, nil
	}
	state, meta, err := store.Read(ctx, t, name)
	switch {
	case errors.Is(err, psstore.ErrBusy):
		// The scope was not read: no verdict is asked, and every word it knows is replaced. The recognizer is not asked
		// under the lock.
		meta = psstore.Meta{}
		if err := x.ask(ctx, nil); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	default:
		if err := meta.Retired(); err != nil {
			return "", err
		}
		// Outside the lock of the scope, as the recognizer takes its time.
		if err := x.ask(ctx, state); err != nil {
			return "", err
		}
		p, err := limited(state, meta)
		if err != nil {
			return "", err
		}
		if !p.Changes() {
			if len(p.Used) == 0 {
				return meta.ID, nil
			}
			return meta.ID, store.TouchUsed(ctx, t, meta, p.Used)
		}
	}
	// Protecting writes no audit row.
	_, written, err := store.Write(ctx, t, name, meta, true, limited, nil)
	if written.ID == "" {
		written = meta
	}
	return written.ID, err
}

// compute gives each value of the texts its token on one state of the scope, which it does not change, and checks
// what is searched against it.
func (x *call) compute(ctx context.Context, state *scope.State) error {
	state.Options.Labels = token.Language(x.pair.Language)
	found, err := x.find(state)
	if err != nil {
		return err
	}
	known := found.Known
	// The texts are rewritten before anything is written: a call that is refused writes nothing.
	texts, err := jsontext.RewriteAll(found.Views, found.Replacements)
	if err != nil {
		return err
	}
	plan := found.Plan
	out := computed{texts: texts, issued: map[scope.Ref]scope.Shown{}, plan: plan}
	made := map[scope.Ref]scope.Shown{}
	for _, e := range plan.Entries {
		made[scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}] = scope.Shown{Text: e.Shown, AsNumber: e.AsNumber}
	}
	for _, repl := range found.Replacements {
		for _, r := range repl {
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
	if len(x.searched) > 0 && x.firstValue(x.searched, x.certain, x.searchedScanned, known) >= 0 {
		return refuse(codeNotProtectable, "searched")
	}
	if err := x.identifiers(ctx, known); err != nil {
		return err
	}
	if i := x.firstValue(x.participantViews, x.participantCertain, x.participantScanned, known); i >= 0 {
		return x.identifier(x.participants[i])
	}
	x.out = out
	return nil
}

// find gives the values of the texts for what is known, and the tokens that the state gives them.
func (x *call) find(state *scope.State) (detect.Protected, error) {
	texts := make([]scope.Text, len(x.views))
	for i, v := range x.views {
		texts[i] = scope.Text{View: v}
	}
	return detect.Protect(x.pipeline, state, texts, x.spans, x.found, state.Known())
}

// eachSearch is how many identifiers are searched together. What is known is prepared once for each group, and the
// end of the call is looked at before each.
const eachSearch = 10_000

// identifiers refuses the call when one of its identifiers holds a value, and names the member.
func (x *call) identifiers(ctx context.Context, known scope.Known) error {
	i, err := x.holds(ctx, known)
	if err != nil || i < 0 {
		return err
	}
	return x.identifier(i)
}

// identifier is the refusal of a call for its identifier i.
func (x *call) identifier(i int) error {
	return &Refusal{Code: codeNotProtectable, Reason: "identifier", Member: x.c.Identifiers[i].Member}
}

// participant reports whether the member of an identifier is the name of a participant of a conversation, as the
// tables of the families tell it.
func participant(member string) bool { return member == "messages[].name" || member == "input[].name" }

// holds gives the first of the identifiers that holds a value, and -1 when none does.
func (x *call) holds(ctx context.Context, known scope.Known) (int, error) {
	for from := 0; from < len(x.named); from += eachSearch {
		if err := ctx.Err(); err != nil {
			return -1, err
		}
		to := min(from+eachSearch, len(x.named))
		if i := x.firstValue(x.named[from:to], detect.Spans{}, x.namedScanned.Part(from, to), known); i >= 0 {
			return from + i, nil
		}
	}
	return -1, nil
}

// firstValue gives the first of the views that holds a known value, what the expressions and terms of the policy
// find, or what is certain of the recognizer's answers for them, and -1 when none does. A token is no value.
func (x *call) firstValue(views []jsontext.View, certain detect.Spans, scanned detect.Scanned, known scope.Known) int {
	found, _, _ := x.pipeline.Find(views, certain, scanned, known, token.NearOf(known.Labels()))
	return slices.IndexFunc(found, func(list []scope.Found) bool {
		return slices.ContainsFunc(list, func(f scope.Found) bool { return f.Kind != scope.KindText })
	})
}
