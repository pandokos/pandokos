package declare

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Document is a declarative document (YAML, decoded with known fields only). The members of its items
// are those of the create bodies of the administration API, minus what the server sets. The members are
// held by key and read with Get; the sections that declare them are those of the Declarer that made it.
type Document struct {
	Pandokos string // Version
	Kind     string // KindPlatform, KindTenant or KindOrganization

	// LeftOut lists what an export could not express (a rule on a subject mapping); the command
	// line writes it as comment lines at the end. It is not part of the YAML mapping.
	LeftOut []string

	decl    *Declarer
	members map[string]any // by key; the value is of the type New points to
}

// NewDocument returns an empty document of a kind.
func (d *Declarer) NewDocument(kind string) *Document {
	return &Document{Pandokos: Version, Kind: kind, decl: d, members: map[string]any{}}
}

// Set puts a member into the document; an empty value removes it. It refuses a key that no section of the
// kind declares (or of the other kind, for the members that v0.4 had) and a value of another type than the section's.
func (d *Document) Set(key string, v any) error {
	s, ok := d.decl.byKey[[2]string{d.Kind, key}]
	if !ok {
		// A member of the other kind that v0.4 had can be held (Validate refuses it when it holds something).
		for _, kind := range []string{KindPlatform, KindTenant, KindOrganization} {
			if o, found := d.decl.byKey[[2]string{kind, key}]; found && o.AnyKind {
				s, ok = o, true
			}
		}
	}
	if !ok {
		return fmt.Errorf("declare: no section %q of kind %q", key, d.Kind)
	}
	if v != nil && reflect.TypeOf(v) != reflect.TypeOf(s.New()).Elem() {
		return fmt.Errorf("declare: the section %q holds a %T, not a %T", key, s.New(), v)
	}
	if empty(v) {
		delete(d.members, key)
		return nil
	}
	d.members[key] = v
	return nil
}

// Get returns the member of a key as a T, the zero value when the document has none. It is an error when
// the document has the member in another type.
func Get[T any](d *Document, key string) (T, error) {
	var zero T
	v, ok := d.members[key]
	if !ok {
		return zero, nil
	}
	t, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("declare: the member %q is a %T, not a %T", key, v, zero)
	}
	return t, nil
}

// member is the member of a section, the zero value of its type when the document has none.
func (d *Document) member(s *Section) any {
	if v, ok := d.members[s.Key]; ok {
		return v
	}
	return s.zero()
}

// MarshalYAML writes the header and then the members by Order, leaving out the empty ones.
func (d *Document) MarshalYAML() (any, error) {
	root := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, v any) error {
		var n yaml.Node
		if err := n.Encode(v); err != nil {
			return err
		}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &n)
		return nil
	}
	if err := add("pandokos", d.Pandokos); err != nil {
		return nil, err
	}
	if err := add("kind", d.Kind); err != nil {
		return nil, err
	}
	if d.decl == nil {
		return root, nil
	}
	for _, s := range d.decl.of(d.Kind) {
		if v, ok := d.members[s.Key]; ok && !empty(v) {
			if err := add(s.Key, v); err != nil {
				return nil, err
			}
		}
	}
	return root, nil
}

// YAML writes a document as the command does: two spaces of indentation, and the notes of what
// the export left out as comment lines at the end.
func (d *Document) YAML() ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	for _, n := range d.LeftOut {
		b.WriteString("# " + strings.ReplaceAll(n, "\n", " ") + "\n")
	}
	return b.Bytes(), nil
}
