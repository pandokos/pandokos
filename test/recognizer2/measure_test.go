//go:build recognizer2

package recognizer2_test

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/recognizer2/score"
	"github.com/pandokos/pandokos/test/testutil"
)

const textsVar = "PANDOKOS_TEST_TEXTS"

var pairs = []string{"it-IT", "en-GB", "en-US", "fr-FR", "de-DE", "es-ES"}

// measuredKinds are asked together in the measure by kind, in this order.
var measuredKinds = []string{"person", "address", "place", "email", "phone", "card", "tax_code", "vat", "id_code"}

// texts reads a file of the generated texts, once it is the one that texts.lock names.
func texts(t *testing.T, name string) []score.Row {
	t.Helper()
	dir := os.Getenv(textsVar)
	if dir == "" {
		t.Fatal(textsVar + " is not set: make the texts with make recognizer2-texts")
	}
	lock, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "test", "recognizer2", "texts.lock"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("%v (make recognizer2-texts makes it)", err)
	}
	defer f.Close()
	sum := sha256.New()
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 1<<20), 16<<20)
	var out []score.Row
	for s.Scan() {
		sum.Write(s.Bytes())
		sum.Write([]byte{'\n'})
		row, err := score.Line(s.Bytes())
		if err != nil {
			t.Fatalf("%s: line %d is not a text of the measures", name, len(out)+1)
		}
		out = append(out, row)
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lock), hex.EncodeToString(sum.Sum(nil))+"  "+name+"\n") {
		t.Fatalf("%s is not the file of texts.lock: make it again", name)
	}
	return out
}

var (
	section = regexp.MustCompile(`^\[([a-z]{2,3})\]$`)
	list    = regexp.MustCompile(`(?s)^kinds\s*=\s*\[(.*)\]$`)
)

// measured are the kinds that the measured.toml of each country lists, by pair of language and country. The form is
// that of the file: a table for each language with one array, kinds.
func measured(t *testing.T) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(testutil.RepoRoot(t), "recognizer2", "modules", "countries", "*", "measured.toml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, path := range files {
		country := filepath.Base(filepath.Dir(path))
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		language, open := "", ""
		for _, line := range strings.Split(string(b), "\n") {
			line, _, _ = strings.Cut(line, "#") // no kind holds the sign
			line = strings.TrimSpace(line)
			switch m := section.FindStringSubmatch(line); {
			case line == "":
				continue
			case open == "" && m != nil:
				language = m[1]
				continue
			}
			open = strings.TrimSpace(open + " " + line)
			if !strings.HasSuffix(open, "]") {
				continue
			}
			m := list.FindStringSubmatch(open)
			if m == nil || language == "" {
				t.Fatalf("%s: a line that is neither a language nor its kinds", path)
			}
			for _, kind := range strings.Split(m[1], ",") {
				if kind = strings.Trim(strings.TrimSpace(kind), `"'`); kind != "" {
					out[language+"-"+country] = append(out[language+"-"+country], kind)
				}
			}
			open = ""
		}
		if open != "" {
			t.Fatalf("%s: an array that is not closed", path)
		}
	}
	return out
}

// figure is what was measured of one kind in one pair, in 100.
type figure struct {
	Values   int     `json:"values"`
	Replaced float64 `json:"replaced"`
	Right    float64 `json:"right_label"`
	Harmless float64 `json:"harmless"`
}

// floor is what floors.json holds of one kind in one pair: the least share of values replaced and the most of harmless
// words marked.
type floor struct {
	Replaced float64 `json:"replaced"`
	Harmless float64 `json:"harmless"`
}

// floors reads test/recognizer2/floors.json: nothing while there is none.
func floors(t *testing.T) map[string]map[string]floor {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "test", "recognizer2", "floors.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		ByKind map[string]map[string]floor `json:"by_kind"`
	}
	if err := json.Unmarshal(b, &f); err != nil || len(f.ByKind) == 0 {
		t.Fatalf("floors.json has no by_kind: %v", err)
	}
	return f.ByKind
}

// TestT2733ByKind is T-2733: the measure halves of the six pairs, each text asked with its language and country and the
// measured kinds together. It prints the table, holds the bar on every pair that a measured.toml lists, then the floors.
func TestT2733ByKind(t *testing.T) {
	c := start(t, startOptions{})
	tables := map[string]*score.Table{}
	for _, pair := range pairs {
		language, country, _ := strings.Cut(pair, "-")
		rows := texts(t, pair+"-measure.jsonl")
		kinds := measuredKinds
		if pair == "en-US" { // the United States have no VAT
			kinds = slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return k == "vat" })
		}
		all := make([]string, len(rows))
		for i, r := range rows {
			all[i] = r.Text
		}
		table := score.New()
		for i, f := range c.findings(t, all, kinds, language, country) {
			table.Add(rows[i], f)
		}
		tables[pair] = table
		t.Logf("%s: %d texts", pair, len(rows))
	}
	c.running(t)

	var text strings.Builder
	fmt.Fprintf(&text, "%-18s %-6s %6s %9s %6s %9s  %d and %d\n", "kind", "pair", "values", "replaced", "right", "harmless",
		score.MinReplaced, score.MaxHarmless)
	data := map[string]map[string]figure{}
	// identity_document is not asked: its row says what the other kinds replace of it.
	for _, kind := range append(slices.Clone(measuredKinds), "identity_document") {
		for _, pair := range pairs {
			table := tables[pair]
			k := table.Of(kind)
			if k.Values == 0 {
				continue
			}
			f := figure{k.Values, score.Percent(k.Replaced, k.Values), score.Percent(k.Right, k.Values), score.Percent(k.Harmless, table.Words)}
			if data[pair] == nil {
				data[pair] = map[string]figure{}
			}
			data[pair][kind] = f
			verdict := "pass"
			switch {
			case !slices.Contains(measuredKinds, kind):
				verdict = "not asked"
			case !table.Passes(kind):
				verdict = "MISS"
			}
			fmt.Fprintf(&text, "%-18s %-6s %6d %9.1f %6.1f %9.2f  %s\n", kind, pair, f.Values, f.Replaced, f.Right, f.Harmless, verdict)
		}
	}
	report(t, "T2733", text.String(), data)

	claimed := measured(t)
	if len(claimed) == 0 {
		t.Error("no recognizer2/modules/countries/*/measured.toml lists a pair: nothing holds the bar")
	}
	for pair, kinds := range claimed {
		if tables[pair] == nil {
			t.Errorf("%s is listed as measured and has no texts", pair)
			continue
		}
		for _, kind := range kinds {
			if !tables[pair].Passes(kind) {
				t.Errorf("%s in %s is listed as measured and is under the bar", kind, pair)
			}
		}
	}
	for pair, byKind := range floors(t) {
		for kind, fl := range byKind {
			got, ok := data[pair][kind]
			if !ok || got.Replaced < fl.Replaced || got.Harmless > fl.Harmless {
				t.Errorf("%s in %s: %.1f replaced and %.2f harmless, the floor is %.1f and %.2f", kind, pair, got.Replaced,
					got.Harmless, fl.Replaced, fl.Harmless)
			}
		}
	}
}
