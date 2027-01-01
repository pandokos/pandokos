package scope

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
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
			n, err := d.next(string(canon.Name))
			if err != nil {
				return refused(codeLimit, "")
			}
			created++
			registered.Number, registered.Created = n, true
			d.plan.People = append(d.plan.People, NewPerson{ID: p.ID, Number: n})
		}
		rep.People = append(rep.People, registered)

		links, err := d.declarations(p)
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
	// A name of more words than a token holds is not a name: its words are values of the person.
	if len(words) > token.MaxWords {
		for _, ref := range words {
			x.value(ref)
		}
		return
	}
	if sig := signature(words); !x.forms[sig] {
		x.forms[sig] = true
		for j, ref := range words {
			x.links[slot{len(x.forms), j}] = ref
		}
	}
}

// declarations gives the links of a person as the call declares it, with the entries they need. A refusal names the
// member of the person.
func (d *draft) declarations(p Person) (map[slot]Ref, error) {
	x := &declaration{links: map[slot]Ref{}, forms: map[string]bool{}, values: map[Ref]bool{}}
	for i, n := range p.Names {
		words, err := d.declaredName(n)
		if err != nil {
			return nil, at(err, ".names", i)
		}
		x.name(words)
	}
	for _, v := range []struct {
		kind    canon.Kind
		member  string
		written []string
	}{
		{canon.Phone, ".phones", p.Phones}, {canon.Email, ".emails", p.Emails}, {canon.Address, ".addresses", p.Addresses},
		{canon.TaxCode, ".tax_codes", p.TaxCodes}, {canon.IBAN, ".ibans", p.IBAN},
	} {
		for i, w := range v.written {
			// A phone of too few digits would never be found in a text. One is known by its digits, so other words in it
			// would come back to whoever writes the digits alone.
			if v.kind == canon.Phone && (!canon.WrittenAsPhone(w) ||
				digits(canon.Key(canon.Phone, canon.Normalized, w)) < canon.MinPhoneDigits) {
				return nil, at(&Error{Code: codeInvalid}, v.member, i)
			}
			ref, err := d.declaredValue(v.kind, "", w, maxValue)
			if err != nil {
				return nil, at(err, v.member, i)
			}
			x.value(ref)
		}
	}
	for i, v := range p.Others {
		if !validLabel(v.Label) {
			return nil, at(&Error{Code: codeInvalid}, ".others", i)
		}
		ref, err := d.declaredValue(canon.Other, v.Label, v.Text, maxOtherValue)
		if err != nil {
			return nil, at(err, ".others", i)
		}
		x.value(ref)
	}
	return x.links, nil
}

func digits(s string) (n int) {
	for _, r := range s {
		if unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

// at gives a refusal the member of the person it is about.
func at(err error, member string, i int) error {
	var e *Error
	if errors.As(err, &e) {
		e.Field = member + "[" + strconv.Itoa(i) + "]"
	}
	return err
}

// declaredName gives the entries of the words of a declared name, in order. A given and a family name are each one
// word; a name given as a text is divided, and the role of its words is not said.
func (d *draft) declaredName(n Name) ([]Ref, error) {
	words := canon.Words(n.Text)
	var roles []Role
	if n.Given != "" || n.Family != "" {
		if n.Text != "" {
			return nil, &Error{Code: codeInvalid}
		}
		words = nil
		for _, part := range []struct {
			written string
			role    Role
		}{{n.Given, Given}, {n.Family, Family}} {
			if word := strings.Join(strings.Fields(part.written), " "); word != "" {
				words, roles = append(words, word), append(roles, part.role)
			}
		}
	}
	if len(words) == 0 {
		return nil, &Error{Code: codeInvalid}
	}
	refs := make([]Ref, len(words))
	for j, w := range words {
		if len(w) > maxValue {
			return nil, &Error{Code: codeInvalid}
		}
		var declared *Role
		if roles != nil {
			declared = &roles[j]
		}
		ref, err := d.declaredWord(w, declared)
		if err != nil {
			return nil, err
		}
		refs[j] = ref
	}
	return refs, nil
}

// declaredWord gives the entry of a word of a declared name. A declared word is never taken for another, and takes
// the role the caller says.
func (d *draft) declaredWord(written string, declared *Role) (Ref, error) {
	mode := d.s.Options.Restore
	id := identity{kind: canon.Name, asWritten: mode == canon.Exact, key: canon.Key(canon.Name, mode, written)}
	ref, ok := d.find(id)
	if !ok {
		r := Given
		if declared != nil {
			r = *declared
		}
		return d.add(id, NewEntry{Role: r, Shown: canon.Shown(canon.Name, mode, written)})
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

func (d *draft) declaredValue(kind canon.Kind, label, written string, most int) (Ref, error) {
	if strings.TrimSpace(written) == "" || len(written) > most {
		return Ref{}, &Error{Code: codeInvalid}
	}
	mode := d.s.Options.Restore
	// The member says what the value is: an address of electronic mail is compared with every sign.
	key, given := keyOf(mode, kind != canon.Email, "", written)
	id := identity{kind: kind, label: label, asWritten: !given, key: key}
	if ref, ok := d.find(id); ok {
		d.use(ref)
		return ref, nil
	}
	return d.add(id, NewEntry{Shown: canon.Shown(kind, mode, written)})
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
