//go:build load

package load_test

// A protected call: what a policy adds to the same call without one. The recognizer of names is a stand-in that answers
// after a fixed time, so that its own speed, and its CPUs, are not in the figures.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/personal"
)

const (
	recognizerTime = 40 * time.Millisecond
	// The one person of the messages, who is also declared in every scope.
	person = "Mario Rossi"
)

// standInRecognizer is the shared fake of a recognizer, told the values of message, whose answers about texts are
// recognizerTime late.
func standInRecognizer(t *testing.T) string {
	t.Helper()
	fake := personal.NewRecognizer(t)
	fake.Person(person, personal.Part{Text: "Mario", Role: "given"}, personal.Part{Text: "Rossi", Role: "family"})
	fake.Canonical("email", emailAddress(), emailAddress())
	for _, v := range [][3]string{
		{"phone", phone, "+390805550101"}, {"tax_code", taxCode, taxCode}, {"bank_account", account, account},
		{"card", card, "4111111111111111"}, {"vat", vat, vat},
	} {
		fake.Canonical(v[0], v[1], v[2])
	}
	_, address, _ := strings.Cut(fake.Env()[0], "=")
	target, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	forward := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			time.Sleep(recognizerTime)
		}
		forward.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// The other values of message, all invented.
const (
	phone   = "+39 080 555 0101"
	taxCode = "RSSMRA85T10A562S"
	account = "IT60X0542811101000000123456"
	card    = "4111 1111 1111 1111"
	vat     = "12345678903"
)

func emailAddress() string { return strings.Join([]string{"anna.verdi", "esempio.test"}, "@") }

// message is a chat message of about size characters with a value of each of six kinds and a name, all invented.
// ref, of letters, makes it unlike any other, so that the recognizer's cache does not answer for it.
func message(size int, ref string) string {
	s := "Pratica " + ref + ". " + person + " scrive da " + emailAddress() + ", telefono " + phone + ", codice fiscale " + taxCode +
		", IBAN " + account + ", carta " + card + ", partita IVA " + vat + ". "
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

// protections are no policy, known people with no kinds, six kinds and the person, and the same with 20
// expressions and 2,000 terms.
func protections() []*protection {
	kinds := []string{"email", "phone", "tax_code", "bank_account", "card", "vat", "person"}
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
		{variant: "known people, no kinds", policy: map[string]any{"name": "known", "kinds": []string{}}},
		{variant: "kinds, recognizer of 40 ms", policy: map[string]any{"name": "kinds", "kinds": kinds}},
		{variant: "kinds, 20 expressions, 2,000 terms, recognizer of 40 ms", policy: map[string]any{"name": "large",
			"kinds": kinds, "patterns": patterns, "terms": []any{map[string]any{"label": "PROJECT", "values": terms}}}},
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
	// The person of the messages and 96 other declared values: the scope holds about 100.
	p.scope = "chat-" + strconv.Itoa(n)
	people := []any{map[string]any{"id": "contact", "names": []any{map[string]string{"given": "Mario", "family": "Rossi"}},
		"emails": []string{emailAddress()}, "phones": []string{phone}}}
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
	// The national kinds need a country.
	settings := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settings, []byte(`{"language":"it","country":"IT"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w.cli(t, tn.Admin, "pseudonymization", "settings", "update", "--tenant", tn.ID, "--file", settings)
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
