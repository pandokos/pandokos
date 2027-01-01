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
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/recognizer2/score"
	"github.com/pandokos/pandokos/test/testutil"
)

const textsVar = "PANDOKOS_TEST_TEXTS"

// kindsVar, set to all, has the measure by kind ask every kind of /v2/info and assert nothing of the figures.
const kindsVar = "PANDOKOS_TEST_KINDS"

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
// measured kinds together. It prints the table, holds the bar on every pair that /v2/info says is measured, then the
// floors. With PANDOKOS_TEST_KINDS=all every kind is asked, and the table is only printed and reported.
func TestT2733ByKind(t *testing.T) {
	c := start(t, startOptions{})
	info := c.info(t)
	every := os.Getenv(kindsVar) == "all"
	tables := map[string]*score.Table{}
	for _, pair := range pairs {
		language, country, _ := strings.Cut(pair, "-")
		rows := texts(t, pair+"-measure.jsonl")
		kinds := measuredKinds
		switch {
		case every:
			kinds = info.kindsOf(country)
		case pair == "en-US": // the United States have no VAT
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
	// identity_document is not one of the measured kinds: its row says what the others replace of it.
	key, shown := "T2733", append(slices.Clone(measuredKinds), "identity_document")
	if every {
		key, shown = "T2733-all-kinds", allKinds
	}
	for _, kind := range shown {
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
			case every:
				verdict = ""
			case !slices.Contains(measuredKinds, kind):
				verdict = "not asked"
			case !table.Passes(kind):
				verdict = "MISS"
			}
			fmt.Fprintf(&text, "%-18s %-6s %6d %9.1f %6.1f %9.2f  %s\n", kind, pair, f.Values, f.Replaced, f.Right, f.Harmless, verdict)
		}
	}
	report(t, key, text.String(), data)
	if every {
		return
	}

	claimed := 0
	for kind, k := range info.Kinds {
		if k.Measured == nil {
			continue
		}
		for _, pair := range *k.Measured {
			claimed++
			switch {
			case tables[pair] == nil:
				t.Errorf("%s in %s is listed as measured and has no texts", kind, pair)
			case !tables[pair].Passes(kind):
				t.Errorf("%s in %s is listed as measured and is under the bar", kind, pair)
			}
		}
	}
	if claimed == 0 {
		t.Error("/v2/info says of no kind that it is measured: nothing holds the bar")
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
