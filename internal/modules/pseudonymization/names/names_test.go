package names

import (
	"strings"
	"sync"
	"testing"
)

func table(t *testing.T) *Lists {
	t.Helper()
	lines := func(s ...string) []byte { return []byte(strings.Join(s, "\n") + "\n") }
	l, err := Parse(
		// A particle, or a word of one letter, is no first name whatever a source says.
		lines("al\t3", "anna\t10", "bari\t1", "chiara\t4", "gioia\t2", "li\t1", "maria\t90", "rosa\t7", "sofia\t5", "x\t1"),
		lines("amico\t0", "conti\t1", "d amico\t2", "d angelo\t5", "de\t1", "de luca\t2", "dell olio\t1", "ferrara\t2", "la rosa\t1", "porta\t3", "re\t1", "rossi\t90", "russo\t80", "serra\t9"),
		lines("bari", "como", "ferrara", "milano"),
		lines("amico\t900", "chiara\t350", "conti\t5000", "gioia\t2500", "luce\t50", "olio\t800", "porta\t4000", "rosa\t500", "serra\t100", "villa\t400"),
	)
	if err != nil {
		t.Fatalf("Parse: %v (step C3 writes it)", err)
	}
	return l
}

// TestLookups is T-1866, the predicates: their answers are those of rules.Lists of the prototype on the same table.
func TestLookups(t *testing.T) {
	l := table(t)
	for _, c := range []struct {
		word                                    string
		known, sureFirst, sureLast, town, plain bool
	}{
		{"maria", true, true, false, false, false},
		{"rosa", true, false, false, false, true},
		{"porta", true, false, false, false, true},
		{"gioia", true, false, false, false, true},
		{"li", false, false, false, false, false},
		{"al", false, false, false, false, false},
		{"x", false, false, false, false, false},
		{"bari", true, false, false, true, false},
		{"ferrara", true, false, false, true, false},
		{"serra", true, false, false, false, true},
		{"re", true, false, false, false, false},
		{"conti", true, false, false, false, true},
		{"d amico", true, false, true, false, false},
		{"chiara", true, false, false, false, true},
		{"villa", false, false, false, false, true},
		{"olio", false, false, false, false, true},
		{"rossi", true, false, true, false, false},
	} {
		got := [5]bool{l.Known(c.word), l.SureFirst(c.word), l.SureLast(c.word), l.Town(c.word), l.Common(c.word)}
		if want := [5]bool{c.known, c.sureFirst, c.sureLast, c.town, c.plain}; got != want {
			t.Errorf("%q: known, sure first, sure last, town, common = %v, want %v", c.word, got, want)
		}
	}
	for _, c := range []struct {
		first    string
		last     []string
		capitals bool
		want     bool
	}{
		{"maria", []string{"rossi"}, false, true},
		{"maria", []string{"rossi"}, true, true},
		{"rosa", []string{"porta"}, false, false},
		{"rosa", []string{"porta"}, true, false},
		{"gioia", []string{"conti"}, true, false},
		{"gioia", []string{"rossi"}, true, false},
		{"gioia", []string{"rossi"}, false, false},
		{"chiara", []string{"rossi"}, false, false},
		{"chiara", []string{"la", "rosa"}, true, true},
		{"maria", []string{"de", "luca"}, false, true},
		{"maria", []string{"de"}, true, false},
		{"maria", []string{"porta"}, true, false},
		{"sofia", []string{"serra"}, false, true},
		{"li", []string{"rossi"}, true, false},
		{"rossi", []string{"maria"}, true, false},
		{"anna", []string{"d", "angelo"}, false, true},
		{"chiara", []string{"serra"}, false, false},
		{"chiara", []string{"serra"}, true, true},
	} {
		if got := l.Pair(c.first, c.last, c.capitals); got != c.want {
			t.Errorf("Pair(%q, %q, %v) = %v, want %v", c.first, c.last, c.capitals, got, c.want)
		}
	}
	for _, c := range []struct {
		prefix, rest string
		want         bool
	}{{"d", "angelo", true}, {"dell", "olio", false}, {"d", "amico", false}, {"d", "errico", false}} {
		if got := l.LastWithApostrophe(c.prefix, c.rest); got != c.want {
			t.Errorf("LastWithApostrophe(%q, %q) = %v, want %v", c.prefix, c.rest, got, c.want)
		}
	}
}

// TestLoadOnce is T-1866, the embedded lists: they are built once, also under concurrent first calls.
func TestLoadOnce(t *testing.T) {
	const callers = 32
	got := make([]*Lists, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got[i] = Load()
		}()
	}
	close(start)
	wg.Wait()
	for _, l := range got {
		if l != got[0] {
			t.Fatal("Load gave two sets of lists")
		}
	}
	if !Loaded() {
		t.Error("Loaded is false after Load")
	}
	for _, w := range []string{"maria", "rossi"} {
		if !got[0].Known(w) {
			t.Errorf("%q is not known to the embedded lists", w)
		}
	}
}
