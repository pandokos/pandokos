package live

// The second half of the proof of the measure without a key: the same code against the fake provider, which
// answers with the tokens it received.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
)

func environment(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func fakeSettings(t *testing.T, more map[string]string) settings {
	t.Helper()
	env := map[string]string{"PANDOKOS_LIVE_PROVIDER": "fake", "PARALLEL_ANTHROPIC": "4", "PARALLEL_OPENAI": "4"}
	for k, v := range more {
		env[k] = v
	}
	s, err := settingsFrom(environment(env), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Without the keys, the prices and the caps nothing starts, and no error quotes a value.
func TestSettingsSpendNothingByDefault(t *testing.T) {
	key := "key-" + strings.Repeat("k", 12)
	full := map[string]string{
		"ANTHROPIC_API_KEY": key, "OPENAI_API_KEY": key,
		"PRICE_ANTHROPIC": "0.10 0.50", "PRICE_OPENAI": "0.10 0.50", "CAP_ANTHROPIC": "5", "CAP_OPENAI": "3",
	}
	s, err := settingsFrom(environment(full), "root")
	if err != nil || s.fake || s.dir != filepath.Join("root", "local", "live") || s.caps[OpenAI] != 3 || s.prices[Anthropic].Out != 0.5 {
		t.Fatalf("%+v %v", s.caps, err)
	}
	for name := range full {
		env := map[string]string{}
		for k, v := range full {
			if k != name {
				env[k] = v
			}
		}
		if _, err := settingsFrom(environment(env), "root"); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("without %s: %v", name, err)
		}
	}
	for name, v := range map[string]string{"CAP_ANTHROPIC": "5.01", "CAP_OPENAI": "0", "PRICE_OPENAI": "0.10", "PRICE_ANTHROPIC": "0 0.5",
		"LIVE_CASES": "0", "PARALLEL_ANTHROPIC": "99", "PARALLEL_OPENAI": "0", "RPM_ANTHROPIC": "0", "RPM_OPENAI": "x",
		"ITPM_ANTHROPIC": "500", "OTPM_ANTHROPIC": "3999", "TPM_OPENAI": "-1", "PANDOKOS_LIVE_PROVIDER": "Fake"} {
		env := map[string]string{name: v}
		for k, x := range full {
			if k != name {
				env[k] = x
			}
		}
		_, err := settingsFrom(environment(env), "root")
		if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), key) {
			t.Errorf("%s=%s: %v", name, v, err)
		}
	}
	// The fake needs nothing, reads no key and keeps its own ledger.
	s, err = settingsFrom(environment(map[string]string{"PANDOKOS_LIVE_PROVIDER": "fake", "OPENAI_API_KEY": key}), "root")
	if err != nil || s.keys[OpenAI] != fixtures.CanaryProviderKey || s.dir != filepath.Join("root", "local", "live-fake") {
		t.Errorf("fake: %v", err)
	}
}

// The full run, at the prices of the earlier trials, fits the caps before any call, and half of each arm streams.
func TestTheFullRunFitsTheCaps(t *testing.T) {
	jobs, total, err := jobsOf(0)
	if err != nil {
		t.Fatal(err)
	}
	ways := map[string]int{}
	for _, j := range jobs {
		ways[armKey(j)]++
		if j.stream {
			ways[armKey(j)+" streamed"]++
		}
		ways[armKey(j)+" "+j.protocol]++
	}
	for _, c := range []struct {
		arm, model string
		cases      int
	}{{"prose", "claude-haiku-5-5", 602}, {"prose", "gpt-6-luna", 602}, {"tools", "claude-haiku-5-5", 480}, {"tools", "gpt-6-luna", 480}} {
		k := c.arm + " " + c.model
		if ways[k] != c.cases || total[c.arm] != c.cases || 2*ways[k+" streamed"] != c.cases {
			t.Errorf("%s: %d cases, %d streamed", k, ways[k], ways[k+" streamed"])
		}
		if c.model == "gpt-6-luna" {
			if chat, resp := ways[k+" "+chatProtocol], ways[k+" "+responsesProtocol]; chat+resp != c.cases || chat-resp > 20 || resp-chat > 20 {
				t.Errorf("%s: %d chat, %d responses", k, chat, resp)
			}
		}
	}
	s := settings{dir: t.TempDir(), prices: map[string]Price{Anthropic: {0.10, 0.50}, OpenAI: {0.10, 0.50}},
		caps: map[string]float64{Anthropic: CapAnthropic, OpenAI: CapOpenAI}}
	r, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.worstCase(t, jobs); err != nil {
		t.Errorf("the full run: %v", err)
	}
	// With output at twice the price it does not fit, and it is refused before anything starts.
	r.ledgers[OpenAI], err = OpenLedger(filepath.Join(s.dir, "spend.jsonl"), OpenAI, CapOpenAI, Price{0.10, 1.00})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.worstCase(t, jobs); !errors.Is(err, ErrOverCap) {
		t.Errorf("over the cap: %v", err)
	}
}

// personal values of the cases, as they may not reach the provider.
func checkNothingInClear(t *testing.T, jobs []job, up *fakeprovider.Server) {
	t.Helper()
	var values []string
	for _, j := range jobs {
		for _, p := range j.c.People {
			for _, list := range [][]string{p.Emails, p.Phones, p.Addresses} {
				values = append(values, list...)
			}
			for _, n := range p.Names {
				values = append(values, n.Family, n.Given+" "+n.Family)
			}
		}
	}
	all := &strings.Builder{}
	for _, req := range up.Requests() {
		all.Write(req.Body)
		all.WriteByte('\n')
	}
	seen := map[string]bool{}
	for _, v := range values {
		if !seen[v] && regexp.MustCompile(`(^|[^\pL])`+regexp.QuoteMeta(v)+`($|[^\pL])`).MatchString(all.String()) {
			t.Errorf("the provider received %q", v)
		}
		seen[v] = true
	}
}

// T-2096, second half: the program against the fake provider reports no altered answer, and one in each arm that
// holds the case when the fake alters it.
func TestLiveAgainstTheFake(t *testing.T) {
	dbtest.Require(t)
	const altered = "tools/2000/search, then answer"
	for name, alter := range map[string]string{"as sent": "", "one case altered": altered} {
		t.Run(name, func(t *testing.T) {
			up := fakeprovider.New(t)
			s := fakeSettings(t, map[string]string{"LIVE_CASES": "16"})
			s.alter = alter
			arms := measure(t, s, up)
			if len(arms) != 4 {
				t.Fatalf("%d arms", len(arms))
			}
			for _, a := range arms {
				bad, refused := a.counts()
				want := 0
				if alter != "" && a.Name == "tools" {
					want = 2 // both answers of that case
				}
				// The second answer of the two cases with a search makes 20 of 16 cases.
				answers := map[string]int{"prose": 16, "tools": 20}[a.Name]
				if a.Done != 16 || len(a.Answers) != answers || bad != want || refused != 0 || a.Outcome() != "not complete" {
					t.Errorf("%s %s: %d cases, %d answers, %d altered, %d refused", a.Name, a.Model, a.Done, len(a.Answers), bad, refused)
				}
				for _, j := range a.Answers {
					if j.Altered && (j.Case != alter || j.NotRestored == 0) {
						t.Errorf("%s: %+v", j.Case, j.Verdict)
					}
				}
			}
			jobs, _, err := jobsOf(s.cases)
			if err != nil {
				t.Fatal(err)
			}
			checkNothingInClear(t, jobs, up)
			// The product is asked for the two real models, on each of their operations.
			served := map[string]bool{}
			for _, req := range up.Requests() {
				served[req.Path] = true
			}
			if len(served) != len(paths) {
				t.Errorf("the provider was asked %v", served)
			}
			// The model reads the sentence as it is written: the product must not take its examples for values.
			sentence, err := Sentence("it", 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, req := range up.Requests() {
				if !strings.Contains(unescaped(req.Body), sentence) {
					t.Fatalf("the provider did not receive the sentence as it is: %.600s", req.Body)
				}
			}
		})
	}
}

// The ledger stops a run before its cap, and the same directory goes on later without asking again for what it has.
func TestARunCutByTheCapGoesOnWithoutPayingTwice(t *testing.T) {
	dbtest.Require(t)
	up := fakeprovider.New(t)
	s := fakeSettings(t, map[string]string{"LIVE_CASES": "8"})
	jobs, total, err := jobsOf(s.cases)
	if err != nil {
		t.Fatal(err)
	}
	// Prices at which a call is reserved at two dollars and costs the fake's three tokens a fraction of a cent, and
	// caps with room for about ten such calls. The check of the worst case would refuse this run; it is left out
	// here to see the ledger alone.
	s.prices = map[string]Price{Anthropic: {1e-9, 500}, OpenAI: {1e-9, 500}}
	s.caps = map[string]float64{Anthropic: 2.015, OpenAI: 2.015}
	s.parallel = map[string]int{Anthropic: 1, OpenAI: 1}
	first, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	first.start(t, up)
	arms := first.execute(jobs, total)
	made := len(up.Requests())
	if made == 0 || made >= len(jobs) || first.stopped[Anthropic] == "" || first.stopped[OpenAI] == "" {
		t.Fatalf("%d calls of %d jobs, stopped %v", made, len(jobs), first.stopped)
	}
	for _, p := range providers {
		if spent := first.ledgers[p.name].Spent(); spent > s.caps[p.name] {
			t.Errorf("%s: $%v over the cap", p.name, spent)
		}
	}
	for _, a := range arms {
		if a.Outcome() != "not complete" {
			t.Errorf("%s %s: %s", a.Name, a.Model, a.Outcome())
		}
	}
	s.caps = map[string]float64{Anthropic: 1000, OpenAI: 1000}
	first.close()
	second, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	second.inference, second.admin, second.adminKey, second.key, second.tenant = first.inference, first.admin, first.adminKey, first.key, first.tenant
	for _, a := range second.execute(jobs, total) {
		if a.Done != 8 {
			t.Errorf("%s %s: %d cases done", a.Name, a.Model, a.Done)
		}
	}
	// Every call of the eight cases of the two arms: 8 of prose and, with a search or two tools, 11 of tools.
	if got, want := len(up.Requests()), 2*(8+11); got != want {
		t.Errorf("the two runs made %d calls, want %d", got, want)
	}
	if second.outcomes["replayed"] != made {
		t.Errorf("%d answers replayed, %d made before", second.outcomes["replayed"], made)
	}
	if found, err := keysIn(s.dir, s.keys); err != nil || found != nil {
		t.Errorf("a key is in %v: %v", found, err)
	}
}

// A key never stays in a text of the run, and a file that holds one is named.
func TestKeysStayOut(t *testing.T) {
	key := "key-" + strings.Repeat("q", 20)
	s := settings{dir: t.TempDir(), keys: map[string]string{Anthropic: key}}
	shaped := "sk" + "-" + strings.Repeat("a", 8) + "***"
	if got := s.redact("bad " + key + " and " + shaped + " here"); got != "bad <hidden> and <hidden> here" {
		t.Errorf("%q", got)
	}
	path := filepath.Join(s.dir, "answers.jsonl")
	if err := os.WriteFile(path, []byte("x "+key), 0o600); err != nil {
		t.Fatal(err)
	}
	if found, err := keysIn(s.dir, s.keys); err != nil || len(found) != 1 || found[0] != path {
		t.Errorf("%v %v", found, err)
	}
}

// unescaped gives a body with its strings as a model reads them.
func unescaped(body []byte) string {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return string(body)
	}
	var out strings.Builder
	walk(v, func(s string) { out.WriteString(s + "\n") })
	return out.String()
}

// The sentence has examples in the shape of tokens with N for the number: the product takes none of them for a
// token or a value, refuses none, and sends it as it is, in the instructions and in a message.
func TestTheSentencePassesTheProduct(t *testing.T) {
	dbtest.Require(t)
	up := fakeprovider.New(t)
	r, err := newRun(fakeSettings(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	r.start(t, up)
	for _, version := range []int{1, 2} {
		italian, err1 := Sentence("it", version)
		english, err2 := Sentence("en", version)
		if err := errors.Join(err1, err2); err != nil {
			t.Fatal(err)
		}
		for _, tg := range targets {
			for _, protocol := range tg.protocols {
				j := job{target: tg, arm: "prose", protocol: protocol, c: Case{ID: protocol + strconv.Itoa(version), System: english,
					Messages: []Message{{Role: "user", Text: italian + " " + english}}}}
				made := len(up.Requests())
				if _, err := r.ask(j, "sentence", "", j.history()); err != nil {
					t.Fatalf("%s, sentence %d: %v", protocol, version, err)
				}
				requests := up.Requests()
				if len(requests) != made+1 {
					t.Fatalf("%s: %d calls", protocol, len(requests)-made)
				}
				got := unescaped(requests[made].Body)
				// The instructions end with the sentence that the run itself adds, always the Italian one.
				if !strings.Contains(got, italian+" "+english+"\n") || !strings.Contains(got, english+" "+mustSentence(t, "it", 1)) {
					t.Errorf("%s, sentence %d, reached the provider as: %s", protocol, version, got)
				}
			}
		}
	}
}

func mustSentence(t *testing.T, language string, version int) string {
	t.Helper()
	s, err := Sentence(language, version)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
