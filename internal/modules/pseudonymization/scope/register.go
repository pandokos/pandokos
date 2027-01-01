package scope

import (
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// The limits of a declared person.
const (
	maxNames, maxValues, maxOthers = 16, 16, 32
	// maxLinks bounds the words and values of a person: the positions of a form are these.
	maxLinks = 256
)

// Register declares people: each takes the names and values of the call in place of those it had.
func (s *State) Register(people []Person) (Plan, RegisterReport, error) {
	d := s.draft()
	var rep RegisterReport
	seen := map[string]bool{}
	created := 0
	for i, p := range people {
		refused := func(code, member string) (Plan, RegisterReport, error) {
			return Plan{}, RegisterReport{}, &Error{Code: code, Field: "people[" + strconv.Itoa(i) + "]" + member}
		}
		if seen[p.ID] {
			return refused(codeInvalid, ".id")
		}
		seen[p.ID] = true
		if len(p.Names) > maxNames || len(p.Others) > maxOthers || slices.ContainsFunc(
			[][]string{p.Phones, p.Emails, p.Addresses, p.TaxCodes, p.IBAN},
			func(v []string) bool { return len(v) > maxValues }) {
			return refused(codeInvalid, "")
		}

		// The person takes its number before its words do.
		registered := Registered{ID: p.ID}
		var old map[slot]Ref
		if x := s.people[p.ID]; x != nil {
			registered.Number, old = x.number, x.links
			if x.removed {
				d.plan.Restored = append(d.plan.Restored, p.ID)
			}
		} else {
			if len(s.people)+created >= maxPeople {
				return refused(codeLimit, "")
			}
			n, err := d.next(string(KindName))
			if err != nil {
				return refused(codeLimit, "")
			}
			created++
			registered.Number, registered.Created = n, true
			d.plan.People = append(d.plan.People, NewPerson{ID: p.ID, Number: n})
		}
		rep.People = append(rep.People, registered)

		links, err := d.declarations(p, old)
		var e *Error
		if errors.As(err, &e) {
			return refused(e.Code, e.Field)
		}
		if len(links) > maxLinks {
			return refused(codeInvalid, "")
		}
		d.relink(p.ID, old, links)
	}
	rep.EntriesCreated = len(d.plan.Entries)
	return d.plan, rep, nil
}

// relink deletes and adds only what differs from the links a person had.
func (d *draft) relink(id string, old, links map[slot]Ref) {
	for _, at := range sortedSlots(old) {
		if ref, ok := links[at]; !ok || ref != old[at] {
			d.plan.Deleted.Links = append(d.plan.Deleted.Links, Link{Person: id, Form: at.form, Position: at.position, Ref: old[at]})
		}
	}
	for _, at := range sortedSlots(links) {
		if ref, ok := old[at]; !ok || ref != links[at] {
			d.plan.Links = append(d.plan.Links, Link{Person: id, Form: at.form, Position: at.position, Ref: links[at]})
		}
	}
}

// declaration gathers the links of one person.
type declaration struct {
	links  map[slot]Ref
	forms  map[string]bool
	values map[Ref]bool
}

func (x *declaration) value(ref Ref) {
	if !x.values[ref] {
		x.links[slot{0, len(x.values)}] = ref
		x.values[ref] = true
	}
}

func (x *declaration) name(words []Ref) {
	if sig := signature(words); !x.forms[sig] {
		x.forms[sig] = true
		for j, ref := range words {
			x.links[slot{len(x.forms), j}] = ref
		}
	}
}

// declarations gives the links of a person as the call declares it, with the entries they need. old are those the
// person has. A refusal names the member of the person.
func (d *draft) declarations(p Person, old map[slot]Ref) (map[slot]Ref, error) {
	x := &declaration{links: map[slot]Ref{}, forms: map[string]bool{}, values: map[Ref]bool{}}
	var held []string // the declared names, as their words are kept
	for i, n := range p.Names {
		words, err := d.declaredName(n)
		if err != nil {
			return nil, at(err, ".names", i)
		}
		x.name(words)
		for _, ref := range words {
			held = append(held, " "+canon.Written(d.shownOf(ref))+" ")
		}
	}
	// A word the person had and a name declared now holds stays theirs: a name declared again as one text does not
	// leave its words, stored one by one, to outlive the erasure of the person.
	for _, place := range sortedSlots(old) {
		if ref := old[place]; ref.Kind == KindName && !slices.Contains(slices.Collect(maps.Values(x.links)), ref) {
			word := " " + canon.Written(d.shownOf(ref)) + " "
			if slices.ContainsFunc(held, func(name string) bool { return strings.Contains(name, word) }) {
				x.value(ref)
			}
		}
	}
	// Each member says what its values are: an address, also of electronic mail, and a value of others, of which nothing
	// is known, are compared with every sign.
	for _, v := range []struct {
		kind      Kind
		member    string
		asWritten bool
		written   []string
	}{
		{KindPhone, ".phones", false, p.Phones}, {KindEmail, ".emails", true, p.Emails},
		{KindAddress, ".addresses", true, p.Addresses}, {KindTaxCode, ".tax_codes", false, p.TaxCodes},
		{KindBankAccount, ".ibans", false, p.IBAN},
	} {
		for i, w := range v.written {
			refs, err := d.declaredValue(v.kind, "", w, v.asWritten, maxValue)
			if err != nil {
				return nil, at(err, v.member, i)
			}
			for _, ref := range refs {
				x.value(ref)
			}
		}
	}
	for i, v := range p.Others {
		if !validLabel(v.Label) {
			return nil, at(&Error{Code: codeInvalid}, ".others", i)
		}
		refs, err := d.declaredValue(KindOther, v.Label, v.Text, true, maxOtherValue)
		if err != nil {
			return nil, at(err, ".others", i)
		}
		for _, ref := range refs {
			x.value(ref)
		}
	}
	return x.links, nil
}

// shownOf is the text to restore of an entry, stored or new in this call.
func (d *draft) shownOf(ref Ref) string {
	if i, ok := d.added[ref]; ok {
		return d.plan.Entries[i].Shown
	}
	if e := d.s.entries[ref]; e != nil {
		return e.shown
	}
	return ""
}

// at gives a refusal the member of the person it is about.
func at(err error, member string, i int) error {
	var e *Error
	if errors.As(err, &e) {
		e.Field = member + "[" + strconv.Itoa(i) + "]"
	}
	return err
}

// declaredName gives the entries of the words of a declared name, in order. A given name, a family name and a name
// given as a text are each one word, whole; the role of a text is not said.
func (d *draft) declaredName(n Name) ([]Ref, error) {
	parts := []struct {
		written string
		role    *Role
	}{{n.Text, nil}}
	if n.Given != "" || n.Family != "" {
		if n.Text != "" {
			return nil, &Error{Code: codeInvalid}
		}
		given, family := Given, Family
		parts[0].written, parts[0].role = n.Given, &given
		parts = append(parts, parts[0])
		parts[1].written, parts[1].role = n.Family, &family
	}
	var refs []Ref
	for _, part := range parts {
		word := strings.Join(strings.Fields(part.written), " ")
		if word == "" {
			continue
		}
		if len(word) > maxValue {
			return nil, &Error{Code: codeInvalid}
		}
		ref, err := d.declaredWord(word, part.role)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	if len(refs) == 0 {
		return nil, &Error{Code: codeInvalid}
	}
	return refs, nil
}

// declaredWord gives the entry of a word of a declared name. A declared word is never taken for another, and takes
// the role the caller says.
func (d *draft) declaredWord(written string, declared *Role) (Ref, error) {
	mode := d.s.Options.Restore
	key, given := keyOf(mode, true, "", canon.NFC(written))
	id := identity{kind: KindName, asWritten: !given, key: key}
	ref, ok := d.find(id)
	if !ok {
		r := Given
		if declared != nil {
			r = *declared
		}
		return d.add(id, NewEntry{Role: r, Shown: written})
	}
	d.use(ref)
	if j, isNew := d.added[ref]; isNew {
		if declared != nil {
			d.plan.Entries[j].Role = *declared
		}
		return ref, nil
	}
	if d.aliasOf(ref) != 0 {
		d.cleared[ref] = true
		d.plan.Cleared = append(d.plan.Cleared, ref.Number)
	}
	if declared != nil {
		if j, changed := d.roles[ref]; changed {
			d.plan.Roles[j].Role = *declared
		} else if d.s.entries[ref].role != *declared {
			d.roles[ref] = len(d.plan.Roles)
			d.plan.Roles = append(d.plan.Roles, RoleChange{Ref: ref, Role: *declared})
		}
	}
	return ref, nil
}

// holdsEscape reports whether a text holds a character of a URL written as an escape, such as "%20".
func holdsEscape(s string) bool {
	for i := strings.IndexByte(s, '%'); i >= 0 && i+3 <= len(s); i = strings.IndexByte(s, '%') {
		if _, err := hex.DecodeString(s[i+1 : i+3]); err == nil {
			return true
		}
		s = s[i+1:]
	}
	return false
}

// declaredValue gives the entries of a declared value: the one it is, and one held as written with the same
// writing, which is the person's too. A value that holds a percent escape is as written whatever member it is in: the
// view of letters and digits parts it at the escape, and would not find it in its own writing.
func (d *draft) declaredValue(kind Kind, label, written string, asWritten bool, most int) ([]Ref, error) {
	if strings.TrimSpace(written) == "" || len(written) > most {
		return nil, &Error{Code: codeInvalid}
	}
	mode := d.s.Options.Restore
	key, given := keyOf(mode, !asWritten && !holdsEscape(written), "", written)
	id := identity{kind: kind, label: label, asWritten: !given, key: key}
	var refs []Ref
	ref, ok := d.find(id)
	// An account stored by v0.7 has the kind iban: a second entry would outlive the erasure of the person.
	if !ok && kind == KindBankAccount {
		old := id
		old.kind = KindIBAN
		ref, ok = d.find(old)
	}
	if given {
		same := id
		same.asWritten, same.key = true, KeyAs(mode, true, written)
		if held, found := d.find(same); found {
			d.use(held)
			refs = append(refs, held)
			// With one key the two are looked for alike: no second entry.
			if !ok && same.key == key {
				return refs, nil
			}
		}
	}
	if !ok {
		var err error
		if ref, err = d.add(id, NewEntry{Shown: shownAs(mode, written)}); err != nil {
			return nil, err
		}
	}
	d.use(ref)
	return append(refs, ref), nil
}

// Remove ends declarations, and says how many: the tokens still restore and the person is no longer written.
func (s *State) Remove(ids []string) (Plan, int) {
	var p Plan
	seen := map[string]bool{}
	for _, id := range ids {
		if x := s.people[id]; x != nil && !x.removed && !seen[id] {
			seen[id] = true
			p.Removed = append(p.Removed, id)
		}
	}
	return p, len(p.Removed)
}
