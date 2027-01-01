package pseudonymization_test

// A number in a member that the gateway does not know is searched and never changed.

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

func TestGatewayNumbers(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, obj{"kinds": []string{"phone", "card"}, "scope_required": false})
	marked := g.bound(t, obj{"kinds": []string{"phone"}, "scope_required": false, "analyse": "marked"})
	phone, card := "395"+"1234567", "4111"+"111111111111"
	add := func(path, member string, v any) obj {
		b := bodyFor(path, "ciao", false)
		b[member] = v
		return b
	}
	turn := func(member string, v any) obj {
		return obj{"model": claudeModel, "max_tokens": 9, "messages": []obj{{"role": "user", "content": "ciao", member: v}}}
	}
	n := func(s string) json.Number { return json.Number(s) }
	// What a rule verified refuses where nothing is changed: a phone, a card, and a phone that a text holds.
	const held = "1766750499"
	g.ai.Canonical("phone", phone, "+"+phone)
	g.ai.Canonical("card", card, card)
	g.ai.Canonical("phone", held, "+"+held)

	// Each way to write a number, in a member that the gateway does not know: one that is a phone, one that is not.
	for _, c := range []struct{ phone, other string }{
		{phone, "1766750400"},
		{"-" + phone, "-1766750400"},
		{phone + ".0", phone + ".5"},
		{phone + ".00", "0.82312"},
		{"3.95" + "1234567e9", "1.7667504e9"},
		{"0.395" + "1234567E+10", "3.95" + "12345675e9"},
		{phone + "0e-1", phone + "e-1"},
	} {
		before := g.up.count()
		g.refusedCall(t, c.phone, g.call(t, a, chatPath, add(chatPath, "zz", obj{"in": []obj{{"x": n(c.phone)}}})), before,
			http.StatusUnprocessableEntity, "content_not_protectable")
		g.served(t, c.other, g.call(t, a, chatPath, add(chatPath, "zz", obj{"in": []obj{{"x": n(c.other)}}})))
		if !strings.Contains(g.up.last(t).body, `"x":`+c.other+`}`) {
			t.Errorf("%s was changed", c.other)
		}
	}

	for name, c := range map[string]struct {
		path string
		body obj
	}{
		"in an object of an unknown member": {chatPath, add(chatPath, "chat_template_kwargs", obj{"customer": obj{"phone": n(phone)}})},
		"a member that takes a text":        {chatPath, add(chatPath, "prompt_cache_key", n(phone))},
		"a card":                            {respPath, add(respPath, "zz", n(card))},
		"a member of a message":             {msgPath, turn("customer_phone", n(phone))},
		"a value that a text of the call holds": {msgPath, obj{"model": claudeModel, "max_tokens": 9,
			"messages": []obj{{"role": "user", "content": "chiama il numero " + held, "zz": n(held)}}}},
		"an attribute of a file": {respPath, obj{"model": chatModel, "input": []obj{{"type": "file_search_call", "id": "f1", "queries": []string{"q"},
			"results": []obj{{"file_id": "f", "filename": "a.txt", "text": "x", "attributes": obj{"phone": n(phone)}}}}}}},
	} {
		before := g.up.count()
		g.refusedCall(t, name, g.call(t, a, c.path, c.body), before, http.StatusUnprocessableEntity, "content_not_protectable")
	}

	// What is not a value of the policy goes on as it was written, and so does a parameter of the provider.
	body := `{"model":"` + chatModel + `","seed":` + phone + `,"zz":{"at":1766750400,"ratio":0.50},"messages":[{"role":"user","content":"tel ` + phone + `"}]}`
	g.served(t, "other numbers", g.call(t, a, chatPath, body))
	if sent := g.up.last(t).body; !strings.Contains(sent, `"seed":`+phone+`,"zz":{"at":1766750400,"ratio":0.50}`) ||
		strings.Contains(sent, "tel "+phone) {
		t.Error("a number was changed, or the text was not")
	}

	// Under marked parts what is not marked is the caller's.
	r := g.call(t, marked, chatPath, obj{"model": chatModel, "zz": n(phone), "messages": userTurn(marking("k7f3q9", "tel "+phone))},
		markerHeader, "k7f3q9")
	if r.status != http.StatusOK || strings.Contains(g.up.last(t).body, "tel "+phone) {
		t.Errorf("a number beside a marked part: %d %q", r.status, r.code())
	}
}

// No declared value is refused for its form: a phone written with other words is accepted. One of digits and signs
// comes back as it was declared, whatever way the caller writes it.
func TestGatewayDeclaredPhone(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, obj{"kinds": []string{"phone"}})
	const digits, written = "3951234567", "395 123 4567"
	declare := func(scope, phone string) *apitest.Response {
		return g.post(t, "/people/register", obj{"scope": scope, "people": []obj{{"id": "p1", "phones": []string{phone}}}})
	}
	if r := declare("contact-2", written+" (moglie, oncologia)"); r.Status != http.StatusOK {
		t.Errorf("a phone with other words: %d %s", r.Status, r.Body)
	}
	if r := declare("contact-1", written); r.Status != http.StatusOK {
		t.Fatalf("a phone: %d", r.Status)
	}
	r := g.call(t, a, chatPath, bodyFor(chatPath, "Ripeti: "+digits, false), scopeHeader, "contact-1")
	if g.leftInClear(t, digits); !strings.Contains(textOf(chatPath, r), written) {
		t.Errorf("the answer is %q", textOf(chatPath, r))
	}
	// Who writes the digits alone is not given the words that were declared with them.
	g.ai.Canonical("phone", digits, "+39"+digits)
	r = g.call(t, a, chatPath, bodyFor(chatPath, "Chiama: "+digits, false), scopeHeader, "contact-2")
	g.leftInClear(t, digits)
	if got := textOf(chatPath, r); !strings.Contains(got, digits) || strings.Contains(got, "moglie") || strings.Contains(got, "oncologia") {
		t.Errorf("the digits alone, where a phone was declared with other words: the answer is %q", got)
	}
}

// One phone at five places of a request: a text has it replaced, and a number that the gateway may not change refuses
// the call.
func TestGatewayPhoneAtEachPlace(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, obj{"kinds": []string{"phone"}, "scope_required": false})
	const phone = "3951234567"
	g.ai.Canonical("phone", phone, "+"+phone)
	for _, c := range []struct {
		name, path, body string
		status           int
	}{
		{"a string at an unknown member", chatPath, `{"model":"` + chatModel + `","messages":[{"role":"user","content":"ciao"}],"customer":{"phone":"` + phone + `"}}`, 200},
		{"a number at an unknown member", chatPath, `{"model":"` + chatModel + `","messages":[{"role":"user","content":"ciao"}],"customer":{"phone":` + phone + `}}`, 422},
		{"a number in metadata", chatPath, `{"model":"` + chatModel + `","messages":[{"role":"user","content":"ciao"}],"metadata":{"phone":` + phone + `}}`, 422},
		{"a number in the results of a file search", respPath, `{"model":"` + chatModel + `","store":false,"input":[{"type":"file_search_call","id":"f","status":"completed","queries":["x"],` +
			`"results":[{"attributes":{"phone":` + phone + `},"text":"ciao"}]},{"role":"user","content":"ciao"}]}`, 422},
		{"a number in the input of a tool", msgPath, `{"model":"` + claudeModel + `","max_tokens":5,"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"n","input":{"phone":` + phone + `}}]},` +
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"x"}]}]}`, 200},
	} {
		before := g.up.count()
		r := g.call(t, a, c.path, c.body)
		if r.status != c.status {
			t.Errorf("%s: %d %s, want %d", c.name, r.status, r.code(), c.status)
		}
		if c.status != 200 {
			if g.up.count() != before {
				t.Errorf("%s: a refused call reached the provider", c.name)
			}
			continue
		}
		if g.leftInClear(t, phone); !strings.Contains(g.up.last(t).body, "PHONE_1") {
			t.Errorf("%s: the provider received %s", c.name, g.up.last(t).body)
		}
	}
}
