//nolint:revive // Not written yet: these are the signatures the tests are written for.
package scope

import (
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/role"
)

// Ref is what a token names. Label is empty but for the kind "other".
type Ref struct {
	Kind   canon.Kind
	Label  string
	Number int
}

// Shown is what is put back in place of a token.
type Shown struct {
	Text     string
	AsNumber bool
}

// Options are those of a scope.
type Options struct {
	Restore      canon.Mode
	SimilarWords bool
}

// State is what a scope holds. The zero State with its Lists is an empty scope.
type State struct {
	Options Options
	Lists   *names.Lists
}

// Known is what of a scope is looked for in a text.
type Known struct{}

// Known gives what of the scope is looked for.
func (s *State) Known() Known { return Known{} }

// Text is one text of a call.
type Text struct {
	View      jsontext.View
	Protected bool
}

// Found is a part of a view to be replaced.
type Found struct {
	Start, End int
	Kind       canon.Kind
	Label      string
	Written    string
	AsNumber   bool
	Part       bool
	NameRun    int
}

// NewEntry is an entry a call creates. AliasOf is the number of the word it is taken for, 0 for none.
type NewEntry struct {
	Kind     canon.Kind
	Label    string
	Number   int
	Role     role.Role
	AsNumber bool
	Part     bool
	AliasOf  int
	Key      string
	Shown    string
}

// NewPerson is a person a call creates.
type NewPerson struct {
	ID     string
	Number int
}

// Link holds a word or a value to a person.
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

// Plan is what a call changes.
type Plan struct {
	Entries  []NewEntry
	People   []NewPerson
	Links    []Link
	Cleared  []int
	Counters map[string]int
	Deleted  Deleted
	Used     []int
}

// SimilarWord is a word given the token of another.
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
	Kind        canon.Kind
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

// Key is the key of a value, to erase it in the other scopes of a group.
type Key struct {
	Kind       canon.Kind
	Label, Key string
}

// Selector says what to erase.
type Selector struct {
	People []string
	Values []Value
	Tokens []string
	Keys   []Key
	All    bool
}

// EraseReport is what erasing reports.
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

// Protect gives each finding its token.
func (s *State) Protect(texts []Text, found [][]Found) (repl [][]jsontext.Replacement, p Plan, rep ProtectReport, err error) {
	return make([][]jsontext.Replacement, len(texts)), Plan{}, ProtectReport{}, nil
}

// Register declares people.
func (s *State) Register(people []Person) (Plan, RegisterReport, error) {
	return Plan{}, RegisterReport{}, nil
}

// Remove ends declarations.
func (s *State) Remove(ids []string) (Plan, int) { return Plan{}, 0 }

// Erase deletes what the selector means in this scope.
func (s *State) Erase(sel Selector) (Plan, EraseReport, error) { return Plan{}, EraseReport{}, nil }

// Keys gives the keys a selector means in this scope.
func (s *State) Keys(sel Selector) []Key { return nil }

// Apply makes the change of a plan.
func (s *State) Apply(p Plan) {}

// Refs gives what the tokens of the views name.
func Refs(views []jsontext.View, near func(string) bool) (refs []Ref, rep RestoreReport) {
	return nil, RestoreReport{}
}

// Restore gives the replacements that put the values back.
func Restore(views []jsontext.View, shown map[Ref]Shown, near func(string) bool) (repl [][]jsontext.Replacement, rep RestoreReport) {
	return make([][]jsontext.Replacement, len(views)), RestoreReport{}
}
