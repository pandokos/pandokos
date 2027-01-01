// Package coverage reads the corpus of the recognizer's tests and
// counts what a set of spans covers, as score.py of the prototype does: a value counts only if every letter and
// digit of it is covered, and positions count code points.
package coverage

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"unicode"

	"github.com/pandokos/pandokos/test/testutil"
)

// Entity is a personal value of a corpus text.
type Entity struct {
	Start int      `json:"start"`
	End   int      `json:"end"`
	Label string   `json:"label"`
	Tags  []string `json:"tags"`
}

// Row is one text of a corpus.
type Row struct {
	ID       string   `json:"id"`
	Text     string   `json:"text"`
	Style    string   `json:"style"`
	Entities []Entity `json:"entities"`
}

// Span is a span that an answer found, in code points.
type Span struct {
	Start, End int
	Kind       string
	Score      float64
}

// Dir is test/recognizer.
func Dir(tb testing.TB) string {
	tb.Helper()
	return filepath.Join(testutil.RepoRoot(tb), "test", "recognizer")
}

// lines decodes each line of a JSONL file.
func lines(tb testing.TB, path, step string, each func([]byte) error) {
	tb.Helper()
	f, err := os.Open(path)
	if err != nil {
		tb.Fatalf("%v (step %s makes it)", err, step)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 1<<20), 16<<20)
	n := 0
	for s.Scan() {
		n++
		if err := each(s.Bytes()); err != nil {
			tb.Fatalf("%s: line %d: %v", path, n, err)
		}
	}
	if err := s.Err(); err != nil {
		tb.Fatalf("%s: %v", path, err)
	}
}

// Corpus reads test/recognizer/corpus/<set>.jsonl.
func Corpus(tb testing.TB, set, step string) []Row {
	tb.Helper()
	var out []Row
	lines(tb, filepath.Join(Dir(tb), "corpus", set+".jsonl"), step, func(b []byte) error {
		var r Row
		err := json.Unmarshal(b, &r)
		out = append(out, r)
		return err
	})
	return out
}

// Count is how many values were covered, of how many.
type Count struct {
	Covered int `json:"covered"`
	Total   int `json:"total"`
}

// Table is what a set of spans covers of a corpus.
type Table struct {
	Names     Count `json:"names"`
	Addresses Count `json:"addresses"`
	Harmless  int   `json:"harmless_words"`
	// ByClass counts the names by each of their tags and by the style of their text.
	ByClass map[string]Count `json:"-"`
}

func word(r rune) bool  { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' }
func alnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// Score counts what the spans with a score of at least .5 cover, each taken to its whole words.
func Score(rows []Row, spans map[string][]Span) Table {
	t := Table{ByClass: map[string]Count{}}
	add := func(c *Count, ok bool) {
		c.Total++
		if ok {
			c.Covered++
		}
	}
	for _, row := range rows {
		text := []rune(row.Text)
		covered := make([]bool, len(text))
		for _, s := range spans[row.ID] {
			start, end := max(s.Start, 0), min(s.End, len(text))
			if s.Score < .5 {
				continue
			}
			for start < end && !alnum(text[start]) {
				start++
			}
			if start >= end {
				continue
			}
			for start > 0 && alnum(text[start-1]) {
				start--
			}
			for end < len(text) && alnum(text[end]) {
				end++
			}
			for i := start; i < end; i++ {
				covered[i] = true
			}
		}
		known := make([]bool, len(text))
		for _, e := range row.Entities {
			ok := true
			for i := e.Start; i < e.End && i < len(text); i++ {
				known[i] = true
				ok = ok && (covered[i] || !alnum(text[i]))
			}
			switch e.Label {
			case "person":
				add(&t.Names, ok)
				for _, tag := range append([]string{"text " + row.Style}, e.Tags...) {
					c := t.ByClass[tag]
					add(&c, ok)
					t.ByClass[tag] = c
				}
			case "address":
				add(&t.Addresses, ok)
			}
		}
		for i := 0; i < len(text); {
			if !word(text[i]) {
				i++
				continue
			}
			j, personal := i, false
			for ; j < len(text) && word(text[j]); j++ {
				personal = personal || known[j]
			}
			if covered[i] && !personal {
				t.Harmless++
			}
			i = j
		}
	}
	return t
}

// Low is the lower end of the 95% Wilson interval of k of n.
func Low(k, n int) float64 {
	if n == 0 {
		return 0
	}
	p, z, m := float64(k)/float64(n), 1.96, float64(n)
	return (p + z*z/(2*m) - z*math.Sqrt(p*(1-p)/m+z*z/(4*m*m))) / (1 + z*z/m)
}

// String is the table with the lower ends.
func (t Table) String() string {
	row := func(name string, c Count) string {
		if c.Total == 0 {
			return fmt.Sprintf("%-10s none\n", name)
		}
		return fmt.Sprintf("%-10s %d of %d, %.1f%%, at least %.1f%%\n", name, c.Covered, c.Total,
			100*float64(c.Covered)/float64(c.Total), 100*Low(c.Covered, c.Total))
	}
	return row("names", t.Names) + row("addresses", t.Addresses) + fmt.Sprintf("harmless words %d\n", t.Harmless)
}
