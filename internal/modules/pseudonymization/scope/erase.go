package scope

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// selected is what a selector means in this scope.
type selected struct {
	keys      map[Key]bool // of the people and of Selector.Keys
	entries   map[Ref]bool
	people    map[string]bool
	unmatched []int
}

// Erase deletes what the selector means in this scope, with what a deleted entry takes with it: the declared names
// that hold it, the words taken for it and the token-shaped input that holds it.
func (s *State) Erase(sel Selector) (Plan, EraseReport, error) {
	m := s.selected(sel)
	// The words taken for a deleted word go with it.
	gone := map[int]bool{}
	for ref := range m.entries {
		if ref.Kind == canon.Name {
			gone[ref.Number] = true
		}
	}
	for ref, e := range s.entries {
		if ref.Kind == canon.Name && gone[e.aliasOf] {
			m.entries[ref] = true
		}
	}
	if sel.Holding != nil && !sel.All {
		s.selectTexts(sel, &m)
	}
	var p Plan
	p.Deleted = s.deletion(m.entries, m.people, &p.Links)
	return p, EraseReport{Entries: len(p.Deleted.Entries), People: len(p.Deleted.People), Unmatched: m.unmatched}, nil
}

// Keys gives the keys a selector means in this scope.
func (s *State) Keys(sel Selector) []Key {
	if sel.All {
		return nil
	}
	seen := map[Key]bool{}
	for ref := range s.selected(sel).entries {
		e := s.entries[ref]
		for _, key := range e.keys() {
			seen[Key{Kind: ref.Kind, Label: ref.Label, Key: key, Shown: e.shown, Mode: s.Options.Restore}] = true
		}
	}
	return slices.SortedFunc(maps.Keys(seen), func(a, b Key) int {
		return cmp.Or(cmp.Compare(kindOrder[a.Kind], kindOrder[b.Kind]), strings.Compare(a.Label, b.Label), strings.Compare(a.Key, b.Key),
			strings.Compare(a.Shown, b.Shown), cmp.Compare(a.Mode, b.Mode))
	})
}

func (s *State) selected(sel Selector) selected {
	m := selected{entries: map[Ref]bool{}, people: map[string]bool{}}
	if sel.All {
		for ref := range s.entries {
			m.entries[ref] = true
		}
		for id := range s.people {
			m.people[id] = true
		}
		return m
	}
	m.keys = s.selectedKeys(sel, &m)
	s.selectValues(sel.Values, m.keys, &m)
	s.selectTokens(sel.Tokens, &m)
	return m
}

// selectedKeys takes the people of the selector and gives the keys to erase for them and for sel.Keys.
func (s *State) selectedKeys(sel Selector, m *selected) map[Key]bool {
	keys := map[Key]bool{}
	for _, k := range sel.Keys {
		of := []string{k.Key}
		if k.Shown != "" && k.Mode != s.Options.Restore {
			of = keysAs(s.Options.Restore, k.Kind, k.Shown)
		}
		for _, key := range of {
			keys[Key{Kind: k.Kind, Label: k.Label, Key: key}] = true
		}
	}
	keysOf := func(x *person, each func(Key)) {
		for _, ref := range x.links {
			if e := s.entries[ref]; e != nil {
				for _, key := range e.keys() {
					each(Key{Kind: ref.Kind, Label: ref.Label, Key: key})
				}
			}
		}
	}
	for i, id := range sel.People {
		x := s.people[id]
		if x == nil {
			m.unmatched = append(m.unmatched, i)
			continue
		}
		m.people[id] = true
		keysOf(x, func(k Key) { keys[k] = true })
	}
	if len(sel.People) > 0 {
		// What another active person has stays.
		for id, x := range s.people {
			if !x.removed && !m.people[id] {
				keysOf(x, func(k Key) { delete(keys, k) })
			}
		}
	}
	return keys
}

// selectValues takes every entry that has one of the keys, a number of a document and a remainder too, and every
// entry one of the values is written as. One pass over the entries answers for all of them.
func (s *State) selectValues(values []Value, keys map[Key]bool, m *selected) {
	wanted := map[Key][]int{}
	for i, v := range values {
		for k := range s.keysOf(v) {
			wanted[k] = append(wanted[k], i)
		}
	}
	matched := make([]bool, len(values))
	for ref, e := range s.entries {
		for _, key := range e.keys() {
			of := Key{Kind: ref.Kind, Label: ref.Label, Key: key}
			if keys[of] {
				m.entries[ref] = true
			}
			asked := wanted[of]
			if ref.Label != "" { // a value without a label matches any
				asked = append(slices.Clip(asked), wanted[Key{Kind: ref.Kind, Key: key}]...)
			}
			for _, i := range asked {
				m.entries[ref], matched[i] = true, true
			}
		}
	}
	for i := range values {
		if !matched[i] {
			m.unmatched = append(m.unmatched, i)
		}
	}
}

// selectTexts takes the entries of token-shaped input that hold what is erased, whether the scope has an entry of it or
// not. A value that is found there alone is matched. Each text is read once, however much is erased.
func (s *State) selectTexts(sel Selector, m *selected) {
	texts := map[Ref]string{}
	for ref, e := range s.entries {
		if ref.Kind == canon.Text && !m.entries[ref] {
			texts[ref] = e.key
		}
	}
	if len(texts) == 0 {
		return
	}
	keys := maps.Clone(m.keys)
	for ref := range m.entries {
		if e := s.entries[ref]; !e.part {
			for _, key := range e.keys() {
				keys[Key{Kind: ref.Kind, Label: ref.Label, Key: key}] = true
			}
		}
	}
	asked := map[Key][]int{}
	for i, v := range sel.Values {
		v.Label = ""
		for k := range s.keysOf(v) {
			keys[k], asked[k] = true, append(asked[k], i)
		}
	}
	holding := sel.Holding(s.knownOf(keys))
	matched := map[int]bool{}
	for ref, text := range texts {
		held := holding(text)
		// A number written on to the label is no word of its own: it is read without the label too.
		if rest := strings.TrimLeftFunc(text[1:], unicode.IsLetter); rest != "" && unicode.IsDigit(rune(rest[0])) {
			held = append(held, holding(rest)...)
		}
		for _, written := range held {
			m.entries[ref] = true
			for k := range s.keysOf(Value{Text: written}) {
				for _, i := range asked[k] {
					matched[i] = true
				}
			}
		}
	}
	if len(sel.Values) > 0 {
		m.unmatched = slices.DeleteFunc(m.unmatched, func(i int) bool { return matched[i] })
	}
}

// keysOf are the keys that a value to erase can have here.
func (s *State) keysOf(v Value) map[Key]bool {
	keys := map[Key]bool{}
	for kind := range kindOrder {
		if v.Kind == "" || v.Kind == kind {
			for _, key := range keysAs(s.Options.Restore, kind, v.Text) {
				keys[Key{Kind: kind, Label: v.Label, Key: key}] = true
			}
		}
	}
	return keys
}

// keysAs are the keys of a text of which nobody said what it is: as a given value and as written, since the scope may
// hold it as either; in a scope that keeps its values exact, the writing.
func keysAs(m canon.Mode, kind canon.Kind, text string) []string {
	if m == canon.Exact {
		if kind == canon.Name {
			text = canon.NFC(text)
		}
		return []string{text}
	}
	return []string{KeyAs(m, false, text), KeyAs(m, true, text)}
}

// knownOf is what to look for to find these keys: each both ways, where a scope has two.
func (s *State) knownOf(keys map[Key]bool) Known {
	k := Known{Mode: s.Options.Restore}
	for key := range keys {
		if key.Kind == canon.Name {
			k.Names = append(k.Names, key.Key)
			continue
		}
		v := KnownValue{Ref: Ref{Kind: key.Kind, Label: key.Label}, Key: key.Key, AsWritten: s.Options.Restore == canon.Exact}
		k.Values = append(k.Values, v)
		if !v.AsWritten {
			v.AsWritten = true
			k.Values = append(k.Values, v)
		}
	}
	return k
}

// selectTokens takes the values the tokens name, in every entry that has them.
func (s *State) selectTokens(tokens []string, m *selected) {
	named := map[Key]bool{}
	for i, written := range tokens {
		refs, ok := refsOfToken(strings.TrimSpace(written))
		if !ok || slices.ContainsFunc(refs, func(ref Ref) bool { return s.entries[ref] == nil }) {
			m.unmatched = append(m.unmatched, i)
			continue
		}
		for _, ref := range refs {
			m.entries[ref] = true
			for _, key := range s.entries[ref].keys() {
				named[Key{Kind: ref.Kind, Label: ref.Label, Key: key}] = true
			}
		}
	}
	for ref, e := range s.entries {
		if slices.ContainsFunc(e.keys(), func(key string) bool { return named[Key{Kind: ref.Kind, Label: ref.Label, Key: key}] }) {
			m.entries[ref] = true
		}
	}
}

// deletion gives what deleting these entries and people takes with it; moved gets the new links of the words of
// the declared names that stop being names.
func (s *State) deletion(entries map[Ref]bool, people map[string]bool, moved *[]Link) Deleted {
	declared := map[string]map[slot]Ref{}
	for ref := range entries {
		for id := range s.holders[ref] {
			declared[id] = s.people[id].links
		}
	}
	for id := range people {
		declared[id] = s.people[id].links
	}
	return unlinking(entries, people, declared, moved)
}

// Cascade gives what deleting entries for their age takes with it, from what the rows of a scope say in clear: no
// value is needed. takenFor gives, for the number of a name word taken for another, the number of that word.
// links are all the links of every person who holds one of the entries or a word taken for one; Person is any
// identifier of the person that the caller uses for all of them. The plan has what to delete (the entries given,
// the words taken for them and the links that go) and, in Links, the new links of the words that stay.
func Cascade(entries []Ref, takenFor map[int]int, links []Link) Plan {
	gone := map[Ref]bool{}
	words := map[int]bool{}
	for _, ref := range entries {
		gone[ref] = true
		if ref.Kind == canon.Name {
			words[ref.Number] = true
		}
	}
	for number, target := range takenFor {
		if words[target] {
			gone[Ref{Kind: canon.Name, Number: number}] = true
		}
	}
	declared := map[string]map[slot]Ref{}
	for _, l := range links {
		if declared[l.Person] == nil {
			declared[l.Person] = map[slot]Ref{}
		}
		declared[l.Person][slot{l.Form, l.Position}] = l.Ref
	}
	var p Plan
	p.Deleted = unlinking(gone, nil, declared, &p.Links)
	return p
}

// unlinking deletes entries and people from what people hold. A declared name that holds a deleted entry stops
// being a name, whole: its other words become values of the person, and moved gets their new links.
func unlinking(entries map[Ref]bool, people map[string]bool, declared map[string]map[slot]Ref, moved *[]Link) Deleted {
	var out Deleted
	for ref := range entries {
		out.Entries = append(out.Entries, ref)
	}
	slices.SortFunc(out.Entries, compareRefs)
	for id := range people {
		out.People = append(out.People, id)
	}
	slices.Sort(out.People)

	for _, id := range slices.Sorted(maps.Keys(declared)) {
		links := declared[id]
		slots := sortedSlots(links)
		broken := map[int]bool{}
		values := map[Ref]bool{}
		taken := map[int]bool{}
		for _, at := range slots {
			switch ref := links[at]; {
			case at.form > 0 && entries[ref]:
				broken[at.form] = true
			case at.form == 0 && !entries[ref]:
				values[ref], taken[at.position] = true, true
			}
		}
		free := 0
		for _, at := range slots {
			ref := links[at]
			if !people[id] && !entries[ref] && !broken[at.form] {
				continue
			}
			out.Links = append(out.Links, Link{Person: id, Form: at.form, Position: at.position, Ref: ref})
			if people[id] || entries[ref] || values[ref] {
				continue
			}
			for taken[free] {
				free++
			}
			values[ref], taken[free] = true, true
			*moved = append(*moved, Link{Person: id, Form: 0, Position: free, Ref: ref})
		}
	}
	return out
}
