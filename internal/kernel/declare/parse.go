package declare

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/internal/certbundle"

	"go.yaml.in/yaml/v3"
)

// MaxDocument is the largest document Parse accepts.
const MaxDocument = 4 << 20

// InvalidError is a document that cannot be applied: the command line answers it with exit code 2.
// Its message names what is wrong and never repeats a value of the document.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return "invalid document: " + e.Msg }

// Invalidf is an InvalidError with a formatted message; a section's Validate returns it.
func Invalidf(format string, args ...any) error {
	return &InvalidError{Msg: fmt.Sprintf(format, args...)}
}

// Once returns a function that refuses a natural key seen twice in a section: "provider "openai" occurs twice".
func Once() func(section, key string) error {
	seen := map[string]bool{}
	return func(section, key string) error {
		k := section + "\x00" + key
		if seen[k] {
			return Invalidf("%s %q occurs twice", section, key)
		}
		seen[k] = true
		return nil
	}
}

// CheckInstant refuses a value that is not an RFC 3339 instant: what names the member in the error.
func CheckInstant(what, v string) error {
	if _, err := time.Parse(time.RFC3339, v); err != nil {
		return Invalidf("%s: valid_from must be an RFC 3339 instant", what)
	}
	return nil
}

// forbidden are the members no document holds: a document carries no secret.
var forbidden = map[string]bool{
	"secret": true, "password": true, "token": true, "api_key": true, "apikey": true, "key_secret": true,
	"secret_key": true, "credential": true, "credentials": true, "private_key": true, "signing_secret": true,
}

var reBackticked = regexp.MustCompile("`[^`]*`")

// reTypePackage is the package of a member's type in a message of the decoder: the members of a module are
// named as v0.4 named them (declare.Provider), whichever package holds their types (gwdeclare).
var reTypePackage = regexp.MustCompile(`\b[a-z]*declare\.`)

// Parse decodes a document: strict about members (an unknown one is an error), without anchors or
// aliases, one document, at most MaxDocument bytes. It does not check the values (Validate does). The members
// are those of the sections of the document's kind.
func (d *Declarer) Parse(data []byte) (*Document, error) {
	if len(data) > MaxDocument {
		return nil, Invalidf("the document is over 4 MiB")
	}
	var root yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&root); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, Invalidf("the document is empty")
		}
		return nil, Invalidf("not valid YAML: %s", scrub(err))
	}
	if err := checkNode(&root); err != nil {
		return nil, err
	}

	// A root that is not a mapping is refused as v0.4's decoder refused it, before the struct made for the
	// sections is built (its type has no name to give).
	if n := root.Content[0]; n.Kind != yaml.MappingNode && n.ShortTag() != "!!null" {
		what := n.ShortTag() + " into"
		if n.Kind == yaml.ScalarNode {
			what = n.ShortTag() + " a value into"
		}
		return nil, Invalidf("unmarshal errors:\n  line %d: cannot unmarshal %s declare.Document", n.Line, what)
	}

	// The members that can appear: those of the kind the document says, and the other kind's that v0.4 had (they
	// decode, and Validate refuses one that holds something). A document with no valid kind is refused by
	// Validate, so it may carry the members of either.
	var kind string
	if n := root.Content[0]; n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "kind" {
				kind = n.Content[i+1].Value
			}
		}
	}
	var secs []*Section
	seen := map[string]bool{}
	for i := range d.sections {
		s := &d.sections[i]
		if (kind == KindPlatform || kind == KindTenant || kind == KindOrganization) && s.Kind != kind && !s.AnyKind {
			continue
		}
		if !seen[s.Key] || s.Kind == kind {
			if seen[s.Key] {
				secs = slices.DeleteFunc(secs, func(o *Section) bool { return o.Key == s.Key })
			}
			seen[s.Key] = true
			secs = append(secs, s)
		}
	}
	// The document is decoded into a struct made for the sections it may hold, so that the strict decoder reports
	// a member of a type with the line it is at. A member no section declares is collected and refused below with
	// the text the decoder gives for a struct that lacks it.
	fields := []reflect.StructField{
		{Name: "Pandokos", Type: reflect.TypeOf(""), Tag: `yaml:"pandokos"`},
		{Name: "Kind", Type: reflect.TypeOf(""), Tag: `yaml:"kind"`},
		{Name: "Rest", Type: reflect.TypeOf(map[string]yaml.Node{}), Tag: `yaml:",inline"`},
	}
	for i, s := range secs {
		fields = append(fields, reflect.StructField{Name: fmt.Sprintf("M%d", i), Type: reflect.TypeOf(s.New()).Elem(), Tag: reflect.StructTag(fmt.Sprintf(`yaml:%q`, s.Key))})
	}
	out := reflect.New(reflect.StructOf(fields))
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	derr := dec.Decode(out.Interface())
	var typeErr *yaml.TypeError
	if derr != nil && !errors.As(derr, &typeErr) {
		return nil, Invalidf("%s", scrub(derr))
	}
	if derr == nil {
		var extra yaml.Node
		if err := dec.Decode(&extra); err == nil {
			return nil, Invalidf("a file holds one document")
		}
	}
	v := out.Elem()
	// The errors of the decoder and the members no section declares, in the order of the document, with the
	// text of the decoder for a field its struct lacks.
	var errs []string
	if typeErr != nil {
		for _, e := range typeErr.Errors {
			errs = append(errs, scrub(errors.New(e)))
		}
	}
	if rest := v.FieldByName("Rest").Interface().(map[string]yaml.Node); len(rest) > 0 {
		if n := root.Content[0]; n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				if k := n.Content[i]; k.Kind == yaml.ScalarNode {
					if _, unknown := rest[k.Value]; unknown {
						errs = append(errs, fmt.Sprintf("line %d: field %s not found in type declare.Document", k.Line, k.Value))
					}
				}
			}
		}
	}
	if len(errs) > 0 {
		slices.SortStableFunc(errs, func(a, b string) int { return errLine(a) - errLine(b) })
		return nil, Invalidf("unmarshal errors:\n  %s", strings.Join(errs, "\n  "))
	}
	doc := d.NewDocument("")
	doc.Pandokos, doc.Kind = v.FieldByName("Pandokos").String(), v.FieldByName("Kind").String()
	for i, s := range secs {
		if m := v.FieldByName(fmt.Sprintf("M%d", i)).Interface(); !empty(m) {
			doc.members[s.Key] = m
		}
	}
	return doc, nil
}

// DecodeOne decodes the one YAML document of data, of which JSON is a form, into v: known members only, without
// anchors or aliases. It is for a command that reads one resource in the shape in which a document writes it. The
// error may quote the document: a caller whose document holds values does not pass it on.
func DecodeOne(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var root, extra yaml.Node
	if err := dec.Decode(&root); err != nil {
		return err
	}
	if err := checkNode(&root); err != nil {
		return err
	}
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return Invalidf("a file holds one document")
	}
	dec = yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	return dec.Decode(v)
}

// errLine is the line a message of the decoder starts with ("line 4: ..."), 0 when it has none.
func errLine(msg string) int {
	var n int
	if _, err := fmt.Sscanf(msg, "line %d:", &n); err != nil {
		return 0
	}
	return n
}

// scrub is the message of a YAML error without the values it quotes.
// The types of the members of a module are named as v0.4 named them (declare.Provider), whatever package holds them.
func scrub(err error) string {
	msg := reBackticked.ReplaceAllString(err.Error(), "a value")
	return strings.TrimSpace(strings.TrimPrefix(reTypePackage.ReplaceAllString(msg, "declare."), "yaml: "))
}

func checkNode(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return Invalidf("anchors and aliases are not allowed (line %d)", n.Line)
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if k := n.Content[i]; k.Kind == yaml.ScalarNode && forbidden[strings.ToLower(k.Value)] {
				return Invalidf("the member %s is not allowed: a document holds no secret (line %d)", k.Value, k.Line)
			}
		}
	}
	for _, c := range n.Content {
		if err := checkNode(c); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks a document against what it is applied to: version, kind, then each member by the section
// that declares it (its natural keys occur once, the form of the values the plan compares).
func (d *Document) Validate(target Target) error {
	switch {
	case d.Pandokos == "":
		return Invalidf("the member pandokos is missing: write pandokos: %s", Version)
	case d.Pandokos != Version:
		return Invalidf("the version %q is not supported: %s is the only one", d.Pandokos, Version)
	case d.Kind == "":
		return Invalidf("the member kind is missing: platform, organization or tenant")
	case d.Kind != KindPlatform && d.Kind != KindTenant && d.Kind != KindOrganization:
		return Invalidf("the kind %q is not platform, organization or tenant", d.Kind)
	case target.Platform && d.Kind != KindPlatform:
		return Invalidf("the document is of kind %s, and --platform needs a document of kind platform", d.Kind)
	case target.Organization != "" && d.Kind != KindOrganization:
		return Invalidf("the document is of kind %s, and --organization needs a document of kind organization", d.Kind)
	case !target.Platform && target.Organization == "" && d.Kind != KindTenant:
		return Invalidf("the document is of kind %s, and --tenant needs a document of kind tenant", d.Kind)
	}
	for i := range d.decl.sections {
		s := &d.decl.sections[i]
		if v, ok := d.members[s.Key]; ok && s.Precheck != nil {
			if err := s.Precheck(d, v); err != nil {
				return err
			}
		}
	}
	// A member of the other kind that v0.4 had is refused when it holds something; an empty one was accepted.
	for _, s := range d.decl.sections {
		if _, own := d.decl.byKey[[2]string{d.Kind, s.Key}]; own {
			continue
		}
		if v, ok := d.members[s.Key]; ok && s.Kind != d.Kind && s.AnyKind && !empty(v) {
			return Invalidf("the section %s belongs to a document of kind %s", s.Key, s.Kind)
		}
	}
	// Each member is validated in the order of v0.4's validation, which is the order of the document but for the
	// price lists, last.
	secs := slices.Clone(d.decl.of(d.Kind))
	rank := func(s *Section) int {
		if s.ValidateOrder != 0 {
			return s.ValidateOrder
		}
		return s.Order
	}
	slices.SortStableFunc(secs, func(a, b *Section) int { return rank(a) - rank(b) })
	for _, s := range secs {
		v, ok := d.members[s.Key]
		if !ok || s.Validate == nil {
			continue
		}
		if err := s.Validate(d, v); err != nil {
			return err
		}
	}
	return nil
}

// checkBinding applies what a document can know of the two members of a registration: the shape of the bundle
// and the rule that the flag needs an authority when both are written. The certificates themselves are judged
// by the API.
func checkBinding(kind, name string, require *bool, bundle *string) error {
	if bundle != nil {
		if _, rule := certbundle.Split(*bundle); rule != "" {
			return Invalidf("the client certificate authorities of %s %s are not a PEM bundle of at most %d certificates", kind, name, certbundle.MaxCertificates)
		}
	}
	if require != nil && *require && bundle != nil && !hasCertificates(*bundle) {
		return Invalidf("%s %s requires certificate binding and has no client certificate authority", kind, name)
	}
	return nil
}

// checkAlgorithms refuses an empty list of signature algorithms: what is named always has one. A list that is left out is nil.
func checkAlgorithms(what string, algorithms []string) error {
	if algorithms != nil && len(algorithms) == 0 {
		return Invalidf("%s: algorithms must name at least one algorithm", what)
	}
	return nil
}

func hasCertificates(bundle string) bool {
	ders, _ := certbundle.Split(bundle)
	return len(ders) > 0
}

// canonicalBundle is the stored form of a bundle that passed checkBinding.
func canonicalBundle(bundle string) string {
	ders, _ := certbundle.Split(bundle)
	return certbundle.Canonical(ders)
}
