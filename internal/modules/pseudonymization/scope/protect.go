package scope

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/role"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// title is a title of a person at the end of what precedes a word.
var title = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:sig\.?(?:ra|na)?|signor[ae]?|signorina|dott\.?(?:ssa)?|` +
	`dottor(?:e|essa)?|dr\.?(?:ssa)?|prof\.?(?:ssa)?|professor(?:e|essa)?|avv\.?|avvocato|ing\.?|ingegnere?|` +
	`geom\.?|geometra|arch\.?|architetto|rag\.?)[ \t]+$`)

// titleWindow is how far before a word a title is looked for, in bytes.
const titleWindow = 40

// AfterTitle reports whether a title of a person, such as "sig." or "dott.", stands before the byte at of text.
func AfterTitle(text string, at int) bool { return title.MatchString(text[max(0, at-titleWindow):at]) }

// protecting is one call of Protect.
type protecting struct {
	*draft
	rep     ProtectReport
	listed  lists
	literal map[string]bool // the token-shaped parts that become TEXT tokens
}

// Protect gives each finding its token. The findings of a text do not overlap. A number is issued in the order in
// which its value first appears in the texts.
func (s *State) Protect(texts []Text, found [][]Found) (repl [][]jsontext.Replacement, p Plan, rep ProtectReport, err error) {
	if len(found) != len(texts) {
		return nil, Plan{}, ProtectReport{}, &Error{Code: codeBroken}
	}
	c := &protecting{draft: s.draft(), listed: lists{}, literal: map[string]bool{}}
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
		if n := f.End - f.Start; n > maxValue || f.Kind == canon.Other && n > maxOtherValue {
			return nil, &Error{Code: codeInvalid, Field: "texts"}
		}
	}
	for i := 0; i < len(spots); {
		f := spots[i]
		j := i + 1
		switch f.Kind {
		case canon.Name:
			for j < len(spots) && f.NameRun > 0 && spots[j].Kind == canon.Name && spots[j].NameRun == f.NameRun {
				j++
			}
			out, err = c.run(view, spots[i:j], out)
		case canon.Text:
			out, err = c.typed(view, f, text.Protected, out)
		default:
			out, err = c.value(view, f, out)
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
	if ref.Kind != canon.Other {
		label = token.Label(string(ref.Kind), ref.Kind == canon.Name && c.roleOf(ref) == role.Family, c.s.Options.Labels)
	}
	return token.Word{Label: label, Number: ref.Number}
}

func (c *protecting) roleOf(ref Ref) role.Role {
	if i, ok := c.added[ref]; ok {
		return c.plan.Entries[i].Role
	}
	return c.s.entries[ref].role
}

func (c *protecting) token(ref Ref) string {
	return token.Token{Words: []token.Word{c.word(ref)}}.String()
}

// run gives a run of name words its tokens: one token of a person when the run is a declared name of one person.
func (c *protecting) run(view string, run []Found, out []jsontext.Replacement) ([]jsontext.Replacement, error) {
	keys := make([]string, len(run))
	for i, f := range run {
		keys[i] = keyOf(canon.Name, canon.Normalized, view[f.Start:f.End])
	}
	afterTitle := AfterTitle(view, run[0].Start)
	refs := make([]Ref, len(run))
	plain := true // every word has its own token, and one space parts it from the next
	for i, f := range run {
		ref, err := c.name(view[f.Start:f.End], keys, i, afterTitle)
		if err != nil {
			return nil, err
		}
		c.use(ref)
		refs[i] = ref
		if target := c.aliasOf(ref); target != 0 {
			refs[i], plain = Ref{Kind: canon.Name, Number: target}, false
			c.use(refs[i])
		}
		plain = plain && (i == 0 || view[run[i-1].End:f.Start] == " ")
	}
	if plain && len(run) <= token.MaxWords {
		if number, ok := c.s.personNamed(refs); ok {
			t := token.Token{Person: number, Language: c.s.Options.Labels}
			for _, ref := range refs {
				t.Words = append(t.Words, c.word(ref))
			}
			// A token longer than the longest that is read would not restore: its words are then written apart.
			if written := t.String(); len(written) <= token.MaxLen {
				return append(out, jsontext.Replacement{Start: run[0].Start, End: run[len(run)-1].End, With: written}), nil
			}
		}
	}
	for i, f := range run {
		out = append(out, jsontext.Replacement{Start: f.Start, End: f.End, With: c.token(refs[i])})
	}
	return out, nil
}

// name gives the entry of a name word, new if the scope has none; keys are those of the words of its run.
func (c *protecting) name(written string, keys []string, i int, afterTitle bool) (Ref, error) {
	mode := c.s.Options.Restore
	id := identity{kind: canon.Name, key: keyOf(canon.Name, mode, written)}
	if ref, ok := c.find(id); ok {
		return ref, nil
	}
	alias := c.similarTo(id.key)
	ref, err := c.add(id, NewEntry{
		Role: role.Decide(keys, i, afterTitle, c.s.Lists), AliasOf: alias, Shown: canon.Shown(canon.Name, mode, written),
	})
	if err != nil {
		return Ref{}, err
	}
	if c.s.Options.SimilarWords {
		c.slips.add(id.key, ref.Number)
	}
	if alias != 0 {
		target := Ref{Kind: canon.Name, Number: alias}
		c.rep.SimilarWords = append(c.rep.SimilarWords, SimilarWord{Given: c.token(ref), TakenFor: c.token(target)})
	}
	return ref, nil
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

// value gives a value that is no name word its token.
func (c *protecting) value(view string, f Found, out []jsontext.Replacement) ([]jsontext.Replacement, error) {
	label := ""
	if f.Kind == canon.Other {
		if label = f.Label; !validLabel(label) {
			return nil, &Error{Code: codeInvalid, Field: "label"}
		}
	} else if token.Label(string(f.Kind), false, c.s.Options.Labels) == "" {
		return nil, &Error{Code: codeBroken}
	}
	// A finding can say how its value is written: a term of a policy is stored as the policy writes it.
	written := f.Written
	if written == "" {
		written = view[f.Start:f.End]
	}
	mode := c.s.Options.Restore
	id := identity{kind: f.Kind, label: label, asNumber: f.AsNumber, part: f.Part, key: keyOf(f.Kind, mode, written)}
	ref, ok := c.find(id)
	if !ok {
		var err error
		if ref, err = c.add(id, NewEntry{Shown: canon.Shown(f.Kind, mode, written)}); err != nil {
			return nil, err
		}
	}
	c.use(ref)
	return append(out, jsontext.Replacement{Start: f.Start, End: f.End, With: c.token(ref)}), nil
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
	id := identity{kind: canon.Text, key: written}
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
		if ref.Kind == canon.Text && !c.used[ref] {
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
