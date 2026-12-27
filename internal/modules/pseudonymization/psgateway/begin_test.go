package psgateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

type change = func(*psgateway.Call)

// TestDecision is T-2027 and T-2032: the table of the design, row by row and in its order.
func TestDecision(t *testing.T) {
	required := func(p *policy.Policy) { p.ScopeRequired = true }
	marked := func(p *policy.Policy) { p.Analyse = "marked" }
	allow := func(p *policy.Policy) { p.Unreadable = "allow" }
	exempts := func(p *policy.Policy) { p.ExemptModels = []string{"openai/big"} }
	unreadable := func(c *psgateway.Call) { c.Unreadable = 1 }
	kept := func(c *psgateway.Call) { c.KeptAtProvider = true }
	reasoning := func(c *psgateway.Call) { c.Reasoning = true }
	big := func(c *psgateway.Call) { c.Model = "big" }
	for i, x := range []struct {
		name        string
		source      string
		policy      func(*policy.Policy)
		call        []change
		scope       string
		state, code string
	}{
		{name: "no policy", source: "none", call: []change{unreadable, kept, reasoning}, state: "none"},
		{name: "exempt account", source: "exempt", call: []change{unreadable, kept, reasoning}, state: "exempt_account"},
		{name: "exempt model", policy: exempts, call: []change{big, unreadable, kept, reasoning}, state: "exempt_model"},
		{name: "another provider", policy: exempts, call: []change{big, func(c *psgateway.Call) { c.Provider = "x" }}, state: "protected"},
		{name: "fallbacks are never of an exempt model", policy: exempts,
			call: []change{big, func(c *psgateway.Call) { c.Fallbacks = true }}, state: "protected"},
		{name: "operation with no row", call: []change{func(c *psgateway.Call) { c.Operation = "images.generations" }, kept},
			code: "content_not_protectable"},
		{name: "kept before unreadable and scope", policy: required, call: []change{kept, unreadable}, code: "content_not_protectable"},
		{name: "unreadable before scope", policy: required, call: []change{unreadable}, code: "content_not_protectable"},
		{name: "unreadable allowed", policy: allow, call: []change{unreadable}, state: "protected"},
		{name: "scope required", policy: required, code: "scope_required"},
		{name: "scope required and given", policy: required, scope: "s1", state: "protected"},
		{name: "embeddings without scope", call: []change{func(c *psgateway.Call) { c.Operation = "embeddings" }}, code: "scope_required"},
		{name: "embeddings with scope", scope: "s1", call: []change{func(c *psgateway.Call) { c.Operation = "embeddings" }}, state: "protected"},
		{name: "reasoning without scope", call: []change{reasoning}, code: "scope_required"},
		{name: "reasoning with scope", scope: "s1", call: []change{reasoning}, state: "protected"},
		{name: "scope before mark", policy: func(p *policy.Policy) { required(p); marked(p) }, code: "scope_required"},
		{name: "marked without header", policy: marked, code: "content_not_protectable"},
		{name: "searched holds a term", call: []change{func(c *psgateway.Call) { c.Searched = []string{"ask Zanzibar"} }},
			code: "content_not_protectable"},
		{name: "searched holds a checked pattern", call: []change{func(c *psgateway.Call) { c.Searched = []string{"a@example.com"} }},
			code: "content_not_protectable"},
		{name: "searched holds nothing known", call: []change{func(c *psgateway.Call) { c.Searched = []string{"nothing here"} }},
			state: "protected"},
		{name: "a metadata value of the same kind", call: []change{func(c *psgateway.Call) { c.Metadata = []string{"Quokka"} }},
			code: "content_not_protectable"},
		{name: "plain", state: "protected"},
		{name: "a bad scope name", scope: "no spaces", code: "invalid_request"},
	} {
		s := with(x.policy)
		switch x.source {
		case "none", "exempt":
			s.applied = psstore.Applied{Source: x.source}
		}
		c := call(x.scope, "Zanzibar")
		for _, f := range x.call {
			f(&c)
		}
		got, err := gatewayOf(t, s, nil).Begin(context.Background(), c)
		if x.code != "" {
			if code(t, err) != x.code {
				t.Errorf("%d %s: code %q, want %q", i, x.name, code(t, err), x.code)
			}
			if len(s.written) != 0 {
				t.Errorf("%d %s: a refused call wrote", i, x.name)
			}
			continue
		}
		if err != nil || got.State() != x.state {
			t.Errorf("%d %s: %v", i, x.name, err)
			continue
		}
		protected := len(got.Texts()) == 1 && !strings.Contains(got.Texts()[0], "Zanzibar")
		if protected != (x.state == "protected") || (x.state != "protected" && got.Texts() != nil) {
			t.Errorf("%d %s: the texts are not those of the state", i, x.name)
		}
	}
}

// TestStoreFails: a store that cannot be read is a refusal, never a call in clear.
func TestStoreFails(t *testing.T) {
	s := with(nil)
	s.err = errors.New("down")
	_, err := gatewayOf(t, s, nil).Begin(context.Background(), call("", "Zanzibar"))
	if code(t, err) != "protection_unavailable" {
		t.Errorf("code %q", code(t, err))
	}
}

const mark = "c0de7"

func part(s string) string {
	return "<<pandokos:" + mark + ":protect>>" + s + "<<pandokos:" + mark + ":end>>"
}

// TestMarkers is T-2026.
func TestMarkers(t *testing.T) {
	g := gatewayOf(t, with(func(p *policy.Policy) { p.Analyse = "marked" }), nil)
	marking := func(marker string, texts ...string) psgateway.Call {
		c := call("s1", texts...)
		c.Marker = marker
		return c
	}
	other := "<<pandokos:other:protect>>Quokka<<pandokos:other:end>>"
	c := marking(mark, "Zanzibar out "+part("Zanzibar in")+" tail", other)
	c.Unreadable, c.Reasoning = 2, true
	got := begin(t, g, c).Texts()
	if !strings.HasPrefix(got[0], "Zanzibar out <") || !strings.HasSuffix(got[0], "> in tail") || strings.Contains(got[0], "pandokos") {
		t.Error("only the marked part is protected and its markers are removed")
	}
	if got[1] != other {
		t.Error("another code is text")
	}
	for name, c := range map[string]psgateway.Call{
		"a protect without end": marking(mark, "<<pandokos:"+mark+":protect>>x"),
		"an end alone":          marking(mark, "x<<pandokos:"+mark+":end>>", part("y")),
		"no mark":               marking(mark, "Zanzibar"),
		"no header":             marking("", part("Zanzibar")),
	} {
		if _, err := g.Begin(context.Background(), c); code(t, err) != "content_not_protectable" {
			t.Errorf("%s: code %q", name, code(t, err))
		}
	}
}

// jsonString is s as a string of JSON, with < and > written as escapes, as the encoder of Go writes them.
func jsonString(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestMarkersWrittenWithEscapes: a text that is left as it is holds no marker of the call, however deep in
// strings of JSON it is written; one that does refuses the call. Another code, and what is no marker, is text.
func TestMarkersWrittenWithEscapes(t *testing.T) {
	g := gatewayOf(t, with(func(p *policy.Policy) { p.Analyse = "marked" }), nil)
	deep := func(levels int) string {
		s := part("Zanzibar")
		for range levels {
			s = `{"to":` + jsonString(t, s) + `}`
		}
		return s
	}
	written := func(s string) string { return strings.Trim(jsonString(t, s), `"`) }
	for name, c := range map[string]struct {
		text    string
		refused bool
	}{
		"in an object":                          {deep(1), true},
		"in an object in a string":              {deep(2), true},
		"in four objects":                       {deep(4), true},
		"in prose":                              {"see " + written(part("Zanzibar")), true},
		"after a backslash":                     {`C:\\` + written(part("Zanzibar")), true},
		"in capital digits":                     {strings.NewReplacer("003c", "003C", "003e", "003E").Replace(written(part("Zanzibar"))), true},
		"the letters of the word":               {`<<\u0070andokos:` + mark + `:protect>>Zanzibar<<\u0070andokos:` + mark + `:end>>`, true},
		"the one that opens":                    {written("<<pandokos:"+mark+":protect>>") + "Zanzibar", true},
		"the one that ends":                     {"Zanzibar" + written("<<pandokos:"+mark+":end>>"), true},
		"beside a part whose marker is written": {part("Quokka") + written(part("Zanzibar")), true},
		"another code":                          {written("<<pandokos:other:protect>>Zanzibar<<pandokos:other:end>>"), false},
		"other escapes":                         {`{"a":"\u003cb\u003e \\n pandokos:` + mark + `"}`, false},
	} {
		in := call("s1", part("Quokka"), c.text)
		in.Marker = mark
		s, err := g.Begin(context.Background(), in)
		if !c.refused {
			if err != nil || s.Texts()[1] != c.text {
				t.Errorf("%s: refused or changed (%v)", name, err)
			}
			continue
		}
		var r *psgateway.Refusal
		if !errors.As(err, &r) || r.Code != "content_not_protectable" || r.Reason != "marker" {
			t.Errorf("%s: %v", name, err)
		}
	}
	// What is written with the characters themselves is protected in a document too.
	in := call("s1", `{"to":"`+part("Zanzibar")+`"}`)
	in.Marker = mark
	if got := begin(t, g, in).Texts()[0]; strings.Contains(got, "Zanzibar") || !json.Valid([]byte(got)) {
		t.Error("a marked part of a document is not protected")
	}
}

// TestMarkersWhereNoneIsRead: a marker of the call in a part that is never changed refuses the call, written with its
// characters or with escapes. Without one, and with another code, such a part goes as it is.
func TestMarkersWhereNoneIsRead(t *testing.T) {
	g := gatewayOf(t, with(func(p *policy.Policy) { p.Analyse = "marked" }), nil)
	places := map[string]func(*psgateway.Call, string){
		"readable reasoning": func(c *psgateway.Call, s string) { c.Searched, c.Reasoning = []string{"x", s}, true },
		"a metadata header":  func(c *psgateway.Call, s string) { c.Metadata = []string{"x", s} },
		"the name of a participant": func(c *psgateway.Call, s string) {
			c.Identifiers = []psgateway.Identifier{{Member: "messages[].name", Value: s}}
		},
	}
	for name, put := range places {
		for text, refused := range map[string]bool{
			part("Zanzibar"):                            true,
			"<<pandokos:" + mark + ":end>>":             true,
			strings.Trim(jsonString(t, part("Z")), `"`): true,
			"Qorvel": false,
			"<<pandokos:other:protect>>Qorvel<<pandokos:other:end>>": false,
		} {
			in := call("s1", part("Quokka"))
			in.Marker = mark
			put(&in, text)
			_, err := g.Begin(context.Background(), in)
			var r *psgateway.Refusal
			if refused != (errors.As(err, &r) && r.Code == "content_not_protectable" && r.Reason == "marker") || !refused && err != nil {
				t.Errorf("%s, %q: %v", name, text, err)
			}
		}
	}
}

// BenchmarkMarkedParts is a call of 900,000 characters of which one part is marked: plain text, and a document
// written in strings of JSON three deep.
func BenchmarkMarkedParts(b *testing.B) {
	g := psgateway.New(psgateway.Options{Store: with(func(p *policy.Policy) { p.Analyse = "marked" }), Lists: names.Load()})
	nested := strings.Repeat(`{"line":"a \"word\" and\nanother"},`, 100)
	for range 2 {
		out, err := json.Marshal(nested)
		if err != nil {
			b.Fatal(err)
		}
		nested = string(out)
	}
	for name, text := range map[string]string{"plain": "Il signor Rossi abita in via Roma. ", "escaped": nested} {
		c := call("", part("Quokka"), strings.Repeat(text, 900_000/len(text)))
		c.Marker = mark
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(c.Texts[1].Value)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := g.Begin(context.Background(), c); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestStablePrefix is T-2038: ten turns, with and without a scope; a name found late changes the beginning once.
func TestStablePrefix(t *testing.T) {
	for _, scopeName := range []string{"", "s1"} {
		w := recognizing(t, map[string]string{"my colleague Qorvel": "person"})
		g := gatewayOf(t, with(func(p *policy.Policy) { p.Kinds = []canon.Kind{canon.Email, canon.Name} }),
			func(o *psgateway.Options) { o.Recognizer = w.client(t) })
		var history, before []string
		changes := 0
		for turn := range 10 {
			text := "turn about Zanzibar and qorvel" + strings.Repeat(".", turn) + " x" + string(rune('a'+turn)) + "@example.com"
			if turn == 4 {
				text = "my colleague Qorvel"
			}
			history = append(history, text)
			got := begin(t, g, call(scopeName, history...)).Texts()
			if len(before) > 0 && !slices.Equal(got[:len(before)], before) {
				changes++
			}
			before = got
		}
		if changes != 1 {
			t.Errorf("scope %q: the beginning changed %d times, want once", scopeName, changes)
		}
	}
}

// busyStore is a store whose scopes change at every try of a read without the lock.
type busyStore struct{ *memStore }

func (busyStore) Read(context.Context, tenant.ID, string) (*scope.State, psstore.Meta, error) {
	return nil, psstore.Meta{}, psstore.ErrBusy
}

// TestScopeThatKeepsChanging: a scope that others write at the same moment does not refuse the call, which is
// computed under the lock, on what the scope holds then.
func TestScopeThatKeepsChanging(t *testing.T) {
	s := with(nil)
	first := begin(t, gatewayOf(t, s, nil), call("contact-1", "mario@example.com")).Texts()[0]
	g := gatewayOf(t, s, func(o *psgateway.Options) { o.Store = busyStore{s} })
	for name, text := range map[string]string{"nothing new": "", "a new value": " anna@example.com"} {
		got := begin(t, g, call("contact-1", "mario@example.com"+text)).Texts()[0]
		tokens := tokenInText.FindAllString(got, -1)
		if strings.Contains(got, "@") || len(tokens) == 0 || tokens[0] != first {
			t.Errorf("%s: the call is not protected with the tokens of the scope", name)
		}
	}
	s.retired = map[string]string{"contact-0": "contact-1"}
	if got := begin(t, g, call("contact-0", "mario@example.com")).Texts()[0]; got != first {
		t.Error("a retired scope is not followed to its successor")
	}
}

// TestRetiredScope is T-2039, and the refusal of a reasoning block there.
func TestRetiredScope(t *testing.T) {
	s := with(nil)
	g := gatewayOf(t, s, nil)
	begin(t, g, call("new", "Quokka"))
	s.retired, s.written = map[string]string{"old": "new"}, nil
	got := begin(t, g, call("old", "Zanzibar"))
	if !slices.Equal(s.written, []string{"new"}) {
		t.Errorf("written: %d scopes, want the successor", len(s.written))
	}
	if _, out := feed(t, got.NewText(false), got.Texts()[0]); out != "Zanzibar" {
		t.Error("the answer is not restored")
	}
	c := call("old", "Zanzibar")
	c.Reasoning = true
	if _, err := g.Begin(context.Background(), c); code(t, err) != "content_not_protectable" {
		t.Errorf("a reasoning block of a retired scope: code %q", code(t, err))
	}
}

// TestNoScopeNoVault: without a scope nothing is read or written.
func TestNoScopeNoVault(t *testing.T) {
	s := with(nil)
	begin(t, gatewayOf(t, s, nil), call("", "Zanzibar"))
	if s.reads != 0 || len(s.written) != 0 {
		t.Errorf("%d reads, %d writes", s.reads, len(s.written))
	}
}
