//go:build load

package load_test

// A protected call: what a policy adds to the same call without one. The recognizer of names is a stand-in that answers
// after a fixed time, so that its own speed, and its CPUs, are not in the figures.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/load/drive"
)

const (
	recognizerTime = 40 * time.Millisecond
	// The one name that the stand-in reports.
	person = "Mario Rossi"
)

// standInRecognizer speaks the recognizer's contract, version 1.
func standInRecognizer(t *testing.T) string {
	t.Helper()
	recognizerModel := map[string]string{"name": "stand-in", "digest": "sha256:" + strings.Repeat("a", 64)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"contract": "1.0", "engine": map[string]string{"name": "stand-in", "version": "1"},
			"model": recognizerModel, "languages": []string{"it"}, "kinds": []string{"person", "address"}})
	})
	mux.HandleFunc("POST /v1/analyze", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var req struct{ Texts []string }
		body, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(body, &req) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		results := []any{}
		for _, text := range req.Texts {
			spans := []any{}
			for from := 0; ; {
				i := strings.Index(text[from:], person)
				if i < 0 {
					break
				}
				at := utf8.RuneCountInString(text[:from+i]) // positions are in characters
				spans = append(spans, map[string]any{"start": at, "end": at + len(person), "kind": "person", "score": 0.9})
				from += i + len(person)
			}
			results = append(results, map[string]any{"spans": spans})
		}
		time.Sleep(time.Until(start.Add(recognizerTime)))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": recognizerModel, "results": results})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

// message is a chat message of about size characters with a value of each of the six kinds and a name, all invented.
// ref, of letters, makes it unlike any other, so that the recognizer's cache does not answer for it.
func message(size int, ref string) string {
	email := strings.Join([]string{"anna.verdi", "esempio.test"}, "@")
	s := "Pratica " + ref + ". " + person + " scrive da " + email + ", telefono +39 080 555 0101, codice fiscale RSSMRA85T10A562S, " +
		"IBAN IT60X0542811101000000123456, carta 4111 1111 1111 1111, partita IVA 12345678903. "
	const rest = "Il resto del messaggio non ha nulla da proteggere. "
	if len(s) >= size {
		return s[:size]
	}
	return (s + strings.Repeat(rest, size/len(rest)+1))[:size]
}

// letters is n written with letters.
func letters(n int) string {
	s := []byte{}
	for ; ; n = n/26 - 1 {
		s = append(s, byte('a'+n%26))
		if n < 26 {
			return string(s)
		}
	}
}

// protection is one of the accounts that the experiment compares.
type protection struct {
	variant string
	policy  map[string]any // nil: the account follows no policy
	key     string
	scope   string
	batch   *int // of the runs made so far: no two have a text in common
}

// protections are no policy, six kinds, six kinds with 20 expressions and 2,000 terms, and names.
func protections() []*protection {
	six := []string{"email", "phone", "tax_code", "iban", "card", "vat"}
	// The slowest patterns that validation accepts: two of the largest shape and eighteen small ones.
	patterns := []any{map[string]any{"label": "CASE", "expression": `(a|\pL){60}=`}}
	for i := range 19 {
		patterns = append(patterns, map[string]any{"label": "FILE", "expression": `F` + strconv.Itoa(i) + `-[0-9]{4}`})
	}
	terms := make([]string, 2000)
	for i := range terms {
		terms[i] = "term number " + strconv.Itoa(i)
	}
	return []*protection{
		{variant: "no policy"},
		{variant: "six kinds", policy: map[string]any{"name": "six", "kinds": six}},
		{variant: "six kinds, 20 expressions, 2,000 terms", policy: map[string]any{"name": "large", "kinds": six,
			"patterns": patterns, "terms": []any{map[string]any{"label": "PROJECT", "values": terms}}}},
		{variant: "names, recognizer of 40 ms", policy: map[string]any{"name": "names", "kinds": []string{"name"}}},
	}
}

// account makes the service account of a protection, its policy and its scope of 100 entries.
func (p *protection) account(t *testing.T, w *world, tn *fixture.Tenant, n int) {
	t.Helper()
	name := fmt.Sprintf("protected-%d", n)
	sa := fixture.IDOf(t, w.cli(t, tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "inference", name))
	keyFile := filepath.Join(t.TempDir(), name+".key")
	w.cli(t, tn.Admin, "key", "create", "--tenant", tn.ID, "--service-account", sa, "--key-out", keyFile)
	p.key = fixture.ReadTrim(keyFile)
	if p.policy == nil {
		return
	}
	b, err := json.Marshal(p.policy)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	w.cli(t, tn.Admin, "pseudonymization", "policy", "apply", "--tenant", tn.ID, "--file", file)
	w.cli(t, tn.Admin, "pseudonymization", "account", "bind", "--tenant", tn.ID, "--policy", p.policy["name"].(string), sa)
	// 96 declared values; with those of the message the scope holds about 100.
	p.scope = "chat-" + strconv.Itoa(n)
	var people []any
	for i := range 4 {
		var values []any
		for v := range 24 {
			values = append(values, map[string]string{"label": "TICKET", "value": "ticket-" + letters(i*24+v)})
		}
		people = append(people, map[string]any{"id": "fill-" + strconv.Itoa(i), "others": values})
	}
	body, err := json.Marshal(map[string]any{"scope": p.scope, "people": people})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+w.proc.Admin+"/v1/tenants/"+tn.ID+"/pseudonymization/people/register", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = http.Header{"Authorization": {"Bearer " + fixture.ReadTrim(tn.Admin)}, "Content-Type": {"application/json"}}
	resp, err := w.proc.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // read below
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the people of the scope: %d", resp.StatusCode)
	}
}

// calls are n callers with messages of the size, unlike one another and those of every other run, so that the
// recognizer's cache answers none of them.
func (p *protection) calls(url string, size, n int, stream bool) []drive.Caller {
	*p.batch++
	out := make([]drive.Caller, n)
	for i := range out {
		c := caller(url, p.key, chat(message(size, letters(*p.batch)+" "+letters(i)), stream))
		if p.scope != "" {
			c.Headers["X-Pandokos-Scope"] = p.scope
		}
		out[i] = c
	}
	return out
}

// mustProtect fails the test unless the gateway says that it protected a call of the account: an experiment must not
// measure an unprotected call under the name of a protected one.
func (w *world) mustProtect(t *testing.T, p *protection) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, w.through(), strings.NewReader(chat(message(200, "check"), false)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = http.Header{"Authorization": {"Bearer " + p.key}, "Content-Type": {"application/json"}, "X-Pandokos-Scope": {p.scope}}
	resp, err := w.proc.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // only the header is read
	if got := resp.Header.Get("X-Pandokos-Protection"); resp.StatusCode != http.StatusOK || got != "protected" {
		t.Fatalf("%s: status %d, protection %q", p.variant, resp.StatusCode, got)
	}
}

// protectedCall: 20 calls a second, whole and streamed, with prompts of 200 and of 6,000 characters.
func protectedCall(t *testing.T, x *experiment) {
	const period = 200 * time.Millisecond
	whole, streamed := calls(20, 30*time.Second), held(100, 5*time.Second, 30*time.Second)
	w := x.world(t, worldOptions{
		mock: []string{"-first-event", firstEvent.String(), "-period", period.String(), "-events", fmt.Sprint(x.events(streamed, period))},
		env:  []string{"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=" + standInRecognizer(t)},
	})
	tn := w.tenants.Add("protected")
	all := protections()
	batch := 0
	for i, p := range all {
		p.batch = &batch
		p.account(t, w, tn, i)
		if p.scope == "" {
			w.ready(t, p.key)
			continue
		}
		w.awaitStatus(t, w.through(), p.key, "X-Pandokos-Scope", p.scope)
		w.mustProtect(t, p)
	}
	config := map[string]string{"pseudonymization.recognizer": "stand-in of 40 ms"}
	for _, stream := range []bool{false, true} {
		for _, size := range []int{200, 6000} {
			sh, how, n := whole, "whole", 1000
			if stream {
				sh, how, n = streamed, "streamed", streamed.streams
			}
			label := func(v string) string { return fmt.Sprintf("%s, %s, %d characters", v, how, size) }
			setups := []setup{{variant: label("direct"), callers: func(int) []drive.Caller { return all[0].calls(w.direct(), size, n, stream) }}}
			for _, p := range all {
				setups = append(setups, setup{variant: label(p.variant), config: config,
					callers: func(int) []drive.Caller { return p.calls(w.through(), size, n, stream) }})
			}
			w.measure(t, sh, setups...)
		}
	}
}
