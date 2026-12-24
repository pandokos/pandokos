// Package vaultseed gives a tenant a vault of every shape and two policies, through the commands of the built
// binary alone, for the proofs of the deletion and of the move. Every personal value is invented and made at run
// time.
package vaultseed

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/personal"
)

const module = "pseudonymization"

// Tables are the tables the module says it has, so that a table added to it is in every proof without an edit.
func Tables(tb testing.TB) []string {
	tb.Helper()
	for _, m := range composition.Declared() {
		if m.Name() == module {
			return m.Tables()
		}
	}
	tb.Fatal("the binary has no pseudonymization")
	return nil
}

// Domain is the key domain under which the module seals the values and the contents of the policies.
func Domain(tb testing.TB) vault.Domain {
	tb.Helper()
	d, err := vault.NewDomain(module, "token-vault")
	if err != nil {
		tb.Fatal(err)
	}
	return d
}

// Recognizer is a recognizer of the test: it reports as a person every place of each word it was told.
type Recognizer struct {
	URL   string
	mu    sync.Mutex
	words []string
}

// NewRecognizer starts one on a loopback address.
func NewRecognizer(tb testing.TB) *Recognizer {
	tb.Helper()
	r := &Recognizer{}
	srv := httptest.NewServer(http.HandlerFunc(r.serve))
	tb.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	r.URL = srv.URL
	return r
}

// Env makes a process of the binary ask this recognizer.
func (r *Recognizer) Env() string { return "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=" + r.URL }

// Know adds words to report.
func (r *Recognizer) Know(words ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.words = append(r.words, words...)
}

func (r *Recognizer) serve(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	var in struct{ Texts []string }
	_ = json.Unmarshal(body, &in)
	r.mu.Lock()
	words := slices.Clone(r.words)
	r.mu.Unlock()
	type span struct {
		Start int     `json:"start"`
		End   int     `json:"end"`
		Kind  string  `json:"kind"`
		Score float64 `json:"score"`
	}
	type result struct {
		Spans []span `json:"spans"`
	}
	results := []result{}
	for _, text := range in.Texts {
		spans := []span{}
		for _, word := range words {
			for from := 0; ; {
				i := strings.Index(text[from:], word)
				if i < 0 {
					break
				}
				i += from
				from = i + len(word)
				start := utf8.RuneCountInString(text[:i])
				spans = append(spans, span{start, start + utf8.RuneCountInString(word), "person", 0.9})
			}
		}
		slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.Start, b.Start) })
		results = append(results, result{spans})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"results": results,
		"model": map[string]string{"name": "test-model", "digest": "sha256:" + strings.Repeat("a", 64)}})
}

// CLI runs a command of the binary with a key file and returns what it printed; a command that fails ends the test.
type CLI func(keyFile string, args ...string) string

// Text is a text of a scope as it was given and as it was protected.
type Text struct{ Scope, Plain, Protected string }

// Vault is what Build made for one tenant.
type Vault struct {
	TenantID, Admin string
	// Live, Old and Gone are the scope that serves, the one retired into it, and the one erased whole.
	Live, Old, Gone string
	// Texts restore to what was given, under their scope.
	Texts []Text
	// Alias is a text with a word one slip from a word of Live: it was given that word's token.
	Alias Text
	// Bound is the service account bound to the policy Policy, Exempt the exempt one.
	Bound, Exempt, Policy string
	// Values are the personal values that were planted, the terms of the policies among them.
	Values []personal.Value
	// Header is the value of the header stored for the destination of the tenant's text export, a secret.
	Header string
	run    CLI
	tb     testing.TB
}

// On is the same vault reached through another installation, as after a move or a restore, for the test tb.
func (v *Vault) On(tb testing.TB, run CLI) *Vault {
	out := *v
	out.tb, out.run = tb, run
	return &out
}

// Word is an invented word that is in no list, made at run time.
func Word(prefix string) string {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return prefix + string(b)
}

func digits(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = '0' + b[i]%10
	}
	return string(b)
}

// Call runs a command of pseudonymization with a JSON body from a file and decodes its answer into out.
func (v *Vault) Call(out any, body any, words ...string) {
	v.tb.Helper()
	answer := v.run(v.Admin, append(append([]string{"pseudonymization"}, words...),
		"--tenant", v.TenantID, "--file", v.file(body), "-o", "json")...)
	if out != nil {
		if err := json.Unmarshal([]byte(answer), out); err != nil {
			v.tb.Fatalf("%s: the answer is not JSON", strings.Join(words, " "))
		}
	}
}

func (v *Vault) file(body any) string {
	v.tb.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		v.tb.Fatal(err)
	}
	path := filepath.Join(v.tb.TempDir(), "request.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		v.tb.Fatal(err)
	}
	return path
}

// Protected is the answer of a protect of one text.
type Protected struct {
	Texts []struct {
		Text string `json:"text"`
	} `json:"texts"`
	SimilarWords []struct{ Given, TakenFor string } `json:"similar_words"`
	// Policy is the name of the policy that the call was under, empty under none.
	Policy string `json:"policy"`
}

// Protect protects one text under a scope.
func (v *Vault) Protect(scope, text string) (string, Protected) {
	v.tb.Helper()
	var out Protected
	v.Call(&out, map[string]any{"scope": scope, "texts": []map[string]any{{"text": text}}}, "protect")
	if len(out.Texts) != 1 {
		v.tb.Fatalf("protect gave %d texts", len(out.Texts))
	}
	return out.Texts[0].Text, out
}

// Restore restores one text under a scope.
func (v *Vault) Restore(scope, text string) string {
	v.tb.Helper()
	var out struct {
		Texts []string `json:"texts"`
	}
	v.Call(&out, map[string]any{"scope": scope, "texts": []string{text}}, "restore")
	if len(out.Texts) != 1 {
		v.tb.Fatalf("restore gave %d texts", len(out.Texts))
	}
	return out.Texts[0]
}

// Policies runs a command of the policies or of the accounts.
func (v *Vault) Policies(args ...string) string {
	v.tb.Helper()
	return v.run(v.Admin, append(append([]string{"pseudonymization"}, args[:2]...),
		append([]string{"--tenant", v.TenantID, "-o", "json"}, args[2:]...)...)...)
}

// keep protects a text, checks that no planted value of its words stays in it, and keeps it to be restored.
func (v *Vault) keep(scope, plain string, hidden ...string) {
	v.tb.Helper()
	protected, _ := v.Protect(scope, plain)
	for _, h := range hidden {
		if strings.Contains(protected, h) {
			v.tb.Fatalf("a planted value stays in the protected text of scope %s", scope)
		}
	}
	v.Texts = append(v.Texts, Text{scope, plain, protected})
}

func (v *Vault) account(name string) string {
	v.tb.Helper()
	out := v.run(v.Admin, "service-account", "create", "--tenant", v.TenantID, "--role", "inference", "-o", "json", name)
	var a struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &a); err != nil || a.ID == "" {
		v.tb.Fatal("no identifier of the service account")
	}
	return a.ID
}

// Destination is where the tenants of Build export the text of their protected calls; nothing is called there.
const Destination = "https://collector.example.test"

// OrganizationTable is the table of the module that is the organization's, not a tenant's.
const OrganizationTable = "pseudonymization_organization_export"

// TenantTables are Tables but the organization's.
func TenantTables(tb testing.TB) []string {
	tb.Helper()
	return slices.DeleteFunc(slices.Clone(Tables(tb)), func(t string) bool { return t == OrganizationTable })
}

// SetOrganizationExport gives the organization a destination with a header, by the key of its administrator, and
// returns the value of the header.
func SetOrganizationExport(tb testing.TB, run CLI, key, organization string) string {
	tb.Helper()
	v := &Vault{tb: tb}
	header := Word("Zo")
	run(key, "organization", "pseudonymization-export", "set", "--organization", organization, "--file",
		v.file(map[string]any{"endpoint": Destination + "/organization", "headers": map[string]string{"X-Key": header}}))
	return header
}

// Build gives the tenant of the key file admin a vault of every shape: a declared person, a retired scope and its
// successor, a similar word, an entry of kind text, a scope erased whole and an erased value (so that the counter is
// past every entry), two policies with content, a bound account, an exempt one and the settings.
func Build(tb testing.TB, run CLI, rec *Recognizer, tenantID, admin string) *Vault {
	tb.Helper()
	v := &Vault{TenantID: tenantID, Admin: admin, Live: "contact-1", Old: "contact-old", Gone: "contact-gone",
		Policy: "strict", run: run, tb: tb}
	first, family := Word("Zn"), Word("Zf")
	// One letter in the middle of the declared name changed: one slip, the only kind of word that is taken for another.
	other := byte('a')
	if first[6] == other {
		other = 'b'
	}
	variant := first[:6] + string(other) + first[7:]
	retired, gone, last := Word("Zr"), Word("Zg"), Word("Zl")
	phone := "+39 33" + digits(8)
	email := strings.ToLower(Word("m")) + "@" + "example.test"
	term, otherTerm := Word("Zt"), Word("Zu")
	rec.Know(first, family, variant, retired, gone, last)
	add := func(k personal.Kind, texts ...string) {
		for _, text := range texts {
			v.Values = append(v.Values, personal.Value{Kind: k, Text: text})
		}
	}
	add(personal.Name, first, family, variant, retired, gone, last)
	add(personal.Phone, phone)
	add(personal.Labeled, phone[4:]) // the number without its prefix, as it is
	add(personal.Email, email)
	add(personal.Term, term, otherTerm)

	v.Header = Word("Zh")
	v.run(admin, "pseudonymization", "settings", "update", "--tenant", tenantID, "--file", v.file(map[string]any{"unused_retention_days": 3650,
		"export_enabled": true, "export_endpoint": Destination, "export_headers": map[string]string{"Authorization": v.Header}}))
	for name, t := range map[string]string{v.Policy: term, "second": otherTerm} {
		v.run(admin, "pseudonymization", "policy", "apply", "--tenant", tenantID, "--file", v.file(map[string]any{
			"name": name, "terms": []map[string]any{{"label": "PROJECT", "values": []string{t}}}}))
	}
	v.Bound, v.Exempt = v.account("bound"), v.account("exempt")
	v.Policies("account", "bind", "--policy", v.Policy, v.Bound)
	v.Policies("account", "exempt", v.Exempt)

	v.Call(nil, map[string]any{"scope": v.Live, "similar_words": true}, "scope", "configure")
	v.Call(nil, map[string]any{"scope": v.Live, "people": []map[string]any{{"id": "person-1",
		"names": []map[string]any{{"text": first + " " + family}}, "phones": []string{phone}, "emails": []string{email}}}}, "register")
	v.keep(v.Live, "scrive "+first+" "+family+" da "+phone+" e da "+email, first, family, phone, email)
	v.keep(v.Live, "il modulo ha "+"<NAME_"+"77> scritto a mano") // a token that the caller wrote: an entry of kind text
	protected, out := v.Protect(v.Live, "parla con "+variant+" domani")
	if len(out.SimilarWords) != 1 {
		tb.Fatalf("%d similar words, want 1", len(out.SimilarWords))
	}
	v.Alias = Text{v.Live, "parla con " + variant + " domani", protected}

	v.keep(v.Old, "nota su "+retired, retired)
	v.Call(nil, map[string]any{"scope": v.Old, "into": v.Live}, "retire")

	v.Protect(v.Gone, "nota su "+gone)
	v.Call(nil, map[string]any{"scope": v.Gone, "all": true}, "erase")

	// The last number of the names is given to a word that is then erased.
	v.Protect(v.Live, "nota su "+last)
	v.Call(nil, map[string]any{"scope": v.Live, "values": []map[string]any{{"text": last}}}, "erase")
	return v
}
