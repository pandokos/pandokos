//go:build upgrade

package upgrade

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
)

// The vault of the previous release, of every shape, made by its binary alone: its commands, its administration API
// and model calls through it. Every personal value is invented and made at run time, and what the release answered
// is kept in memory only, to be compared after an upgrade.

// seedPair is a token of a scope and the value the previous release gave for it.
type seedPair struct{ Tenant, Scope, Token, Value string }

// seedText is a text the previous release protected. Key is the inference key of the account that made the model
// call, empty for the direct operation "protect". Restored is what the release gave back for Protected.
type seedText struct{ Tenant, Scope, Key, Plain, Protected, Restored string }

// seedPolicy is a policy as it was written and as the previous release showed it, with the account bound to it.
type seedPolicy struct {
	Tenant, Name string
	Written      map[string]any
	Shown        map[string]any
	Account, Key string // the bound service account and its inference key
	ContentShown map[string]any
}

// seedV07Result is what the seed made. The tenants are those of the world, by their names in it.
type seedV07Result struct {
	Pairs []seedPair
	Texts []seedText
	// Alias is a text with a word one slip from a declared word: it got that word's token, so it does not restore
	// to what was said.
	Alias seedText
	// Gone are the tokens of a value and of a scope that were erased: they restore to nothing.
	Gone     []seedPair
	Policies []seedPolicy
	// Known are the values of the vault by what they are, to be written again in another way.
	Known map[string]string
	// Persons and Addresses are what the recognizer of the seed was told to find.
	Persons, Addresses []string
	// NotAsAsked names the shapes that the previous release could not hold, or holds and does not find.
	NotAsAsked []string
}

// The tenants of the world that the seed fills: one with a vault and policies, one with a policy and no scope.
const (
	seedTenant  = "a"
	emptyTenant = "c"
)

// newSeedWorld is a world of the previous release whose processes ask the recognizer of contract version 1.
func newSeedWorld(t *testing.T) (*world, *personal.Recognizer) {
	t.Helper()
	rec := personal.NewRecognizer(t)
	return newWorldOf(t, []string{seedTenant, emptyTenant}, rec.Env()...), rec
}

// invented is a word that is in no list, with a capital.
func invented() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = 'a' + b[i]%26
	}
	return "Z" + string(b)
}

func inventedDigits(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = '0' + b[i]%10
	}
	return string(b)
}

// seeder calls the previous release.
type seeder struct {
	t   *testing.T
	w   *world
	rec *personal.Recognizer
	res *seedV07Result
}

// vaultCall is one operation of the administration API of pseudonymization on the tenant, by its administrator; it
// fails on any answer but 200.
func vaultCall(t *testing.T, admin string, tn *tenantW, method, operation string, body any) string {
	t.Helper()
	url := "http://" + admin + "/v1/tenants/" + tn.ID + "/pseudonymization/" + operation
	status, _, out := post(t, method, url, readFileTrim(t, tn.Admin), body, nil)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("%s %s: %d %s", method, operation, status, out)
	}
	return out
}

func decode[T any](t *testing.T, body string) (out T) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("the answer is not JSON: %v", err)
	}
	return out
}

// protectedAnswer is the answer of "protect".
type protectedAnswer struct {
	Texts        []struct{ Text string }
	SimilarWords []struct{ Given string } `json:"similar_words"`
}

func directProtect(t *testing.T, admin string, tn *tenantW, scope, text string) (string, protectedAnswer) {
	t.Helper()
	out := decode[protectedAnswer](t, vaultCall(t, admin, tn, http.MethodPost, "protect",
		map[string]any{"scope": scope, "texts": []any{map[string]string{"text": text}}}))
	if len(out.Texts) != 1 {
		t.Fatalf("protect gave %d texts", len(out.Texts))
	}
	return out.Texts[0].Text, out
}

func directRestore(t *testing.T, admin string, tn *tenantW, scope string, texts ...string) []string {
	t.Helper()
	out := decode[struct{ Texts []string }](t, vaultCall(t, admin, tn, http.MethodPost, "restore",
		map[string]any{"scope": scope, "texts": texts}))
	if len(out.Texts) != len(texts) {
		t.Fatalf("restore gave %d texts for %d", len(out.Texts), len(texts))
	}
	return out.Texts
}

// modelCall sends one text to the model that answers with the tokens it received, and returns what the provider
// received, the answer to the caller and the protection header.
func modelCall(t *testing.T, w *world, key, scope, text string) (sent, answer, protection string) {
	t.Helper()
	before := len(w.up.Requests())
	status, head, body := post(t, http.MethodPost, w.url()+"/openai/v1/chat/completions", key,
		map[string]any{"model": fakeprovider.ModelTokens, "messages": []any{map[string]string{"role": "user", "content": text}}},
		map[string]string{"User-Agent": fakeprovider.ModelTokens, "X-Pandokos-Scope": scope})
	if status != http.StatusOK {
		t.Fatalf("a model call answered %d %s", status, body)
	}
	requests := w.up.Requests()[before:]
	if len(requests) != 1 {
		t.Fatalf("the provider received %d requests for one call", len(requests))
	}
	var in struct{ Messages []struct{ Content string } }
	if err := json.Unmarshal(requests[0].Body, &in); err != nil || len(in.Messages) != 1 {
		t.Fatalf("the request to the provider: %v", err)
	}
	return in.Messages[0].Content, body, head.Get("X-Pandokos-Protection")
}

func (s *seeder) call(method, operation string, body any) string {
	s.t.Helper()
	return vaultCall(s.t, s.w.proc.Admin, s.w.tenants[seedTenant], method, operation, body)
}

// protect keeps a text protected by the direct operation, under the default policy of the tenant.
func (s *seeder) protect(scope, plain string, hidden ...string) seedText {
	s.t.Helper()
	protected, _ := directProtect(s.t, s.w.proc.Admin, s.w.tenants[seedTenant], scope, plain)
	return s.keep(scope, "", plain, protected, hidden)
}

func (s *seeder) keep(scope, key, plain, protected string, hidden []string) seedText {
	s.t.Helper()
	for i, h := range hidden {
		if strings.Contains(protected, h) {
			s.t.Fatalf("scope %s: the value %d of a text stays in it", scope, i)
		}
	}
	x := seedText{Tenant: seedTenant, Scope: scope, Key: key, Plain: plain, Protected: protected,
		Restored: directRestore(s.t, s.w.proc.Admin, s.w.tenants[seedTenant], scope, protected)[0]}
	s.res.Texts = append(s.res.Texts, x)
	return x
}

func (s *seeder) person(words ...string) {
	for _, x := range words {
		s.rec.Person(x)
		s.res.Persons = append(s.res.Persons, x)
	}
}

func (s *seeder) address(text string) {
	s.rec.Address(text)
	s.res.Addresses = append(s.res.Addresses, text)
}

// policy writes a policy of a tenant and binds a new service account to it.
func (s *seeder) policy(tenant, name string, written map[string]any) {
	s.t.Helper()
	t, w, tn := s.t, s.w, s.w.tenants[tenant]
	vaultCall(t, w.proc.Admin, tn, http.MethodPut, "policies/"+name, written)
	account := idOf(t, w.cli(tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "inference", "seed-"+name))
	keyFile := filepath.Join(t.TempDir(), name+".key")
	w.cli(tn.Admin, "key", "create", "--tenant", tn.ID, "--service-account", account, "--key-out", keyFile)
	key := readFile(t, keyFile)
	w.inst.Canaries.Add(key)
	vaultCall(t, w.proc.Admin, tn, http.MethodPut, "accounts/"+account, map[string]string{"policy": name})
	s.res.Policies = append(s.res.Policies, seedPolicy{Tenant: tenant, Name: name, Written: written, Account: account, Key: key,
		Shown:        decode[map[string]any](t, vaultCall(t, w.proc.Admin, tn, http.MethodGet, "policies/"+name, nil)),
		ContentShown: decode[map[string]any](t, vaultCall(t, w.proc.Admin, tn, http.MethodGet, "policies/"+name+"/content", nil))})
}

func (s *seeder) keyOf(policy string) string {
	s.t.Helper()
	i := slices.IndexFunc(s.res.Policies, func(p seedPolicy) bool { return p.Name == policy })
	if i < 0 {
		s.t.Fatalf("no policy %s", policy)
	}
	return s.res.Policies[i].Key
}

// called keeps a text protected by a model call of the account bound to the policy, once the binding is in force.
func (s *seeder) called(policy, scope, plain string, hidden ...string) {
	s.t.Helper()
	key := s.keyOf(policy)
	testutil.Eventually(s.t, 30*time.Second, "the binding to "+policy+" to be in force", func() bool {
		_, _, protection := modelCall(s.t, s.w, key, "probe", "scrive oggi")
		return protection == "protected"
	})
	protected, _, protection := modelCall(s.t, s.w, key, scope, plain)
	if protection != "protected" {
		s.t.Fatalf("a call under %s is not protected: %q", policy, protection)
	}
	s.keep(scope, key, plain, protected, hidden)
}

var reSeedToken = regexp.MustCompile(`<[A-Z]{2,16}_[0-9]+(?::[A-Z]{2,16}_[0-9]+(?: [A-Z]{2,16}_[0-9]+)*)?>`)

// values are the pairs the release lists for a scope, by its export of the values of the vault.
func (s *seeder) values(scope string) (out []seedPair) {
	s.t.Helper()
	body := s.call(http.MethodPost, "values/export", map[string]any{"scopes": []string{scope}})
	lines := bufio.NewScanner(strings.NewReader(body))
	for lines.Scan() {
		v := decode[struct{ Scope, Token, Value string }](s.t, lines.Text())
		out = append(out, seedPair{seedTenant, v.Scope, v.Token, v.Value})
	}
	return out
}

// collect fills Pairs with every token of the scopes: those of the export, and those that stand in a protected
// text, which can be written in another language or be the token of a person.
func (s *seeder) collect(scopes ...string) {
	s.t.Helper()
	tn := s.w.tenants[seedTenant]
	for _, scope := range scopes {
		pairs := map[string]string{}
		for _, p := range s.values(scope) {
			pairs[p.Token] = p.Value
		}
		var written []string
		for _, x := range append(slices.Clone(s.res.Texts), s.res.Alias) {
			if x.Scope == scope {
				written = append(written, reSeedToken.FindAllString(x.Protected, -1)...)
			}
		}
		if len(written) > 0 {
			for i, v := range directRestore(s.t, s.w.proc.Admin, tn, scope, written...) {
				pairs[written[i]] = v
			}
		}
		for _, token := range slices.Sorted(maps.Keys(pairs)) {
			s.res.Pairs = append(s.res.Pairs, seedPair{seedTenant, scope, token, pairs[token]})
		}
	}
}

// The scopes of the seed that live.
var seedScopes = []string{"people", "found", "italian", "similar"}

// seedV07 gives the world of the previous release a vault of every shape. The processes of the world ask rec.
func seedV07(t *testing.T, w *world, rec *personal.Recognizer) *seedV07Result {
	t.Helper()
	s := &seeder{t: t, w: w, rec: rec, res: &seedV07Result{Known: map[string]string{}}}
	known := s.res.Known
	w.cli(w.admin, "model", "create", "--availability", "all", "openai/"+fakeprovider.ModelTokens)

	// The values. The generators of the canaries give those with a check digit, and an address with a comma.
	declared, found := personal.For(seedTenant, "declared"), personal.For(seedTenant, "found")
	known["name"] = invented() + " " + invented()
	known["given"], known["family"] = invented(), invented()
	known["particle given"], known["particle family"] = invented(), "De "+invented()
	known["nickname"] = invented()
	known["phone prefixed"] = "+39 342 " + inventedDigits(3) + " " + inventedDigits(4)
	known["phone bare"] = "347 " + inventedDigits(3) + " " + inventedDigits(4)
	known["phone foreign"] = "+33 6 " + inventedDigits(2) + " " + inventedDigits(2) + " " + inventedDigits(2) + " " + inventedDigits(2)
	mailbox, domain := strings.ToLower(invented()), strings.ToLower(invented())+".example"
	known["email dotted"] = mailbox[:4] + "." + mailbox[4:] + "@" + domain
	known["email plain"] = mailbox + "@" + domain
	known["address"] = declared.Value(personal.Address).Text
	known["iban"] = declared.Value(personal.IBAN).Text
	known["tax code"] = declared.Value(personal.TaxCode).Text
	known["card"] = found.Value(personal.Card).Text
	known["vat"] = found.Value(personal.VAT).Text
	known["project"] = "Aurora" + invented()
	known["project capitals"] = strings.ToUpper(known["project"])
	known["date"] = "3 aprile 19" + inventedDigits(2)
	seven := inventedDigits(7)
	known["slashed"], known["joined"] = seven[:2]+"/"+seven[2:4]+" "+seven[4:], seven
	number := inventedDigits(7)
	known["code slashed"], known["code joined"] = number[:2]+"/"+number[2:4]+" "+number[4:], number
	known["term"] = found.Value(personal.Term).Text
	known["allowed"] = found.Value(personal.Allowed).Text
	known["practice"] = found.Value(personal.Match).Text

	// Two tenants' policies. "every" is the default, so the direct operations of the administrator are under it.
	s.policy(seedTenant, "every", map[string]any{"default": true,
		"kinds":    []string{"email", "phone", "tax_code", "iban", "card", "vat", "name", "address"},
		"patterns": []any{map[string]string{"label": "PRACTICE", "expression": found.Literal + "-[0-9]{6}"}},
		"allow":    []string{known["allowed"]}})
	s.policy(seedTenant, "names", map[string]any{"kinds": []string{"name"}})
	s.policy(seedTenant, "nothing", map[string]any{"kinds": []string{}})
	s.policy(seedTenant, "always", map[string]any{"ordinary_words": "always"})
	s.policy(seedTenant, "italian", map[string]any{"labels": "it"})
	s.policy(seedTenant, "coded", map[string]any{"kinds": []string{},
		"terms": []any{map[string]any{"label": "CODE", "values": []string{known["term"]}}}})
	s.policy(emptyTenant, "lonely", map[string]any{"default": true, "kinds": []string{"email", "phone"}})

	// The declared people.
	register := func(scope string, people ...map[string]any) {
		s.call(http.MethodPost, "people/register", map[string]any{"scope": scope, "people": people})
	}
	other := func(label, value string) map[string]string { return map[string]string{"label": label, "value": value} }
	register("people",
		map[string]any{"id": "person-1", "names": []any{map[string]string{"text": known["name"]}},
			"phones": []string{known["phone prefixed"]}, "emails": []string{known["email dotted"], known["email plain"]},
			"addresses": []string{known["address"]}, "ibans": []string{known["iban"]}, "tax_codes": []string{known["tax code"]}},
		map[string]any{"id": "person-2", "names": []any{map[string]string{"given": known["given"], "family": known["family"]}},
			"phones": []string{known["phone bare"], known["phone foreign"]},
			"others": []any{other("PROJECT", known["project"]), other("PROJECT", known["project capitals"]), other("DATE", known["date"])}},
		map[string]any{"id": "person-3",
			"names": []any{map[string]string{"given": known["particle given"], "family": known["particle family"]},
				map[string]string{"text": known["nickname"]}},
			"phones":    []string{known["slashed"], known["joined"]},
			"tax_codes": []string{known["code slashed"], known["code joined"]}})

	// Texts of the declared values, by "protect" and by a model call.
	s.protect("people", "Ha chiamato "+known["name"]+" dal "+known["phone prefixed"]+", scrive da "+known["email dotted"]+
		" e da "+known["email plain"]+".", known["name"], known["phone prefixed"], known["email dotted"], known["email plain"])
	s.protect("people", "Abita in "+known["address"]+"; conto "+known["iban"]+", codice "+known["tax code"]+".",
		known["address"], known["iban"], known["tax code"])
	s.protect("people", known["given"]+" "+known["family"]+" ("+known["phone bare"]+", "+known["phone foreign"]+") segue "+
		known["project"]+" e "+known["project capitals"]+" dal "+known["date"]+".",
		known["given"], known["family"], known["phone bare"], known["phone foreign"], known["project"], known["project capitals"], known["date"])
	// A code with a slash is a row of its own, and the previous release does not find it in a text: it cuts a code at
	// spaces, dots and hyphens only.
	particle := s.protect("people", known["particle given"]+" "+known["particle family"]+", detta "+known["nickname"]+", pratica "+
		known["code slashed"]+" e "+known["code joined"]+".",
		known["particle given"], known["particle family"], known["nickname"], known["code joined"])
	if !strings.Contains(particle.Protected, known["code slashed"]) {
		t.Fatal("the previous release found the code with a slash")
	}
	s.protect("people", "il modulo ha <NAME_"+"77> scritto a mano")

	// Texts of what the patterns and the recognizer of the previous release find.
	foundName, foundAddress := invented()+" "+invented(), "via "+invented()+" 7, "+invented()
	s.person(foundName)
	s.address(foundAddress)
	s.protect("found", "Scrive "+foundName+" da "+foundAddress+": "+found.Value(personal.Email).Text+", tel "+
		found.Value(personal.Phone).Text+", codice fiscale "+found.Value(personal.TaxCode).Text+", IBAN "+
		found.Value(personal.IBAN).Text+", carta "+known["card"]+", VAT "+known["vat"]+", "+known["practice"]+
		". Saluti da "+known["allowed"]+".",
		foundName, foundAddress, found.Value(personal.Email).Text, found.Value(personal.Phone).Text, found.Value(personal.TaxCode).Text,
		found.Value(personal.IBAN).Text, known["card"], known["vat"], known["practice"])

	// A model call under each policy that has an account.
	s.called("every", "people", "Richiamare "+known["name"]+" al "+known["phone prefixed"]+".", known["name"], known["phone prefixed"])
	s.called("names", "people", "Richiamare "+known["nickname"]+".", known["nickname"])
	s.called("nothing", "people", "Confermare "+known["email plain"]+".", known["email plain"])
	s.called("always", "people", "Passa "+known["family"]+" domani.", known["family"])
	s.called("coded", "people", "Avanza "+known["term"]+".", known["term"])
	italianName := invented()
	s.person(italianName)
	italianPhone := "+39 348 " + inventedDigits(3) + " " + inventedDigits(4)
	s.called("italian", "italian", "Sono "+italianName+", tel "+italianPhone+".", italianName, italianPhone)

	// A word taken for another.
	declaredWord, family := invented(), invented()
	letter := byte('a')
	if declaredWord[5] == letter {
		letter = 'b'
	}
	variant := declaredWord[:5] + string(letter) + declaredWord[6:]
	s.person(variant)
	s.call(http.MethodPost, "scopes/configure", map[string]any{"scope": "similar", "similar_words": true})
	register("similar", map[string]any{"id": "person-1", "names": []any{map[string]string{"text": declaredWord + " " + family}}})
	s.protect("similar", "Parla "+declaredWord+" "+family+".", declaredWord, family)
	said := "Ha scritto il signor " + variant + "."
	protected, answer := directProtect(t, w.proc.Admin, w.tenants[seedTenant], "similar", said)
	if len(answer.SimilarWords) != 1 {
		t.Fatalf("%d similar words, want 1", len(answer.SimilarWords))
	}
	s.res.Alias = seedText{Tenant: seedTenant, Scope: "similar", Plain: said, Protected: protected,
		Restored: directRestore(t, w.proc.Admin, w.tenants[seedTenant], "similar", protected)[0]}

	// A value erased, and a scope erased whole.
	erased, whole := invented(), invented()
	s.person(erased, whole)
	gone := func(scope, word string) {
		t.Helper()
		p, _ := directProtect(t, w.proc.Admin, w.tenants[seedTenant], scope, "nota su "+word)
		tokens := reSeedToken.FindAllString(p, -1)
		if len(tokens) != 1 {
			t.Fatalf("%d tokens in the text of a value to erase", len(tokens))
		}
		s.res.Gone = append(s.res.Gone, seedPair{seedTenant, scope, tokens[0], word})
	}
	gone("found", erased)
	s.call(http.MethodPost, "erase", map[string]any{"scope": "found", "values": []any{map[string]string{"text": erased}}})
	gone("erased", whole)
	s.call(http.MethodPost, "erase", map[string]any{"scope": "erased", "all": true})

	s.collect(seedScopes...)

	s.res.NotAsAsked = []string{
		// A phone is keyed by its digits: the writing with a slash and the one without are one row.
		"phone slashed and joined: one row",
		"code with a slash: a row that no text finds",
	}
	return s.res
}

// seedRows are the rows of the vault that the seed expects, by scope, kind and label.
var seedRows = map[string]int{
	// The name as one text 2; given and family 2; particle 2; nickname 1.
	"people/name": 7,
	// Prefixed, bare, foreign, and one for the slashed and the joined writing.
	"people/phone":   4,
	"people/email":   2,
	"people/address": 1,
	"people/iban":    1,
	// The tax code, and the two writings of a code that differ by a slash.
	"people/tax_code":      3,
	"people/other:PROJECT": 2,
	"people/other:DATE":    1,
	"people/other:CODE":    1,
	"people/text":          1,

	"found/name":           2,
	"found/address":        1,
	"found/email":          1,
	"found/phone":          1,
	"found/tax_code":       1,
	"found/iban":           1,
	"found/card":           1,
	"found/vat":            1,
	"found/other:PRACTICE": 1,

	"italian/name":  1,
	"italian/phone": 1,

	// The two declared words and the word taken for the first.
	"similar/name": 3,
}

// TestSeedV07OnV07 is the control of the proof on a vault of the previous release: on that release itself every
// token restores to its value, the same text is protected the same way again, the rows are those expected and the
// erased tokens give nothing. It passes before anything of this release touches the database.
func TestSeedV07OnV07(t *testing.T) {
	t.Parallel()
	w, rec := newSeedWorld(t)
	seed := seedV07(t, w, rec)
	admin := w.proc.Admin

	if len(seed.Pairs) == 0 || len(seed.Texts) == 0 {
		t.Fatal("the seed kept nothing")
	}
	for i, p := range seed.Pairs {
		if got := directRestore(t, admin, w.tenants[p.Tenant], p.Scope, p.Token)[0]; got != p.Value || got == p.Token {
			t.Errorf("pair %d: %s of scope %s does not restore to its value", i, p.Token, p.Scope)
		}
	}
	for i, x := range seed.Texts {
		if x.Restored != x.Plain {
			t.Errorf("text %d of scope %s does not restore to what was said", i, x.Scope)
		}
		var again string
		if x.Key == "" {
			again, _ = directProtect(t, admin, w.tenants[x.Tenant], x.Scope, x.Plain)
		} else {
			var answer string
			again, answer, _ = modelCall(t, w, x.Key, x.Scope, x.Plain)
			for _, tok := range reSeedToken.FindAllString(again, -1) {
				if strings.Contains(answer, tok) {
					t.Errorf("text %d: the answer of the model call holds %s", i, tok)
				}
			}
		}
		if again != x.Protected {
			t.Errorf("text %d of scope %s is protected in another way: %s, was %s", i, x.Scope, again, x.Protected)
		}
	}
	if x := seed.Alias; x.Restored == x.Plain {
		t.Error("the word taken for another restores to what was said")
	}
	if again, _ := directProtect(t, admin, w.tenants[seed.Alias.Tenant], seed.Alias.Scope, seed.Alias.Plain); again != seed.Alias.Protected {
		t.Error("the word taken for another gets another token")
	}
	for i, p := range seed.Gone {
		if got := directRestore(t, admin, w.tenants[p.Tenant], p.Scope, p.Token)[0]; got != p.Token {
			t.Errorf("erased token %d restores", i)
		}
	}

	var scopes int
	if err := w.db.Super(t).QueryRow(testCtx(), `SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid`,
		w.tenants[emptyTenant].ID).Scan(&scopes); err != nil || scopes != 0 {
		t.Errorf("the tenant with a policy alone has %d scopes (%v)", scopes, err)
	}

	// The shapes of the tokens that an upgrade has to keep reading.
	all := ""
	for _, p := range seed.Pairs {
		all += p.Token + "\n"
	}
	for _, prefix := range []string{"<PERSON_", "<NAME_", "<SURNAME_", "<NOME_", "<TELEFONO_", "<PHONE_", "<EMAIL_", "<ADDRESS_",
		"<IBAN_", "<TAXCODE_", "<CARD_", "<VAT_", "<TEXT_", "<PROJECT_", "<DATE_", "<CODE_", "<PRACTICE_"} {
		if !strings.Contains(all, prefix) {
			t.Errorf("no token %s in the seed", prefix)
		}
	}

	rows, err := w.db.Super(t).Query(testCtx(), `SELECT t.id::text, s.name, e.kind, e.label, count(*)::int
		FROM pandokos.pseudonymization_entry e
		JOIN pandokos.pseudonymization_scope s ON s.tenant_id = e.tenant_id AND s.id = e.scope_id
		JOIN pandokos.tenant t ON t.id = e.tenant_id
		GROUP BY 1, 2, 3, 4`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]int{}
	for rows.Next() {
		var tenant, scope, kind, label string
		var n int
		if err := rows.Scan(&tenant, &scope, &kind, &label, &n); err != nil {
			t.Fatal(err)
		}
		if tenant != w.tenants[seedTenant].ID {
			t.Errorf("the tenant with a policy alone has rows in scope %s", scope)
		}
		if label != "" {
			kind += ":" + label
		}
		got[scope+"/"+kind] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, seedRows) {
		for _, k := range slices.Sorted(maps.Keys(got)) {
			if got[k] != seedRows[k] {
				t.Errorf("rows of %s: %d, want %d", k, got[k], seedRows[k])
			}
		}
		for k := range seedRows {
			if _, ok := got[k]; !ok {
				t.Errorf("rows of %s: none, want %d", k, seedRows[k])
			}
		}
	}
}
