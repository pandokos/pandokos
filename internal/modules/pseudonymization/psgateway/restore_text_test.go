package psgateway_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/wire"
)

// feed restores a text given in these pieces and gives what was written after each.
func feed(t *testing.T, x *psgateway.Text, pieces ...string) (after []string, all string) {
	t.Helper()
	for _, p := range pieces {
		out, err := x.Feed(p)
		if err != nil {
			t.Fatalf("Feed: %v", err)
		}
		all += out
		after = append(after, all)
	}
	all += x.End()
	return after, all
}

func every(s string) (out []string) {
	for _, r := range s {
		out = append(out, string(r))
	}
	return out
}

// TestProseInPieces is T-2017: the texts of the recorded streams, with tokens of the call in place of the
// recorded ones, cut at every character.
func TestProseInPieces(t *testing.T) {
	s, tokens := issued(t, gatewayOf(t, with(nil), nil), "Zanzibar", "Quokka")
	values := map[string]string{tokens[0][1 : len(tokens[0])-1]: "Zanzibar", tokens[1][1 : len(tokens[1])-1]: "Quokka"}
	recs, err := wire.Recordings()
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{"a " + tokens[0] + " b " + tokens[1] + tokens[0] + " 3 < 4 <NAME <", `esc \u003c` + tokens[0][1:len(tokens[0])-1] + `\u003e end`}
	for _, r := range recs {
		read, err := wire.ReadStream(r.Protocol, r.Body)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, b := range read.Blocks {
			if b.Kind == "text" && b.Text() != "" && !wire.IsDocument(b.Text()) {
				text := b.Text()
				for token := range r.Values {
					text = strings.ReplaceAll(text, "<"+token+">", tokens[n%2])
					n++
				}
				texts = append(texts, text)
			}
		}
	}
	for i, text := range texts {
		want := wire.Prose(strings.ReplaceAll(strings.ReplaceAll(text, `\u003c`, "<"), `\u003e`, ">"), values)
		_, whole := feed(t, s.NewText(false), text)
		if whole != want {
			t.Fatalf("text %d whole: %d bytes, %d wanted", i, len(whole), len(want))
		}
		after, one := feed(t, s.NewText(false), every(text)...)
		if one != want {
			t.Fatalf("text %d one character at a time: %d bytes, %d wanted", i, len(one), len(want))
		}
		sent := ""
		for j, p := range every(text) {
			sent += p
			held := len(wire.Prose(sent, values)) - len(after[j])
			if strings.Contains(text, `\u`) {
				continue
			}
			if held > 120 {
				t.Fatalf("text %d: %d bytes held", i, held)
			}
		}
		runes := []rune(text)
		for k := 1; k < len(runes); k++ {
			if _, got := feed(t, s.NewText(false), string(runes[:k]), string(runes[k:])); got != want {
				t.Fatalf("text %d cut at character %d: %d bytes, %d wanted", i, k, len(got), len(want))
			}
		}
	}
}

// TestDocumentThatStopsBeingOne is T-2018.
func TestDocumentThatStopsBeingOne(t *testing.T) {
	s, tokens := issued(t, gatewayOf(t, with(nil), nil), "Zanzibar")
	x := s.NewText(false)
	out, _ := x.Feed(`{"a":"` + tokens[0] + `"`)
	if out != "" {
		t.Fatalf("%d bytes of a document written before its end", len(out))
	}
	out, _ = x.Feed(` oops `)
	if !strings.HasPrefix(out, `{"a":"Zanzibar" oops`) {
		t.Errorf("what was held is not written at once: %d bytes", len(out))
	}
	more, _ := x.Feed("then " + tokens[0] + " ")
	if !strings.HasSuffix(more, "then Zanzibar ") {
		t.Error("it does not continue as prose")
	}
}

// TestDocument is T-2019: values with a quote, a backslash and a new line.
func TestDocument(t *testing.T) {
	w := recognizing(t, map[string]string{"Via Roma\n5": "address"})
	g := gatewayOf(t, with(func(p *policy.Policy) { p.Kinds = []scope.Kind{scope.KindAddress} }),
		func(o *psgateway.Options) { o.Recognizer = w.client(t) })
	s, tokens := issued(t, g, `O"Brien \ Co`, "Via Roma\n5")
	document := `{"who":"` + tokens[0] + `","where":["` + tokens[1] + `"]}`
	_, out := feed(t, s.NewText(false), every(document)...)
	var got struct {
		Who   string
		Where []string
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("the document is not JSON any more (%d bytes)", len(out))
	}
	if got.Who != `O"Brien \ Co` || len(got.Where) != 1 || got.Where[0] != "Via Roma 5" { // as a scope restores it: runs of space are one
		t.Error("the document does not decode to the values")
	}
}

// TestBareToken is T-2020, as changed after the live measure: in prose too.
func TestBareToken(t *testing.T) {
	s, tokens := issued(t, gatewayOf(t, with(nil), nil), "Zanzibar")
	bare := strings.Trim(tokens[0], "<>")
	for _, c := range []struct {
		in, want string
	}{
		{`{"a":"` + bare + `"}`, `{"a":"Zanzibar"}`},
		{`{"a":"to ` + bare + `."}`, `{"a":"to Zanzibar."}`},
		{`{"a":"x` + bare + `","b":"` + bare + `x"}`, `{"a":"x` + bare + `","b":"` + bare + `x"}`},
		{`{"a":"CLIENT_99"}`, `{"a":"CLIENT_99"}`},
		{"call " + bare + " now", "call Zanzibar now"},
		{`{"a": 1} is not the start: ` + bare, `{"a": 1} is not the start: Zanzibar`},
	} {
		if _, got := feed(t, s.NewText(false), every(c.in)...); got != c.want {
			t.Errorf("%q gives %d bytes, %d wanted", c.in, len(got), len(c.want))
		}
	}
}

// A word that the request itself holds without brackets is the caller's: it is left where the answer says it.
func TestBareTokenOfTheCaller(t *testing.T) {
	g := gatewayOf(t, with(nil), nil)
	s := begin(t, g, call("", "Zanzibar", "fill in the field CLIENT_1 of the form"))
	if s.Texts()[0] != "<CLIENT_1>" {
		t.Fatalf("the token is %d bytes long", len(s.Texts()[0]))
	}
	if _, got := feed(t, s.NewText(false), "CLIENT_1 is for <CLIENT_1>"); got != "CLIENT_1 is for Zanzibar" {
		t.Errorf("%d bytes", len(got))
	}
	if _, got := feed(t, s.NewText(false), `{"a":"CLIENT_1"}`); got != `{"a":"CLIENT_1"}` {
		t.Errorf("in a document: %d bytes", len(got))
	}
}

// TestLeftTokens is T-2021: what names nobody, what is unknown, what has one unknown word.
func TestLeftTokens(t *testing.T) {
	s, tokens := issued(t, gatewayOf(t, with(nil), nil), "Zanzibar")
	left := "<PERSON_7> <NAME_9> <PERSON_1:" + strings.Trim(tokens[0], "<>") + " SURNAME_8>"
	if _, got := feed(t, s.NewText(false), left); got != left {
		t.Errorf("a token that names nobody or is unknown was changed")
	}
	r := s.Report()
	if r.Incomplete != 1 || r.Unknown != 2 || r.Restored != 0 || len(r.NotRestored) != 3 {
		t.Errorf("incomplete %d, unknown %d, restored %d, listed %d", r.Incomplete, r.Unknown, r.Restored, len(r.NotRestored))
	}
	for i := range 30 {
		feed(t, s.NewText(false), "<NAME_"+strings.Repeat("1", 1+i%6)+">")
	}
	if n := len(s.Report().NotRestored); n > 16 {
		t.Errorf("%d tokens listed, at most 16", n)
	}
}

// TestOnceAndAsWritten is T-2022 and part of T-2040: a token the caller wrote is a value; it comes back as
// written and is not read again, and it is not counted as left.
func TestOnceAndAsWritten(t *testing.T) {
	for _, scopeName := range []string{"", "s1"} {
		g := gatewayOf(t, with(nil), nil)
		if scopeName != "" {
			begin(t, g, call(scopeName, "Zanzibar")) // the scope holds the first token
		}
		first := begin(t, g, call(scopeName, "Zanzibar")).Texts()[0]
		c := call(scopeName, "I wrote "+first+" here", "and Zanzibar")
		s := begin(t, g, c)
		sent := s.Texts()
		if strings.Contains(sent[0], first) && strings.Contains(sent[1], first) {
			t.Fatalf("scope %q: the token the caller wrote and that of the value are one", scopeName)
		}
		_, out := feed(t, s.NewText(false), sent[0])
		if out != c.Texts[0].Value {
			t.Errorf("scope %q: what the caller wrote does not come back as written (%d bytes)", scopeName, len(out))
		}
		if len(s.Report().NotRestored) != 0 {
			t.Errorf("scope %q: it is counted as left", scopeName)
		}
	}
}

// TestOnlyIssued is the other part of T-2040: a token of the scope that the request did not hold stays.
func TestOnlyIssued(t *testing.T) {
	g := gatewayOf(t, with(nil), nil)
	other := begin(t, g, call("s1", "Quokka")).Texts()[0]
	s := begin(t, g, call("s1", "Zanzibar"))
	if _, got := feed(t, s.NewText(false), other); got != other {
		t.Error("a token the request did not hold was restored")
	}
}
