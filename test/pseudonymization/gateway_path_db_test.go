package pseudonymization_test

// The whole path of a protected call: each operation, what cannot be protected, how soon a binding holds,
// reasoning blocks and metadata headers.

import (
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// T-2060: every operation, whole and stream, with a scope and without.
func TestGatewayEveryOperation(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, withNames())
	g.ai.people("Zelmira Quantobelli")
	g.ai.emails(slices.Concat([]string{address(7), address(30), address(31)}, addresses(20, 6))...)

	// Each row of the scope table that a statement reads adds one to this sequence. The tenant has one scope, so the
	// number that one read of the vault adds is that of a call of the direct API with nothing new, which reads once.
	g.served(t, "the first call of the scope", g.call(t, a, chatPath, bodyFor(chatPath, "Zelmira Quantobelli", false), scopeHeader, "one"), "Zelmira")
	g.super(t, `CREATE SEQUENCE pandokos.test_reads`)
	g.super(t, `GRANT USAGE ON SEQUENCE pandokos.test_reads TO PUBLIC`)
	g.super(t, `CREATE POLICY test_count ON pandokos.pseudonymization_scope AS RESTRICTIVE FOR SELECT TO `+
		g.d.User("gateway")+`, `+g.d.User("admin")+` USING (nextval('pandokos.test_reads') > 0)`)
	reads := func() int {
		return g.count(t, `SELECT CASE WHEN is_called THEN last_value ELSE 0 END::int FROM pandokos.test_reads`)
	}
	g.protected(t, "one", "Zelmira Quantobelli")
	oneRead := reads()
	if oneRead == 0 {
		t.Fatal("the reads of the vault are not counted")
	}

	for _, c := range []struct {
		path    string
		streams []bool
		answers bool
	}{
		{chatPath, []bool{false, true}, true},
		{respPath, []bool{false, true}, true},
		{msgPath, []bool{false, true}, true},
		{embPath, []bool{false}, false},
		{countPath, []bool{false}, false},
	} {
		for _, stream := range c.streams {
			for _, scoped := range []bool{true, false} {
				if !scoped && c.path == embPath {
					continue
				}
				name := c.path + " stream=" + strconv.FormatBool(stream) + " scope=" + strconv.FormatBool(scoped)
				t.Run(name, func(t *testing.T) {
					var hdr []string
					if scoped {
						hdr = []string{scopeHeader, "one"}
					}
					had := reads()
					text := "Zelmira Quantobelli attende"
					r := g.call(t, a, c.path, bodyFor(c.path, text, stream), hdr...)
					g.served(t, name, r, "Zelmira")
					sent := g.up.last(t)
					if !strings.Contains(sent.body, "<NAME_1>") {
						t.Error("the request holds no token")
					}
					if sent.header.Get(scopeHeader) != "" {
						t.Error("the header of the scope was forwarded")
					}
					if c.answers && textOf(c.path, r) != text {
						t.Error("the answer is not the text restored")
					}
					want := 0
					if scoped {
						want = oneRead
					}
					if n := reads() - had; n != want {
						t.Errorf("the scope table was read %d times, want %d (one read of the vault or none)", n, want)
					}
				})
			}
		}
	}
	g.super(t, `DROP POLICY test_count ON pandokos.pseudonymization_scope`)

	t.Run("two calls at once on one scope give one token to one value", func(t *testing.T) {
		value := address(7)
		var wg sync.WaitGroup
		out := make([]reply, 6)
		for i := range out {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out[i] = g.call(t, a, chatPath, bodyFor(chatPath, "a "+value+" e a "+address(20+i), false), scopeHeader, "race")
			}()
		}
		wg.Wait()
		tokens := map[string]bool{}
		for i, r := range out {
			g.served(t, "a concurrent call", r, value, address(20+i))
			if textOf(chatPath, r) != "a "+value+" e a "+address(20+i) {
				t.Error("an answer holds the value of another call")
			}
		}
		for _, c := range g.up.calls()[g.up.count()-len(out):] {
			tokens[reEmailToken.FindString(c.body)] = true
		}
		if len(tokens) != 1 {
			t.Errorf("one value has %d tokens", len(tokens))
		}
	})

	t.Run("an erasure while the call is computed", func(t *testing.T) {
		g.served(t, "before", g.call(t, a, chatPath, bodyFor(chatPath, address(30), false), scopeHeader, "erased"), address(30))
		g.ai.once(func() { g.erase(t, "erased", obj{"all": true}) })
		r := g.call(t, a, chatPath, bodyFor(chatPath, "di nuovo "+address(30)+" e "+address(31), false), scopeHeader, "erased")
		g.served(t, "during", r, address(30), address(31))
		if textOf(chatPath, r) != "di nuovo "+address(30)+" e "+address(31) {
			t.Error("the answer is not the text restored")
		}
	})
}

// T-2062: where a text is expected, anything but a string or an array of strings is refused.
func TestGatewayNotAString(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, emails())
	msg := func(content any) []obj { return []obj{{"role": "user", "content": content}} }
	ids := []int{15496, 995}
	for name, c := range map[string]struct {
		path string
		body obj
	}{
		"embeddings of integers":             {embPath, obj{"model": chatModel, "input": ids}},
		"embeddings of arrays of integers":   {embPath, obj{"model": chatModel, "input": [][]int{ids, ids}}},
		"embeddings of strings and integers": {embPath, obj{"model": chatModel, "input": []any{"ciao", 5}}},
		"embeddings of a number":             {embPath, obj{"model": chatModel, "input": 5}},
		"chat content":                       {chatPath, obj{"model": chatModel, "messages": msg(5)}},
		"chat content of integers":           {chatPath, obj{"model": chatModel, "messages": msg(ids)}},
		"chat text of a part":                {chatPath, obj{"model": chatModel, "messages": msg([]obj{{"type": "text", "text": ids}})}},
		"responses input":                    {respPath, obj{"model": chatModel, "input": ids}},
		"responses instructions":             {respPath, obj{"model": chatModel, "input": "ciao", "instructions": ids}},
		"responses text of a part":           {respPath, obj{"model": chatModel, "input": msg([]obj{{"type": "input_text", "text": 5}})}},
		"responses output of a function":     {respPath, obj{"model": chatModel, "input": []obj{{"type": "function_call_output", "call_id": "c1", "output": ids}}}},
		"messages system":                    {msgPath, obj{"model": claudeModel, "max_tokens": 9, "system": ids, "messages": msg("ciao")}},
		"messages content":                   {msgPath, obj{"model": claudeModel, "max_tokens": 9, "messages": msg(ids)}},
		"messages text of a block":           {msgPath, obj{"model": claudeModel, "max_tokens": 9, "messages": msg([]obj{{"type": "text", "text": ids}})}},
		"count_tokens content":               {countPath, obj{"model": claudeModel, "messages": msg(ids)}},
	} {
		t.Run(name, func(t *testing.T) {
			before := g.up.count()
			r := g.call(t, a, c.path, c.body, scopeHeader, "s")
			g.refusedCall(t, name, r, before, 422, "content_not_protectable")
		})
	}
}

// T-2063: a binding protects the next call, or the one within the age of what the process remembers.
func TestGatewayBindingHolds(t *testing.T) {
	t.Parallel()
	text := "scrivi a " + address(1)
	clear := func(t *testing.T, g *gw, p account) reply {
		t.Helper()
		r := g.call(t, p, chatPath, bodyFor(chatPath, text, false))
		if r.status != 200 || r.header.Get(protectionHeader) != "" || !strings.Contains(g.up.last(t).body, address(1)) {
			t.Fatalf("an account with no policy is not served as it is: %d %q", r.status, r.code())
		}
		return r
	}
	protects := func(t *testing.T, g *gw, p account) bool {
		r := g.call(t, p, chatPath, bodyFor(chatPath, text, false))
		return r.status == 200 && r.header.Get(protectionHeader) == "protected" && !strings.Contains(g.up.last(t).body, address(1))
	}
	bindNow := func(t *testing.T, g *gw, p account) {
		g.putPolicy(t, "late", emails())
		g.bind(t, p.id, obj{"policy": "late"})
	}
	// direct gives the listener its own way to the database, which the test can cut.
	direct := func(t *testing.T, ttl string) (*gw, *relay) {
		g := newGateway(t)
		g.ai.emails(address(1))
		to := net.JoinHostPort(g.d.Host, strconv.Itoa(g.d.Port))
		way := newRelay(t, to)
		g.proc.Stop(t)
		g.proc = g.start(t, "PANDOKOS_DATABASE_DIRECT_ADDRESS="+way.l.Addr().String(), "PANDOKOS_CACHE_PRINCIPAL_TTL="+ttl)
		return g, way
	}

	t.Run("with the listener, the next call", func(t *testing.T) {
		t.Parallel()
		g, _ := direct(t, "60s")
		a := g.account(t)
		clear(t, g, a)
		bindNow(t, g, a)
		time.Sleep(time.Second) // the notification
		if !protects(t, g, a) {
			t.Error("the call after the binding is not protected")
		}
	})

	t.Run("with the listener stopped, within the age", func(t *testing.T) {
		t.Parallel()
		g, way := direct(t, "3s")
		a := g.account(t)
		clear(t, g, a)
		way.cut(true)
		bindNow(t, g, a)
		time.Sleep(3500 * time.Millisecond)
		if !protects(t, g, a) {
			t.Error("the call after the age is not protected")
		}
	})

	t.Run("the listener starts again: every answer is forgotten", func(t *testing.T) {
		t.Parallel()
		g, way := direct(t, "60s")
		a := g.account(t)
		clear(t, g, a)
		way.cut(true)
		bindNow(t, g, a)
		way.cut(false)
		testutil.Eventually(t, 40*time.Second, "the call is protected", func() bool { return protects(t, g, a) })
	})

	t.Run("an account with no policy costs one query a period", func(t *testing.T) {
		t.Parallel()
		g := newGateway(t, "PANDOKOS_CACHE_PRINCIPAL_TTL=4s")
		g.ai.emails(address(1))
		a := g.account(t)
		clear(t, g, a)
		defer g.revoke(t, "SELECT", "pandokos.pseudonymization_binding")()
		clear(t, g, a) // within the period the database is not asked
		time.Sleep(4500 * time.Millisecond)
		before := g.up.count()
		g.unavailable(t, "after the period, with the store unreadable", g.call(t, a, chatPath, bodyFor(chatPath, text, false)), before)
	})

	t.Run("a policy changed to protect more holds as a binding does", func(t *testing.T) {
		t.Parallel()
		g := newGateway(t)
		g.ai.emails(address(1))
		g.putPolicy(t, "grows", obj{"kinds": []string{"phone"}, "scope_required": false})
		a := g.account(t)
		g.bind(t, a.id, obj{"policy": "grows"})
		g.served(t, "before", g.call(t, a, chatPath, bodyFor(chatPath, "nulla", false)))
		g.putPolicy(t, "grows", obj{"kinds": []string{"phone", "email"}, "scope_required": false})
		time.Sleep(time.Second)
		g.served(t, "after", g.call(t, a, chatPath, bodyFor(chatPath, text, false)), address(1))
	})
}

// T-2067: reasoning blocks.
func TestGatewayReasoning(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, withNames())
	g.ai.people("Zelmira Quantobelli", "Ortensio Vallombra", "Isidoro Pennacchi")
	g.register(t, "r", person("p1", "Ortensio Vallombra"))
	g.ai.Canonical("email", address(9), address(9))

	signed := func(text string) obj { return obj{"type": "thinking", "thinking": text, "signature": "c2lnbmF0dXJl"} }
	unsigned := func(text string) obj { return obj{"type": "thinking", "thinking": text, "signature": ""} }
	messages := func(block obj, last string) obj {
		return obj{"model": claudeModel, "max_tokens": 9, "messages": []obj{{"role": "user", "content": "prima"},
			{"role": "assistant", "content": []obj{block, {"type": "text", "text": "va bene"}}}, {"role": "user", "content": last}}}
	}
	responses := func(item obj, last string) obj {
		return obj{"model": chatModel, "input": []obj{{"role": "user", "content": "prima"}, item, {"role": "user", "content": last}}}
	}
	readable := func(text string) obj {
		return obj{"type": "reasoning", "id": "rs_1", "summary": []obj{{"type": "summary_text", "text": text}}}
	}

	// What passes: the block is byte for byte. One that is sealed the recognizer never sees; one that can be read is
	// asked about, as what is never changed is: only what a rule verified refuses there.
	marker := "ragionamento riservato sul tema"
	for name, c := range map[string]struct {
		path  string
		block obj
		body  func(obj, string) obj
		said  string
		asked bool
	}{
		"thinking with a signature":  {msgPath, signed(marker + " uno Ortensio Vallombra"), messages, marker + " uno", false},
		"redacted thinking":          {msgPath, obj{"type": "redacted_thinking", "data": "b3BhY28="}, messages, "", false},
		"thinking with no signature": {msgPath, unsigned(marker + " due"), messages, marker + " due", true},
		"reasoning encrypted":        {respPath, obj{"type": "reasoning", "id": "rs_1", "encrypted_content": "b3BhY28=", "summary": []any{}}, responses, "", false},
		"reasoning with an id alone": {respPath, obj{"type": "reasoning", "id": "rs_2"}, responses, "", false},
		"reasoning that can be read": {respPath, readable(marker + " tre"), responses, marker + " tre", true},
	} {
		t.Run("passes: "+name, func(t *testing.T) {
			r := g.call(t, a, c.path, c.body(c.block, "Zelmira Quantobelli"), scopeHeader, "r")
			g.served(t, name, r, "Zelmira")
			if !strings.Contains(g.up.last(t).body, jsonOf(c.block)) {
				t.Error("the block was changed")
			}
			if c.said != "" && g.ai.saw(c.said) != c.asked {
				t.Errorf("the recognizer was given the block: %v, want %v", !c.asked, c.asked)
			}
		})
	}

	for name, held := range map[string]string{
		"a value of the scope": "parla di Ortensio Vallombra",
		"a value of this call": "parla di Isidoro Pennacchi",
		"a verified value":     "scrive a " + address(9),
	} {
		last := "Zelmira Quantobelli"
		if name == "a value of this call" {
			last = "Isidoro Pennacchi"
		}
		for kind, c := range map[string]struct {
			path string
			body obj
		}{
			"thinking":  {msgPath, messages(unsigned(held), last)},
			"reasoning": {respPath, responses(readable(held), last)},
		} {
			t.Run("refused: "+name+" in "+kind, func(t *testing.T) {
				before := g.up.count()
				r := g.call(t, a, c.path, c.body, scopeHeader, "r")
				g.refusedCall(t, name, r, before, 422, "content_not_protectable")
			})
		}
	}

	t.Run("an item that points at the provider is refused", func(t *testing.T) {
		before := g.up.count()
		r := g.call(t, a, respPath, responses(obj{"type": "item_reference", "id": "rs_1"}, "ciao"), scopeHeader, "r")
		g.refusedCall(t, "item_reference", r, before, 422, "content_not_protectable")
	})

	t.Run("without a scope any reasoning block asks for one", func(t *testing.T) {
		for name, c := range map[string]struct {
			path string
			body obj
		}{
			"signed":    {msgPath, messages(signed("x"), "ciao")},
			"redacted":  {msgPath, messages(obj{"type": "redacted_thinking", "data": "b3BhY28="}, "ciao")},
			"unsigned":  {msgPath, messages(unsigned("x"), "ciao")},
			"encrypted": {respPath, responses(obj{"type": "reasoning", "id": "rs_1", "encrypted_content": "b3BhY28="}, "ciao")},
			"an id":     {respPath, responses(obj{"type": "reasoning", "id": "rs_1"}, "ciao")},
			"readable":  {respPath, responses(readable("x"), "ciao")},
		} {
			before := g.up.count()
			g.refusedCall(t, name, g.call(t, a, c.path, c.body), before, http.StatusBadRequest, "scope_required")
		}
	})

	t.Run("a scope followed to its successor refuses a reasoning block", func(t *testing.T) {
		g.served(t, "the old scope", g.call(t, a, chatPath, bodyFor(chatPath, "Zelmira Quantobelli", false), scopeHeader, "old"), "Zelmira")
		g.register(t, "new", person("p1", "Ortensio Vallombra")) // a successor exists before a scope is retired into it
		g.retire(t, "old", "new")
		before := g.up.count()
		r := g.call(t, a, msgPath, messages(signed("x"), "ciao"), scopeHeader, "old")
		g.refusedCall(t, "a reasoning block and a retired scope", r, before, 422, "content_not_protectable")
		g.served(t, "no reasoning block: the successor", g.call(t, a, chatPath, bodyFor(chatPath, "Zelmira Quantobelli", false), scopeHeader, "old"), "Zelmira")
	})
}

// T-2075: the metadata headers reach the usage record, so what they hold is searched.
func TestGatewayMetadataHeaders(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, withNames())
	g.register(t, "m", person("p1", "Ortensio Vallombra"))
	g.ai.Canonical("email", address(4), address(4)) // a value that a rule verified refuses where nothing is changed
	call := func(value string) reply {
		return g.call(t, a, chatPath, bodyFor(chatPath, "ciao", false), scopeHeader, "m", "X-Pandokos-Metadata-Note", value)
	}
	for name, value := range map[string]string{"a value of the scope": "per Ortensio Vallombra", "a verified value": address(4)} {
		t.Run(name, func(t *testing.T) {
			before := g.up.count()
			g.refusedCall(t, name, call(value), before, 422, "content_not_protectable")
		})
	}
	t.Run("an ordinary value passes and is recorded", func(t *testing.T) {
		g.served(t, "ordinary", call("pratica-42"))
	})
	g.records(t, a, 3)
	for _, value := range []string{"Vallombra", address(4)} {
		if n := g.count(t, `SELECT count(*)::int FROM pandokos.usage_record u WHERE position($1 in to_jsonb(u)::text) > 0`, value); n != 0 {
			t.Errorf("%d usage records hold a value of a header", n)
		}
	}
}

// A policy that says nothing of the scope requires one, however much of the text it looks at: the refusal comes
// before anything is sent and says which header to send. With the header the call is protected.
func TestGatewayScopeRequiredByDefault(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	g.ai.emails(address(1))
	for _, analyse := range []string{"all", "marked"} {
		a := g.bound(t, obj{"kinds": []string{"email"}, "analyse": analyse})
		body := bodyFor(chatPath, "scrivi a "+address(1), false)
		before := g.up.count()
		r := g.call(t, a, chatPath, body)
		g.refusedCall(t, analyse+": no scope", r, before, http.StatusBadRequest, "scope_required")
		if !strings.Contains(r.body, "X-Pandokos-Scope") {
			t.Errorf("%s: the message does not name the header", analyse)
		}
	}
	a := g.bound(t, obj{"kinds": []string{"email"}})
	g.served(t, "with a scope", g.call(t, a, chatPath, bodyFor(chatPath, "scrivi a "+address(1), false),
		"X-Pandokos-Scope", "contatto-1"), address(1))
}
