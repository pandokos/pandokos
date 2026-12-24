package policy_test

// The policy, its validation, its expressions and its content (sprint.md §6.1, §6.8, §6.16): T-1980, T-1981,
// T-1983.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp/syntax"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// valid is a policy that breaks no rule.
func valid() policy.Policy {
	return policy.Policy{Name: "main", Kinds: []canon.Kind{canon.Email, canon.Name}}
}

// faults are those of the normalized policy, as "field: message".
func faults(p policy.Policy) []string {
	var out []string
	for _, f := range policy.Validate(policy.Normalize(p)) {
		out = append(out, f.Field+": "+f.Message)
	}
	return out
}

func list(n int, f func(int) string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = f(i)
	}
	return out
}

// label is the i-th label of 2 to 16 capital letters that no one reserves.
func label(i int) string {
	return "ZQ" + string(rune('A'+i/26)) + string(rune('A'+i%26))
}

// T-1980: validation as a table: every member and every limit, with its field and fixed sentence.
func TestValidation(t *testing.T) {
	term := func(i int) string { return fmt.Sprintf("term %d", i) }
	pattern := func(i int) policy.Pattern { return policy.Pattern{Label: label(i), Expression: "[0-9]{3}"} }
	patterns := func(n int) []policy.Pattern {
		out := make([]policy.Pattern, n)
		for i := range out {
			out[i] = pattern(i)
		}
		return out
	}
	lists := func(n int) []policy.Terms {
		out := make([]policy.Terms, n)
		for i := range out {
			out[i] = policy.Terms{Label: label(i), Values: []string{term(i)}}
		}
		return out
	}
	models := func(n int) []string { return list(n, func(i int) string { return fmt.Sprintf("local/m%d", i) }) }
	for _, c := range []struct {
		name string
		with func(*policy.Policy)
		want []string
	}{
		{"valid", func(*policy.Policy) {}, nil},
		{"nothing looked for", func(p *policy.Policy) { p.Kinds = []canon.Kind{} }, nil},
		{"name", func(p *policy.Policy) { p.Name = "Main" }, []string{"name: must be 1 to 63 lower-case letters, digits and hyphens, with no hyphen at either end"}},
		{"name too long", func(p *policy.Policy) { p.Name = strings.Repeat("a", 64) }, []string{"name: must be 1 to 63 lower-case letters, digits and hyphens, with no hyphen at either end"}},
		{"description", func(p *policy.Policy) { p.Description = strings.Repeat("\u00e8", 500) }, nil},
		{"description too long", func(p *policy.Policy) { p.Description = strings.Repeat("a", 501) }, []string{"description: is longer than 500 characters"}},
		{"description with a control character", func(p *policy.Policy) { p.Description = "two\nlines" }, []string{"description: holds a control character"}},
		{"name with a control character", func(p *policy.Policy) { p.Name = "main\x00" }, []string{"name: holds a control character"}},
		{"a kind that is none", func(p *policy.Policy) { p.Kinds = []canon.Kind{canon.Other} }, []string{"kinds: is not one of email, phone, tax_code, iban, card, vat, name, address"}},
		{"address without name", func(p *policy.Policy) { p.Kinds = []canon.Kind{canon.Address} }, []string{"kinds: address needs name"}},
		{"ordinary words", func(p *policy.Policy) { p.OrdinaryWords = "never" }, []string{"ordinary_words: is not one of second_sign, always"}},
		{"labels", func(p *policy.Policy) { p.Labels = "fr" }, []string{"labels: is not one of en, it"}},
		{"unreadable", func(p *policy.Policy) { p.Unreadable = "analyse" }, []string{"unreadable: is not one of refuse, allow"}},

		{"50 models", func(p *policy.Policy) { p.ExemptModels = models(50) }, nil},
		{"51 models", func(p *policy.Policy) { p.ExemptModels = models(51) }, []string{"exempt_models: has more than 50 items"}},
		{"a model with slashes", func(p *policy.Policy) { p.ExemptModels = []string{"local/org/model:7b@q4+x"} }, nil},
		{"a model without provider", func(p *policy.Policy) { p.ExemptModels = []string{"local/m", "model"} }, []string{"exempt_models[1]: must be provider/name"}},
		{"a provider in capitals", func(p *policy.Policy) { p.ExemptModels = []string{"Local/m"} }, []string{"exempt_models[0]: must be provider/name"}},

		{"20 patterns", func(p *policy.Policy) { p.Content.Patterns = patterns(20) }, nil},
		{"21 patterns", func(p *policy.Policy) { p.Content.Patterns = patterns(21) }, []string{"patterns: has more than 20 items"}},
		{"label of one letter", func(p *policy.Policy) { p.Content.Patterns = []policy.Pattern{{Label: "A", Expression: "[0-9]{3}"}} }, []string{"patterns[0].label: must be 2 to 16 capital letters"}},
		{"label of 17 letters", func(p *policy.Policy) {
			p.Content.Patterns = []policy.Pattern{{Label: strings.Repeat("A", 17), Expression: "[0-9]{3}"}}
		}, []string{"patterns[0].label: must be 2 to 16 capital letters"}},
		{"a reserved label", func(p *policy.Policy) {
			p.Content.Patterns = []policy.Pattern{{Label: "COGNOME", Expression: "[0-9]{3}"}}
		}, []string{"patterns[0].label: is a reserved label"}},
		{"a pattern twice", func(p *policy.Policy) { p.Content.Patterns = []policy.Pattern{pattern(0), pattern(0)} }, []string{"patterns[1]: is repeated"}},
		{"two patterns of one label", func(p *policy.Policy) {
			p.Content.Patterns = []policy.Pattern{pattern(0), {Label: label(0), Expression: "[0-9]{4}"}}
		}, nil},

		{"20 lists", func(p *policy.Policy) { p.Content.Terms = lists(20) }, nil},
		{"21 lists", func(p *policy.Policy) { p.Content.Terms = lists(21) }, []string{"terms: has more than 20 items"}},
		{"2000 values", func(p *policy.Policy) {
			p.Content.Terms = []policy.Terms{{Label: "PROJECT", Values: list(2000, term)}}
		}, nil},
		{"2001 values in two lists", func(p *policy.Policy) {
			p.Content.Terms = []policy.Terms{{Label: "PROJECT", Values: list(2000, term)}, {Label: "PRODUCT", Values: []string{"one more"}}}
		}, []string{"terms: has more than 2000 items"}},
		{"a term of 2 and of 128 bytes", func(p *policy.Policy) {
			p.Content.Terms = []policy.Terms{{Label: "PROJECT", Values: []string{"ab", strings.Repeat("a", 128)}}}
		}, nil},
		{"terms too short, too long and without a letter", func(p *policy.Policy) {
			p.Content.Terms = []policy.Terms{{Label: "PROJECT", Values: []string{"fine", " a ", strings.Repeat("b", 129), "--"}}}
		}, []string{"terms[0].values[1]: is shorter than 2 bytes", "terms[0].values[2]: is longer than 128 bytes", "terms[0].values[3]: must hold a letter or a digit"}},
		{"a label of terms", func(p *policy.Policy) { p.Content.Terms = []policy.Terms{{Label: "NAME", Values: []string{"ab"}}} }, []string{"terms[0].label: is a reserved label"}},

		{"200 allow values", func(p *policy.Policy) { p.Content.Allow = list(200, term) }, nil},
		{"201 allow values", func(p *policy.Policy) { p.Content.Allow = list(201, term) }, []string{"allow: has more than 200 items"}},
		{"allow of 256 bytes", func(p *policy.Policy) { p.Content.Allow = []string{strings.Repeat("a", 256), "--"} }, nil},
		{"allow too short and too long", func(p *policy.Policy) { p.Content.Allow = []string{"a", strings.Repeat("a", 257)} },
			[]string{"allow[0]: is shorter than 2 bytes", "allow[1]: is longer than 256 bytes"}},
	} {
		p := valid()
		c.with(&p)
		if got := faults(p); !slices.Equal(got, c.want) {
			t.Errorf("%s: faults %q, want %q", c.name, got, c.want)
		}
	}
}

// T-1980: the policy as it is stored.
func TestNormalize(t *testing.T) {
	got := policy.Normalize(policy.Policy{Name: "main", ExemptModels: []string{"local/b", "local/a", "local/b"}, Content: policy.Content{
		Patterns: []policy.Pattern{{Label: "CASE", Expression: " x{3} "}},
		Terms: []policy.Terms{{Label: "PROJECT", Values: []string{" aurora ", "boreale"}}, {Label: "PRODUCT", Values: []string{"delta"}},
			{Label: "PROJECT", Values: []string{"aurora", "comete"}}},
		Allow: []string{" delta ", "delta", "eta"},
	}})
	if !slices.Equal(got.Kinds, policy.AllKinds) {
		t.Errorf("kinds left out are %v, want all eight", got.Kinds)
	}
	if got.OrdinaryWords != "second_sign" || got.Labels != token.English || got.Unreadable != "refuse" {
		t.Errorf("defaults: %q %q %q", got.OrdinaryWords, got.Labels, got.Unreadable)
	}
	if !slices.Equal(got.ExemptModels, []string{"local/b", "local/a"}) {
		t.Errorf("models %v", got.ExemptModels)
	}
	want := []policy.Terms{{Label: "PROJECT", Values: []string{"aurora", "boreale", "comete"}}, {Label: "PRODUCT", Values: []string{"delta"}}}
	if !reflect.DeepEqual(got.Content.Terms, want) {
		t.Errorf("lists %v", got.Content.Terms)
	}
	if !slices.Equal(got.Content.Allow, []string{"delta", "eta"}) {
		t.Errorf("allow %v", got.Content.Allow)
	}
	if got.Content.Patterns[0].Expression != " x{3} " {
		t.Errorf("an expression was trimmed: %q", got.Content.Patterns[0].Expression)
	}
	kinds := policy.Normalize(policy.Policy{Kinds: []canon.Kind{canon.Address, canon.Email, canon.Name, canon.Email}}).Kinds
	if !slices.Equal(kinds, []canon.Kind{canon.Email, canon.Name, canon.Address}) {
		t.Errorf("kinds %v", kinds)
	}
	if none := policy.Normalize(policy.Policy{Kinds: []canon.Kind{}}); len(none.Kinds) != 0 {
		t.Errorf("an empty list of kinds became %v", none.Kinds)
	}
	want8 := []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.IBAN, canon.Card, canon.VAT, canon.Name, canon.Address}
	if !slices.Equal(policy.AllKinds, want8) {
		t.Errorf("AllKinds %v", policy.AllKinds)
	}
}

// T-1980: names need the recognizer; an exemption is the provider and the model of the call.
func TestWhatAPolicyAsks(t *testing.T) {
	p := valid()
	if !p.NeedsRecognizer() {
		t.Error("a policy with names needs no recognizer")
	}
	p.Kinds = []canon.Kind{canon.Email, canon.Phone}
	if p.NeedsRecognizer() {
		t.Error("a policy without names needs the recognizer")
	}
	p.ExemptModels = []string{"local/org/model"}
	for _, c := range []struct {
		provider, model string
		want            bool
	}{
		{"local", "org/model", true}, {"local", "model", false}, {"other", "org/model", false},
		{"local/org", "model", false}, {"", "local/org/model", false},
	} {
		if got := p.Exempts(c.provider, c.model); got != c.want {
			t.Errorf("Exempts(%q, %q) = %v", c.provider, c.model, got)
		}
	}
}

// T-1980: no fault and no error of Compile holds an expression, a term or an allow value.
func TestNoValueInAFault(t *testing.T) {
	canary := "zzcanary" + "value"
	p := valid()
	p.Content = policy.Content{
		Patterns: []policy.Pattern{{Label: "CASE", Expression: "(" + canary}, {Label: "CASE", Expression: canary + "+"},
			{Label: canary, Expression: canary + "{400}"}, {Label: "CASE", Expression: "(?P<" + canary + ">x"}},
		Terms: []policy.Terms{{Label: canary, Values: []string{canary + strings.Repeat("x", 200)}}},
		Allow: []string{canary + strings.Repeat("y", 300)},
	}
	found := policy.Validate(policy.Normalize(p))
	if len(found) < 5 {
		t.Fatalf("%d faults", len(found))
	}
	for _, f := range found {
		if strings.Contains(f.Field+f.Message, canary) {
			t.Errorf("a fault of %s holds a value", f.Field)
		}
	}
	for i, bad := range []string{"(" + canary, canary + "+", canary + "{200}"} {
		q := valid()
		q.Content.Patterns = []policy.Pattern{{Label: "CASE", Expression: "[0-9]{3}"}, {Label: "CASE", Expression: bad}}
		_, err := policy.Compile(&q)
		if err == nil {
			t.Errorf("case %d compiles", i)
			continue
		}
		if strings.Contains(err.Error(), canary) || !strings.Contains(err.Error(), "1") {
			t.Errorf("case %d: the error holds the expression, or not its index", i)
		}
	}
}

// expression is the faults of a policy with this one pattern.
func expression(e string) []string {
	p := valid()
	p.Content.Patterns = []policy.Pattern{{Label: "CASE", Expression: e}}
	return faults(p)
}

// instructions is the size of an expression as the standard library compiles it.
func instructions(t testing.TB, e string) int {
	t.Helper()
	tree, err := syntax.Parse(e, syntax.Perl)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := syntax.Compile(tree.Simplify())
	if err != nil {
		t.Fatal(err)
	}
	return len(prog.Inst)
}

const (
	long      = "is longer than 256 bytes"
	invalid   = "is not a valid expression"
	large     = "is too large when compiled"
	unbounded = "can match a text of any length: give every repetition an upper bound"
	over      = "can match more than 64 characters"
	short     = "can match fewer than 3 characters"
	group     = "the group value must be in every match, once"
)

// T-1981: each bound of an expression with its sentence.
func TestExpressionBounds(t *testing.T) {
	if policy.MaxExpressionBytes != 256 || policy.MaxInstructions != 200 || policy.MaxPolicyInstructions != 400 ||
		policy.MaxMatch != 64 || policy.MinMatch != 3 {
		t.Fatal("the bounds are not 256 bytes, 200 and 400 instructions, 64 and 3 characters")
	}
	for _, c := range []struct {
		expression, want string
	}{
		{"[0-9]{3}", ""},
		{`(?i)pratica n\. ?(?P<value>[0-9]{4,10})`, ""},
		{`(?P<value>[0-9]{4})[a-z]{0,3}`, ""},
		{`((?P<value>[0-9]{4}))x`, ""},
		{`\b[A-Z]{2}[0-9]{6}\b`, ""},
		{strings.Repeat("\u00e8", 64), ""},
		{`[0-9]{64}`, ""},
		{strings.Repeat("a", 257), long},
		{"(", invalid},
		{`(?=abc)def`, invalid},
		{`(abc)\1`, invalid},
		{"a{1001}", invalid},
		{`[0-9]+`, unbounded},
		{`abc[0-9]*`, unbounded},
		{`abc[0-9]{2,}`, unbounded},
		{`[0-9]{65}`, over},
		{`[0-9]{60}abcde`, over},
		{`abc|[0-9]{65}`, over},
		{`[0-9]{2}`, short},
		{`abc|de`, short},
		{`[0-9]{0,8}`, short},
		{`(abc)?`, short},
		{`^$|abc`, short},
		{`(?P<value>[0-9]{4})?abc`, group},
		{`abc|(?P<value>[0-9]{4})`, group},
		{`(?P<value>[0-9]{4}){2}`, group},
		{`(?P<value>[0-9]{4}){1,2}`, group},
		{`(?:x(?P<value>[0-9]{4}))?abc`, group},
		{`(?P<value>[0-9]{4})*abc`, unbounded},
		{`(?P<value>[0-9]{4})x(?P<value>[0-9]{4})`, group},
		{`(?:a(?P<value>[0-9]{3})b|c(?P<value>[0-9]{3})d)`, group},
		{`pratica (?P<value>[0-9]{2})`, short},
		{`pratica (?P<value>[0-9]{0,8})`, short},
		{`(a|\pL){32}(a|\pL){31}y`, ""},
		{`((a|\pL)){64}`, large},
	} {
		got := expression(c.expression)
		var want []string
		if c.want != "" {
			want = []string{"patterns[0].expression: " + c.want}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%.60q: faults %q, want %q", c.expression, got, want)
		}
	}
}

// The slow shapes of sprint.md §17, each a function of a size.
var slow = []func(int) string{
	func(n int) string { return fmt.Sprintf(`(a|\pL){%d}=`, n) },
	func(n int) string { return fmt.Sprintf(`(\pL|\pN){%d}=`, n) },
	func(n int) string { return fmt.Sprintf(`[\pL\pN]{1,%d}[^\pL\pN]=@`, n) },
	func(n int) string { return fmt.Sprintf(`((a|\pL)(a|\pL)?){%d}==`, n) },
	func(n int) string { return fmt.Sprintf(`(a?){%d}a{3}=`, n) },
}

// largest gives each shape at the largest size that validation accepts.
func largest(t testing.TB) []string {
	t.Helper()
	out := make([]string, len(slow))
	for i, shape := range slow {
		n := 1
		for n < 1000 && expression(shape(n+1)) == nil {
			n++
		}
		if expression(shape(n)) != nil {
			t.Fatalf("shape %d is refused at every size", i)
		}
		if got := expression(shape(n + 1)); len(got) != 1 {
			t.Errorf("shape %d at %d: faults %q", i, n+1, got)
		}
		out[i] = shape(n)
	}
	return out
}

// T-1981: on every run, the slow shapes at the largest size accepted are within 200 instructions each, and a policy
// that is accepted within 400 together.
func TestSlowShapesAreBounded(t *testing.T) {
	shapes := largest(t)
	for i, e := range shapes {
		if n := instructions(t, e); n > 200 {
			t.Errorf("shape %d: %d instructions", i, n)
		}
	}
	refused := 0
	for i, a := range shapes {
		for j, b := range shapes {
			for _, c := range shapes {
				p := valid()
				p.Content.Patterns = []policy.Pattern{{Label: "CASE", Expression: a}, {Label: "FILE", Expression: b}}
				if i == j {
					p.Content.Patterns = append(p.Content.Patterns, policy.Pattern{Label: "DOSSIER", Expression: c})
				}
				sum := 0
				for _, x := range p.Content.Patterns {
					sum += instructions(t, x.Expression)
				}
				got := faults(p)
				if sum > 400 {
					refused++
					if !slices.Equal(got, []string{"patterns: are too large together when compiled"}) {
						t.Errorf("%d instructions together: faults %q", sum, got)
					}
					if _, err := policy.Compile(&p); err == nil {
						t.Errorf("%d instructions together compile", sum)
					}
					continue
				}
				compiled, err := policy.Compile(&p)
				if got != nil || err != nil || compiled.Instructions != sum {
					t.Errorf("%d instructions together: faults %q, err %v", sum, got, err)
				}
			}
		}
	}
	if refused == 0 {
		t.Error("no policy passed 400 instructions: the limit was not reached")
	}
}

// T-1981: a compiled policy has what a call needs.
func TestCompile(t *testing.T) {
	p := policy.Normalize(policy.Policy{Name: "main", OrdinaryWords: "always", Labels: token.Italian,
		Kinds: []canon.Kind{canon.Email, canon.VAT, canon.Name},
		Content: policy.Content{
			Patterns: []policy.Pattern{{Label: "CASE", Expression: `(?i)n\. ?(x)?(?P<value>[0-9]{4})`}, {Label: "FILE", Expression: "[0-9]{3}"}},
			Terms:    []policy.Terms{{Label: "PROJECT", Values: []string{"Aurora", "Boreale"}}, {Label: "PRODUCT", Values: []string{"Delta"}}},
			Allow:    []string{"Studio Verdi"},
		}})
	c, err := policy.Compile(&p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Kinds, []canon.Kind{canon.Email, canon.VAT}) || !c.Names || c.Address || !c.OrdinaryAlways || c.Labels != token.Italian {
		t.Errorf("kinds %v, names %v, address %v, always %v, labels %q", c.Kinds, c.Names, c.Address, c.OrdinaryAlways, c.Labels)
	}
	if len(c.Patterns) != 2 || c.Patterns[0].Label != "CASE" || c.Patterns[0].Value != 2 || c.Patterns[1].Value != 0 ||
		c.Patterns[0].Re.String() != p.Content.Patterns[0].Expression {
		t.Errorf("expressions %v", c.Patterns)
	}
	if c.Instructions != instructions(t, p.Content.Patterns[0].Expression)+instructions(t, p.Content.Patterns[1].Expression) {
		t.Errorf("%d instructions", c.Instructions)
	}
	want := []policy.Term{{Label: "PROJECT", Written: "Aurora"}, {Label: "PROJECT", Written: "Boreale"}, {Label: "PRODUCT", Written: "Delta"}}
	if !slices.Equal(c.Terms, want) || !slices.Equal(c.Allow, []string{"Studio Verdi"}) {
		t.Errorf("terms %v, allow %v", c.Terms, c.Allow)
	}

	b := policy.Baseline()
	if len(b.Kinds) != 0 || !b.Names || !b.Address || b.OrdinaryAlways || b.Labels != token.English ||
		len(b.Patterns) != 0 || len(b.Terms) != 0 || len(b.Allow) != 0 || b.Instructions != 0 {
		t.Errorf("the baseline is %+v", b)
	}
}

// T-1983: a content written and read is the same, its order kept; another first byte, an unknown member, trailing
// bytes and a sealed value of an entry are no content.
func TestContent(t *testing.T) {
	c := policy.Content{
		Patterns: []policy.Pattern{{Label: "CASE", Expression: `<[0-9]{4}>&`}, {Label: "FILE", Expression: "abc"}},
		Terms:    []policy.Terms{{Label: "PROJECT", Values: []string{"zeta", "Aurora"}}, {Label: "PRODUCT", Values: []string{"Delta"}}},
		Allow:    []string{"Studio Verdi", "Aldo"},
	}
	b := c.Encode()
	const body = `{"patterns":[{"label":"CASE","expression":"<[0-9]{4}>&"},{"label":"FILE","expression":"abc"}],` +
		`"terms":[{"label":"PROJECT","values":["zeta","Aurora"]},{"label":"PRODUCT","values":["Delta"]}],"allow":["Studio Verdi","Aldo"]}`
	if len(b) == 0 || b[0] != 0x10 || string(b[1:]) != body {
		t.Fatalf("written %q", b)
	}
	got, err := policy.Decode(b)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Errorf("read %v, err %v", got, err)
	}
	empty := policy.Content{}.Encode()
	if string(empty[1:]) != `{"patterns":[],"terms":[],"allow":[]}` {
		t.Errorf("an empty content is written %q", empty)
	}
	if got, err := policy.Decode(empty); err != nil || len(got.Patterns)+len(got.Terms)+len(got.Allow) != 0 {
		t.Errorf("an empty content read %v, err %v", got, err)
	}

	// The plaintext of an entry of the vault starts with 1 or 2.
	entry, err := json.Marshal(map[string]string{"allow": "x"})
	if err != nil {
		t.Fatal(err)
	}
	for name, sealed := range map[string][]byte{
		"nothing":            nil,
		"an entry of kind 1": append([]byte{0x01}, b[1:]...),
		"an entry of kind 2": append([]byte{0x02}, b[1:]...),
		"no first byte":      b[1:],
		"no body":            {0x10},
		"an unknown member":  []byte("\x10" + `{"patterns":[],"terms":[],"allow":[],"more":1}`),
		"trailing bytes":     append(slices.Clone(b), ' '),
		"a second value":     append(slices.Clone(b), '{', '}'),
		"an object in allow": append([]byte{0x10}, entry...),
		"cut":                b[:len(b)-1],
	} {
		if _, err := policy.Decode(sealed); err == nil {
			t.Errorf("%s is read as a content", name)
		} else if strings.Contains(err.Error(), "Aurora") || strings.Contains(err.Error(), "more") {
			t.Errorf("%s: the error quotes the content: %v", name, err)
		}
	}
}
