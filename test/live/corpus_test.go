package live

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// The corpus is written once, before the first run, and not changed after it: a change of a byte fails here.
var digests = map[string]string{
	"copies3": "f40dd4aea1361f08ae43cf02a4c6dfa8e94ed6c79072bd56d5789d0f85ddff0d",
	"tools3":  "e1a7c3490b96cdec6ec1281e5e1590acf155a96ad1ad8fb69fb38bb585944748",
	"copies2": "9a13213387b6f7d1da82513ef8adaa50a44d3ba91edba8180eab1a0ee356077b",
	"tools2":  "8713efc1cec6b361e284373f67ffd2ed38936319aa24fc212610be34d285540c",
	"copies":  "4d2bc3d6be148469b6682dde5960d07b700ff8265eb67ebb9cda27955c494795",
	"tools":   "ad5f5a7a5642005d703bca302f2cebe11f8524f21de73a3aa40c25ff64ba44f2",
}

func TestCorpusIsTheCommittedOne(t *testing.T) {
	readme, err := os.ReadFile("corpus/README.md")
	if err != nil {
		t.Fatal(err)
	}
	for part, want := range digests {
		b, err := os.ReadFile("corpus/" + part + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != want {
			t.Errorf("%s: digest %x", part, sum)
		}
		if !strings.Contains(string(readme), want) {
			t.Errorf("the README does not state the digest of %s", part)
		}
	}
}

func TestCorpus(t *testing.T) {
	// 43 seeds of 14 cases of prose; 60 seeds of 8 cases of tools, two of which have a second answer.
	// The later ones are as large, on seeds from 2100 and from 2200 on.
	for part, want := range map[string]struct{ cases, answers, perSeed, first, last int }{
		"copies":  {602, 602, 14, 2000, 2042},
		"tools":   {480, 600, 8, 2000, 2059},
		"copies2": {602, 602, 14, 2100, 2142},
		"tools2":  {480, 600, 8, 2100, 2159},
		"copies3": {602, 602, 14, 2200, 2242},
		"tools3":  {480, 600, 8, 2200, 2259},
	} {
		cases, err := Cases(part)
		if err != nil {
			t.Fatal(err)
		}
		ids, seeds, answers := map[string]bool{}, map[int]int{}, 0
		for _, c := range cases {
			ids[c.ID] = true
			seeds[c.Seed]++
			answers++
			if c.Right.ThenText != nil || c.Right.ThenCalls != nil {
				answers++
			}
			check(t, c, strings.TrimRight(part, "23"))
		}
		if len(cases) != want.cases || len(ids) != want.cases || answers != want.answers {
			t.Errorf("%s: %d cases, %d names, %d answers", part, len(cases), len(ids), answers)
		}
		for seed := want.first; seed <= want.last; seed++ {
			if seeds[seed] != want.perSeed {
				t.Errorf("%s: seed %d has %d cases", part, seed, seeds[seed])
			}
		}
		if len(seeds) != want.last-want.first+1 {
			t.Errorf("%s: %d seeds", part, len(seeds))
		}
	}
	if _, err := Cases("long"); err == nil {
		t.Error("a part that the corpus does not have")
	}
}

var (
	invented = regexp.MustCompile(`^[a-z.]+[0-9]@example\.(com|org)$`)
	prefixes = regexp.MustCompile(`^39[58] [0-9]{3} [0-9]{4}$`)
)

// check holds that a case is in clear and that its data is of the invented forms.
func check(t *testing.T, c Case, part string) {
	t.Helper()
	if c.Part != part || c.System == "" || len(c.Messages) == 0 || len(c.People) == 0 {
		t.Fatalf("%s is not complete", c.ID)
	}
	clear := []string{c.System, c.Result}
	for _, m := range c.Messages {
		clear = append(clear, m.Text)
	}
	if v := Judge(Reply{Texts: clear}); v.Altered {
		t.Errorf("%s holds a token: %v", c.ID, v.Found)
	}
	if strings.Contains(strings.Join(clear, " "), "{1") {
		t.Errorf("%s holds a slot", c.ID)
	}
	for _, p := range c.People {
		if p.ID == "" || len(p.Names) == 0 || p.Names[0].Given == "" || p.Names[0].Family == "" {
			t.Errorf("%s: a person without a name", c.ID)
		}
		for _, e := range p.Emails {
			if !invented.MatchString(e) {
				t.Errorf("%s: %q is not an invented address", c.ID, e)
			}
		}
		for _, n := range p.Phones {
			if !prefixes.MatchString(n) {
				t.Errorf("%s: a phone without an invented prefix", c.ID)
			}
		}
		if part == "tools" && (len(p.Phones) != 1 || len(p.Emails) != 1 || len(p.Addresses) != 1) {
			t.Errorf("%s: a person without data", c.ID)
		}
	}
	want := 1
	if part == "tools" {
		if len(c.Tools) == 0 || len(c.Right.Calls) == 0 || c.Tools[0].Schema == nil {
			t.Errorf("%s: no tool or no call", c.ID)
		}
		want = len(c.Right.Calls)
		if c.Right.ThenText != nil || c.Right.ThenCalls != nil {
			want = 2
			if c.Result == "" {
				t.Errorf("%s: no result of the search", c.ID)
			}
		}
	} else if len(c.Right.Want) == 0 {
		t.Errorf("%s: nothing wanted", c.ID)
	}
	if c.MostCalls() != want {
		t.Errorf("%s: at most %d calls, want %d", c.ID, c.MostCalls(), want)
	}
}

// The first sentence is the one of the first run, byte for byte; the second adds the form of a full name.
func TestSentence(t *testing.T) {
	added := map[string]struct{ after, text string }{
		"it": {"dove al posto di N c'è un numero.", " Il nome completo di una persona ha la forma <PERSONA_N:NOME_N COGNOME_N>: " +
			"copialo tutto intero. Se ti serve solo una parte, scrivi <NOME_N> o <COGNOME_N>, sempre con i segni < e >."},
		"en": {"with a number in the place of N.", " The full name of a person has the form <PERSON_N:NAME_N SURNAME_N>: " +
			"copy it whole. If you need only a part, write <NAME_N> or <SURNAME_N>, always with the signs < and >."},
	}
	guide, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "operations", "pseudonymization-integration.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"it", "en"} {
		first, err := Sentence(language, 1)
		if err != nil {
			t.Fatal(err)
		}
		second, err := Sentence(language, 2)
		if err != nil {
			t.Fatal(err)
		}
		before, after, _ := strings.Cut(first, added[language].after)
		if want := before + added[language].after + added[language].text + after; second != want {
			t.Errorf("%s: the second sentence is %q", language, second)
		}
		// The guide gives the sentence in use, as it is in the file.
		if !strings.Contains(string(guide), "\n> "+second+"\n") {
			t.Errorf("%s: the guide does not give the second sentence", language)
		}
		for _, s := range []string{first, second} {
			// An example with a number is a token, which the gateway replaces as a value that the caller typed.
			if regexp.MustCompile(`_[0-9]`).MatchString(s) || strings.ContainsAny(s, "\r\n") {
				t.Errorf("%s: an example in the shape of a token, or two lines: %q", language, s)
			}
		}
	}
	if _, err := Sentence("de", 1); err == nil {
		t.Error("a language that the file does not have")
	}
	if _, err := Sentence("it", 3); err == nil {
		t.Error("a sentence that there is not")
	}
}

// Each corpus is asked with its own sentence, and the answers of the first run are found by their calls: their keys
// are the ones that run had.
func TestEachCorpusHasItsSentence(t *testing.T) {
	keys := sha256.New()
	for corpus, version := range map[string]int{"": 1, "2": 2, "3": 2} {
		jobs, _, err := jobsOf(0, corpus)
		if err != nil {
			t.Fatal(err)
		}
		sentence, err := Sentence("it", version)
		if err != nil {
			t.Fatal(err)
		}
		for i, j := range jobs {
			system, err := j.system()
			if err != nil || system != j.c.System+" "+sentence {
				t.Fatalf("corpus %q, %s: %v %q", corpus, j.c.ID, err, system)
			}
			if corpus == "" {
				body, err := j.body(j.history())
				if err != nil {
					t.Fatal(err)
				}
				keys.Write([]byte(jobs[i].key(body)))
			}
		}
	}
	if got := hex.EncodeToString(keys.Sum(nil)); got != "62ee96dbf6e25b6b9d92e33bd748008f377879c0943c24e76f895589673c89fc" {
		t.Errorf("the calls of the first corpus changed: %s", got)
	}
}

// LIVE_CORPUS chooses the corpus; the first is the default.
func TestTheCorpusIsChosen(t *testing.T) {
	for name, want := range map[string]int{"": 2000, "1": 2000, "2": 2100, "3": 2200} {
		s := fakeSettings(t, map[string]string{"LIVE_CORPUS": name})
		jobs, total, err := s.jobs()
		if err != nil || len(jobs) != 2*(602+480) || total["prose"] != 602 || jobs[0].c.Seed != want {
			t.Errorf("LIVE_CORPUS=%q: %d jobs, %v", name, len(jobs), err)
		}
	}
	if _, err := settingsFrom(environment(map[string]string{"PANDOKOS_LIVE_PROVIDER": "fake", "LIVE_CORPUS": "4"}), "root"); err == nil {
		t.Error("a corpus that there is not")
	}
}
