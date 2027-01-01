package pseudonymization_test

// What a protected call leaves behind: the audit row of a restoration, the usage record, the row of an exempt
// model, and what the role of the gateway may reach.

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
)

var reEmailToken = regexp.MustCompile(`<EMAIL_[0-9]+>`)

func distinct(rows []string) map[string]int {
	out := map[string]int{}
	for _, row := range rows {
		for _, tok := range reEmailToken.FindAllString(row, -1) {
			out[tok]++
		}
	}
	return out
}

func addresses(from, n int) (out []string) {
	for i := range n {
		out = append(out, address(from+i))
	}
	return out
}

// T-2052: the audit rows of a restoration.
func TestGatewayAuditRows(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, emails())
	g.ai.emails(slices.Concat(addresses(1, 3), addresses(100, 201), addresses(400, 201))...)

	t.Run("no token restored writes no row", func(t *testing.T) {
		before := len(g.auditRows(t))
		r := g.call(t, a, chatPath, bodyFor(chatPath, "nessun dato", false), scopeHeader, "audit-none")
		g.served(t, "a call with no value", r)
		// The first call of the tenant without a limit writes a row of the limits, which is not of protection.
		for _, row := range g.auditRows(t)[before:] {
			if !strings.Contains(row, `"limit.unlimited_traffic"`) {
				t.Error("a row is written by a call with nothing restored")
			}
		}
	})

	t.Run("one token writes one row with what identifies the call", func(t *testing.T) {
		before := len(g.auditRows(t))
		r := g.call(t, a, chatPath, bodyFor(chatPath, "scrivi a "+address(1), false), scopeHeader, "audit-one")
		g.served(t, "one value", r, address(1))
		if got := textOf(chatPath, r); got != "scrivi a "+address(1) {
			t.Errorf("the answer is not the text restored (%d bytes)", len(got))
		}
		rows := g.restorationRows(t, before)
		if len(rows) != 1 || len(distinct(rows)) != 1 {
			t.Fatalf("%d rows, %d tokens, want 1 and 1", len(rows), len(distinct(rows)))
		}
		for what, want := range map[string]string{"the account": a.id, "the scope": g.scopeID(t, "audit-one"),
			"the operation": "chat.completions"} {
			if !strings.Contains(rows[0], want) {
				t.Errorf("the row does not hold %s", what)
			}
		}
		var row struct {
			RequestID string `json:"request_id"`
		}
		_ = json.Unmarshal([]byte(rows[0]), &row)
		var recorded string
		g.records(t, a, 2)
		if err := g.api.Super(t).QueryRow(ctxFor(t), `SELECT request_id FROM pandokos.usage_record WHERE principal_id = $1
			ORDER BY started_at DESC LIMIT 1`, a.id).Scan(&recorded); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rows[0], recorded) {
			t.Error("the row does not hold the request identifier of the usage record")
		}
		if strings.Contains(rows[0], address(1)) || strings.Contains(rows[0], "persona1") {
			t.Error("the row holds a value")
		}
	})

	for name, c := range map[string]struct {
		stream bool
		from   int
	}{"201 tokens of a whole answer write two rows": {false, 100}, "201 tokens of a stream write two rows": {true, 400}} {
		t.Run(name, func(t *testing.T) {
			values := addresses(c.from, 201)
			before := len(g.auditRows(t))
			r := g.call(t, a, chatPath, bodyFor(chatPath, strings.Join(values, " "), c.stream), scopeHeader, "audit-many-"+strings.Fields(name)[3])
			g.served(t, name, r, values...)
			if textOf(chatPath, r) != strings.Join(values, " ") {
				t.Error("the answer is not the text restored")
			}
			var rows []string
			soon(t, func() bool { rows = g.restorationRows(t, before); return len(rows) >= 2 })
			if len(rows) != 2 || len(distinct(rows)) != 201 {
				t.Errorf("%d rows with %d tokens, want 2 with 201", len(rows), len(distinct(rows)))
			}
			for _, row := range rows {
				if n := len(distinct([]string{row})); n > 200 {
					t.Errorf("a row holds %d tokens", n)
				}
			}
		})
	}

	// The instructions that responses repeats are restored and add nothing; a token said in four places counts once.
	for name, stream := range map[string]bool{"repeated instructions, whole": false, "four places of a stream": true} {
		t.Run(name, func(t *testing.T) {
			sc := "audit-echo-" + map[bool]string{true: "s", false: "w"}[stream]
			instruction, said := address(2), address(3)
			before := len(g.auditRows(t))
			body := bodyFor(respPath, "scrivi a "+said, stream)
			body["instructions"] = "firma come " + instruction
			r := g.call(t, a, respPath, body, scopeHeader, sc)
			g.served(t, name, r, instruction, said)
			if !strings.Contains(r.body, instruction) {
				t.Error("the instructions the answer repeats are not restored")
			}
			if strings.Contains(r.body, "<EMAIL_") {
				t.Error("a token is left in the answer")
			}
			var rows []string
			soon(t, func() bool { rows = g.restorationRows(t, before); return len(rows) >= 1 })
			counts := distinct(rows)
			if len(rows) != 1 || len(counts) != 1 {
				t.Errorf("%d rows with %d tokens, want 1 with the token of the output alone", len(rows), len(counts))
			}
			for _, n := range counts {
				if n != 1 {
					t.Errorf("a token is %d times in the row", n)
				}
			}
			// The record of this call, not the last one: that of the call before can be written later than it was answered.
			id := r.header.Get("X-Pandokos-Request-Id")
			var restored, left int
			soon(t, func() bool {
				return g.api.Super(t).QueryRow(ctxFor(t), `SELECT tokens_restored, tokens_not_restored FROM pandokos.usage_record
					WHERE request_id = $1`, id).Scan(&restored, &left) == nil
			})
			if restored != 1 || left != 0 {
				t.Errorf("the record counts %d restored and %d left, want 1 and 0", restored, left)
			}
		})
	}
}

// eventually waits for the condition and lets the test go on to report what it finds.
func soon(t testing.TB, ok func() bool) {
	t.Helper()
	for until := time.Now().Add(15 * time.Second); !ok() && time.Now().Before(until); {
		time.Sleep(50 * time.Millisecond)
	}
}

// T-2053: the audit row of a restoration cannot be written.
func TestGatewayAuditRowNotWritten(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, emails())
	g.ai.emails(addresses(1, 3)...)
	first := g.call(t, a, chatPath, bodyFor(chatPath, "scrivi a "+address(1), false), scopeHeader, "s")
	g.served(t, "while the row can be written", first, address(1))
	g.revoke(t, "EXECUTE", "FUNCTION pandokos.pseudonymization_record_gateway_restoration")

	whole := g.call(t, a, chatPath, bodyFor(chatPath, "scrivi a "+address(2), false), scopeHeader, "s")
	g.leftInClear(t, address(2))
	if whole.status != http.StatusBadGateway || whole.code() != "restoration_failed" {
		t.Errorf("a whole answer: %d %q, want 502 restoration_failed", whole.status, whole.code())
	}
	if strings.Contains(whole.body, address(2)) || strings.Contains(whole.body, "scrivi") || strings.Contains(whole.body, "<EMAIL_") {
		t.Error("something of the answer of the provider was sent")
	}

	stream := g.call(t, a, chatPath, bodyFor(chatPath, "scrivi a "+address(3), true), scopeHeader, "s")
	g.served(t, "a stream", stream, address(3))
	if textOf(chatPath, stream) != "scrivi a "+address(3) {
		t.Error("the stream was not delivered whole")
	}
	all := g.records(t, a, 3)
	if last := all[2]; last.Audited == nil || *last.Audited {
		t.Error("the record of the stream does not say restoration_audited false")
	}
	if first := all[0]; first.Audited != nil && !*first.Audited {
		t.Error("the record of a row that was written says it was not")
	}
}

// T-2054: the usage record of each state of protection.
func TestGatewayUsageRecord(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	g.ai.emails(address(1), address(2))
	check := func(t *testing.T, a account, state string, protected, restored, left int) {
		t.Helper()
		u := g.records(t, a, 1)[0]
		if word(u.Protection) != state || number(u.Protected) != protected || number(u.Restored) != restored || number(u.NotRestored) != left {
			t.Errorf("%s %d/%d/%d, want %s %d/%d/%d", word(u.Protection), number(u.Protected), number(u.Restored), number(u.NotRestored),
				state, protected, restored, left)
		}
	}
	text := "scrivi a " + address(1) + " e a " + address(2)

	// Its values reach the provider as written: they are not those that the protected call is searched for.
	plain := g.account(t)
	if r := g.call(t, plain, chatPath, bodyFor(chatPath, "scrivi a "+address(7), false)); r.status != 200 || r.header.Get(protectionHeader) != "" {
		t.Errorf("an account with no policy: %d, header %q", r.status, r.header.Get(protectionHeader))
	}
	check(t, plain, "none", 0, 0, 0)

	protected := g.bound(t, emails())
	// The provider answers one token of the request and one that was never issued.
	g.up.answer(func(w http.ResponseWriter, _ *http.Request, _ []byte) bool {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(jsonOf(obj{"id": "c", "object": "chat.completion", "created": 1, "model": chatModel,
			"choices": []obj{{"index": 0, "finish_reason": "stop", "message": obj{"role": "assistant", "content": "<EMAIL_1> <EMAIL_99>"}}}})))
		return true
	})
	r := g.call(t, protected, chatPath, bodyFor(chatPath, text, false))
	g.served(t, "protected", r, address(1), address(2))
	if got := r.header.Get("X-Pandokos-Tokens-Not-Restored"); got != "<EMAIL_99>" {
		t.Errorf("the header of the tokens left is %q", got)
	}
	g.up.answer(nil)
	check(t, protected, "protected", 2, 1, 1)

	exempt := g.account(t)
	g.bind(t, exempt.id, obj{"exempt": true})
	r = g.call(t, exempt, chatPath, bodyFor(chatPath, text, false))
	if r.status != 200 || r.header.Get(protectionHeader) != "exempt-account" {
		t.Errorf("an exempt account: %d, header %q", r.status, r.header.Get(protectionHeader))
	}
	check(t, exempt, "exempt_account", 0, 0, 0)

	model := g.bound(t, obj{"kinds": []string{"email"}, "exempt_models": []string{"openai/" + smallModel}})
	body := bodyFor(chatPath, text, false)
	body["model"] = smallModel
	r = g.call(t, model, chatPath, body)
	if r.status != 200 || r.header.Get(protectionHeader) != "exempt-model" {
		t.Errorf("an exempt model: %d, header %q", r.status, r.header.Get(protectionHeader))
	}
	check(t, model, "exempt_model", 0, 0, 0)

	refusedAccount := g.bound(t, emails())
	before := g.up.count()
	g.refusedCall(t, "text kept at the provider", g.call(t, refusedAccount, respPath,
		obj{"model": chatModel, "input": text, "previous_response_id": "resp_0"}), before, 422, "content_not_protectable")
	check(t, refusedAccount, "refused", 0, 0, 0)
	if u := g.records(t, refusedAccount, 1)[0]; u.ErrorCode != "content_not_protectable" {
		t.Errorf("the record of a refusal has the code %q", u.ErrorCode)
	}
}

// T-2055: the role of the gateway reads and writes the vault of its tenant only, and the two functions refuse
// another tenant.
func TestGatewayRoleIsolation(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	other := worldOn(t, w.d, w.server).detecting(t)
	w.rec.people("Zelmira", "Ortensio")
	w.protected(t, "mine", "scrive Zelmira a <EMAIL_90>")
	other.protected(t, "mine", "scrive Ortensio")
	mine, err := tenant.ParseID(w.tid)
	if err != nil {
		t.Fatal(err)
	}
	db := w.d.Open(t, store.RoleGateway)
	in := func(sql string, args ...any) (n int, err error) {
		err = db.WithTenant(ctxFor(t), mine, func(ctx context.Context, tx store.Tx) error { return tx.QueryRow(ctx, sql, args...).Scan(&n) })
		return n, err
	}
	for _, tbl := range []string{"policy", "binding", "settings", "scope", "entry", "person", "person_entry"} {
		if _, err := in(`SELECT count(*)::int FROM pandokos.pseudonymization_` + tbl); err != nil {
			t.Errorf("the gateway does not read pseudonymization_%s", tbl)
		}
		n, err := in(`SELECT count(*)::int FROM pandokos.pseudonymization_`+tbl+` WHERE tenant_id = $1::uuid`, other.tid)
		if err != nil || n != 0 {
			t.Errorf("pseudonymization_%s: %d rows of another tenant, %v", tbl, n, err != nil)
		}
	}
	for name, sql := range map[string]string{
		"writing a policy":         `UPDATE pandokos.pseudonymization_policy SET unreadable = 'allow'`,
		"writing a binding":        `INSERT INTO pandokos.pseudonymization_binding (tenant_id, service_account_id, exempt) VALUES ($1::uuid, pandokos.uuid_v7(), true)`,
		"deleting a binding":       `DELETE FROM pandokos.pseudonymization_binding`,
		"deleting a scope":         `DELETE FROM pandokos.pseudonymization_scope`,
		"reading the days":         `SELECT * FROM pandokos.pseudonymization_exempt_day`,
		"a row for another tenant": `UPDATE pandokos.pseudonymization_scope SET tenant_id = $1::uuid`,
	} {
		err := db.WithTenant(ctxFor(t), mine, func(ctx context.Context, tx store.Tx) error {
			var args []any
			if strings.Contains(sql, "$1") {
				args = append(args, other.tid)
			}
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
		if state, _ := sqlError(err); state != "42501" {
			t.Errorf("%s: SQLSTATE %q, want the role refused", name, state)
		}
	}
	// Of the entries it may delete those of token-shaped input, which give way past their bound, and no other.
	entries := func(where string) int {
		return w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid AND `+where, w.tid)
	}
	texts, others := entries("kind = 'text'"), entries("kind <> 'text'")
	if texts == 0 || others == 0 {
		t.Fatalf("%d entries of token-shaped input and %d others to delete", texts, others)
	}
	deleted := func(sql string) (n int64) {
		if err := db.WithTenant(ctxFor(t), mine, func(ctx context.Context, tx store.Tx) error {
			tag, err := tx.Exec(ctx, sql)
			n = tag.RowsAffected()
			return err
		}); err != nil {
			state, _ := sqlError(err)
			t.Errorf("a deletion of entries: SQLSTATE %q", state)
		}
		return n
	}
	if n := deleted(`DELETE FROM pandokos.pseudonymization_entry WHERE kind <> 'text'`); n != 0 || entries("kind <> 'text'") != others {
		t.Errorf("%d entries of other kinds were deleted", n)
	}
	if n := deleted(`DELETE FROM pandokos.pseudonymization_entry`); n != int64(texts) || entries("kind <> 'text'") != others {
		t.Errorf("%d entries deleted, want the %d of token-shaped input", n, texts)
	}
	id := w.scopeID(t, "mine")
	restore := func(tid string, tokens []string) error {
		return db.WithTenant(ctxFor(t), mine, func(ctx context.Context, tx store.Tx) error {
			_, err := tx.Exec(ctx, `SELECT pandokos.pseudonymization_record_gateway_restoration($1::uuid, $2, $3, $4::uuid, $5, $6)`,
				tid, "request-1", apitest.UniqueName("a"), id, "chat.completions", tokens)
			return err
		})
	}
	exempt := func(tid string) error {
		return db.WithTenant(ctxFor(t), mine, func(ctx context.Context, tx store.Tx) error {
			_, err := tx.Exec(ctx, `SELECT pandokos.pseudonymization_record_exempt_traffic($1::uuid, $2, $3, $4, current_date)`,
				tid, "account-1", "openai", chatModel)
			return err
		})
	}
	if err := restore(w.tid, []string{"<EMAIL_1>"}); err != nil {
		state, _ := sqlError(err)
		t.Errorf("a restoration of the tenant of the session: SQLSTATE %q", state)
	}
	if err := exempt(w.tid); err != nil {
		state, _ := sqlError(err)
		t.Errorf("an exempt day of the tenant of the session: SQLSTATE %q", state)
	}
	before := w.count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, other.tid)
	for name, err := range map[string]error{
		"a restoration of another tenant": restore(other.tid, []string{"<EMAIL_1>"}),
		"an exempt day of another tenant": exempt(other.tid),
		"a value given as a token":        restore(w.tid, []string{address(1)}),
		"201 tokens":                      restore(w.tid, strings.Split(strings.Repeat("<EMAIL_1>,", 200)+"<EMAIL_1>", ",")),
	} {
		if state, _ := sqlError(err); err == nil || state == "42883" {
			t.Errorf("%s is not refused by the function (SQLSTATE %q)", name, state)
		}
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, other.tid); n != before {
		t.Errorf("%d rows were written for another tenant", n-before)
	}

	// The same scope name in two tenants is two scopes: a token of one is never the value of the other.
	if got := w.restored(t, "mine", "<NAME_1>"); got != "Zelmira" {
		t.Error("the first tenant does not read its own value")
	}
	if got := other.restored(t, "mine", "<NAME_1>"); got != "Ortensio" {
		t.Error("the second tenant does not read its own value")
	}
}

// T-2056: an exempt model has one audit row a day for an account and a model, and the process asks the database
// once; a row that cannot be written refuses the call.
func TestGatewayExemptModel(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	policy := obj{"kinds": []string{"email"}, "exempt_models": []string{"openai/" + smallModel}}
	a, b := g.bound(t, policy), g.bound(t, policy)
	body := bodyFor(chatPath, "scrivi a "+address(1), false)
	body["model"] = smallModel
	had := len(g.auditRows(t))
	rowsOf := func() (n int) {
		for _, row := range g.auditRows(t)[had:] {
			if strings.Contains(row, smallModel) && strings.Contains(row, a.id) {
				n++
			}
		}
		return n
	}
	for range 3 {
		r := g.call(t, a, chatPath, body)
		if r.status != 200 || r.header.Get(protectionHeader) != "exempt-model" {
			t.Fatalf("an exempt model: %d %q, header %q", r.status, r.code(), r.header.Get(protectionHeader))
		}
	}
	if !strings.Contains(g.up.last(t).body, address(1)) {
		t.Error("the exempt call did not send what the caller wrote")
	}
	if n := rowsOf(); n != 1 {
		t.Errorf("%d audit rows for three calls, want 1", n)
	}
	for _, u := range g.records(t, a, 3) {
		if word(u.Protection) != "exempt_model" {
			t.Errorf("a record says %s", word(u.Protection))
		}
	}
	g.revoke(t, "EXECUTE", "FUNCTION pandokos.pseudonymization_record_exempt_traffic")
	if r := g.call(t, a, chatPath, body); r.status != 200 {
		t.Errorf("a call of a row already written: %d %q, so the database was asked again", r.status, r.code())
	}
	before := g.up.count()
	g.unavailable(t, "an exempt call whose row cannot be written", g.call(t, b, chatPath, body), before)
}
