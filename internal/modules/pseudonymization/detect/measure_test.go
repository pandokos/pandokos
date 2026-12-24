package detect_test

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
)

// measured is one line of a part of the corpus of the structured kinds.
type measured struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Writing  string `json:"writing"`
	Category string `json:"category"`
	Entities []struct {
		Start int    `json:"start"` // in characters
		End   int    `json:"end"`
		Label string `json:"label"`
	} `json:"entities"`
}

func measurePart(t *testing.T, name string) []measured {
	t.Helper()
	f, err := os.Open("testdata/" + name + ".jsonl.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var out []measured
	scan := bufio.NewScanner(z)
	scan.Buffer(nil, 1<<20)
	for scan.Scan() {
		var line measured
		if err := json.Unmarshal(scan.Bytes(), &line); err != nil {
			t.Fatalf("%s, line %d does not read", name, len(out)+1)
		}
		out = append(out, line)
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// tuned are the writings that the tuning part has; every other one is only in the measure part.
var tuned = []string{"alone", "case", "json", "label", "punctuation", "sentence", "variation"}

var structured = []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.IBAN, canon.Card, canon.VAT}

// wilson gives the ends of the Wilson interval of k in n at 95%.
func wilson(k, n int) (float64, float64) {
	if n == 0 {
		return 0, 1
	}
	const z = 1.959964
	p, m := float64(k)/float64(n), float64(n)
	mid := p + z*z/(2*m)
	half := z * math.Sqrt(p*(1-p)/m+z*z/(4*m*m))
	return (mid - half) / (1 + z*z/m), (mid + half) / (1 + z*z/m)
}

// TestWilson is the table of T-1979's interval.
func TestWilson(t *testing.T) {
	for _, c := range []struct {
		misses int
		low    float64
		passes bool
	}{{0, 0.99808, true}, {11, 0.99018, true}, {12, 0.98954, false}} {
		low, _ := wilson(2000-c.misses, 2000)
		if math.Abs(low-c.low) > 0.00001 || (low >= 0.99) != c.passes {
			t.Errorf("%d misses of 2000: %.5f", c.misses, low)
		}
	}
}

// covered reports whether one match of the kind holds the value from start to end, in bytes, and goes no further
// than the ends of the words that the value touches.
func covered(text string, start, end int, kind canon.Kind) bool {
	low, high := start, end
	for low > 0 && canon.Joined(text, low, false) {
		_, size := utf8.DecodeLastRuneInString(text[:low])
		low -= size
	}
	for high < len(text) && canon.Joined(text, high, false) {
		_, size := utf8.DecodeRuneInString(text[high:])
		high += size
	}
	for _, m := range pattern.Find(text, 0, len(text), pattern.Of(kind)) {
		if m.Start <= start && m.End >= end && m.Start >= low && m.End <= high {
			return true
		}
	}
	return false
}

// offset is where the character at is in text, in bytes.
func offset(text string, at int) int {
	n := 0
	for i := range text {
		if n == at {
			return i
		}
		n++
	}
	return len(text)
}

// count is how many values of one kind there are and how many are covered.
type count struct{ n, k int }

func (c *count) add(ok bool) {
	c.n++
	if ok {
		c.k++
	}
}

// coverage counts the values of each kind of a part, those of the writings of the tuning part and the others
// apart, and gives the misses as positions.
func coverage(lines []measured, miss func(kind canon.Kind, line measured, start, end int)) (all, unseen map[canon.Kind]*count) {
	all, unseen = map[canon.Kind]*count{}, map[canon.Kind]*count{}
	for _, k := range structured {
		all[k], unseen[k] = &count{}, &count{}
	}
	for _, line := range lines {
		for _, e := range line.Entities {
			kind := canon.Kind(e.Label)
			if all[kind] == nil {
				continue
			}
			ok := covered(line.Text, offset(line.Text, e.Start), offset(line.Text, e.End), kind)
			all[kind].add(ok)
			if !slices.Contains(tuned, line.Writing) {
				unseen[kind].add(ok)
			}
			if !ok && miss != nil {
				miss(kind, line, e.Start, e.End)
			}
		}
	}
	return all, unseen
}

// TestStructuredMeasure is T-1979: the measurement of sprint 16.3, section 10. Each kind is asked for alone. On
// the measure part the lower end of the interval of its coverage is at least 0.99, and so it is on the mistyped
// part for the tax code and the IBAN; of the 2,400 texts with no value, at most 4 hold a finding, or 90 for the
// phone. What it prints holds no text and no value.
func TestStructuredMeasure(t *testing.T) {
	var misses []string
	all, unseen := coverage(measurePart(t, "structured-measure"), func(kind canon.Kind, line measured, start, end int) {
		misses = append(misses, string(kind)+" "+line.ID+" "+line.Writing+" "+strconv.Itoa(start)+"-"+strconv.Itoa(end))
	})
	t.Log("coverage: kind, n, covered, interval; of those, the writings that only the measure part has")
	failed := map[canon.Kind]bool{}
	for _, k := range structured {
		low, high := wilson(all[k].k, all[k].n)
		ulow, uhigh := wilson(unseen[k].k, unseen[k].n)
		t.Logf("| %s | %d | %d | %.5f to %.5f | %d | %d | %.5f to %.5f |",
			k, all[k].n, all[k].k, low, high, unseen[k].n, unseen[k].k, ulow, uhigh)
		if all[k].n != 2000 || low < 0.99 {
			failed[k] = true
			t.Errorf("%s: the coverage fails", k)
		}
	}
	for _, m := range misses {
		for k := range failed {
			if len(m) > len(k) && m[:len(k)+1] == string(k)+" " {
				t.Log("miss:", m)
			}
		}
	}

	negative := measurePart(t, "structured-negative")
	if len(negative) != 2400 {
		t.Errorf("%d texts with no value", len(negative))
	}
	var categories []string
	taken := map[canon.Kind]map[string]int{}
	total := map[canon.Kind]int{}
	for _, k := range structured {
		taken[k] = map[string]int{}
		for _, line := range negative {
			if !slices.Contains(categories, line.Category) {
				categories = append(categories, line.Category)
			}
			if len(pattern.Find(line.Text, 0, len(line.Text), pattern.Of(k))) > 0 {
				taken[k][line.Category]++
				total[k]++
			}
		}
	}
	slices.Sort(categories)
	t.Log("texts with a finding: category; email, phone, tax_code, iban, card, vat")
	for _, c := range categories {
		t.Logf("| %s | %d | %d | %d | %d | %d | %d |", c, taken[canon.Email][c], taken[canon.Phone][c],
			taken[canon.TaxCode][c], taken[canon.IBAN][c], taken[canon.Card][c], taken[canon.VAT][c])
	}
	t.Logf("| all | %d | %d | %d | %d | %d | %d |", total[canon.Email], total[canon.Phone], total[canon.TaxCode],
		total[canon.IBAN], total[canon.Card], total[canon.VAT])
	for _, k := range structured {
		ceiling := 4
		if k == canon.Phone {
			ceiling = 90
		}
		if total[k] > ceiling {
			t.Errorf("%s: %d texts with a finding, over %d", k, total[k], ceiling)
		}
	}

	// A tax code or an IBAN with one wrong character is to be found as a right one is; the card and the VAT number
	// are counted alone.
	var near []string
	mistyped, mistypedUnseen := coverage(measurePart(t, "structured-mistyped"), func(kind canon.Kind, line measured, start, end int) {
		near = append(near, string(kind)+" "+line.ID+" "+line.Writing+" "+strconv.Itoa(start)+"-"+strconv.Itoa(end))
	})
	t.Log("mistyped: kind, n, covered, interval; of those, the writings that only the measure part has")
	for _, k := range structured {
		if mistyped[k].n == 0 {
			continue
		}
		low, high := wilson(mistyped[k].k, mistyped[k].n)
		ulow, uhigh := wilson(mistypedUnseen[k].k, mistypedUnseen[k].n)
		t.Logf("| %s | %d | %d | %.5f to %.5f | %d | %d | %.5f to %.5f |", k, mistyped[k].n, mistyped[k].k, low, high,
			mistypedUnseen[k].n, mistypedUnseen[k].k, ulow, uhigh)
		if k != canon.TaxCode && k != canon.IBAN {
			continue
		}
		if mistyped[k].n != 2000 || low < 0.99 {
			t.Errorf("%s: the coverage of the mistyped values fails", k)
			for _, m := range near {
				if strings.HasPrefix(m, string(k)+" ") {
					t.Log("miss:", m)
				}
			}
		}
	}
}
