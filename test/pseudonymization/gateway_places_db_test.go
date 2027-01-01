package pseudonymization_test

// The language and the country of a model call, a stored policy of an earlier release, the values that the
// recognizer gives back, and two tenants that send one text: T-2770, T-2771 and T-2772.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/personal"
)

const (
	languageHeader = "X-Pandokos-Language"
	countryHeader  = "X-Pandokos-Country"
)

// twice posts a call with each header given every one of its values.
func (g *gw) twice(t testing.TB, a account, path string, body any, header http.Header) reply {
	t.Helper()
	req, err := http.NewRequestWithContext(ctxFor(t), http.MethodPost, "http://"+g.proc.Inference+path, strings.NewReader(jsonOf(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = header.Clone()
	req.Header.Set("Authorization", "Bearer "+a.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Anthropic-Version", "2023-06-01")
	res, err := g.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{res.StatusCode, res.Header, string(out)}
}

// T-2770: the two headers of a model call are read, refused when they are not what they say or given twice, and
// never forwarded, also where no policy applies. A stored policy with a kind that the recognizer does not list refuses
// the call, and nothing is written.
func TestGatewayLanguageAndCountry(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	// A gateway that reads a catalogue without one of the kinds.
	unlisted := personal.DefaultCatalogue()
	delete(unlisted.Kinds, "vehicle")
	g.rec.Catalogue(unlisted)
	g.proc = g.start(t)
	a, plain := g.bound(t, withNames()), g.account(t)
	paths := []string{chatPath, respPath, embPath, msgPath, countPath}
	notForwarded := func(t *testing.T) {
		t.Helper()
		sent := g.up.last(t).header
		if sent.Get(languageHeader) != "" || sent.Get(countryHeader) != "" {
			t.Error("a header of the language or the country was forwarded")
		}
	}
	for _, path := range paths {
		had := len(g.ai.Asked())
		// A text of its own for each path: an answer kept in memory is not asked again.
		r := g.call(t, a, path, bodyFor(path, "ciao "+path, false), scopeHeader, "placed", languageHeader, "de", countryHeader, "DE")
		g.served(t, path, r)
		notForwarded(t)
		if asked := g.ai.Asked(); len(asked) == had || asked[len(asked)-1].Language != "de" || asked[len(asked)-1].Country != "DE" {
			t.Errorf("%s: the recognizer was not asked in the language and country of the call", path)
		}
		if r := g.call(t, plain, path, bodyFor(path, "ciao", false), languageHeader, "de", countryHeader, "DE"); r.status != http.StatusOK {
			t.Errorf("%s with no policy: %d %q", path, r.status, r.code())
		}
		notForwarded(t)
		for name, header := range map[string]http.Header{
			languageHeader: {languageHeader: {"Deutsch"}},
			countryHeader:  {countryHeader: {"qzx"}},
		} {
			before := g.up.count()
			r := g.twice(t, a, path, bodyFor(path, "ciao", false), header)
			g.refusedCall(t, path+" "+name+" malformed", r, before, http.StatusBadRequest, "invalid_request")
			if !strings.Contains(r.body, name) || strings.Contains(r.body, header.Get(name)+`"`) {
				t.Errorf("%s: the refusal does not name %s alone", path, name)
			}
		}
		for name, header := range map[string]http.Header{
			languageHeader: {languageHeader: {"de", "it"}},
			countryHeader:  {countryHeader: {"DE", "IT"}},
		} {
			before := g.up.count()
			g.refusedCall(t, path+" "+name+" twice", g.twice(t, a, path, bodyFor(path, "ciao", false), header), before,
				http.StatusBadRequest, "invalid_request")
		}
	}

	old := g.bound(t, obj{"kinds": []string{"email"}, "scope_required": false, "description": "old"})
	g.super(t, `UPDATE pandokos.pseudonymization_policy SET kinds = '{vehicle}' WHERE description = 'old'`)
	written := rows(t, g.d, g.tid)
	for _, path := range paths {
		before := g.up.count()
		g.unavailable(t, path+" under a policy with a kind that is not listed",
			g.call(t, old, path, bodyFor(path, "Zelmira "+address(1), false), scopeHeader, "old-policy"), before)
	}
	for table, n := range rows(t, g.d, g.tid) {
		if n != written[table] {
			t.Errorf("%s: %d rows were written by refused calls", table, n-written[table])
		}
	}
}

// T-2771: what the recognizer gives back of a value, its canonical form and the parts of a person, and what a
// refused header or marker held, is in no log, metric, span, audit row, event, error or export.
func TestGatewayCanaryOfEveryKind(t *testing.T) {
	t.Parallel()
	collector := otlptest.New(t)
	g := newGateway(t, "PANDOKOS_TELEMETRY_OTLP_ENDPOINT="+collector.URL().String(), "PANDOKOS_TELEMETRY_METRICS_OTLP=true",
		"PANDOKOS_TELEMETRY_METRICS_EXPORT_INTERVAL=5s", "PANDOKOS_TELEMETRY_OTLP_TIMEOUT=2s")
	if r := g.send(t, http.MethodPatch, "/settings", obj{"language": "en", "country": "ES"}); r.Status != http.StatusOK {
		t.Fatalf("settings: %d %q", r.Status, r.Problem())
	}
	kinds := []string{"account", "address", "bank_account", "card", "coordinates", "date", "email", "id_code",
		"identity_document", "network_address", "organization", "person", "phone", "place", "secret", "tax_code", "url",
		"vat", "vehicle"}
	a := g.bound(t, obj{"kinds": kinds, "scope_required": false})
	marked := g.bound(t, obj{"kinds": kinds, "scope_required": false, "analyse": "marked"})

	first, family := invented("Qa"), invented("Qb")
	// The forms that the recognizer gives to the parts, which the fake of the directory does not write by itself.
	partForms := []string{strings.ToUpper(first), strings.ToUpper(family)}
	g.ai.inner.ModifyResponse = func(res *http.Response) error {
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			return err
		}
		results, _ := body["results"].([]any)
		for _, x := range results {
			result, _ := x.(map[string]any)
			findings, _ := result["findings"].([]any)
			for _, f := range findings {
				finding, _ := f.(map[string]any)
				parts, _ := finding["parts"].([]any)
				for i, p := range parts {
					part, _ := p.(map[string]any)
					part["canonical"] = partForms[i]
				}
			}
		}
		raw = []byte(jsonOf(body))
		res.Body, res.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
		res.Header.Set("Content-Length", strconv.Itoa(len(raw)))
		return nil
	}
	g.ai.Person(first+" "+family, personal.Part{Text: first, Role: "given"}, personal.Part{Text: family, Role: "family"})
	canaries := append([]string{first, family}, partForms...)
	texts := []string{first + " " + family}
	var verified string
	for _, kind := range kinds {
		if kind == "person" {
			continue
		}
		value, form := invented("Va"), invented("Fo")
		if kind == "phone" || kind == "card" {
			value, form = "39"+digits(10), "40"+digits(10)
		}
		g.ai.Canonical(kind, value, form)
		canaries, texts = append(canaries, value, form), append(texts, value)
		verified = value
	}
	text := "di " + strings.Join(texts, " poi ")

	var said []string
	r := g.call(t, a, chatPath, bodyFor(chatPath, text, false), scopeHeader, "every-kind")
	g.served(t, "every kind", r, canaries...)
	if textOf(chatPath, r) == "" {
		t.Error("no answer")
	}
	// Each value became a token: none of what was asked about is left.
	if n := len(tokensIn(strings.ReplaceAll(g.up.last(t).body, `\u003c`, "<"))); n < len(kinds) {
		t.Errorf("%d tokens for %d kinds", n, len(kinds))
	}

	refusedHeader, refusedAttribute := invented("zz"), invented("zy")
	canaries = append(canaries, refusedHeader, refusedAttribute)
	refusal := func(what string, r reply, before, status int, code string) {
		t.Helper()
		g.refusedCall(t, what, r, before, status, code)
		said = append(said, r.body, jsonOf(r.header))
	}
	before := g.up.count()
	refusal("a header", g.call(t, a, chatPath, bodyFor(chatPath, text, false), languageHeader, refusedHeader), before,
		http.StatusBadRequest, "invalid_request")
	refusal("an attribute", g.call(t, marked, chatPath, bodyFor(chatPath,
		"<<pandokos:k7f3q9:protect language="+refusedAttribute+">>x<<pandokos:k7f3q9:end>>", false), markerHeader, "k7f3q9"),
		before, http.StatusUnprocessableEntity, "content_not_protectable")
	refusal("a metadata value", g.call(t, a, chatPath, bodyFor(chatPath, "ciao", false), "X-Pandokos-Metadata-Note", verified), before,
		http.StatusUnprocessableEntity, "content_not_protectable")
	refusal("a kept part", g.call(t, a, msgPath, obj{"model": claudeModel, "max_tokens": 9, "messages": []obj{
		{"role": "assistant", "content": []obj{{"type": "thinking", "thinking": verified, "signature": ""}}}, {"role": "user", "content": "ciao"}}},
		scopeHeader, "every-kind"), before, http.StatusUnprocessableEntity, "content_not_protectable")
	g.records(t, a, 4)

	kindsOfExport := slices.Clone(tenantexport.Kinds)
	for _, m := range composition.Declared() {
		kindsOfExport = append(kindsOfExport, m.ExportKinds()...)
	}
	dir := filepath.Join(t.TempDir(), "export")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := tenantexport.Write(ctx, g.api.Client(g.owner), g.tid, dir,
		tenantexport.Options{PandokosVersion: "test", Kinds: kindsOfExport}); err != nil {
		t.Fatalf("export: %v", err)
	}
	var exported strings.Builder
	if err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		exported.Write(b)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	g.proc.Stop(t) // the spans and the metrics are all sent when the process has ended
	var signals strings.Builder
	spans, metrics := collector.Spans(), collector.Metrics()
	for _, s := range spans {
		signals.WriteString(s.String())
	}
	for _, m := range metrics {
		signals.WriteString(m.String())
	}
	if len(spans) == 0 || len(metrics) == 0 || exported.Len() == 0 {
		t.Fatalf("%d spans, %d metrics, %d bytes exported", len(spans), len(metrics), exported.Len())
	}
	all := map[string]string{"the log": g.proc.Stdout.String() + g.proc.Stderr.String() + g.api.Logs.String(),
		"the spans and metrics": signals.String(), "the audit rows": strings.Join(g.auditRows(t), "\n"),
		"the refusals": strings.Join(said, "\n"), "the export": exported.String()}
	for where, s := range all {
		s = strings.ToLower(s)
		for i, v := range canaries {
			if strings.Contains(s, strings.ToLower(v)) {
				t.Errorf("canary %d is in %s", i, where)
			}
		}
	}
	// Every column of every table, the events and the usage records among them.
	for i, v := range canaries {
		if got := found(t, g.d, v); len(got) != 0 {
			t.Errorf("canary %d is in %v", i, got)
		}
	}
}

// T-2772: two tenants and one text are two questions; the language of one does not reach the other, and a header
// that one had refused is in no record of the other.
func TestGatewayTwoTenantsOneText(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	if r := g.send(t, http.MethodPatch, "/settings", obj{"language": "it", "country": "IT"}); r.Status != http.StatusOK {
		t.Fatalf("settings: %d %q", r.Status, r.Problem())
	}
	a := g.bound(t, withNames())
	other := &gw{world: worldOn(t, g.d, g.server), ai: g.ai, up: g.up, proc: g.proc, client: g.client}
	for _, provider := range []string{"openai", "anthropic"} {
		other.api.Credential(t, other.tid, other.owner, provider, "main")
	}
	b := other.bound(t, withNames())
	g.ai.people("Zelmira")

	for _, c := range []struct {
		g                        *gw
		a                        account
		language, country, token string
	}{{g, a, "it", "IT", "<NOME_1>"}, {other, b, "", "", "<NAME_1>"}} {
		had := len(g.ai.Asked())
		c.g.served(t, "a tenant", c.g.call(t, c.a, chatPath, bodyFor(chatPath, "Zelmira attende", false), scopeHeader, "same"), "Zelmira")
		asked := g.ai.Asked()[had:]
		if len(asked) != 1 || asked[0].Language != c.language || asked[0].Country != c.country {
			t.Errorf("the recognizer was asked %+v, want one question in %q %q", asked, c.language, c.country)
		}
		if sent := strings.ReplaceAll(g.up.last(t).body, `\u003c`, "<"); !strings.Contains(strings.ReplaceAll(sent, `\u003e`, ">"), c.token) {
			t.Errorf("the request does not hold %s", c.token)
		}
	}

	refused := invented("zz")
	before := g.up.count()
	g.refusedCall(t, "a header", g.call(t, a, chatPath, bodyFor(chatPath, "ciao", false), languageHeader, refused), before,
		http.StatusBadRequest, "invalid_request")
	other.records(t, b, 1)
	for _, row := range other.auditRows(t) {
		if strings.Contains(row, refused) {
			t.Error("the header is in an audit row of the other tenant")
		}
	}
	if got := found(t, g.d, refused); len(got) != 0 {
		t.Errorf("the header is in %v", got)
	}
}
