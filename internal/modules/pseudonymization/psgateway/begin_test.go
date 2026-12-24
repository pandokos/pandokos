package psgateway_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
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

// TestStablePrefix is T-2038: ten turns, with and without a scope; a name found late changes the beginning once.
func TestStablePrefix(t *testing.T) {
	for _, scopeName := range []string{"", "s1"} {
		w := recognizing(t, map[string]string{"my colleague Nicola": "person"})
		g := gatewayOf(t, with(func(p *policy.Policy) { p.Kinds = []canon.Kind{canon.Email, canon.Name} }),
			func(o *psgateway.Options) { o.Recognizer = w.client(t) })
		var history, before []string
		changes := 0
		for turn := range 10 {
			text := "turn about Zanzibar and nicola" + strings.Repeat(".", turn) + " x" + string(rune('a'+turn)) + "@example.com"
			if turn == 4 {
				text = "my colleague Nicola"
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
	if _, out := feed(t, got.NewText(false, false), got.Texts()[0]); out != "Zanzibar" {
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
