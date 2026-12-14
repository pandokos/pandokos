package declare

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// Section is one top-level member of a document of a kind (sprint 14.3, section 5.7).
type Section struct {
	Key   string // "providers"
	Kind  string // KindPlatform, KindTenant or KindOrganization
	Order int    // its place among the members of an exported document, unique across owners (D-3)
	// AnyKind says that the member also decodes in a document of the other kind, where Validate refuses it
	// when it holds something and accepts it empty: the members v0.4 had, which were fields of one struct.
	AnyKind bool
	// ValidateOrder is the place of Validate among those of the other members when it is not Order (0 for Order).
	ValidateOrder int
	// New returns a pointer to the empty value the member decodes into, with known fields only. The value
	// of a member of a Document is the pointed-to type: Get[[]Provider] for a New that returns *[]Provider.
	New func() any
	// Precheck, when set, runs before every other check of Validate that follows the header's, for a member the
	// document holds, in a document of either kind (v0.4 refused a ceiling with a mapping subject first).
	Precheck func(d *Document, v any) error
	// Validate checks the member the document holds (it is called only when the member is present).
	Validate func(d *Document, v any) error
	// Read reads the current state the member needs, into st.
	Read func(ctx context.Context, c *adminapi.Client, st *State) error
	// Steps are what the member adds to a plan.
	Steps []Step
	// Export builds the member from the state; a nil or empty value omits the member from the document.
	Export func(st *State) (v any, leftOut []string)
}

// Step is one step of a plan.
type Step struct {
	Order int // its place among the steps of a plan, unique across owners (D-3)
	// Plan adds the lines of the step; v is the member of the document the section holds, the zero value of
	// its type when the document has none (every step of a kind runs for every document of that kind).
	Plan func(p *Planner, st *State, v any) error
}

// Declarer is a set of sections: the value whose methods Parse, Diff and Export are.
type Declarer struct {
	sections []Section              // by kind, then Order
	byKey    map[[2]string]*Section // kind, key
}

// New assembles the sections of the kernel and the modules. It panics, as authz.Declare does, when a key
// or an order is declared twice in one kind: a list that cannot be composed is a defect of the build.
func New(sections []Section) *Declarer {
	d := &Declarer{byKey: map[[2]string]*Section{}}
	d.sections = slices.Clone(sections)
	slices.SortStableFunc(d.sections, func(a, b Section) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return a.Order - b.Order
	})
	orders := map[[2]any]string{}
	steps := map[[2]any]string{}
	for i := range d.sections {
		s := &d.sections[i]
		if _, dup := d.byKey[[2]string{s.Kind, s.Key}]; dup {
			panic(fmt.Sprintf("declare: the section %q of kind %q is declared twice", s.Key, s.Kind))
		}
		d.byKey[[2]string{s.Kind, s.Key}] = s
		if other, dup := orders[[2]any{s.Kind, s.Order}]; dup {
			panic(fmt.Sprintf("declare: the section %q of kind %q has order %d, which %q has", s.Key, s.Kind, s.Order, other))
		}
		orders[[2]any{s.Kind, s.Order}] = s.Key
		for _, st := range s.Steps {
			if other, dup := steps[[2]any{s.Kind, st.Order}]; dup {
				panic(fmt.Sprintf("declare: the section %q of kind %q has a step with order %d, which %q has", s.Key, s.Kind, st.Order, other))
			}
			steps[[2]any{s.Kind, st.Order}] = s.Key
		}
	}
	return d
}

// of returns the sections of a kind in the order of a document.
func (d *Declarer) of(kind string) []*Section {
	var out []*Section
	for i := range d.sections {
		if d.sections[i].Kind == kind {
			out = append(out, &d.sections[i])
		}
	}
	return out
}

// zero is the empty value of the type of the member.
func (s *Section) zero() any { return reflect.ValueOf(s.New()).Elem().Interface() }

// empty reports whether a member holds nothing: no item of a list, no value of a pointer.
func empty(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Map:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil()
	}
	return rv.IsZero()
}
