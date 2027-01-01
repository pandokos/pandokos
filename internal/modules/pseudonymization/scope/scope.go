package scope

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// The limits of a scope and of a call.
const (
	// maxEntries bounds the entries of a scope, those of token-shaped input apart.
	maxEntries = 10000
	maxPeople  = 1000
	// maxTextEntries bounds the entries of token-shaped input: the ones used longest ago give way.
	maxTextEntries = 1000
	// maxTextParts bounds the different token-shaped parts of one call that become a TEXT token.
	maxTextParts = 500
	maxNumber    = 999999
	// maxValue and maxOtherValue are in bytes.
	maxValue, maxOtherValue = 512, 256
	// maxListed bounds each list of tokens of a report.
	maxListed = 200
)

// The codes of the refusals.
const (
	codeInvalid = "invalid_request"
	codeLimit   = "scope_limit_reached"
	codeBroken  = "internal"
)

// Ref is what a token names. Label is empty but for the kind "other".
type Ref struct {
	Kind   Kind
	Label  string
	Number int
}

// Shown is what is put back in place of a token.
type Shown struct {
	Text     string
	AsNumber bool
}

// Role says whether a word of a name is a first name or a surname.
type Role uint8

// The two roles. A word that no one said the role of is a first name.
const (
	Given Role = iota
	Family
)

// Options are those of a scope.
type Options struct {
	Restore      canon.Mode
	SimilarWords bool
	// Labels is the language of the labels written by one call; empty is English. It is set by the caller of each
	// call and is in no stored row.
	Labels token.Language
}

// State is what a scope holds. The zero State is an empty scope. It is filled and changed by Apply
// alone; every other method leaves what it holds as it is and answers with the change to make. It is the state of
// one call: it is not for concurrent use.
type State struct {
	Options Options

	entries  map[Ref]*entry
	index    map[identity]Ref
	people   map[string]*person
	holders  map[Ref]map[string]struct{}    // the people linked to an entry
	forms    map[string]map[string]struct{} // the active people who declared a name that is these words
	counters map[string]int
	texts    int        // the entries of token-shaped input
	slips    *slipIndex // the name words, to find those one slip from another; nil until asked
}

type entry struct {
	role           Role
	asNumber, part bool
	asWritten      bool // the value is compared as written
	aliasOf        int
	key, shown     string
	second         string // the key of the text, when the value is kept under another; empty for most
	lastUsed       time.Time
	declared       int // the declared names of active people that hold it
}

// identity is what makes a value one entry. A value somebody gave and one as written with the same key are two: they
// are not looked for alike.
type identity struct {
	kind           Kind
	label          string
	asNumber, part bool
	asWritten      bool
	key            string
}

type slot struct{ form, position int }

type person struct {
	number  int
	removed bool
	links   map[slot]Ref
	// signatures are the declared names as they are indexed in State.forms.
	signatures []string
}

// Text is one text of a call.
type Text struct {
	View      jsontext.View
	Protected bool
}

// Found is a part of a view to be replaced. Written is the value it is, by which it is known and shown: the part of
// the view, what that part reads as with its escapes decoded once more, or a term as a policy writes it. NameRun
// numbers the runs of name words of a text from 1, and is 0 for
// what is no name word; a token-shaped part has the kind "text". Given says that somebody gave the value it is: it was
// found by a declared value or a term, or has a canonical form. Misspelled says that it is a name word judged to be a
// known one written wrong.
type Found struct {
	Start, End int
	Kind       Kind
	Label      string
	Written    string
	AsNumber   bool
	Part       bool
	NameRun    int
	Canonical  string
	Family     bool
	Given      bool
	Misspelled bool
}

// NewEntry is an entry a call creates, and the form in which a State is given the ones it holds. AliasOf is the
// number of the word it is taken for, 0 for none. LastUsed is the day a stored entry was last used; it is zero in
// what a call creates. AsWritten says that the value is compared as it is written, with every character of it.
type NewEntry struct {
	Kind      Kind
	Label     string
	Number    int
	Role      Role
	AsNumber  bool
	Part      bool
	AliasOf   int
	Key       string
	Shown     string
	LastUsed  time.Time
	AsWritten bool
}

// NewPerson is a person a call creates. Removed is set only for a stored person whose declaration has ended.
type NewPerson struct {
	ID      string
	Number  int
	Removed bool
}

// Link holds a word or a value to a person: in the declared name Form, from 1, at Position; or, with Form 0, as a
// value of the person.
type Link struct {
	Person         string
	Form, Position int
	Ref            Ref
}

// Deleted is what a call deletes.
type Deleted struct {
	Entries []Ref
	People  []string
	Links   []Link
}

// RoleChange is a stored word that takes another role.
type RoleChange struct {
	Ref  Ref
	Role Role
}

// Plan is what a call changes. It is made in this order: what is deleted, then what is new or changes.
type Plan struct {
	Entries []NewEntry
	People  []NewPerson
	Links   []Link
	// Removed are the people whose declaration ends, Restored those declared again after that.
	Removed, Restored []string
	// Cleared are the numbers of the words that no longer take the token of another.
	Cleared  []int
	Roles    []RoleChange
	Counters map[string]int // the last number issued in each series that issued one
	Deleted  Deleted
	Used     []Ref // the stored entries the answer used: to touch
}

// Changes reports whether the plan writes anything but the day of use of what it used.
func (p Plan) Changes() bool {
	return len(p.Entries)+len(p.People)+len(p.Links)+len(p.Removed)+len(p.Restored)+len(p.Cleared)+len(p.Roles)+
		len(p.Deleted.Entries)+len(p.Deleted.People)+len(p.Deleted.Links) > 0
}

// SimilarWord is a word given the token of another: the token of its own number, and the one written for it.
type SimilarWord struct{ Given, TakenFor string }

// ProtectReport is what protecting reports.
type ProtectReport struct {
	SimilarWords []SimilarWord
	Unknown      []string
}

// Name is a declared name: Text, or Given and Family.
type Name struct{ Text, Given, Family string }

// Value is a value with a label, or with an optional kind where it is a selector of an erasure.
type Value struct {
	Kind        Kind
	Label, Text string
}

// Person is a declared person.
type Person struct {
	ID                                        string
	Names                                     []Name
	Phones, Emails, Addresses, TaxCodes, IBAN []string
	Others                                    []Value
}

// Registered is a person of the answer of a registration.
type Registered struct {
	ID      string
	Number  int
	Created bool
}

// RegisterReport is what registering reports.
type RegisterReport struct {
	People         []Registered
	EntriesCreated int
}

// Key is the key of a value, to erase it in the other scopes of a group. A scope that keeps its values as the one of
// the key does, which Mode says, looks for Key; any other derives its own from Shown, the value as it was opened.
type Key struct {
	Kind       Kind
	Label, Key string
	Shown      string
	Mode       canon.Mode
}

// Selector says what to erase: People, Values, Tokens or All. Keys are what Keys gave in the scopes of the group:
// they are erased as values, but with People what an active person of this scope has is spared.
//
// Holding finds the known values that a text holds, as the text writes them. With it, the entries of token-shaped input that hold an erased value go
// too; without it, as for an erasure by age, which knows no value, they stay.
type Selector struct {
	People []string
	Values []Value
	Tokens []string
	Keys   []Key
	All    bool

	Holding func(Known) func(text string) []string
}

// EraseReport is what erasing reports. Unmatched are the positions, in People, Values or Tokens, of what matched
// nothing in this scope.
type EraseReport struct {
	Entries, People int
	Unmatched       []int
}

// RestoreReport is what restoring reports.
type RestoreReport struct {
	Restored                          int
	Unknown, Incomplete, Near, Nested []string
}

// Error is a refusal of a rule: a code, a position and a member, never a text.
type Error struct {
	Code  string
	Text  int
	Field string
}

func (e *Error) Error() string { return "scope: " + e.Code }

// Known is what of a scope is looked for in a text.
type Known struct {
	Mode canon.Mode
	// Values are the values that are not name words, without the remainders, which are never looked for. They are
	// in the order that decides between two that answer for one span of one length: by kind, label and number.
	Values []KnownValue
	Names  []string // the keys of the name words
}

// KnownValue is one stored value that is looked for, by the key of its text. AsWritten says that every character of
// the key counts.
type KnownValue struct {
	Ref       Ref
	Key       string
	AsNumber  bool
	AsWritten bool
}

// kindOrder is the order of the kinds between two values that answer for one span.
var kindOrder = map[Kind]int{
	KindName: 0, KindAddress: 1, KindEmail: 2, KindPhone: 3, KindTaxCode: 4, KindIBAN: 5, KindCard: 6,
	KindVAT: 7, KindPlace: 8, KindBankAccount: 9, KindIdentityDocument: 10, KindIDCode: 11, KindDate: 12,
	KindOrganization: 13, KindAccount: 14, KindSecret: 15, KindNetworkAddress: 16, KindURL: 17,
	KindCoordinates: 18, KindVehicle: 19, KindText: 20, KindOther: 21,
}

func compareRefs(a, b Ref) int {
	return cmp.Or(cmp.Compare(kindOrder[a.Kind], kindOrder[b.Kind]), strings.Compare(a.Label, b.Label), cmp.Compare(a.Number, b.Number))
}

// Known gives what of the scope is looked for.
func (s *State) Known() Known {
	k := Known{Mode: s.Options.Restore}
	for ref, e := range s.entries {
		switch {
		case ref.Kind == KindName:
			k.Names = append(k.Names, e.key)
		case !e.part:
			// By what was written alone: a canonical form that says more than the writing would be found where the writing
			// does not restore it.
			k.Values = append(k.Values, KnownValue{Ref: ref, Key: cmp.Or(e.second, e.key), AsNumber: e.asNumber, AsWritten: e.asWritten})
		}
	}
	slices.SortStableFunc(k.Values, func(a, b KnownValue) int { return compareRefs(a.Ref, b.Ref) })
	slices.Sort(k.Names)
	return k
}

// series is the series of numbers of a value; the people share that of the name words.
func series(kind Kind, label string) string {
	if kind == KindOther {
		return string(kind) + ":" + label
	}
	return string(kind)
}

// KeyAs is the key of a value: of one somebody gave, its form; of one kept as written, all its characters. A scope
// that keeps its values exact keeps the writing. The key of a name word there is composed by the caller.
func KeyAs(m canon.Mode, asWritten bool, value string) string {
	if m == canon.Exact {
		return value
	}
	key := canon.Form(value)
	if asWritten {
		key = canon.Written(value)
	}
	// A key that is empty would tell no two values apart.
	if key == "" {
		return value
	}
	return key
}

// keyOf is the key of a value in a scope and whether the value is given. declared says the application or the tenant
// gave the value. A canonical form with a sign inside makes the value as written, whoever gave it; one without makes
// it given.
func keyOf(m canon.Mode, declared bool, canonical, written string) (key string, given bool) {
	if m == canon.Exact {
		return written, false
	}
	said, given := written, declared
	if canonical != "" {
		said, given = canonical, !signInside(canonical)
	}
	return KeyAs(m, !given, said), given
}

// SignedNumber reports whether a JSON number holds a sign that its form would drop, as 12.5 and -125 do: such a
// number is kept as written, since its form is that of another number.
func SignedNumber(digits string) bool { return canon.Form(digits) != canon.Written(digits) }

// signInside reports whether s holds a character that is no letter and no number between two that are. A mark is part
// of its letter.
func signInside(s string) bool {
	kept, sign := false, false
	for _, r := range canon.Written(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if sign {
				return true
			}
			kept = true
		case !unicode.IsMark(r):
			sign = kept
		}
	}
	return false
}

// writtenKey is the key of the text of a value, when that is not the key it is kept under: a value kept under the
// canonical form the recognizer gave is still the value that was written. Empty when there is no other key.
func (s *State) writtenKey(ref Ref, e *entry) string {
	if ref.Kind == KindName || ref.Kind == KindText || e.part || e.shown == "" {
		return ""
	}
	if key := KeyAs(s.Options.Restore, e.asWritten, e.shown); key != e.key {
		return key
	}
	return ""
}

// keys are the keys an entry answers for.
func (e *entry) keys() []string {
	if e.second != "" {
		return []string{e.key, e.second}
	}
	return []string{e.key}
}

func identityOf(ref Ref, e *entry, key string) identity {
	return identity{kind: ref.Kind, label: ref.Label, asNumber: e.asNumber, part: e.part, asWritten: e.asWritten, key: key}
}

// claim lets an entry answer for an identity, unless one with a lower number does.
func (s *State) claim(id identity, ref Ref) {
	if held, ok := s.index[id]; !ok || ref.Number < held.Number {
		s.index[id] = ref
	}
}

// Apply makes the change of a plan.
func (s *State) Apply(p Plan) {
	if s.entries == nil {
		s.entries, s.index, s.people = map[Ref]*entry{}, map[identity]Ref{}, map[string]*person{}
		s.holders, s.forms, s.counters = map[Ref]map[string]struct{}{}, map[string]map[string]struct{}{}, map[string]int{}
	}
	// The people whose names may change leave the index of names, and return to it at the end.
	touched := map[string]bool{}
	touch := func(id string) {
		if !touched[id] {
			touched[id] = true
			s.unindex(id)
		}
	}
	for _, l := range slices.Concat(p.Deleted.Links, p.Links) {
		touch(l.Person)
	}
	for _, ref := range p.Deleted.Entries {
		for id := range s.holders[ref] {
			touch(id)
		}
	}
	for _, id := range slices.Concat(p.Deleted.People, p.Removed, p.Restored) {
		touch(id)
	}
	for _, n := range p.People {
		touch(n.ID)
	}

	s.delete(p.Deleted)
	s.add(p)
	for series, last := range p.Counters {
		s.counters[series] = max(s.counters[series], last)
	}
	for id := range touched {
		s.reindex(id)
	}
}

func (s *State) delete(d Deleted) {
	for _, l := range d.Links {
		if x := s.people[l.Person]; x != nil {
			s.unlink(l.Person, x, slot{l.Form, l.Position})
		}
	}
	for _, id := range d.People {
		if x := s.people[id]; x != nil {
			for at := range x.links {
				s.unlink(id, x, at)
			}
			delete(s.people, id)
		}
	}
	freed := map[identity]bool{}
	for _, ref := range d.Entries {
		e := s.entries[ref]
		if e == nil {
			continue
		}
		for _, key := range e.keys() {
			if id := identityOf(ref, e, key); s.index[id] == ref {
				delete(s.index, id)
				freed[id] = true
			}
		}
		delete(s.entries, ref)
		delete(s.holders, ref)
		if ref.Kind == KindName {
			s.slips = nil
		}
		if ref.Kind == KindText {
			s.texts--
		}
	}
	if len(freed) == 0 {
		return
	}
	// The next lowest number that has the identity takes its place: one pass, however much was deleted.
	for ref, e := range s.entries {
		for _, key := range e.keys() {
			if id := identityOf(ref, e, key); freed[id] {
				s.claim(id, ref)
			}
		}
	}
}

// add takes what a plan creates and changes.
func (s *State) add(p Plan) {
	for _, n := range p.People {
		s.people[n.ID] = &person{number: n.Number, removed: n.Removed, links: map[slot]Ref{}}
		s.counters[string(KindName)] = max(s.counters[string(KindName)], n.Number)
	}
	for _, n := range p.Entries {
		ref := Ref{Kind: n.Kind, Label: n.Label, Number: n.Number}
		e := &entry{role: n.Role, asNumber: n.AsNumber, part: n.Part, asWritten: n.AsWritten, aliasOf: n.AliasOf,
			key: n.Key, shown: n.Shown, lastUsed: n.LastUsed}
		e.second = s.writtenKey(ref, e)
		if _, ok := s.entries[ref]; !ok && ref.Kind == KindText {
			s.texts++
		}
		s.entries[ref] = e
		for _, key := range e.keys() {
			s.claim(identityOf(ref, e, key), ref)
		}
		if ref.Kind == KindName {
			s.slips = nil
		}
		s.counters[series(n.Kind, n.Label)] = max(s.counters[series(n.Kind, n.Label)], n.Number)
	}
	for _, id := range p.Removed {
		if x := s.people[id]; x != nil {
			x.removed = true
		}
	}
	for _, id := range p.Restored {
		if x := s.people[id]; x != nil {
			x.removed = false
		}
	}
	for _, n := range p.Cleared {
		if e := s.entries[Ref{Kind: KindName, Number: n}]; e != nil {
			e.aliasOf = 0
			s.slips = nil
		}
	}
	for _, c := range p.Roles {
		if e := s.entries[c.Ref]; e != nil {
			e.role = c.Role
		}
	}
	for _, l := range p.Links {
		x := s.people[l.Person]
		if x == nil {
			continue
		}
		at := slot{l.Form, l.Position}
		s.unlink(l.Person, x, at)
		x.links[at] = l.Ref
		if s.holders[l.Ref] == nil {
			s.holders[l.Ref] = map[string]struct{}{}
		}
		s.holders[l.Ref][l.Person] = struct{}{}
	}
}

func (s *State) unlink(id string, x *person, at slot) {
	ref, ok := x.links[at]
	if !ok {
		return
	}
	delete(x.links, at)
	for _, other := range x.links {
		if other == ref {
			return
		}
	}
	delete(s.holders[ref], id)
}

// declaredNames are the words of each declared name of a person, in order.
func (x *person) declaredNames() map[int][]Ref {
	out := map[int][]Ref{}
	for _, at := range sortedSlots(x.links) {
		if at.form > 0 {
			out[at.form] = append(out[at.form], x.links[at])
		}
	}
	return out
}

func sortedSlots(links map[slot]Ref) []slot {
	slots := make([]slot, 0, len(links))
	for at := range links {
		slots = append(slots, at)
	}
	slices.SortFunc(slots, func(a, b slot) int {
		return cmp.Or(cmp.Compare(a.form, b.form), cmp.Compare(a.position, b.position))
	})
	return slots
}

// unindex takes a person out of the index of names; reindex puts an active one back.
func (s *State) unindex(id string) {
	x := s.people[id]
	if x == nil || x.signatures == nil {
		return
	}
	for _, sig := range x.signatures {
		delete(s.forms[sig], id)
		if len(s.forms[sig]) == 0 {
			delete(s.forms, sig)
		}
	}
	s.countDeclared(x, -1)
	x.signatures = nil
}

func (s *State) reindex(id string) {
	x := s.people[id]
	if x == nil || x.removed {
		return
	}
	for _, words := range x.declaredNames() {
		sig := signature(words)
		x.signatures = append(x.signatures, sig)
		if s.forms[sig] == nil {
			s.forms[sig] = map[string]struct{}{}
		}
		s.forms[sig][id] = struct{}{}
	}
	if x.signatures != nil {
		s.countDeclared(x, 1)
	}
}

func (s *State) countDeclared(x *person, by int) {
	for at, ref := range x.links {
		if e := s.entries[ref]; e != nil && at.form > 0 {
			e.declared += by
		}
	}
}
