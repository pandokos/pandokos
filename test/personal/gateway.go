package personal

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Gateway is what PlantGateway needs of the inference side of the installation, besides Installation.
type Gateway struct {
	// Address is the base address of the inference listener.
	Address string
	// OpenAI and Anthropic are models of the two providers, and Exempt a second one of openai that a policy exempts.
	OpenAI, Anthropic, Exempt string
	// Account makes a service account of the tenant with the inference role and gives its identifier and a key.
	Account func(name string) (id, key string)
	// Allow plants a value that may be in the outputs named and in no other.
	Allow func(v Value, in ...Output)
	// Received gives what the provider received so far, in order.
	Received func() []Received
}

// Received is one request that reached the provider.
type Received struct {
	Path   string
	Header http.Header
	Body   []byte
}

// Sent is what PlantGateway saw and what is left to check by the caller.
type Sent struct {
	// Provider are the requests that the provider received from protected accounts.
	Provider [][]byte
	// Token is a token that stands for a value in one of them.
	Token string
	// Tool is a value that reached the provider inside the definition of a tool, as its row says.
	Tool Value
	// Usage are the values of metadata headers that only the usage records may hold.
	Usage []Value
	// Refusals are the answers that refused a call.
	Refusals []Answer
	// Calls counts the calls, by the row.
	Calls map[string]int
	// Residual are the values of protected accounts that leave in clear by design, by the row of the residual.
	Residual map[string][]Value
	// Unmarked are the values that a caller of the mode of the marked parts left outside every marker, in a text: they
	// are at the provider and in the export of the text.
	Unmarked []Value
}

// residualOf is the row of the residual of the values that a place leaves in clear.
var residualOf = map[string]string{"Q-3": "C-1", "Q-4": "C-2", "Q-5": "C-3", "Q-6": "C-4", "Q-7": "C-5", "Q-8": "C-6",
	"Q-10": "C-7", "Q-15": "C-8"}

// The operations of the gateway.
const (
	chat      = "/openai/v1/chat/completions"
	responses = "/openai/v1/responses"
	embed     = "/openai/v1/embeddings"
	messages  = "/anthropic/v1/messages"
	count     = "/anthropic/v1/messages/count_tokens"
)

var operations = []string{chat, responses, embed, messages, count}

// The accounts that call.
const (
	inAll          = "all"    // a policy that looks at everything, and needs a scope
	inMarked       = "marked" // a policy that looks at the marked parts
	noScope        = "free"   // a policy that needs no scope
	exemptAccount  = "exempt"
	exemptForModel = "model" // a policy that exempts one model
)

// The outcomes of a row for one value.
type outcome int

const (
	asToken outcome = iota + 1
	asRefusal
	asClear    // at the provider, as the row says
	asUsage    // not at the provider: in the usage records alone
	asUnmarked // at the provider and in the export of the text: a text outside every marker
)

// atProvider says whether a value of the outcome reaches the provider in clear.
func (o outcome) atProvider() bool { return o == asClear || o == asUnmarked }

// kept are the outputs that hold a usage record.
var kept = []Output{OutUsage, OutColumns, OutStatements, OutTenantExport, OutEvents}

var aToken = regexp.MustCompile(`<[A-Z]+_[0-9]+>`)

const code = "Qm4x"

type gatewayRun struct {
	s      *scenario
	gw     Gateway
	t      Tenant
	sent   Sent
	keys   map[string]string
	scopes map[string]string
	serial int
	people map[string][]object // by account, the people to register in its scope
}

// planned is one call: the body and headers, and the values that it holds with their outcomes.
type planned struct {
	row, account, path string
	body               object
	header             map[string]string
	values             []Value
	outcomes           []outcome
	stream             bool
}

// PlantGateway sends a value that is known and one that only the recognizer finds through each place of a request
// (the rows of Places), for each operation where the place exists, and asserts the outcome of the row
// for each. Q-14 holds no value. The policies and bindings are made on the tenant.
func PlantGateway(tb testing.TB, in Installation, gw Gateway, t Tenant) Sent {
	tb.Helper()
	g := &gatewayRun{s: &scenario{tb: tb, in: in}, gw: gw, t: t, keys: map[string]string{}, scopes: map[string]string{},
		people: map[string][]object{}, sent: Sent{Calls: map[string]int{}, Residual: map[string][]Value{}}}
	policies := map[string]object{
		inAll:          {},
		inMarked:       {"analyse": "marked"},
		noScope:        {"scope_required": false},
		exemptForModel: {"exempt_models": []string{"openai/" + gw.Exempt}},
	}
	for _, p := range policies {
		p["kinds"] = []string{"person", "email"}
	}
	for _, name := range []string{inAll, inMarked, noScope, exemptAccount, exemptForModel} {
		id, key := gw.Account("gw-" + name)
		g.keys[name] = key
		binding := object{"exempt": true}
		if p, ok := policies[name]; ok {
			g.s.ok(t, http.MethodPut, "/policies/gw-"+name, p, nil, nil)
			binding = object{"policy": "gw-" + name}
		}
		g.s.ok(t, http.MethodPut, "/accounts/"+id, binding, nil, nil)
		g.scopes[name] = random("g-")
		g.s.scopes(g.scopes[name])
	}
	plan := g.plan()
	for account, people := range g.people {
		// One call declares at most 100 people.
		for part := range slices.Chunk(people, 100) {
			g.s.ok(t, http.MethodPost, "/people/register", object{"scope": g.scopes[account], "people": part}, nil, nil)
		}
	}
	for _, p := range plan {
		g.call(p)
	}
	// Every row with a value has calls.
	for _, place := range Places {
		if place.ID == "Q-14" {
			continue
		}
		n := g.sent.Calls[place.ID]
		if place.ID == "Q-11" || place.ID == "Q-12" {
			n = g.sent.Calls["Q-11 and Q-12"]
		}
		if n == 0 {
			tb.Errorf("no call for the row %s", place.ID)
		}
	}
	return g.sent
}

// The kinds of value of a case.
type shape int

const (
	aName shape = iota // a name with an accent and an apostrophe
	aKey               // of the form that a key may have
	anID               // ASCII, as a header holds: a known one is an address of e-mail, the other a name
)

// value makes a value of the shape and, when it is known, gives it to the scope of the account, or else to the
// recognizer.
func (g *gatewayRun) value(account string, s shape, known bool) Value {
	g.serial++
	set := For("gateway", strings.Repeat("v", g.serial))
	v := set.Value(Name)
	switch {
	case s == aName && !known:
		v = set.Value(Unknown)
	case s == aKey:
		v = Value{Kind: Labeled, Text: random("zq_")}
	case s == anID && known:
		v = set.Value(Email)
	case s == anID:
		v = Value{Kind: Unknown, Text: random("Xq") + " " + random("Vz")}
	}
	// Without a scope only a value that a rule verifies is known: a name there stays unknown to the product.
	if known && account == noScope {
		v = set.Value(Email)
	}
	switch {
	case !known:
		g.s.in.Recognizer.Person(v.Text)
	case account == noScope || (s == anID):
		// An address of e-mail: the recognizer finds it and its rule verifies it.
		g.s.in.Recognizer.Canonical("email", v.Text, v.Text)
	default:
		person := object{"id": random("p-")}
		g.s.in.Restrict(Value{Kind: PersonID, Text: person["id"].(string)})
		if s == aKey {
			person["others"] = []any{object{"label": "TICKET", "value": v.Text}}
		} else {
			person["names"] = []any{object{"text": v.Text}}
		}
		g.people[account] = append(g.people[account], person)
	}
	return v
}

// add gives the call a value with its outcome and tells the canary where the value may be.
func (p *planned) add(g *gatewayRun, s shape, known bool, o outcome) string {
	v := g.value(p.account, s, known)
	p.values, p.outcomes = append(p.values, v), append(p.outcomes, o)
	switch o {
	case asClear:
		g.gw.Allow(v, OutProvider)
		g.residual(p.row, v)
	case asUnmarked:
		g.gw.Allow(v, OutProvider, OutTextExport)
		g.sent.Unmarked = append(g.sent.Unmarked, v)
	case asUsage:
		g.gw.Allow(v, kept...)
		g.sent.Usage = append(g.sent.Usage, v)
		g.residual(p.row, v)
	default:
		g.s.in.Plant(v)
	}
	return v.Text
}

// residual counts a value in the row of the residual of its place; an exempt account has none.
func (g *gatewayRun) residual(row string, v Value) {
	if id := residualOf[row]; id != "" {
		g.sent.Residual[id] = append(g.sent.Residual[id], v)
	}
}

// unfound gives the call a value that nothing knows and the recognizer is not told, which leaves in clear.
func (p *planned) unfound(g *gatewayRun) string {
	v := Value{Kind: Unknown, Text: random("Xq") + " " + random("Vz")}
	p.values, p.outcomes = append(p.values, v), append(p.outcomes, asClear)
	g.gw.Allow(v, OutProvider)
	g.residual(p.row, v)
	return v.Text
}

// both is a sentence with a known value and one that only the recognizer finds.
func (p *planned) both(g *gatewayRun, known, unknown outcome) string {
	return "scrive " + p.add(g, aName, true, known) + " a " + p.add(g, aName, false, unknown) + " oggi"
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// request is a body of the operation around the items of its conversation, after a turn of the user.
func (g *gatewayRun) request(path, turn string, items ...any) object {
	model := g.gw.OpenAI
	switch path {
	case chat:
		return object{"model": model, "messages": append([]any{object{"role": "user", "content": turn}}, items...)}
	case responses:
		first := object{"type": "message", "role": "user", "content": []any{object{"type": "input_text", "text": turn}}}
		return object{"model": model, "input": append([]any{first}, items...)}
	case embed:
		return object{"model": model, "input": []any{turn}}
	}
	body := object{"model": g.gw.Anthropic, "messages": append([]any{object{"role": "user", "content": turn}}, items...)}
	if path == messages {
		body["max_tokens"] = 16
	}
	return body
}

// toolUse is a call of a tool with its input and, where the operation has one, its output.
func toolUse(path string, input object, output string) []any {
	switch path {
	case chat:
		out := []any{object{"role": "assistant", "tool_calls": []any{object{"id": "call_1", "type": "function",
			"function": object{"name": "lookup", "arguments": jsonText(input)}}}}}
		return append(out, object{"role": "tool", "tool_call_id": "call_1", "content": output})
	case responses:
		return []any{object{"type": "function_call", "call_id": "call_1", "name": "lookup", "arguments": jsonText(input)},
			object{"type": "function_call_output", "call_id": "call_1", "output": output}}
	}
	return []any{object{"role": "assistant", "content": []any{object{"type": "tool_use", "id": "toolu_1", "name": "lookup", "input": input}}},
		object{"role": "user", "content": []any{object{"type": "tool_result", "tool_use_id": "toolu_1", "content": output}}}}
}

// conversations are the operations that hold turns of others than the user.
var conversations = []string{chat, responses, messages, count}

// plan builds every call. The values are made while it is built, so that the known ones are registered at once.
func (g *gatewayRun) plan() []*planned {
	var out []*planned
	with := func(row, account, path string, build func(p *planned) object) {
		p := &planned{row: row, account: account, path: path}
		p.body = build(p)
		out = append(out, p)
	}
	for _, path := range operations {
		for _, account := range []string{inAll, noScope} {
			// Embeddings need a scope.
			if path == embed && account == noScope {
				continue
			}
			with("Q-1", account, path, func(p *planned) object {
				if path == embed {
					body := g.request(path, p.both(g, asToken, asToken))
					body["input"] = []any{p.both(g, asToken, asToken), p.both(g, asToken, asToken)}
					return body
				}
				body := g.request(path, p.both(g, asToken, asToken),
					toolUse(path, object{"query": p.both(g, asToken, asToken)}, p.both(g, asToken, asToken))...)
				switch path {
				case chat:
					body["messages"] = append(body["messages"].([]any), object{"role": "system", "content": p.both(g, asToken, asToken)},
						object{"role": "assistant", "content": []any{object{"type": "refusal", "refusal": p.both(g, asToken, asToken)}}})
					body["stop"] = p.both(g, asToken, asToken)
				case responses:
					body["instructions"] = p.both(g, asToken, asToken)
					body["input"] = append(body["input"].([]any), object{"type": "message", "role": "assistant",
						"content": []any{object{"type": "refusal", "refusal": p.both(g, asToken, asToken)}}})
				default:
					body["system"] = p.both(g, asToken, asToken)
				}
				return body
			})
		}
		if path != embed && path != count {
			with("Q-1", inAll, path, func(p *planned) object {
				p.stream = true
				body := g.request(path, p.both(g, asToken, asToken))
				body["stream"] = true
				return body
			})
		}
	}
	for _, account := range []string{inAll, inMarked, noScope} {
		out = append(out, g.identifiers(account)...)
		out = append(out, g.refusedPlaces(account)...)
	}
	out = append(out, g.unread()...)
	out = append(out, g.marked()...)
	out = append(out, g.structure()...)
	return append(out, g.exempt()...)
}

// markedText puts a text between the markers.
func markedText(text string) string {
	return "<<pandokos:" + code + ":protect>>" + text + "<<pandokos:" + code + ":end>>"
}

// turn is a first text of the user: in the mode of the marked parts, one that holds a marked part.
func turn(account string) string {
	if account == inMarked {
		return markedText("testo")
	}
	return "testo"
}

// identifiers is Q-2.
func (g *gatewayRun) identifiers(account string) []*planned {
	var out []*planned
	for _, path := range []string{chat, responses, embed, messages} {
		if path == embed && account == noScope {
			continue
		}
		p := &planned{row: "Q-2", account: account, path: path}
		p.body = g.request(path, turn(account))
		// In the mode of the marked parts a value is protected inside a marker alone, here as in any text.
		v := func() string {
			if account == inMarked {
				return markedText(p.both(g, asToken, asToken))
			}
			return p.both(g, asToken, asToken)
		}
		switch path {
		case chat, responses:
			p.body["user"], p.body["safety_identifier"], p.body["prompt_cache_key"] = v(), v(), v()
			p.body["metadata"] = object{"note": v()}
		case embed:
			p.body["user"] = v()
		default:
			p.body["metadata"] = object{"user_id": v()}
		}
		out = append(out, p)
	}
	return out
}

// refusedPlaces are Q-3, Q-4, Q-9 and Q-10.
func (g *gatewayRun) refusedPlaces(account string) []*planned {
	var out []*planned
	with := func(row, path string, build func(p *planned)) {
		p := &planned{row: row, account: account, path: path, header: map[string]string{}}
		p.body = g.request(path, turn(account))
		build(p)
		out = append(out, p)
	}
	last := func(p *planned, item any) {
		member := "messages"
		if p.path == responses {
			member = "input"
		}
		p.body[member] = append(p.body[member].([]any), item)
	}
	for _, known := range []bool{true, false} {
		for _, path := range []string{chat, responses, messages} {
			participant := func(p *planned, name string) {
				item := object{"role": "user", "name": name, "content": "testo"}
				if path == responses {
					item["type"] = "message"
				}
				last(p, item)
			}
			// A known value, or a person that the recognizer finds: a made-up one in ASCII.
			with("Q-3", path, func(p *planned) {
				shaped := aName
				if !known {
					shaped = anID
				}
				participant(p, p.add(g, shaped, known, asRefusal))
			})
			if !known {
				// A name that nobody declared and the recognizer does not find leaves in clear.
				with("Q-3", path, func(p *planned) { participant(p, p.unfound(g)) })
			}
		}
		for _, path := range []string{responses, messages, count} {
			// A reasoning block needs a scope.
			if account == noScope {
				continue
			}
			o := asRefusal
			// The mode of the marked parts does not look at reasoning.
			if !known || account == inMarked {
				o = asClear
			}
			with("Q-4", path, func(p *planned) {
				text := "penso a " + p.add(g, aName, known, o)
				if path == responses {
					last(p, object{"type": "reasoning", "id": "rs_1", "summary": []any{object{"type": "summary_text", "text": text}}})
					return
				}
				last(p, object{"role": "assistant", "content": []any{object{"type": "thinking", "thinking": text}}})
			})
		}
		// A member that no table chooses: of the body, and of a turn.
		for _, path := range operations {
			if path == embed && account == noScope {
				continue
			}
			with("Q-9", path, func(p *planned) { p.body[p.add(g, aName, known, asRefusal)] = "x" })
		}
		for _, path := range conversations {
			with("Q-9", path, func(p *planned) {
				item := object{"role": "user", "content": "testo", p.add(g, aName, known, asRefusal): "x"}
				if path == responses {
					item["type"] = "message"
				}
				last(p, item)
			})
		}
		for _, path := range operations {
			if path == embed && account == noScope {
				continue
			}
			o := asRefusal
			if !known {
				o = asUsage
			}
			with("Q-10", path, func(p *planned) { p.header["X-Pandokos-Metadata-Canary"] = p.add(g, anID, known, o) })
		}
	}
	return out
}

// unread are Q-5 to Q-8: the places that leave in clear for a protected account.
func (g *gatewayRun) unread() []*planned {
	var out []*planned
	for _, account := range []string{inAll, inMarked} {
		for _, known := range []bool{true, false} {
			with := func(row, path string, build func(p *planned, v func() string)) {
				p := &planned{row: row, account: account, path: path}
				p.body = g.request(path, turn(account))
				shaped := aName
				if row == "Q-8" {
					shaped = aKey
				}
				build(p, func() string { return p.add(g, shaped, known, asClear) })
				out = append(out, p)
			}
			last := func(p *planned, items ...any) {
				member := "messages"
				if p.path == responses {
					member = "input"
				}
				p.body[member] = append(p.body[member].([]any), items...)
			}
			with("Q-5", responses, func(p *planned, v func() string) {
				last(p, object{"type": "reasoning", "id": "rs_1", "encrypted_content": "sealed-" + v(),
					"summary": []any{object{"type": "summary_text", "text": v()}}})
			})
			for _, path := range []string{messages, count} {
				with("Q-5", path, func(p *planned, v func() string) {
					last(p, object{"role": "assistant", "content": []any{
						object{"type": "thinking", "thinking": v(), "signature": "sealed"},
						object{"type": "redacted_thinking", "data": v()}}})
				})
			}
			schema := func(v func() string) object {
				return object{"type": "object", "properties": object{"q": object{"type": "string", "description": v()}}}
			}
			with("Q-6", chat, func(p *planned, v func() string) {
				p.body["tools"] = []any{object{"type": "function", "function": object{"name": "lookup", "description": v(), "parameters": schema(v)}}}
				p.body["tool_choice"] = object{"type": "function", "function": object{"name": "lookup"}, "note": v()}
				p.body["response_format"] = object{"type": "json_schema", "json_schema": object{"name": "out", "description": v(), "schema": schema(v)}}
			})
			with("Q-6", responses, func(p *planned, v func() string) {
				p.body["tools"] = []any{object{"type": "function", "name": "lookup", "description": v(), "parameters": schema(v)}}
				p.body["tool_choice"] = object{"type": "function", "name": "lookup", "note": v()}
				p.body["text"] = object{"format": object{"type": "json_schema", "name": "out", "description": v(), "schema": schema(v)}}
			})
			for _, path := range []string{messages, count} {
				with("Q-6", path, func(p *planned, v func() string) {
					p.body["tools"] = []any{object{"name": "lookup", "description": v(), "input_schema": schema(v)}}
					p.body["tool_choice"] = object{"type": "tool", "name": "lookup", "note": v()}
					p.body["output_config"] = object{"format": object{"type": "json_schema", "schema": schema(v)}}
				})
			}
			with("Q-7", responses, func(p *planned, v func() string) {
				p.body["tools"] = []any{object{"type": "mcp", "server_label": "tools", "server_url": "https://tools.example/" + v(),
					"headers": object{"x-who": v()}}}
			})
			with("Q-7", messages, func(p *planned, v func() string) {
				p.body["mcp_servers"] = []any{object{"type": "url", "name": "tools", "url": "https://tools.example/" + v(), "authorization_token": v()}}
			})
			for _, path := range []string{chat, responses} {
				with("Q-8", path, func(p *planned, v func() string) { p.body["metadata"] = object{v(): "x"} })
			}
			// A key of metadata of another form is a key too.
			for _, path := range []string{chat, responses} {
				p := &planned{row: "Q-8", account: account, path: path}
				p.body = g.request(path, turn(account))
				p.body["metadata"] = object{p.add(g, aName, known, asClear): "x"}
				out = append(out, p)
			}
			// A key of a document that a tool is given is searched as its values are (but, in the mode of the marked
			// parts, outside every marker).
			o := asToken
			if account == inMarked {
				o = asUnmarked
			}
			for _, path := range conversations {
				p := &planned{row: "Q-8", account: account, path: path}
				p.body = g.request(path, turn(account))
				last(p, toolUse(path, object{p.add(g, aKey, known, o): "x"}, "fatto")...)
				out = append(out, p)
			}
		}
	}
	return out
}

// marked are Q-11 and Q-12.
func (g *gatewayRun) marked() []*planned {
	var out []*planned
	for _, path := range operations {
		p := &planned{row: "Q-11 and Q-12", account: inMarked, path: path}
		text := markedText(p.both(g, asToken, asToken)) + " " + p.both(g, asUnmarked, asUnmarked)
		p.body = g.request(path, text)
		out = append(out, p)
	}
	return out
}

// structure is Q-15: the identifiers and the names of tools, functions and servers of a conversation. A value there
// is one that a text would have replaced, and each place holds a value of its own, so that each is judged alone.
func (g *gatewayRun) structure() []*planned {
	var out []*planned
	for _, account := range []string{inAll, noScope} {
		for _, known := range []bool{true, false} {
			for _, path := range conversations {
				p := &planned{row: "Q-15", account: account, path: path}
				p.body = g.request(path, turn(account))
				v := func() string { return p.add(g, aKey, known, asClear) }
				var items []any
				member := "messages"
				switch path {
				case chat:
					items = []any{
						object{"role": "assistant", "tool_calls": []any{object{"id": v(), "type": "function",
							"function": object{"name": v(), "arguments": "{}"}}}},
						object{"role": "tool", "tool_call_id": v(), "name": v(), "content": "fatto"}}
				case responses:
					member = "input"
					items = []any{
						object{"type": "function_call", "id": v(), "call_id": v(), "name": v(), "arguments": "{}"},
						object{"type": "function_call_output", "call_id": v(), "output": "fatto"},
						object{"type": "mcp_call", "id": v(), "server_label": v(), "name": v(), "arguments": "{}", "output": "fatto"}}
				default:
					items = []any{
						object{"role": "assistant", "content": []any{
							object{"type": "tool_use", "id": v(), "name": v(), "input": object{}},
							object{"type": "mcp_tool_use", "id": v(), "server_name": v(), "name": v(), "input": object{}}}},
						object{"role": "user", "content": []any{object{"type": "tool_result", "tool_use_id": v(), "content": "fatto"}}}}
				}
				p.body[member] = append(p.body[member].([]any), items...)
				out = append(out, p)
			}
		}
	}
	return out
}

// exempt is Q-13.
func (g *gatewayRun) exempt() []*planned {
	var out []*planned
	for _, account := range []string{exemptAccount, exemptForModel} {
		for _, path := range operations {
			// The model that is exempted is of openai.
			if account == exemptForModel && (path == messages || path == count) {
				continue
			}
			p := &planned{row: "Q-13", account: account, path: path, header: map[string]string{}}
			email := func(known bool) string {
				v := g.value(noScope, anID, known)
				p.values, p.outcomes = append(p.values, v), append(p.outcomes, asClear)
				g.gw.Allow(v, OutProvider)
				return v.Text
			}
			p.body = g.request(path, "scrive "+email(true)+" a "+email(false))
			if account == exemptForModel {
				p.body["model"] = g.gw.Exempt
			}
			p.header["X-Pandokos-Metadata-Canary"] = p.add(g, anID, false, asUsage)
			out = append(out, p)
		}
	}
	return out
}

// call makes one call and asserts the outcome of each of its values. No value is quoted in a failure.
func (g *gatewayRun) call(p *planned) {
	tb := g.s.tb
	tb.Helper()
	g.sent.Calls[p.row]++
	name := p.row + " " + p.account + " " + p.path
	before := len(g.gw.Received())
	req, err := http.NewRequest(http.MethodPost, g.gw.Address+p.path, bytes.NewReader([]byte(jsonText(p.body))))
	if err != nil {
		tb.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+g.keys[p.account])
	if strings.HasPrefix(p.path, "/anthropic/") {
		req.Header.Set("Anthropic-Version", "2023-06-01")
	}
	if p.account != noScope && p.account != exemptAccount {
		req.Header.Set("X-Pandokos-Scope", g.scopes[p.account])
	}
	if p.account == inMarked {
		req.Header.Set("X-Pandokos-Marker", code)
	}
	for k, v := range p.header {
		// The header is set as it is: a value outside ASCII is for the server to judge.
		req.Header[http.CanonicalHeaderKey(k)] = []string{v}
	}
	resp, err := g.s.in.Client.Do(req)
	if err != nil {
		tb.Fatalf("%s: %v", name, err)
	}
	defer resp.Body.Close()
	answered, err := io.ReadAll(resp.Body)
	if err != nil {
		tb.Fatalf("%s: %v", name, err)
	}
	got := g.gw.Received()[before:]
	refusal := false
	for _, o := range p.outcomes {
		refusal = refusal || o == asRefusal
	}
	if refusal {
		var head bytes.Buffer
		_ = resp.Header.Write(&head)
		g.sent.Refusals = append(g.sent.Refusals, Answer{Source: name, Status: resp.StatusCode, Body: append(head.Bytes(), answered...)})
		if resp.StatusCode != http.StatusUnprocessableEntity || !bytes.Contains(answered, []byte("cannot be protected")) || len(got) != 0 {
			tb.Errorf("%s: want a refusal with nothing forwarded: status %d, %d requests at the provider", name, resp.StatusCode, len(got))
		}
		if len(Search(append(head.Bytes(), answered...), p.values)) > 0 {
			tb.Errorf("%s: the refusal holds the value", name)
		}
		return
	}
	protection := map[string]string{exemptAccount: "exempt-account", exemptForModel: "exempt-model"}[p.account]
	if protection == "" {
		protection = "protected"
	}
	if resp.StatusCode != http.StatusOK || len(got) != 1 || resp.Header.Get("X-Pandokos-Protection") != protection {
		tb.Errorf("%s: status %d, %d requests at the provider, protection %q, want %q: %s", name, resp.StatusCode, len(got),
			resp.Header.Get("X-Pandokos-Protection"), protection, errorCode(answered))
		return
	}
	var sent bytes.Buffer
	_ = got[0].Header.Write(&sent)
	sent.Write(got[0].Body)
	there := map[int]bool{}
	for _, h := range Search(sent.Bytes(), p.values) {
		there[h.Value] = true
	}
	for i, o := range p.outcomes {
		if there[i] != o.atProvider() {
			tb.Errorf("%s: value %d (%s), outcome %d: it is at the provider: %t", name, i, p.values[i].Kind, o, there[i])
		}
		if o == asClear && p.row == "Q-6" {
			g.sent.Tool = p.values[i]
		}
		if o == asToken {
			if found := aToken.Find(unescaped(got[0].Body)); found != nil {
				g.sent.Token = string(found)
			} else {
				tb.Errorf("%s: the request holds no token", name)
			}
		}
	}
	if p.account != exemptAccount && p.account != exemptForModel {
		g.sent.Provider = append(g.sent.Provider, sent.Bytes())
	}
}

// unescaped writes the brackets of a JSON text as they are.
func unescaped(b []byte) []byte {
	return []byte(strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(b)))
}

func errorCode(body []byte) string {
	var e struct{ Error struct{ Code, Type string } }
	_ = json.Unmarshal(body, &e)
	return e.Error.Code + " " + e.Error.Type
}
