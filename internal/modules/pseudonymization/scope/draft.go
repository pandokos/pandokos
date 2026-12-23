package scope

import "github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"

// draft is the plan of a call while it is made: the state, which it does not change, and what the call adds.
type draft struct {
	s     *State
	plan  Plan
	made  map[identity]Ref
	added map[Ref]int // the position in plan.Entries
	used  map[Ref]bool
	// cleared and roles are the stored words the call already changes.
	cleared map[Ref]bool
	roles   map[Ref]int // the position in plan.Roles
	others  int         // the new entries that are not of token-shaped input
	texts   int         // and those that are
	slips   slipIndex   // the new name words
}

func (s *State) draft() *draft {
	return &draft{
		s: s, made: map[identity]Ref{}, added: map[Ref]int{}, used: map[Ref]bool{}, cleared: map[Ref]bool{},
		roles: map[Ref]int{},
	}
}

// next issues the next number of a series.
func (d *draft) next(series string) (int, error) {
	n, ok := d.plan.Counters[series]
	if !ok {
		n = d.s.counters[series]
	}
	if n >= maxNumber {
		return 0, &Error{Code: codeLimit}
	}
	if d.plan.Counters == nil {
		d.plan.Counters = map[string]int{}
	}
	d.plan.Counters[series] = n + 1
	return n + 1, nil
}

// find gives the entry of a value, stored or new in this call.
func (d *draft) find(id identity) (Ref, bool) {
	if ref, ok := d.s.index[id]; ok {
		return ref, true
	}
	ref, ok := d.made[id]
	return ref, ok
}

// add creates the entry of a value that has none.
func (d *draft) add(id identity, e NewEntry) (Ref, error) {
	if id.kind == canon.Text {
		d.texts++
	} else {
		if len(d.s.entries)-d.s.texts+d.others >= maxEntries {
			return Ref{}, &Error{Code: codeLimit}
		}
		d.others++
	}
	n, err := d.next(series(id.kind, id.label))
	if err != nil {
		return Ref{}, err
	}
	ref := Ref{Kind: id.kind, Label: id.label, Number: n}
	e.Kind, e.Label, e.Number, e.AsNumber, e.Part, e.Key = id.kind, id.label, n, id.asNumber, id.part, id.key
	d.made[id], d.added[ref] = ref, len(d.plan.Entries)
	d.plan.Entries = append(d.plan.Entries, e)
	return ref, nil
}

// use marks a stored entry as used by the answer.
func (d *draft) use(ref Ref) {
	if _, ok := d.s.entries[ref]; ok && !d.used[ref] {
		d.used[ref] = true
		d.plan.Used = append(d.plan.Used, ref)
	}
}

// aliasOf is the number of the word an entry is taken for, 0 for none, and for a word the scope no longer has.
func (d *draft) aliasOf(ref Ref) int {
	if i, ok := d.added[ref]; ok {
		return d.plan.Entries[i].AliasOf
	}
	if d.cleared[ref] {
		return 0
	}
	n := d.s.entries[ref].aliasOf
	if _, ok := d.s.entries[Ref{Kind: canon.Name, Number: n}]; !ok {
		return 0
	}
	return n
}
