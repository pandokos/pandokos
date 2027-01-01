//go:build recognizer

// The measures of what the recognizer takes for personal data where there is none, and the time of a protected call of
// long texts. They are reports: the sets are made at run time from invented values, and there is no floor.

package recognizer_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
)

// tool is a set of names of tools or of members, each written as words.
type tool struct {
	name, language, country string
	names                   []string
}

// toolNames makes the sets: harmless English and Italian names, Italian names with a word that is also a first name,
// and names that hold an invented person.
func toolNames() []tool {
	cross := func(parts ...[]string) []string {
		out := []string{""}
		for _, part := range parts {
			var next []string
			for _, head := range out {
				for _, p := range part {
					next = append(next, strings.TrimSpace(head+" "+p))
				}
			}
			out = next
		}
		return out
	}
	words := strings.Fields
	english := cross(words("get list create update delete search send fetch lookup sync export import check cancel open close read write count merge"),
		words("customer order invoice ticket report account payment shipment contract product message calendar document record task event user file price stock"))
	italian := cross(words("cerca crea aggiorna elimina invia leggi conta esporta apri chiudi"),
		words("cliente ordine fattura pratica rapporto conto pagamento spedizione contratto prodotto messaggio calendario documento scheda attivita evento utente archivio prezzo magazzino richiesta listino reclamo appuntamento verbale"))
	ambiguous := cross(words("cerca crea calcola invia leggi conta apri chiudi aggiorna elimina esporta mostra"),
		words("franco rosa viola bruno bianca massimo serena"))
	people := []string{}
	for _, person := range []string{"mario rossi", "giulia conti", "paolo ferrari", "laura esposito", "andrea romano", "chiara ricci",
		"luca marino", "elena greco", "marco bruno", "sara gallo", "davide costa", "anna fontana"} {
		for _, form := range []string{"get %s invoices", "send report to %s", "list orders of %s", "call %s back"} {
			people = append(people, fmt.Sprintf(form, person))
		}
	}
	return []tool{
		{"harmless English names", "en", "GB", english},
		{"harmless Italian names", "it", "IT", italian},
		{"Italian names with a first name", "it", "IT", ambiguous},
		{"names with an invented person", "it", "IT", people},
	}
}

// identifiers makes 200 values of each set of identifier-like values; the seed is of the run.
func identifiers(r *rand.Rand) (names []string, sets map[string][]string) {
	const base32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	hexadecimal := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = "0123456789abcdef"[r.IntN(16)]
		}
		return string(b)
	}
	uuid := func(version string) string {
		return hexadecimal(8) + "-" + hexadecimal(4) + "-" + version + hexadecimal(3) + "-" + string("89ab"[r.IntN(4)]) + hexadecimal(3) + "-" + hexadecimal(12)
	}
	makers := []struct {
		name string
		make func() string
	}{
		{"UUID, version 4", func() string { return uuid("4") }},
		{"UUID, version 7", func() string { return "019" + uuid("7")[3:] }},
		{"UUID without hyphens", func() string { return strings.ReplaceAll(uuid("4"), "-", "") }},
		{"req_ and 24 hexadecimal digits", func() string { return "req_" + hexadecimal(24) }},
		{"ORD-2026-000123", func() string { return fmt.Sprintf("ORD-2026-%06d", r.IntN(1000000)) }},
		{"whole number of 10 to 13 digits", func() string {
			digits := 10 + r.IntN(4)
			low := int64(1)
			for range digits - 1 {
				low *= 10
			}
			return strconv.FormatInt(low+r.Int64N(9*low), 10)
		}},
		{"SHA-256 sum", func() string {
			sum := sha256.Sum256([]byte(hexadecimal(32)))
			return hex.EncodeToString(sum[:])
		}},
		{"26 characters of base 32", func() string {
			b := make([]byte, 26)
			for i := range b {
				b[i] = base32[r.IntN(32)]
			}
			return string(b)
		}},
		{"trace identifier, 32 and 16 digits", func() string { return hexadecimal(32) + "-" + hexadecimal(16) }},
		{"time", func() string {
			return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(r.Int64N(int64(365 * 24 * time.Hour)))).Format("2006-01-02T15:04:05Z")
		}},
		{"ten ordinary words", func() string {
			words := strings.Fields("production staging eu-west west v2 pending active default primary archived")
			return words[r.IntN(len(words))]
		}},
	}
	sets = map[string][]string{}
	for _, m := range makers {
		names = append(names, m.name)
		n := 200
		if m.name == "ten ordinary words" {
			sets[m.name] = strings.Fields("production staging eu-west west v2 pending active default primary archived")
			continue
		}
		for range n {
			sets[m.name] = append(sets[m.name], m.make())
		}
	}
	return names, sets
}

// marked asks for each text on its own, 64 a request, and says how many have a finding and how many one that a rule
// verified.
func (c *container) marked(t *testing.T, texts, kinds []string, language, country string) (found, verified int) {
	t.Helper()
	for batch := range slices.Chunk(texts, 64) {
		for _, res := range c.ask(t, batch, kinds, fields{"language": language, "country": country, "timeout_ms": 120000}) {
			if len(res.Findings) > 0 {
				found++
			}
			if slices.ContainsFunc(res.Findings, func(f finding) bool { return f.Canonical != "" }) {
				verified++
			}
		}
	}
	return found, verified
}

// resultJSON is an invented result of a tool: records with identifiers, times and a state, and no personal value.
func resultJSON(t *testing.T, r *rand.Rand, records int) (string, map[string][]string) {
	t.Helper()
	_, sets := identifiers(r)
	members := []struct{ name, set string }{
		{"id", "UUID, version 4"}, {"event_id", "UUID, version 7"}, {"request_id", "req_ and 24 hexadecimal digits"},
		{"order", "ORD-2026-000123"}, {"sequence", "whole number of 10 to 13 digits"}, {"checksum", "SHA-256 sum"},
		{"trace", "trace identifier, 32 and 16 digits"}, {"created_at", "time"}, {"updated_at", "time"}, {"state", "ten ordinary words"},
	}
	values := map[string][]string{}
	var all []map[string]string
	for range records {
		record := map[string]string{}
		for _, m := range members {
			v := sets[m.set][r.IntN(len(sets[m.set]))]
			record[m.name] = v
			values[m.name] = append(values[m.name], v)
		}
		all = append(all, record)
	}
	b, err := json.Marshal(map[string]any{"results": all})
	if err != nil {
		t.Fatal(err)
	}
	return string(b), values
}

// TestT2775Harmless is T-2775: how often a name of a tool or an identifier, asked as a text of its own, has a finding,
// and how many values of a tool result in JSON are replaced by protect. It reports and holds no floor.
func TestT2775Harmless(t *testing.T) {
	seed := uint64(time.Now().UnixNano()) // #nosec G115 -- a seed
	r := rand.New(rand.NewPCG(seed, 1))   // #nosec G404 -- values of a measure, no secret
	c := start(t, startOptions{})
	info := c.info(t)
	var text strings.Builder
	data := map[string]any{"machine": machine(), "seed": seed, "digest": info.Digest}
	fmt.Fprintf(&text, "machine: %s; seed %d\n\nnames of tools and members, asked with person alone (%% with a finding)\n%-34s %6s %9s %11s\n",
		machine(), seed, "set", "names", "as words", "as written")
	for _, set := range toolNames() {
		written := make([]string, len(set.names))
		for i, n := range set.names {
			written[i] = strings.ReplaceAll(n, " ", "_")
		}
		words, _ := c.marked(t, set.names, []string{"person"}, set.language, set.country)
		as, _ := c.marked(t, written, []string{"person"}, set.language, set.country)
		share := func(n int) float64 { return 100 * float64(n) / float64(len(set.names)) }
		fmt.Fprintf(&text, "%-34s %6d %9.1f %11.1f\n", set.name, len(set.names), share(words), share(as))
		data[set.name] = map[string]any{"names": len(set.names), "as_words": share(words), "as_written": share(as)}
	}

	names, sets := identifiers(r)
	every := info.kindsOf("IT")
	columns := []struct {
		name  string
		kinds []string
	}{{"phone", []string{"phone"}}, {"measured", measuredKinds}, {"every", every}, {"id_code", []string{"id_code"}}, {"person", []string{"person"}}}
	fmt.Fprintf(&text, "\nidentifier-like values, it and IT (%% with a finding; verified: one that a rule verified, every kind asked)\n%-36s %6s", "value", "values")
	for _, col := range columns {
		fmt.Fprintf(&text, " %9s", col.name)
	}
	fmt.Fprintf(&text, " %9s\n", "verified")
	for _, name := range names {
		values := sets[name]
		row := map[string]any{"values": len(values)}
		fmt.Fprintf(&text, "%-36s %6d", name, len(values))
		verified := 0.0
		for _, col := range columns {
			found, v := c.marked(t, values, col.kinds, "it", "IT")
			share := 100 * float64(found) / float64(len(values))
			if col.name == "every" {
				verified = 100 * float64(v) / float64(len(values))
			}
			row[col.name] = share
			fmt.Fprintf(&text, " %9.1f", share)
		}
		row["verified"] = verified
		fmt.Fprintf(&text, " %9.1f\n", verified)
		data[name] = row
	}
	c.running(t)
	report(t, "T2775", text.String(), data)
	text.Reset()
	data = map[string]any{"machine": machine(), "seed": seed}

	// A tool result, through protect, where it is one document. The measure is of what is replaced, not of the time:
	// the times of Pandokos are long enough for a busy machine.
	d := deploy(t, "  pandokos:\n    environment:\n      PANDOKOS_PSEUDONYMIZATION_PROTECT_TIMEOUT: 2m\n"+
		"      PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_REQUEST_TIMEOUT: 1m\n")
	var listed struct {
		Kinds []struct {
			Kind     string
			Listable bool
		}
	}
	if status, _, _ := d.send(http.MethodPatch, d.admin+"/settings", d.adminKey, map[string]string{"language": "it", "country": "IT"}, nil); status != http.StatusOK {
		t.Fatalf("the settings answered %d", status)
	}
	status, _, body := d.send(http.MethodGet, d.admin+"/kinds", d.adminKey, nil, nil)
	if err := json.Unmarshal([]byte(body), &listed); status != http.StatusOK || err != nil {
		t.Fatalf("the kinds: %d %v", status, err)
	}
	var all []string
	for _, k := range listed.Kinds {
		if k.Listable {
			all = append(all, k.Kind)
		}
	}
	const documents, records = 10, 5
	for _, asked := range []struct {
		name  string
		kinds []string
	}{{"measured kinds", measuredKinds}, {"every kind", all}} {
		d.policy(asked.kinds)
		replaced, total := map[string]int{}, map[string]int{}
		values := rand.New(rand.NewPCG(seed, 2)) // #nosec G404 -- the same documents for both
		for n := range documents {
			document, members := resultJSON(t, values, records)
			status, out := d.protect(fmt.Sprintf("result-%d-%d", len(asked.kinds), n), document, "", "")
			if status != http.StatusOK {
				t.Fatalf("protect of a tool result with %s: %d", asked.name, status)
			}
			var got struct{ Results []map[string]string }
			if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Results) != records {
				t.Fatalf("the protected document is not the document: %v", err)
			}
			for member, sent := range members {
				for i, v := range sent {
					total[member]++
					if got.Results[i][member] != v {
						replaced[member]++
					}
				}
			}
		}
		fmt.Fprintf(&text, "\nvalues of a tool result in JSON that protect replaced, %s (%d documents of %d records)\n", asked.name, documents, records)
		sum, of := 0, 0
		row := map[string]any{}
		for _, member := range []string{"id", "event_id", "request_id", "order", "sequence", "checksum", "trace", "created_at", "updated_at", "state"} {
			fmt.Fprintf(&text, "%-12s %3d of %3d\n", member, replaced[member], total[member])
			row[member] = replaced[member]
			sum, of = sum+replaced[member], of+total[member]
		}
		fmt.Fprintf(&text, "%-12s %3d of %3d\n", "all", sum, of)
		row["all"], row["of"] = sum, of
		data["tool result, "+asked.name] = row
	}
	report(t, "T2775-tool-result", text.String(), data)
}

// newText is n characters of invented Italian prose with names in it; no two sentences are the same, nor are two texts
// of different tags.
func newText(tag string, n int) string {
	people := []string{"Maria Bianchi", "Giulia Conti", "Paolo Ferrari", "Laura Esposito", "Andrea Romano"}
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "La signora %s chiede notizie della pratica %s-%d aperta a Ferrara il mese scorso. ", people[i%len(people)], tag, i)
	}
	return b.String()[:n]
}

// TestT2776Time is T-2776: the time of a protected model call with 1,500, 14,000 and 60,000 new characters, and of the
// same call made twice more, with the default times of Pandokos and the recognizer on two CPUs. It reports; the times
// are held to nothing.
func TestT2776Time(t *testing.T) {
	d := deploy(t, "  recognizer:\n    cpuset: \"0,1\"\n")
	// The national kinds of a policy need a country.
	if status, _, _ := d.send(http.MethodPatch, d.admin+"/settings", d.adminKey, map[string]string{"language": "it", "country": "IT"}, nil); status != http.StatusOK {
		t.Fatalf("the settings answered %d", status)
	}
	d.policy(measuredKinds)
	var text strings.Builder
	fmt.Fprintf(&text, "machine: %s; the recognizer on 2 CPUs; protect_timeout and request_timeout at their defaults\n", machine())
	data := map[string]any{"machine": machine()}
	call := func(scope, content string) (time.Duration, int) {
		t.Helper()
		began := time.Now()
		status, head, body := d.call(fakeprovider.ModelBasic, content, map[string]string{"X-Pandokos-Scope": scope})
		took := time.Since(began)
		switch {
		case status == http.StatusOK && head.Get("X-Pandokos-Protection") == "protected":
		case status == http.StatusServiceUnavailable && strings.Contains(body, "protection_unavailable"):
		default:
			t.Fatalf("a call answered %d %s", status, body)
		}
		return took, status
	}
	for _, n := range []int{1500, 14000, 60000} {
		content := newText(strconv.Itoa(n), n)
		scope := "time-" + strconv.Itoa(n)
		// The first call asks about names as new words. They are known to the scope from then on and are asked about as
		// such, so the second asks again; the third asks what the second did. A call that runs out of time is refused,
		// and made again it gets further.
		row := map[string]any{}
		for _, which := range []string{"first", "second", "third"} {
			const most = 15
			var calls []string
			var times []float64
			passed := false
			for !passed && len(calls) < most {
				took, status := call(scope, content)
				calls = append(calls, fmt.Sprintf("%.2f s (%d)", took.Seconds(), status))
				times = append(times, took.Seconds())
				passed = status == http.StatusOK
			}
			if !passed {
				t.Errorf("%d characters: the %s call did not pass in %d tries", n, which, most)
				break
			}
			fmt.Fprintf(&text, "%6d characters, %-6s call: %s\n", n, which, strings.Join(calls, ", "))
			row[which+"_s"] = times
		}
		data[strconv.Itoa(n)] = row
	}
	report(t, "T2776", text.String(), data)
}
