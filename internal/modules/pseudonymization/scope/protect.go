package scope

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// protecting is one call of Protect.
type protecting struct {
	*draft
	rep     ProtectReport
	listed  lists
	literal map[string]bool // the token-shaped parts that become TEXT tokens
	// misspelled are the words that were judged, at some place of the call, a known word written wrong.
	misspelled map[string]bool
}

// Protect gives each finding its token. The findings of a text do not overlap. A number is issued in the order in
// which its value first appears in the texts.
func (s *State) Protect(texts []Text, found [][]Found) (repl [][]jsontext.Replacement, p Plan, rep ProtectReport, err error) {
	if len(found) != len(texts) {
		return nil, Plan{}, ProtectReport{}, &Error{Code: codeBroken}
	}
	c := &protecting{draft: s.draft(), listed: lists{}, literal: map[string]bool{}, misspelled: map[string]bool{}}
	// What is judged of a word at one place holds at every place of the call, whichever is met first.
	for _, list := range found {
		for _, f := range list {
			if f.Misspelled {
				c.misspelled[canon.Form(f.Written)] = true
			}
		}
	}
	repl = make([][]jsontext.Replacement, len(texts))
	for i, text := range texts {
		if repl[i], err = c.text(text, found[i]); err != nil {
			if refused, ok := err.(*Error); ok { //nolint:errorlint // made here, never wrapped
				refused.Text = i
			}
			return nil, Plan{}, ProtectReport{}, err
		}
	}
	if err := c.giveWay(); err != nil {
		return nil, Plan{}, ProtectReport{}, err
	}
	return repl, c.plan, c.rep, nil
}

func (c *protecting) text(text Text, found []Found) (out []jsontext.Replacement, err error) {
	view := text.View.Text()
	spots := slices.Clone(found)
	slices.SortFunc(spots, func(a, b Found) int { return cmp.Compare(a.Start, b.Start) })
	at := 0
	for _, f := range spots {
		if f.Start < at || f.End <= f.Start || f.End > len(view) {
			return nil, &Error{Code: codeBroken}
		}
		at = f.End
		if n := len(f.Written); n > maxValue || f.Kind == KindOther && n > maxOtherValue {
			return nil, &Error{Code: codeInvalid, Field: "texts"}
		}
	}
	for i := 0; i < len(spots); {
		f := spots[i]
		j := i + 1
		for f.Kind == KindName && f.NameRun > 0 && j < len(spots) && spots[j].Kind == KindName && spots[j].NameRun == f.NameRun {
			j++
		}
		// What stands around the place and is in no other.
		from, to := 0, len(view)
		if i > 0 {
			from = spots[i-1].End
		}
		if n := len(out); n > 0 {
			from = max(from, out[n-1].End)
		}
		if j < len(spots) {
			to = spots[j].Start
		}
		switch f.Kind {
		case KindName:
			out, err = c.run(text.View, from, to, spots[i:j], out)
		case KindText:
			out, err = c.typed(view, f, text.Protected, out)
		default:
			out, err = c.value(text.View, from, to, f, out)
		}
		if err != nil {
			return nil, err
		}
		i = j
	}
	return out, nil
}

// word is the word of a token for one stored or new entry.
func (c *protecting) word(ref Ref) token.Word {
	label := ref.Label
	if ref.Kind != KindOther {
		label = token.Label(string(ref.Kind), ref.Kind == KindName && c.roleOf(ref) == Family, c.s.Options.Labels)
	}
	return token.Word{Label: label, Number: ref.Number}
}

func (c *protecting) roleOf(ref Ref) Role {
	if i, ok := c.added[ref]; ok {
		return c.plan.Entries[i].Role
	}
	return c.s.entries[ref].role
}

func (c *protecting) token(ref Ref) string {
	return token.Token{Words: []token.Word{c.word(ref)}}.String()
}

// run gives a run of name words its tokens: one token of a person when the run is a declared name of one person. The
// view is free for them from "from" to "to".
func (c *protecting) run(view jsontext.View, from, to int, run []Found, out []jsontext.Replacement) ([]jsontext.Replacement, error) {
	var refs []Ref
	ends := make([]int, len(run)) // where the words of each finding end in refs
	plain := true                 // every word has its own token, and one space parts it from the next
	for i, f := range run {
		words, err := c.name(f)
		if err != nil {
			return nil, err
		}
		for _, ref := range words {
			c.use(ref)
			if target := c.aliasOf(ref); target != 0 {
				ref, plain = Ref{Kind: KindName, Number: target}, false
				c.use(ref)
			}
			refs = append(refs, ref)
		}
		ends[i] = len(refs)
		plain = plain && (i == 0 || view.Text()[run[i-1].End:f.Start] == " ")
	}
	if plain && len(refs) <= token.MaxWords {
		if number, ok := c.s.personNamed(refs); ok {
			t := token.Token{Person: number, Language: c.s.Options.Labels}
			for _, ref := range refs {
				t.Words = append(t.Words, c.word(ref))
			}
			// A token longer than the longest that is read would not restore: its words are then written apart.
			if written := t.String(); len(written) <= token.MaxLen {
				return append(out, c.put(view, from, to, run[0].Start, run[len(run)-1].End, refs, written)), nil
			}
		}
	}
	at := 0
	for i, f := range run {
		words := refs[at:ends[i]]
		tokens := make([]string, 0, 1)
		for _, ref := range words {
			tokens = append(tokens, c.token(ref))
		}
		at = ends[i]
		next := to
		if i+1 < len(run) {
			next = run[i+1].Start
		}
		out = append(out, c.put(view, from, next, f.Start, f.End, words, strings.Join(tokens, " ")))
		from = out[len(out)-1].End
	}
	return out, nil
}

// name gives the entries of a finding of a name, which is one word: new if the scope has none. One that the scope
// does not have whole and that is made only of words it has takes those. A new word that was judged written wrong is
// taken for the word of this state that is one slip from it, when there is one.
func (c *protecting) name(f Found) ([]Ref, error) {
	mode := c.s.Options.Restore
	said := shownAs(mode, f.Written)
	if mode == canon.Normalized && f.Canonical != "" && len(f.Canonical) <= maxValue {
		said = shownAs(mode, f.Canonical)
	}
	word := func(w string) identity {
		key, given := keyOf(mode, true, "", canon.NFC(w))
		return identity{kind: KindName, asWritten: !given, key: key}
	}
	id := word(said)
	if ref, ok := c.find(id); ok {
		return []Ref{ref}, nil
	}
	if words := strings.Fields(said); len(words) > 1 {
		var refs []Ref
		for _, w := range words {
			if ref, ok := c.find(word(w)); ok {
				refs = append(refs, ref)
			}
		}
		if len(refs) == len(words) {
			return refs, nil
		}
	}
	role := Given
	if f.Family {
		role = Family
	}
	alias := 0
	if c.misspelled[canon.Form(f.Written)] {
		alias, _ = c.s.Similar(f.Written)
	}
	ref, err := c.add(id, NewEntry{Role: role, AliasOf: alias, Shown: said})
	if err != nil {
		return nil, err
	}
	if alias != 0 {
		target := c.token(Ref{Kind: KindName, Number: alias})
		c.rep.SimilarWords = append(c.rep.SimilarWords, SimilarWord{Given: c.token(ref), TakenFor: target})
	}
	return []Ref{ref}, nil
}

// personNamed gives the number of the one active person who declared these words as a name: two words in either
// order, one word or three and more as declared.
func (s *State) personNamed(words []Ref) (int, bool) {
	sigs := []string{signature(words)}
	if len(words) == 2 {
		sigs = append(sigs, signature([]Ref{words[1], words[0]}))
	}
	one := ""
	for _, sig := range sigs {
		people := s.forms[sig]
		if len(people) > 1 {
			return 0, false
		}
		for id := range people {
			if one != "" && one != id {
				return 0, false
			}
			one = id
		}
	}
	if one == "" {
		return 0, false
	}
	return s.people[one].number, true
}

func signature(words []Ref) string {
	b := make([]byte, 0, 8*len(words))
	for _, w := range words {
		b = strconv.AppendInt(b, int64(w.Number), 10)
		b = append(b, ' ')
	}
	return string(b)
}

// value gives a value that is no name word its token. The view is free for it from "from" to "to".
func (c *protecting) value(view jsontext.View, from, to int, f Found, out []jsontext.Replacement) ([]jsontext.Replacement, error) {
	label := ""
	if f.Kind == KindOther {
		if label = f.Label; !validLabel(label) {
			return nil, &Error{Code: codeInvalid, Field: "label"}
		}
	} else if token.Label(string(f.Kind), false, c.s.Options.Labels) == "" {
		return nil, &Error{Code: codeBroken}
	}
	written := f.Written
	mode := c.s.Options.Restore
	canonical := f.Canonical
	// A number is known by its digits as they stand.
	if mode == canon.Exact || len(canonical) > maxValue || f.AsNumber {
		canonical = ""
	}
	// An address is as written, found or declared: a canonical form could make one of two that differ by a sign.
	given := f.Given
	if f.Kind == KindAddress {
		canonical, given = "", false
	}
	signed := f.AsNumber && SignedNumber(written)
	// A new value is kept under its canonical form, when there is one.
	key, given := keyOf(mode, given && !signed, canonical, written)
	id := identity{kind: f.Kind, label: label, asNumber: f.AsNumber, part: f.Part, asWritten: !given, key: key}
	// A value known as written keeps its entry: the writing is looked for first.
	ref, ok := c.stands(id, signed || canonical != "" && !given, written, canonical)
	if !ok {
		var err error
		if ref, err = c.add(id, NewEntry{Shown: shownAs(mode, written)}); err != nil {
			return nil, err
		}
		// It answers for its writing too, as a stored one does.
		id.key = KeyAs(mode, id.asWritten, written)
		c.made[id] = ref
	}
	c.use(ref)
	return append(out, c.put(view, from, to, f.Start, f.End, []Ref{ref}, c.token(ref))), nil
}

// shownOf gives the writing an entry is restored as.
func (c *protecting) shownOf(ref Ref) string {
	if i, ok := c.added[ref]; ok {
		return c.plan.Entries[i].Shown
	}
	return c.s.entries[ref].shown
}

// put replaces a place with what is written for these entries, and takes into it the signs at the ends of the writing
// that they restore, those nearest to it that the view has just there, as far as the leaf goes: they would otherwise be
// restored twice. The view is free for it from "from" to "to".
func (c *protecting) put(view jsontext.View, from, to, start, end int, refs []Ref, with string) jsontext.Replacement {
	sign := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) }
	place := view.Text()[start:end]
	before, after := view.Clip(from, end), view.Clip(start, to)
	bare := end - len(strings.TrimLeftFunc(place, sign))
	head, first := view.Text()[before[len(before)-1][0]:bare], c.shownOf(refs[0])
	lead := first[:len(first)-len(strings.TrimLeftFunc(first, sign))]
	for lead != "" && !strings.HasSuffix(head, lead) {
		_, size := utf8.DecodeRuneInString(lead)
		lead = lead[size:]
	}
	start = min(start, bare-len(lead))
	bare = end - len(place) + len(strings.TrimRightFunc(place, sign))
	tail, last := view.Text()[bare:after[0][1]], c.shownOf(refs[len(refs)-1])
	trail := last[len(strings.TrimRightFunc(last, sign)):]
	for trail != "" && !strings.HasPrefix(tail, trail) {
		_, size := utf8.DecodeLastRuneInString(trail)
		trail = trail[:len(trail)-size]
	}
	return jsontext.Replacement{Start: start, End: max(end, bare+len(trail)), With: with}
}

// stands gives the entry for a place, by its writing and then by its canonical form. An entry is taken when the key
// made as its own was is its key: as the place says first, then the other way, except where signs matter, and in a
// scope that keeps the writing.
func (c *protecting) stands(id identity, signs bool, written, canonical string) (Ref, bool) {
	mode := c.s.Options.Restore
	natures := []bool{id.asWritten}
	if mode != canon.Exact && !signs {
		natures = append(natures, !id.asWritten)
	}
	for _, value := range []string{written, canonical} {
		if value == "" {
			continue
		}
		for _, asWritten := range natures {
			id.asWritten, id.key = asWritten, KeyAs(mode, asWritten, value)
			if ref, ok := c.find(id); ok {
				return ref, true
			}
		}
	}
	return Ref{}, false
}

// typed handles a token-shaped part of a text. In a text declared protected, a token of the scope stays; anything
// else is a value like another, and comes back as it was written. Only the stored entries are asked: a token
// cannot name what this call creates.
func (c *protecting) typed(view string, f Found, protected bool, out []jsontext.Replacement) ([]jsontext.Replacement, error) {
	written := view[f.Start:f.End]
	if protected {
		if refs, ok := refsOfToken(written); ok && c.stored(refs) {
			for _, ref := range refs {
				c.use(ref)
			}
			return out, nil
		}
		c.listed.add("unknown", &c.rep.Unknown, written)
	}
	if c.literal[written] = true; len(c.literal) > maxTextParts {
		return nil, &Error{Code: codeInvalid, Field: "texts"}
	}
	id := identity{kind: KindText, asWritten: true, key: written}
	ref, ok := c.find(id)
	if !ok {
		var err error
		if ref, err = c.add(id, NewEntry{Shown: written}); err != nil {
			return nil, err
		}
	}
	c.use(ref)
	return append(out, jsontext.Replacement{Start: f.Start, End: f.End, With: c.token(ref)}), nil
}

// shownAs is the text to restore: the writing with each run of white space as one space, and in a scope that keeps
// the writing, the writing.
func shownAs(m canon.Mode, written string) string {
	if m == canon.Exact {
		return written
	}
	return strings.Join(strings.Fields(written), " ")
}

// stored reports whether the scope holds every one of these.
func (c *protecting) stored(refs []Ref) bool {
	return !slices.ContainsFunc(refs, func(ref Ref) bool { _, ok := c.s.entries[ref]; return !ok })
}

// giveWay deletes the entries of token-shaped input that pass the bound: never one this call uses, first those
// used longest ago, and the lowest number first among equals.
func (c *protecting) giveWay() error {
	excess := c.s.texts + c.texts - maxTextEntries
	if c.texts == 0 || excess <= 0 {
		return nil
	}
	var unused []Ref
	for ref := range c.s.entries {
		if ref.Kind == KindText && !c.used[ref] {
			unused = append(unused, ref)
		}
	}
	// A call keeps the tokens it uses: with too few others to delete, it is refused.
	if len(unused) < excess {
		return &Error{Code: codeInvalid, Field: "texts"}
	}
	slices.SortFunc(unused, func(a, b Ref) int {
		return cmp.Or(c.s.entries[a].lastUsed.Compare(c.s.entries[b].lastUsed), cmp.Compare(a.Number, b.Number))
	})
	gone := map[Ref]bool{}
	for _, ref := range unused[:excess] {
		gone[ref] = true
	}
	c.plan.Deleted = c.s.deletion(gone, nil, &c.plan.Links)
	return nil
}

// validLabel reports whether a value of the kind "other" may have this label.
func validLabel(label string) bool {
	_, reserved := token.Reserved(label)
	return !reserved && len(label) >= 2 && len(label) <= 16 && strings.Trim(label, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}
