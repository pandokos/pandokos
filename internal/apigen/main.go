// Command apigen generates internal/kernel/adminapi from the OpenAPI document of the administration
// API. It accepts a deliberate subset of OpenAPI 3.1 and fails on anything else, so that the
// document cannot say something the generated code does not enforce. The output imports only
// the standard library.
//
// Usage: go run ./internal/apigen -spec api/openapi/admin.v1.yaml -out internal/kernel/adminapi/adminapi.gen.go
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

type document struct {
	OpenAPI    string                `yaml:"openapi"`
	Info       map[string]any        `yaml:"info"`
	Security   []map[string][]string `yaml:"security"`
	Tags       []map[string]string   `yaml:"tags"`
	Paths      map[string]pathItem   `yaml:"paths"`
	Components struct {
		SecuritySchemes map[string]map[string]string `yaml:"securitySchemes"`
		Parameters      map[string]*parameter        `yaml:"parameters"`
		Responses       map[string]*response         `yaml:"responses"`
		Schemas         map[string]*schema           `yaml:"schemas"`
	} `yaml:"components"`
}

type pathItem struct {
	Parameters []*parameter `yaml:"parameters"`
	Get        *operation   `yaml:"get"`
	Post       *operation   `yaml:"post"`
	Patch      *operation   `yaml:"patch"`
	Put        *operation   `yaml:"put"`
	Delete     *operation   `yaml:"delete"`
}

type operation struct {
	OperationID string   `yaml:"operationId"`
	Tags        []string `yaml:"tags"`
	Summary     string   `yaml:"summary"`
	Description string   `yaml:"description"`
	Permission  string   `yaml:"x-pandokos-permission"`
	// Reason is "required" on an operation whose request body is a required object with a required
	// string member reason that must not be empty or only white space (sprint 4.3).
	Reason string `yaml:"x-pandokos-reason"`
	// Public marks an operation that needs no credential (sign-in): it names no permission and
	// says security: [].
	Public bool `yaml:"x-pandokos-public"`
	// LenientQuery lets a public operation ignore query parameters it does not declare (the
	// callback of an identity provider adds some); a repeated declared one is still refused.
	LenientQuery bool                   `yaml:"x-pandokos-lenient-query"`
	Security     *[]map[string][]string `yaml:"security"`
	Parameters   []*parameter           `yaml:"parameters"`
	RequestBody  *requestBody           `yaml:"requestBody"`
	Responses    map[string]*response   `yaml:"responses"`
}

type parameter struct {
	Ref         string  `yaml:"$ref"`
	Name        string  `yaml:"name"`
	In          string  `yaml:"in"`
	Required    bool    `yaml:"required"`
	Description string  `yaml:"description"`
	Schema      *schema `yaml:"schema"`
	// Explode is accepted for an array query parameter; repeating the name is the only form
	// the router reads, so only true is allowed.
	Explode *bool `yaml:"explode"`
}

type mediaType struct {
	Schema *schema `yaml:"schema"`
}

type requestBody struct {
	Required bool                 `yaml:"required"`
	Content  map[string]mediaType `yaml:"content"`
}

type response struct {
	Ref         string               `yaml:"$ref"`
	Description string               `yaml:"description"`
	Content     map[string]mediaType `yaml:"content"`
	// Headers are accepted and ignored by the generator (Set-Cookie, Retry-After,
	// Idempotency-Replayed), except that Location marks a redirect.
	Headers map[string]any `yaml:"headers"`
}

// typeSpec is "string" or ["string", "null"].
type typeSpec struct {
	Name     string
	Nullable bool
}

func (t *typeSpec) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		t.Name = n.Value
		return nil
	}
	var list []string
	if err := n.Decode(&list); err != nil || len(list) != 2 || list[1] != "null" {
		return errors.New(`type must be a name or [name, "null"]`)
	}
	t.Name, t.Nullable = list[0], true
	return nil
}

// properties keeps the order of the document.
type properties struct {
	Names []string
	By    map[string]*schema
}

func (p *properties) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("properties must be a mapping")
	}
	p.By = map[string]*schema{}
	for i := 0; i < len(n.Content); i += 2 {
		s := &schema{}
		if err := n.Content[i+1].Decode(s); err != nil {
			return err
		}
		p.Names = append(p.Names, n.Content[i].Value)
		p.By[n.Content[i].Value] = s
	}
	return nil
}

type schema struct {
	Ref                  string     `yaml:"$ref"`
	Type                 typeSpec   `yaml:"type"`
	Format               string     `yaml:"format"`
	Description          string     `yaml:"description"`
	Pattern              string     `yaml:"pattern"`
	Enum                 []string   `yaml:"enum"`
	Default              *string    `yaml:"default"`
	MinLength            *int       `yaml:"minLength"`
	MaxLength            *int       `yaml:"maxLength"`
	Minimum              *int       `yaml:"minimum"`
	Maximum              *int       `yaml:"maximum"`
	MinItems             *int       `yaml:"minItems"`
	MaxItems             *int       `yaml:"maxItems"`
	UniqueItems          bool       `yaml:"uniqueItems"`
	Items                *schema    `yaml:"items"`
	Properties           properties `yaml:"properties"`
	Required             []string   `yaml:"required"`
	AdditionalProperties additional `yaml:"additionalProperties"`
	MaxProperties        *int       `yaml:"maxProperties"`
	MinProperties        *int       `yaml:"minProperties"`
	// PresenceOnly marks a request body that is not a PATCH body but whose members must tell an
	// absent member from a zero value (an update schema: Optional members); minProperties and
	// maxProperties of such a schema count the members that were sent.
	PresenceOnly bool `yaml:"x-pandokos-presence"`
	// RawJSON marks a component object that is passed through as the JSON the database holds
	// (json.RawMessage), written and read without decoding. Responses only (ADR 0064).
	RawJSON bool `yaml:"x-pandokos-raw-json"`
	// NotEmpty marks an optional string member of a request body whose empty value is a value that
	// breaks the schema, not an absence: decodeBody refuses it when the body sends it.
	NotEmpty bool `yaml:"x-pandokos-not-empty"`
	// Values marks a request body schema that carries personal values: an unknown member of such a body is
	// answered with the path of the object that holds it, never with its name.
	Values bool `yaml:"x-pandokos-values"`
	// EmptySent marks an optional array member whose empty value says something else than its absence: a
	// client leaves out a nil slice alone.
	EmptySent bool `yaml:"x-pandokos-empty-sent"`
}

// additional is the additionalProperties member: false closes an object; a schema makes it a map
// from any name to a value of that schema.
type additional struct {
	Closed *bool   // set when the member is a boolean
	Values *schema // set when the member is a schema
}

// UnmarshalYAML reads a boolean or a schema.
func (a *additional) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.MappingNode {
		a.Values = new(schema)
		return n.Decode(a.Values)
	}
	a.Closed = new(bool)
	return n.Decode(a.Closed)
}

type generator struct {
	doc    document
	buf    bytes.Buffer
	update map[string]bool // update schemas: component objects used as the body of a PATCH operation
	// trueByDefault lists, per component object, the optional boolean members whose document says
	// default: true. Such a member is always written (an absent member would read as false) and a
	// request body starts with it set, so that a body that omits it means true and false stays
	// expressible.
	trueByDefault map[string][]string
	patterns      []string // regular expressions, in order of first use
	// request holds the component objects reachable from a request body: only the others may have
	// a required member that is nullable (a response writes it as null, never leaves it out).
	request map[string]bool
}

func main() {
	spec := flag.String("spec", "api/openapi/admin.v1.yaml", "OpenAPI document")
	out := flag.String("out", "internal/kernel/adminapi/adminapi.gen.go", "output file")
	schemaOut := flag.String("export-schema", "", "also write the JSON Schema of the tenant data export to this file")
	flag.Parse()
	src, err := generate(*spec)
	if err == nil {
		err = os.WriteFile(*out, src, 0o644) //nolint:gosec // generated source, not a secret
	}
	if err == nil && *schemaOut != "" {
		var schemaDoc []byte
		if schemaDoc, err = exportSchemaOf(*spec); err == nil {
			err = os.WriteFile(*schemaOut, schemaDoc, 0o644) //nolint:gosec // generated document, not a secret
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "apigen:", err)
		os.Exit(1)
	}
}

// load reads the document.
func load(path string) (*generator, error) {
	b, err := os.ReadFile(path) //nolint:gosec // the path is a build input
	if err != nil {
		return nil, err
	}
	g := &generator{}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true) // a construct outside the subset is an error
	if err := dec.Decode(&g.doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if g.doc.OpenAPI != "3.1.0" {
		return nil, errors.New("openapi must be 3.1.0")
	}
	return g, nil
}

func generate(path string) ([]byte, error) {
	g, err := load(path)
	if err != nil {
		return nil, err
	}
	body, err := g.run()
	if err != nil {
		return nil, err
	}
	src, err := format.Source(body)
	if err != nil {
		return nil, fmt.Errorf("generated code does not parse: %w", err)
	}
	return src, nil
}

func (g *generator) p(format string, args ...any) { fmt.Fprintf(&g.buf, format+"\n", args...) }

func refName(ref, kind string) (string, error) {
	prefix := "#/components/" + kind + "/"
	if !strings.HasPrefix(ref, prefix) {
		return "", fmt.Errorf("reference %q must start with %s", ref, prefix)
	}
	return strings.TrimPrefix(ref, prefix), nil
}

// resolve follows a reference to a component schema. name is "" for an inline schema.
func (g *generator) resolve(s *schema) (*schema, string, error) {
	if s == nil {
		return nil, "", errors.New("missing schema")
	}
	if s.Ref == "" {
		return s, "", nil
	}
	name, err := refName(s.Ref, "schemas")
	if err != nil {
		return nil, "", err
	}
	t, ok := g.doc.Components.Schemas[name]
	if !ok {
		return nil, "", fmt.Errorf("unknown schema %q", name)
	}
	if t.Ref != "" {
		return nil, "", fmt.Errorf("schema %q: a component schema cannot be a reference", name)
	}
	return t, name, nil
}

func (g *generator) re(pattern string) string {
	for i, p := range g.patterns {
		if p == pattern {
			return "re" + strconv.Itoa(i)
		}
	}
	g.patterns = append(g.patterns, pattern)
	return "re" + strconv.Itoa(len(g.patterns)-1)
}

// fieldName is the Go name of a schema property. A property whose name would collide with the
// generated Validate method of its type (a "validate" flag) is named ValidateAtWrite; the wire
// name does not change.
func fieldName(pn string) string {
	if n := goName(pn); n != "Validate" {
		return n
	}
	return "ValidateAtWrite"
}

func goName(s string) string {
	var b strings.Builder
	up := true
	for _, r := range s {
		if r == '_' || r == '-' {
			up = true
			continue
		}
		if up {
			b.WriteString(strings.ToUpper(string(r)))
			up = false
		} else {
			b.WriteRune(r)
		}
	}
	n := b.String()
	for _, a := range [][2]string{{"Id", "ID"}, {"Url", "URL"}} {
		if strings.HasSuffix(n, a[0]) {
			n = strings.TrimSuffix(n, a[0]) + a[1]
		}
	}
	return n
}

func enumConst(typ, v string) string {
	return typ + goName(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(v, "-", "minus_"), ":", "_"), ".", "_"))
}

func comment(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// field describes how one property or parameter is represented in Go.
type field struct {
	goType   string
	kind     string // "string", "enum", "time", "int", "bool", "object", "strings", "ints", "objects"
	nullable bool
	s        *schema // resolved schema, for the constraints
	item     *schema // resolved item schema of an array
}

func (g *generator) fieldOf(s *schema, required bool) (field, error) {
	t, name, err := g.resolve(s)
	if err != nil {
		return field{}, err
	}
	f := field{s: t, nullable: t.Type.Nullable}
	if f.nullable && (name != "" || (t.Type.Name != "string" && t.Type.Name != "boolean" && t.Type.Name != "integer")) {
		return f, errors.New(`only an inline string, boolean or integer can be nullable`)
	}
	switch {
	case t.Type.Name == "object" && t.RawJSON:
		if name == "" {
			return f, errors.New("a raw JSON object must be a component schema")
		}
		f.kind, f.goType = "raw", "json.RawMessage"
	case t.Type.Name == "object" && name == "" && t.AdditionalProperties.Values != nil:
		v, _, err := g.resolve(t.AdditionalProperties.Values)
		if err != nil {
			return f, fmt.Errorf("additionalProperties: %w", err)
		}
		if v.Type.Name != "string" || len(v.Enum) > 0 || v.Format != "" {
			return f, errors.New("the values of a map must be plain strings")
		}
		f.kind, f.goType, f.item = "stringmap", "map[string]string", v
	case t.Type.Name == "object":
		if name == "" {
			return f, errors.New("an object must be a component schema")
		}
		f.kind, f.goType = "object", name
		if !required {
			f.goType = "*" + name
		}
	case t.Type.Name == "string" && len(t.Enum) > 0:
		if name == "" {
			return f, errors.New("an enum must be a component schema")
		}
		f.kind, f.goType = "enum", name
	case t.Type.Name == "string" && t.Format == "date-time":
		f.kind, f.goType = "time", "time.Time"
		if f.nullable {
			f.goType = "Nullable[time.Time]"
		} else if !required {
			f.goType = "*time.Time"
		}
	case t.Type.Name == "string" && t.Format == "":
		f.kind, f.goType = "string", "string"
		if f.nullable {
			f.goType = "Nullable[string]"
		}
	case t.Type.Name == "integer":
		f.kind, f.goType = "int", "int"
		if f.nullable {
			f.goType = "Nullable[int]"
		}
	case t.Type.Name == "boolean":
		f.kind, f.goType = "bool", "bool"
		if f.nullable {
			f.goType = "Nullable[bool]" // a response leaves it out when it has no value (usage_record.certificate_bound)
		}
	case t.Type.Name == "array":
		it, itName, err := g.resolve(t.Items)
		if err != nil {
			return f, fmt.Errorf("items: %w", err)
		}
		f.item = it
		switch {
		case it.Type.Name == "object" && itName != "":
			f.kind, f.goType = "objects", "[]"+itName
		case it.Type.Name == "string" && len(it.Enum) == 0 && it.Format == "":
			f.kind, f.goType = "strings", "[]string"
		case it.Type.Name == "integer":
			f.kind, f.goType = "ints", "[]int"
		case it.Type.Name == "string" && len(it.Enum) > 0 && itName != "":
			f.kind, f.goType = "enums", "[]"+itName // query parameters only
		default:
			return f, errors.New("array items must be a component object, a plain string, an enum or an integer")
		}
	default:
		return f, fmt.Errorf("unsupported type %q with format %q", t.Type.Name, t.Format)
	}
	return f, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (g *generator) run() ([]byte, error) {
	var body bytes.Buffer
	if err := g.findUpdateSchemas(); err != nil {
		return nil, err
	}
	g.findRequestSchemas()
	if err := g.checkValuesMarks(); err != nil {
		return nil, err
	}
	if err := g.schemas(); err != nil {
		return nil, err
	}
	if err := g.operations(); err != nil {
		return nil, err
	}
	body.WriteString("// Code generated by internal/apigen from api/openapi/admin.v1.yaml. DO NOT EDIT.\n\n")
	body.WriteString("package adminapi\n\nimport (\n\t\"context\"\n\t\"encoding/json\"\n\t\"io\"\n\t\"net/http\"\n\t\"net/url\"\n\t\"regexp\"\n\t\"strconv\"\n\t\"time\"\n)\n\n")
	body.WriteString("var (\n\t_ = strconv.Itoa\n\t_ = time.Now\n\t_ = url.PathEscape\n\t_ json.RawMessage\n\t_ = io.EOF\n)\n\n")
	if len(g.patterns) > 0 {
		body.WriteString("var (\n")
		for i, p := range g.patterns {
			fmt.Fprintf(&body, "\tre%d = regexp.MustCompile(%s)\n", i, strconv.Quote(p))
		}
		body.WriteString(")\n\n")
	}
	body.Write(g.buf.Bytes())
	return body.Bytes(), nil
}

// findUpdateSchemas records the update schemas: the component objects that are the request body
// of a PATCH operation. Such a schema is generated with Optional members, so it may not be used
// anywhere else (as another operation's body, a member of another object, an item, a response).
func (g *generator) findUpdateSchemas() error {
	g.update = map[string]bool{}
	elsewhere := map[string]string{}
	var walk func(where string, s *schema)
	walk = func(where string, s *schema) {
		if s == nil {
			return
		}
		if s.Ref != "" {
			if n, err := refName(s.Ref, "schemas"); err == nil {
				elsewhere[n] = where
			}
		}
		walk(where, s.Items)
		for _, pn := range s.Properties.Names {
			walk(where, s.Properties.By[pn])
		}
	}
	for _, name := range sortedKeys(g.doc.Components.Schemas) {
		s := g.doc.Components.Schemas[name]
		for _, pn := range s.Properties.Names {
			walk("a member of schema "+name, s.Properties.By[pn])
		}
		walk("an item of schema "+name, s.Items)
	}
	for _, name := range sortedKeys(g.doc.Components.Responses) {
		for _, m := range g.doc.Components.Responses[name].Content {
			walk("response "+name, m.Schema)
		}
	}
	for _, path := range sortedKeys(g.doc.Paths) {
		item := g.doc.Paths[path]
		for _, m := range []struct {
			method string
			op     *operation
		}{{"GET", item.Get}, {"POST", item.Post}, {"PATCH", item.Patch}, {"PUT", item.Put}, {"DELETE", item.Delete}} {
			if m.op == nil || m.op.RequestBody == nil {
				continue
			}
			mt, ok := m.op.RequestBody.Content["application/json"]
			if !ok || mt.Schema == nil || mt.Schema.Ref == "" {
				continue // reported by operations
			}
			n, err := refName(mt.Schema.Ref, "schemas")
			if err != nil {
				continue
			}
			if m.method == "PATCH" || g.doc.Components.Schemas[n] != nil && g.doc.Components.Schemas[n].PresenceOnly {
				g.update[n] = true
			} else {
				elsewhere[n] = m.method + " " + path
			}
		}
	}
	for _, n := range sortedKeys(g.update) {
		if w, ok := elsewhere[n]; ok {
			return fmt.Errorf("schema %s is the body of a PATCH operation (an update schema) and is also used by %s", n, w)
		}
	}
	return nil
}

func (g *generator) schemas() error {
	for _, name := range sortedKeys(g.doc.Components.Schemas) {
		s := g.doc.Components.Schemas[name]
		var err error
		switch {
		case s.Type.Name == "object" && s.RawJSON:
			if len(s.Properties.Names) > 0 || len(s.Required) > 0 {
				err = errors.New("a raw JSON object has no members")
			}
			// Raw JSON: a member of Go type json.RawMessage, with no Go type of its own.
		case s.Type.Name == "object":
			err = g.object(name, s)
		case s.Type.Name == "string" && len(s.Enum) > 0:
			g.enum(name, s)
		case s.Type.Name == "string" || s.Type.Name == "integer":
			// A named scalar: used through references, it has no Go type of its own.
		default:
			err = fmt.Errorf("unsupported component schema of type %q", s.Type.Name)
		}
		if err != nil {
			return fmt.Errorf("schema %s: %w", name, err)
		}
	}
	return nil
}

func (g *generator) enum(name string, s *schema) {
	if s.Description != "" {
		g.p("// %s: %s", name, comment(s.Description))
	} else {
		g.p("// %s is an enumeration of the administration API.", name)
	}
	g.p("type %s string\n", name)
	g.p("// Values of %s.", name)
	g.p("const (")
	for _, v := range s.Enum {
		g.p("%s %s = %q", enumConst(name, v), name, v)
	}
	g.p(")\n")
	g.p("// Valid reports whether v is a value of the enumeration.")
	g.p("func (v %s) Valid() bool {", name)
	g.p("switch v {")
	consts := make([]string, len(s.Enum))
	for i, v := range s.Enum {
		consts[i] = enumConst(name, v)
	}
	g.p("case %s:", strings.Join(consts, ", "))
	g.p("return true")
	g.p("}")
	g.p("return false")
	g.p("}\n")
}

func (g *generator) object(name string, s *schema) error {
	if s.AdditionalProperties.Closed == nil || *s.AdditionalProperties.Closed {
		return errors.New("an object must say additionalProperties: false")
	}
	required := map[string]bool{}
	for _, r := range s.Required {
		if _, ok := s.Properties.By[r]; !ok {
			return fmt.Errorf("required names %q, which is not a property", r)
		}
		required[r] = true
	}
	if s.Description != "" {
		g.p("// %s: %s", name, comment(s.Description))
	} else {
		g.p("// %s is a schema of the administration API.", name)
	}
	g.p("type %s struct {", name)
	var checks bytes.Buffer
	var nested []string   // the members that are objects, or arrays of objects, for the presence check
	var notEmpty []string // optional strings that the document does not allow to be empty
	for _, pn := range s.Properties.Names {
		ps := s.Properties.By[pn]
		f, err := g.fieldOf(ps, required[pn])
		if err != nil {
			return fmt.Errorf("property %s: %w", pn, err)
		}
		tag := pn
		optional := g.update[name] && !required[pn] && !f.nullable
		// The type of a nested object, before an update schema wraps it in Optional.
		target := strings.TrimLeft(f.goType, "[]*")
		switch {
		case optional:
			switch f.kind {
			case "string", "enum", "int", "bool", "strings", "enums", "ints", "stringmap", "time":
			case "object":
				f.goType = target // the Optional says whether the object was sent; it is replaced whole
			default:
				return fmt.Errorf("property %s: an optional member of an update schema must be a string, enum, integer, boolean, date-time, component object, array of strings, enums or integers, or map of strings", pn)
			}
			f.goType = "Optional[" + f.goType + "]"
			tag += ",omitzero"
		case f.nullable && required[pn]:
			if g.request[name] {
				return fmt.Errorf("property %s: a nullable property of a request body cannot be required", pn)
			}
			// A response: the member is always written, as null when it has no value.
		case f.nullable:
			tag += ",omitzero"
		case f.kind == "bool" && !required[pn] && ps.Default != nil && *ps.Default == "true":
			if g.trueByDefault == nil {
				g.trueByDefault = map[string][]string{}
			}
			g.trueByDefault[name] = append(g.trueByDefault[name], fieldName(pn))
		case !required[pn] && ps.EmptySent:
			tag += ",omitzero"
		case !required[pn]:
			tag += ",omitempty"
		}
		if d := comment(ps.Description); d != "" {
			g.p("// %s", d)
		}
		g.p("%s %s `json:%q`", fieldName(pn), f.goType, tag)
		if f.kind == "object" || f.kind == "objects" {
			many := ""
			if f.kind == "objects" {
				many = "Many: true, "
			}
			nested = append(nested, fmt.Sprintf("{Name: %q, %sRequired: required%s, Nested: nested%s}", pn, many, target, target))
		}
		if !optional && !required[pn] && f.kind == "string" && !f.nullable && !g.update[name] && ps.NotEmpty {
			notEmpty = append(notEmpty, pn)
		}
		if optional {
			// Validation runs only when the member is present.
			fmt.Fprintf(&checks, "if v.%s.Set {\n", fieldName(pn))
			g.check(&checks, "v."+fieldName(pn)+".Value", pn, f, true)
			checks.WriteString("}\n")
			continue
		}
		g.check(&checks, "v."+fieldName(pn), pn, f, required[pn])
	}
	if s.MinProperties != nil || s.MaxProperties != nil {
		if !g.update[name] {
			return errors.New("minProperties and maxProperties of an object are for an update schema (a PATCH body, or x-pandokos-presence)")
		}
		fmt.Fprintf(&checks, "{\nn := %d\n", len(s.Required))
		for _, pn := range s.Properties.Names {
			if ps := s.Properties.By[pn]; !required[pn] {
				if f, err := g.fieldOf(ps, false); err == nil && !f.nullable {
					fmt.Fprintf(&checks, "if v.%s.Set {\nn++\n}\n", fieldName(pn))
				}
			}
		}
		if s.MinProperties != nil {
			fmt.Fprintf(&checks, "if n < %d {\nerrs = append(errs, FieldError{Field: \"body\", Message: %q})\n}\n", *s.MinProperties, "must have at least "+strconv.Itoa(*s.MinProperties)+" members")
		}
		if s.MaxProperties != nil {
			fmt.Fprintf(&checks, "if n > %d {\nerrs = append(errs, FieldError{Field: \"body\", Message: %q})\n}\n", *s.MaxProperties, "must have at most "+strconv.Itoa(*s.MaxProperties)+" members")
		}
		checks.WriteString("}\n")
	}
	g.p("}\n")
	g.p("var required%s = []string{%s}\n", name, quoteList(s.Required))
	if len(nested) == 0 {
		g.p("var nested%s []nestedSpec\n", name)
	} else {
		g.p("var nested%s = []nestedSpec{%s}\n", name, strings.Join(nested, ", "))
	}
	if len(notEmpty) > 0 {
		// An optional string is "" when absent, so a body that sends "" for a member whose
		// schema does not admit it is found by decodeBody from the document's members.
		g.p("// sentEmpty names the optional members that the document does not allow to be empty.")
		g.p("func (*%s) sentEmpty() []string { return []string{%s} }\n", name, quoteList(notEmpty))
	}
	if s.Values {
		g.p("// carriesValues tells decodeBody that the body carries personal values.")
		g.p("func (*%s) carriesValues() {}\n", name)
	}
	g.p("// Validate returns the rules of the document that v breaks. A message never repeats a value.")
	g.p("func (v *%s) Validate() []FieldError {", name)
	g.p("var errs []FieldError")
	g.buf.Write(checks.Bytes())
	g.p("return errs")
	g.p("}\n")
	return nil
}

func quoteList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, ", ")
}

// check writes the validation of one value. expr is the Go expression, name the member name.
func (g *generator) check(w *bytes.Buffer, expr, name string, f field, required bool) {
	add := func(cond, msg string) {
		fmt.Fprintf(w, "if %s {\nerrs = append(errs, FieldError{Field: %q, Message: %q})\n}\n", cond, name, msg)
	}
	str := func(expr string, s *schema, guard string) {
		if s.Pattern != "" {
			add(guard+"!"+g.re(s.Pattern)+".MatchString("+expr+")", "must match "+s.Pattern)
		}
		if s.MinLength != nil {
			add(guard+"runeCount("+expr+") < "+strconv.Itoa(*s.MinLength), "length must be at least "+strconv.Itoa(*s.MinLength))
		}
		if s.MaxLength != nil {
			add("runeCount("+expr+") > "+strconv.Itoa(*s.MaxLength), "length must be at most "+strconv.Itoa(*s.MaxLength))
		}
	}
	switch f.kind {
	case "object":
		// The members of a nested object are checked by its own Validate; their names are
		// prefixed with the name of the member.
		if !required {
			fmt.Fprintf(w, "if %s != nil {\n", expr)
		}
		fmt.Fprintf(w, "for _, e := range %s.Validate() {\nerrs = append(errs, FieldError{Field: %q + e.Field, Message: e.Message})\n}\n", expr, name+".")
		if !required {
			w.WriteString("}\n")
		}
	case "objects":
		if f.s.MinItems != nil {
			add(expr+" != nil && len("+expr+") < "+strconv.Itoa(*f.s.MinItems), "must have at least "+strconv.Itoa(*f.s.MinItems)+" items")
		}
		if f.s.MaxItems != nil {
			add("len("+expr+") > "+strconv.Itoa(*f.s.MaxItems), "must have at most "+strconv.Itoa(*f.s.MaxItems)+" items")
		}
		fmt.Fprintf(w, "for i := range %s {\nfor _, e := range %s[i].Validate() {\nerrs = append(errs, FieldError{Field: %q + strconv.Itoa(i) + \"].\" + e.Field, Message: e.Message})\n}\n}\n", expr, expr, name+"[")
	case "string":
		if f.nullable {
			str(expr+".Value", f.s, expr+".Set && !"+expr+".Null && ")
			return
		}
		guard := ""
		if !required {
			guard = expr + ` != "" && `
		}
		str(expr, f.s, guard)
	case "enum":
		guard := ""
		if !required {
			guard = expr + ` != "" && `
		}
		add(guard+"!"+expr+".Valid()", "must be one of "+strings.Join(f.s.Enum, ", "))
	case "int":
		if f.nullable {
			given := expr + ".Set && !" + expr + ".Null && "
			if f.s.Minimum != nil {
				add(given+expr+".Value < "+strconv.Itoa(*f.s.Minimum), "must be at least "+strconv.Itoa(*f.s.Minimum))
			}
			if f.s.Maximum != nil {
				add(given+expr+".Value > "+strconv.Itoa(*f.s.Maximum), "must be at most "+strconv.Itoa(*f.s.Maximum))
			}
			return
		}
		// An optional integer is 0 when absent: a minimum above 0 is checked only when present.
		guard := ""
		if !required {
			guard = expr + " != 0 && "
		}
		if f.s.Minimum != nil {
			add(guard+expr+" < "+strconv.Itoa(*f.s.Minimum), "must be at least "+strconv.Itoa(*f.s.Minimum))
		}
		if f.s.Maximum != nil {
			add(expr+" > "+strconv.Itoa(*f.s.Maximum), "must be at most "+strconv.Itoa(*f.s.Maximum))
		}
	case "stringmap":
		if f.s.MaxProperties != nil {
			add("len("+expr+") > "+strconv.Itoa(*f.s.MaxProperties), "must have at most "+strconv.Itoa(*f.s.MaxProperties)+" members")
		}
		if f.item.Pattern != "" || f.item.MinLength != nil || f.item.MaxLength != nil {
			fmt.Fprintf(w, "for _, item := range %s {\n", expr)
			str("item", f.item, "")
			fmt.Fprintf(w, "}\n")
		}
	case "ints":
		if f.s.MinItems != nil {
			add(expr+" != nil && len("+expr+") < "+strconv.Itoa(*f.s.MinItems), "must have at least "+strconv.Itoa(*f.s.MinItems)+" items")
		}
		if f.s.MaxItems != nil {
			add("len("+expr+") > "+strconv.Itoa(*f.s.MaxItems), "must have at most "+strconv.Itoa(*f.s.MaxItems)+" items")
		}
		if f.s.UniqueItems {
			add("!unique("+expr+")", "must not repeat an item")
		}
		if f.item.Minimum != nil {
			add("anyBelow("+expr+", "+strconv.Itoa(*f.item.Minimum)+")", "every item must be at least "+strconv.Itoa(*f.item.Minimum))
		}
		if f.item.Maximum != nil {
			add("anyAbove("+expr+", "+strconv.Itoa(*f.item.Maximum)+")", "every item must be at most "+strconv.Itoa(*f.item.Maximum))
		}
	case "enums":
		if f.s.MaxItems != nil {
			add("len("+expr+") > "+strconv.Itoa(*f.s.MaxItems), "must have at most "+strconv.Itoa(*f.s.MaxItems)+" items")
		}
		if f.s.UniqueItems {
			add("!unique("+expr+")", "must not repeat an item")
		}
		fmt.Fprintf(w, "for _, item := range %s {\nif !item.Valid() {\nerrs = append(errs, FieldError{Field: %q, Message: %q})\n}\n}\n", expr, name, "every item must be one of "+strings.Join(f.item.Enum, ", "))
	case "strings":
		if f.s.MinItems != nil {
			add(expr+" != nil && len("+expr+") < "+strconv.Itoa(*f.s.MinItems), "must have at least "+strconv.Itoa(*f.s.MinItems)+" items")
		}
		if f.s.MaxItems != nil {
			add("len("+expr+") > "+strconv.Itoa(*f.s.MaxItems), "must have at most "+strconv.Itoa(*f.s.MaxItems)+" items")
		}
		if f.s.UniqueItems {
			add("!unique("+expr+")", "must not repeat an item")
		}
		if f.item.Pattern != "" || f.item.MinLength != nil || f.item.MaxLength != nil {
			fmt.Fprintf(w, "for _, item := range %s {\n", expr)
			str("item", f.item, "")
			fmt.Fprintf(w, "}\n")
		}
	}
}

type param struct {
	name string
	f    field
	p    *parameter
}

func (g *generator) param(p *parameter) (*parameter, error) {
	if p.Ref == "" {
		return p, nil
	}
	name, err := refName(p.Ref, "parameters")
	if err != nil {
		return nil, err
	}
	t, ok := g.doc.Components.Parameters[name]
	if !ok {
		return nil, fmt.Errorf("unknown parameter %q", name)
	}
	return t, nil
}

// successBody returns the status and the schema name of the one 2xx response, and checks that
// every other response is a problem. A 303 response with a Location header and no content is
// the one response of a redirect (a public GET): its schema name is "Redirect".
func (g *generator) successBody(op *operation) (int, string, error) {
	status, name := 0, ""
	for _, code := range sortedKeys(op.Responses) {
		r := op.Responses[code]
		rn, err := refName(r.Ref, "responses")
		if err != nil {
			return 0, "", fmt.Errorf("response %s: %w", code, err)
		}
		t, ok := g.doc.Components.Responses[rn]
		if !ok {
			return 0, "", fmt.Errorf("response %s: unknown response %q", code, rn)
		}
		n, err := strconv.Atoi(code)
		if err != nil || n < 200 || n > 599 {
			return 0, "", fmt.Errorf("response %q: the status must be a number", code)
		}
		if n == http.StatusSeeOther {
			if _, ok := t.Headers["Location"]; !ok || len(t.Content) != 0 || status != 0 {
				return 0, "", errors.New("a 303 response has a Location header, no content, and is the only success response")
			}
			status, name = n, "Redirect"
			continue
		}
		if n == http.StatusNoContent {
			if len(t.Content) != 0 || status != 0 {
				return 0, "", errors.New("a 204 response has no content and is the only success response")
			}
			status, name = n, "NoContent"
			continue
		}
		if n >= 300 {
			m, ok := t.Content["application/problem+json"]
			if !ok || len(t.Content) != 1 || m.Schema == nil || m.Schema.Ref != "#/components/schemas/Problem" {
				return 0, "", fmt.Errorf("response %s: an error response must be application/problem+json with the schema Problem", code)
			}
			continue
		}
		if nd, ok := t.Content["application/x-ndjson"]; ok {
			// A streamed answer (ADR 0064): application/x-ndjson, whose schema is a component
			// object (the line), and optionally text/csv, whose schema is a plain string.
			if n != http.StatusOK || status != 0 {
				return 0, "", errors.New("a streamed answer is the only success response, and it is a 200")
			}
			if ls, ln, err := g.resolve(nd.Schema); err != nil || ln == "" || ls.Type.Name != "object" {
				return 0, "", fmt.Errorf("response %s: the schema of application/x-ndjson must be a component object", code)
			}
			for ct, mt := range t.Content {
				if ct == "application/x-ndjson" {
					continue
				}
				if ct != "text/csv" || mt.Schema == nil || mt.Schema.Ref != "" || mt.Schema.Type.Name != "string" {
					return 0, "", fmt.Errorf("response %s: a streamed answer has application/x-ndjson and optionally text/csv with the schema {type: string}", code)
				}
			}
			status, name = n, "Stream"
			continue
		}
		m, ok := t.Content["application/json"]
		if !ok || len(t.Content) != 1 || status != 0 {
			return 0, "", errors.New("an operation has exactly one 2xx response, with application/json content")
		}
		s, sn, err := g.resolve(m.Schema)
		if err != nil || sn == "" || s.Type.Name != "object" {
			return 0, "", fmt.Errorf("response %s: the schema must be a component object", code)
		}
		status, name = n, sn
	}
	if status == 0 {
		return 0, "", errors.New("an operation has exactly one 2xx response")
	}
	return status, name, nil
}

var rePermission = regexp.MustCompile(`^[a-z_]+:[a-z_]+$`)

func (g *generator) operations() error {
	type opInfo struct {
		id, method, path, permission, input, output, body, owner string
		status                                                   int
		bodyRequired                                             bool
		pathParams, queryParams                                  []param
		doc                                                      string
		public, lenient, idempotent, reasonRequired              bool
		values                                                   bool // the body carries personal values
		csv                                                      bool // a streamed answer that also has text/csv
	}
	var ops []opInfo
	seen := map[string]bool{}
	tagOwner, err := g.tagOwners()
	if err != nil {
		return err
	}
	for _, path := range sortedKeys(g.doc.Paths) {
		item := g.doc.Paths[path]
		for _, m := range []struct {
			method string
			op     *operation
		}{{"GET", item.Get}, {"POST", item.Post}, {"PATCH", item.Patch}, {"PUT", item.Put}, {"DELETE", item.Delete}} {
			if m.op == nil {
				continue
			}
			op := m.op
			fail := func(err error) error { return fmt.Errorf("%s %s: %w", m.method, path, err) }
			if !regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`).MatchString(op.OperationID) || seen[op.OperationID] {
				return fail(errors.New("operationId must be a unique lowerCamelCase name"))
			}
			seen[op.OperationID] = true
			switch {
			case op.Public && op.Permission != "":
				return fail(errors.New("an operation is x-pandokos-public or names x-pandokos-permission, not both"))
			case op.Public:
				if op.Security == nil || len(*op.Security) != 0 {
					return fail(errors.New("a public operation says security: []"))
				}
			case op.LenientQuery:
				return fail(errors.New("x-pandokos-lenient-query is for public operations only"))
			case !rePermission.MatchString(op.Permission):
				return fail(errors.New("x-pandokos-permission must name one permission (resource:action), or the operation is x-pandokos-public"))
			}
			info := opInfo{id: op.OperationID, method: m.method, path: path, permission: op.Permission, doc: comment(op.Summary),
				public: op.Public, lenient: op.LenientQuery}
			info.input = goName(op.OperationID) + "Input"
			if info.status, info.output, err = g.successBody(op); err != nil {
				return fail(err)
			}
			if info.status == http.StatusSeeOther && (!op.Public || m.method != "GET") {
				return fail(errors.New("a 303 response is for a public GET"))
			}
			if info.output == "Stream" {
				// A POST streams what it reads when what it reads is named in a body: a name that must not be in an address.
				if (m.method != "GET" || op.RequestBody != nil) && (m.method != "POST" || op.RequestBody == nil) {
					return fail(errors.New("a streamed answer is for a GET without a body or a POST with one"))
				}
				info.csv = g.streamsCSV(op)
			}
			for _, raw := range append(append([]*parameter{}, item.Parameters...), op.Parameters...) {
				p, err := g.param(raw)
				if err != nil {
					return fail(err)
				}
				if p.In == "header" && p.Name == "Idempotency-Key" && raw.Ref == "#/components/parameters/IdempotencyKey" {
					if m.method != http.MethodPost || (info.status != http.StatusCreated && info.status != http.StatusOK) {
						return fail(errors.New("the Idempotency-Key parameter is for POST operations that answer 201 (a creation) or 200 (a replacement)"))
					}
					info.idempotent = true
					continue
				}
				f, err := g.fieldOf(p.Schema, true)
				if err != nil {
					return fail(fmt.Errorf("parameter %s: %w", p.Name, err))
				}
				switch {
				case p.In == "path" && p.Required && f.kind == "string" && f.s.Pattern != "" && strings.Contains(path, "{"+p.Name+"}"):
					info.pathParams = append(info.pathParams, param{p.Name, f, p})
				case p.In == "query" && !p.Required && f.kind == "enums" && p.Explode != nil && *p.Explode:
					info.queryParams = append(info.queryParams, param{p.Name, f, p})
				case p.In == "query" && !p.Required && (f.kind == "string" || f.kind == "enum" || f.kind == "int"):
					info.queryParams = append(info.queryParams, param{p.Name, f, p})
				default:
					return fail(fmt.Errorf("parameter %s: must be a required path string with a pattern, or an optional query string, enum or integer", p.Name))
				}
			}
			if info.csv {
				ok := false
				for _, p := range info.queryParams {
					ok = ok || (p.name == "format" && p.p.Schema != nil && p.p.Schema.Ref == "#/components/schemas/ExportFormat")
				}
				if !ok {
					return fail(errors.New("an operation with two streamed formats has a query parameter format whose schema is ExportFormat"))
				}
			}
			if n := strings.Count(path, "{"); n != len(info.pathParams) {
				return fail(errors.New("every {name} of the path needs a path parameter"))
			}
			if op.RequestBody != nil {
				m, ok := op.RequestBody.Content["application/json"]
				if !ok || len(op.RequestBody.Content) != 1 {
					return fail(errors.New("a request body is application/json"))
				}
				s, sn, err := g.resolve(m.Schema)
				if err != nil || sn == "" || s.Type.Name != "object" {
					return fail(errors.New("a request body must be a component object"))
				}
				info.body, info.bodyRequired, info.values = sn, op.RequestBody.Required, s.Values
				if err := g.noRaw(s, map[string]bool{}); err != nil {
					return fail(err)
				}
			}
			if op.Reason != "" {
				if op.Reason != "required" {
					return fail(errors.New(`x-pandokos-reason must be "required"`))
				}
				if op.RequestBody == nil || !op.RequestBody.Required || info.body == "" {
					return fail(errors.New("x-pandokos-reason needs a required request body"))
				}
				if m.method == "GET" || m.method == "DELETE" {
					return fail(errors.New("x-pandokos-reason is not for a GET or a DELETE"))
				}
				bs, _, err := g.resolve(op.RequestBody.Content["application/json"].Schema)
				if err != nil {
					return fail(err)
				}
				member, ok := bs.Properties.By["reason"]
				if !ok || !slices.Contains(bs.Required, "reason") {
					return fail(errors.New("x-pandokos-reason needs a required member reason in the body"))
				}
				if ms, _, err := g.resolve(member); err != nil || ms.Type.Name != "string" || ms.Type.Nullable {
					return fail(errors.New("x-pandokos-reason needs a member reason that is a string"))
				}
				info.reasonRequired = true
			}
			switch len(op.Tags) {
			case 0:
				return fail(errors.New("an operation has exactly one tag, which names its owner: this one has none"))
			case 1:
				owner, ok := tagOwner[op.Tags[0]]
				if !ok {
					return fail(fmt.Errorf("tag %q is not declared in tags", op.Tags[0]))
				}
				info.owner = owner
			default:
				return fail(fmt.Errorf("an operation has exactly one tag, which names its owner: this one has %d", len(op.Tags)))
			}
			ops = append(ops, info)
		}
	}

	// Operation table.
	g.p("// Operations lists every operation of the document, sorted by path and method.")
	g.p("var Operations = []Operation{")
	for _, o := range ops {
		var pp []string
		for _, p := range o.pathParams {
			pp = append(pp, fmt.Sprintf("{Name: %q, Pattern: %s}", p.name, g.re(p.f.s.Pattern)))
		}
		values := "" // written only when set
		if o.values {
			values = ", CarriesValues: true"
		}
		g.p("{ID: %q, Owner: %q, Method: %q, Path: %q, Permission: %q, Public: %t, Idempotent: %t, ReasonRequired: %t, Status: %d, HasBody: %t, PathParams: []PathParam{%s}%s},",
			o.id, o.owner, o.method, o.path, o.permission, o.public, o.idempotent, o.reasonRequired, o.status, o.body != "", strings.Join(pp, ", "), values)
	}
	g.p("}\n")

	// Inputs.
	for _, o := range ops {
		g.p("// %s is the input of %s.", o.input, o.id)
		g.p("type %s struct {", o.input)
		for _, p := range o.pathParams {
			g.p("%s string // path", goName(p.name))
		}
		for _, p := range o.queryParams {
			g.p("%s %s // query; the zero value means absent", goName(p.name), p.f.goType)
		}
		if o.idempotent {
			g.p("IdempotencyKey string // header Idempotency-Key; checked by the hook, not by the router")
		}
		if o.body != "" {
			g.p("Body %s", o.body)
		}
		g.p("}\n")
	}

	// Server interfaces: one per owner, and Server as their union.
	ownerSet := map[string]bool{}
	for _, o := range ops {
		ownerSet[o.owner] = true
	}
	owners := sortedOwners(ownerSet)
	for _, owner := range owners {
		g.p("// %s is implemented by the handlers of the operations that %s owns: one method per operation.", ownerServer(owner), owner)
		g.p("type %s interface {", ownerServer(owner))
		for _, o := range ops {
			if o.owner != owner {
				continue
			}
			g.p("// %s: %s %s. %s", goName(o.id), o.method, o.path, o.doc)
			g.p("%s(ctx context.Context, in %s) (*%s, error)", goName(o.id), o.input, o.output)
		}
		g.p("}\n")
	}
	g.p("// Server is implemented by the handlers of the administration API: the servers of every owner.")
	g.p("type Server interface {")
	for _, owner := range owners {
		g.p("%s", ownerServer(owner))
	}
	g.p("}\n")
	g.p("// Redirect is the answer of an operation whose only success is a 303 with a Location header.")
	g.p("type Redirect struct{ Location string }\n")
	g.p("// NoContent is the answer of an operation whose only success is a 204 with no body.")
	g.p("type NoContent struct{}\n")

	// Dispatch.
	for _, owner := range owners {
		g.p("// %sRoutes returns the routes of the operations that %s owns, over their server.", ownerName(owner), owner)
		g.p("func %sRoutes(s %s) Routes {", ownerName(owner), ownerServer(owner))
		g.p("return Routes{owner: %q, fns: map[string]routeFunc{", owner)
		for _, o := range ops {
			if o.owner != owner {
				continue
			}
			g.p("%q: func(h *handler, op *Operation, w http.ResponseWriter, r *http.Request, params map[string]string) {", o.id)
			g.p("var in %s", o.input)
			for _, p := range o.pathParams {
				g.p("in.%s = params[%q]", goName(p.name), p.name)
			}
			var names, lists []string
			for _, p := range o.queryParams {
				if p.f.kind == "enums" {
					lists = append(lists, p.name)
					continue
				}
				names = append(names, p.name)
			}
			parse := "parseQuery"
			if o.lenient {
				parse = "parseQueryLenient"
			}
			switch {
			case len(lists) > 0:
				g.p("q, ql, err := parseQueryLists(r, []string{%s}, %s)", quoteList(lists), quoteList(names))
				g.p("if err != nil { h.fail(w, r, op, err); return }")
				g.p("_ = q")
			case len(names) == 0:
				g.p("if _, err := %s(r); err != nil { h.fail(w, r, op, err); return }", parse)
			default:
				g.p("q, err := %s(r, %s)", parse, quoteList(names))
				g.p("if err != nil { h.fail(w, r, op, err); return }")
			}
			if len(o.queryParams) > 0 {
				g.p("var errs []FieldError")
			}
			for _, p := range o.queryParams {
				fn, s := "in."+goName(p.name), p.f.s
				switch p.f.kind {
				case "enums":
					// A repeated parameter: every value is a member of the enumeration.
					item := strings.TrimPrefix(p.f.goType, "[]")
					g.p("for _, v := range ql[%q] {", p.name)
					g.p("%s = append(%s, %s(v))", fn, fn, item)
					g.p("if !%s(v).Valid() { errs = append(errs, FieldError{Field: %q, Message: %q}) }", item, p.name, "must be one of "+strings.Join(p.f.item.Enum, ", "))
					g.p("}")
					if s.MaxItems != nil {
						g.p("if len(%s) > %d { errs = append(errs, FieldError{Field: %q, Message: \"must have at most %d items\"}) }", fn, *s.MaxItems, p.name, *s.MaxItems)
					}
					if s.UniqueItems {
						g.p("if !unique(%s) { errs = append(errs, FieldError{Field: %q, Message: \"must not repeat an item\"}) }", fn, p.name)
					}
					continue
				case "int":
					if s.Default != nil {
						g.p("%s = %s", fn, *s.Default)
					}
					g.p("if v, ok := q[%q]; ok {", p.name)
					g.p("n, err := strconv.Atoi(v)")
					g.p("if err != nil { errs = append(errs, FieldError{Field: %q, Message: \"must be an integer\"}) } else { %s = n }", p.name, fn)
					if s.Default == nil {
						// Without a default the parameter is checked only when it is given, whatever its value.
						var checks bytes.Buffer
						g.check(&checks, fn, p.name, p.f, true)
						g.buf.WriteString(strings.ReplaceAll(checks.String(), "if ", "if err == nil && "))
						g.p("}")
						continue
					}
					g.p("}")
				case "enum":
					if s.Default != nil {
						g.p("%s = %s(%q)", fn, p.f.goType, *s.Default)
					}
					g.p("if v, ok := q[%q]; ok { %s = %s(v) }", p.name, fn, p.f.goType)
				default:
					g.p("if v, ok := q[%q]; ok {", p.name)
					g.p("if v == \"\" { errs = append(errs, FieldError{Field: %q, Message: \"must not be empty\"}) }", p.name)
					g.p("%s = v", fn)
					g.p("}")
				}
				var checks bytes.Buffer
				g.check(&checks, fn, p.name, p.f, p.f.kind == "int")
				g.buf.Write(checks.Bytes())
			}
			if len(o.queryParams) > 0 {
				g.p("if len(errs) > 0 { h.fail(w, r, op, invalid(errs)); return }")
			}
			if o.idempotent {
				g.p("in.IdempotencyKey = r.Header.Get(\"Idempotency-Key\")")
			}
			if o.body != "" {
				for _, fn := range g.trueByDefault[o.body] {
					g.p("in.Body.%s = true", fn)
				}
				g.p("if err := decodeBody(r, h.hooks.MaxBodyBytes, %t, required%s, nested%s, &in.Body); err != nil { h.fail(w, r, op, err); return }", o.bodyRequired, o.body, o.body)
				if o.reasonRequired {
					g.p("if err := requireReason(in.Body.Reason); err != nil { h.fail(w, r, op, err); return }")
				}
				g.p("if errs := in.Body.Validate(); len(errs) > 0 { h.fail(w, r, op, invalid(errs)); return }")
			}
			g.p("out, err := s.%s(r.Context(), in)", goName(o.id))
			g.p("if err != nil { h.fail(w, r, op, err); return }")
			switch o.output {
			case "Redirect":
				g.p("writeRedirect(w, out)")
			case "NoContent":
				g.p("_ = out")
				g.p("writeNoContent(w)")
			case "Stream":
				g.p("h.writeStream(w, r, op, out)")
			default:
				g.p("writeJSON(w, %d, out)", o.status)
			}
			g.p("},")
		}
		g.p("}}")
		g.p("}\n")
	}
	g.p("// allRoutes returns the routes of every owner over one server: NewHandler's.")
	g.p("func allRoutes(s Server) []Routes {")
	g.p("return []Routes{")
	for _, owner := range owners {
		g.p("%sRoutes(s),", ownerName(owner))
	}
	g.p("}")
	g.p("}\n")

	// Client.
	for _, o := range ops {
		out := o.output
		if out == "Stream" {
			out = "StreamBody"
		}
		g.p("// %s calls %s %s. %s", goName(o.id), o.method, o.path, o.doc)
		g.p("func (c *Client) %s(ctx context.Context, in %s) (*%s, error) {", goName(o.id), o.input, out)
		expr := strconv.Quote(o.path)
		for _, p := range o.pathParams {
			expr = strings.Replace(expr, "{"+p.name+"}", `" + url.PathEscape(in.`+goName(p.name)+`) + "`, 1)
		}
		g.p("q := url.Values{}")
		for _, p := range o.queryParams {
			fn := "in." + goName(p.name)
			switch p.f.kind {
			case "enums":
				g.p("for _, v := range %s { q.Add(%q, string(v)) }", fn, p.name)
			case "int":
				g.p("if %s != 0 { q.Set(%q, strconv.Itoa(%s)) }", fn, p.name, fn)
			default:
				g.p("if %s != \"\" { q.Set(%q, string(%s)) }", fn, p.name, fn)
			}
		}
		bodyArg := "nil"
		if o.body != "" {
			bodyArg = "&in.Body"
		}
		hdr := "nil"
		if o.idempotent {
			g.p("var hdr map[string]string")
			g.p("if in.IdempotencyKey != \"\" { hdr = map[string]string{\"Idempotency-Key\": in.IdempotencyKey} }")
			hdr = "hdr"
		}
		if o.output == "Stream" {
			accept := `"application/x-ndjson"`
			if o.csv {
				g.p("accept := %s", accept)
				g.p("if in.Format == %s { accept = \"text/csv\" }", enumConst("ExportFormat", "csv"))
				accept = "accept"
			}
			if o.body != "" {
				g.p("return c.doPostStream(ctx, %s, q, %s, %s)", expr, accept, bodyArg)
			} else {
				g.p("return c.doStream(ctx, %s, q, %s)", expr, accept)
			}
			g.p("}\n")
			continue
		}
		if o.output == "Redirect" {
			g.p("loc, err := c.doRedirect(ctx, %q, %s, q)", o.method, expr)
			g.p("if err != nil { return nil, err }")
			g.p("return &Redirect{Location: loc}, nil")
			g.p("}\n")
			continue
		}
		g.p("var out %s", o.output)
		g.p("if err := c.do(ctx, %q, %s, q, %s, %d, &out, %s); err != nil { return nil, err }", o.method, expr, bodyArg, o.status, hdr)
		g.p("return &out, nil")
		g.p("}\n")
	}
	return nil
}

// tagOwners reads the owner of every tag (x-pandokos-owner): the label that says which part of the
// product serves the operations of the tag. A tag without it, or with an owner that is not in kebab
// case, is refused; the owner "kernel" is the kernel's.
func (g *generator) tagOwners() (map[string]string, error) {
	out := map[string]string{}
	for _, t := range g.doc.Tags {
		name := t["name"]
		owner, ok := t["x-pandokos-owner"]
		switch {
		case name == "":
			return nil, errors.New("a tag has no name")
		case !ok || owner == "":
			return nil, fmt.Errorf("tag %q has no x-pandokos-owner", name)
		case !regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`).MatchString(owner):
			return nil, fmt.Errorf("tag %q: x-pandokos-owner %q is not kernel or a name in kebab case", name, owner)
		}
		out[name] = owner
	}
	return out, nil
}

// ownerName is the Go name of an owner: llm-gateway is LlmGateway.
func ownerName(owner string) string { return goName(owner) }

// ownerServer is the name of the interface of the operations of an owner.
func ownerServer(owner string) string { return ownerName(owner) + "Server" }

// sortedOwners returns the owners in the set: the kernel first, then the others by name.
func sortedOwners(set map[string]bool) []string {
	var out []string
	if set["kernel"] {
		out = append(out, "kernel")
	}
	for _, o := range sortedKeys(set) {
		if o != "kernel" {
			out = append(out, o)
		}
	}
	return out
}

// streamsCSV reports whether the streamed answer of op also has text/csv.
func (g *generator) streamsCSV(op *operation) bool {
	for _, r := range op.Responses {
		if t, ok := g.doc.Components.Responses[strings.TrimPrefix(r.Ref, "#/components/responses/")]; ok {
			if _, ok := t.Content["text/csv"]; ok {
				return true
			}
		}
	}
	return false
}

// noRaw fails when a raw JSON object can be reached from s: raw members are for responses only.
func (g *generator) noRaw(s *schema, seen map[string]bool) error {
	if s == nil {
		return nil
	}
	t, name, err := g.resolve(s)
	if err != nil {
		return err
	}
	if name != "" {
		if seen[name] {
			return nil
		}
		seen[name] = true
	}
	if t.RawJSON {
		return fmt.Errorf("a raw JSON object (%s) is allowed in responses only", name)
	}
	if err := g.noRaw(t.Items, seen); err != nil {
		return err
	}
	for _, pn := range t.Properties.Names {
		if err := g.noRaw(t.Properties.By[pn], seen); err != nil {
			return err
		}
	}
	return nil
}

// checkValuesMarks refuses x-pandokos-values anywhere but on a component object that is a request body: there
// it would say something the generated code does not do.
func (g *generator) checkValuesMarks() error {
	bodies := map[string]bool{}
	for _, item := range g.doc.Paths {
		for _, op := range []*operation{item.Get, item.Post, item.Patch, item.Put, item.Delete} {
			if op == nil || op.RequestBody == nil {
				continue
			}
			if m, ok := op.RequestBody.Content["application/json"]; ok && m.Schema != nil {
				if n, err := refName(m.Schema.Ref, "schemas"); err == nil {
					bodies[n] = true
				}
			}
		}
	}
	var marked func(s *schema) bool // s or an inline schema below it has the mark
	marked = func(s *schema) bool {
		if s == nil {
			return false
		}
		if s.Values || marked(s.Items) || marked(s.AdditionalProperties.Values) {
			return true
		}
		for _, pn := range s.Properties.Names {
			if marked(s.Properties.By[pn]) {
				return true
			}
		}
		return false
	}
	for _, name := range sortedKeys(g.doc.Components.Schemas) {
		s := g.doc.Components.Schemas[name]
		below := *s
		below.Values = s.Values && !bodies[name]
		if marked(&below) {
			return fmt.Errorf("schema %s: x-pandokos-values is for the schema of a request body", name)
		}
	}
	return nil
}

// findRequestSchemas records the component objects reachable from a request body.
func (g *generator) findRequestSchemas() {
	g.request = map[string]bool{}
	var walk func(s *schema)
	walk = func(s *schema) {
		if s == nil {
			return
		}
		t, name, err := g.resolve(s)
		if err != nil || (name != "" && g.request[name]) {
			return
		}
		if name != "" {
			g.request[name] = true
		}
		walk(t.Items)
		for _, pn := range t.Properties.Names {
			walk(t.Properties.By[pn])
		}
	}
	for _, item := range g.doc.Paths {
		for _, op := range []*operation{item.Get, item.Post, item.Patch, item.Put, item.Delete} {
			if op != nil && op.RequestBody != nil {
				walk(op.RequestBody.Content["application/json"].Schema)
			}
		}
	}
}
