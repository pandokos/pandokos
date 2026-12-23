package role_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/role"
	"github.com/pandokos/pandokos/test/testutil"
)

// table are lists small enough to read: each word is in one list only, but "andrea", which is mostly a first name.
func table(t *testing.T) *names.Lists {
	t.Helper()
	lines := func(s ...string) []byte {
		var b strings.Builder
		for _, x := range s {
			b.WriteString(x + "\n")
		}
		return []byte(b.String())
	}
	l, err := names.Parse(
		lines("andrea\t900", "anna\t500", "laura\t500", "maria\t900", "mario\t800", "nicol\u00f2\t50"),
		lines("andrea\t3", "conti\t500", "d angelo\t100", "de luca\t200", "ferrari\t700", "rossi\t900"),
		lines(), lines("conti\t5000"),
	)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

const (
	g = role.Given
	f = role.Family
)

func decide(words []string, afterTitle bool, l *names.Lists) (out []role.Role) {
	for i := range words {
		out = append(out, role.Decide(words, i, afterTitle, l))
	}
	return out
}

// TestDecide is T-1909: position decides unless the lists say clearly otherwise; a word alone follows the lists,
// and is a surname after a title.
func TestDecide(t *testing.T) {
	l := table(t)
	for i, c := range []struct {
		words []string
		title bool
		want  []role.Role
	}{
		{[]string{"mario", "rossi"}, false, []role.Role{g, f}},
		{[]string{"rossi", "mario"}, false, []role.Role{f, g}},
		{[]string{"mario"}, false, []role.Role{g}},
		{[]string{"rossi"}, false, []role.Role{f}},
		{[]string{"andrea"}, false, []role.Role{g}},
		{[]string{"mario"}, true, []role.Role{f}},
		{[]string{"rossi"}, true, []role.Role{f}},
		{[]string{"zorvan"}, false, []role.Role{g}},
		{[]string{"zorvan"}, true, []role.Role{f}},
		{[]string{"zorvan", "kelti"}, false, []role.Role{g, f}},
		{[]string{"zorvan", "rossi"}, false, []role.Role{g, f}},
		{[]string{"rossi", "zorvan"}, false, []role.Role{f, g}},
		{[]string{"anna", "maria", "rossi"}, false, []role.Role{g, g, f}},
		{[]string{"laura", "ferrari", "conti"}, false, []role.Role{g, f, f}},
		{[]string{"mario", "de luca"}, false, []role.Role{g, f}},
		{[]string{"nicol\u00f2", "d'angelo"}, false, []role.Role{g, f}},
		{[]string{"d'angelo"}, false, []role.Role{f}},
		{[]string{"de luca", "mario"}, false, []role.Role{f, g}},
	} {
		if got := decide(c.words, c.title, l); !slices.Equal(got, c.want) {
			t.Errorf("case %d: roles %v, want %v", i, got, c.want)
		}
	}
}

// TestShares is T-1909: the rule on the people of the final set of the recognizer's corpus, with the product's
// lists. The floors are a little under what the model's rule gets on the same names (the command "roles" of the
// script of the model's traces): 313 of 315, 150 of 153, 352 of 380 and 233 of 242.
func TestShares(t *testing.T) {
	file, err := os.Open(filepath.Join(testutil.RepoRoot(t), "test", "recognizer", "corpus", "final.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	lists := names.Load()
	right, total := map[string]int{}, map[string]int{}
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 1<<20), 1<<20)
	for scan.Scan() {
		var row struct {
			Text     string
			Entities []struct {
				Start, End int
				Label      string
				Tags       []string
			}
		}
		if err := json.Unmarshal(scan.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		runes := []rune(row.Text)
		for _, e := range row.Entities {
			if e.Label != "person" {
				continue
			}
			w := strings.Fields(strings.ToLower(string(runes[e.Start:e.End])))
			var kind string
			var words []string
			var want []role.Role
			last := len(w) - 1
			switch {
			case slices.Contains(e.Tags, "surname-first"):
				kind, words, want = "surname first", []string{strings.Join(w[:last], " "), w[last]}, []role.Role{f, g}
			case slices.Contains(e.Tags, "full"):
				kind, words, want = "first name first", []string{w[0], strings.Join(w[1:], " ")}, []role.Role{g, f}
			case slices.Contains(e.Tags, "first"):
				kind, words, want = "first name alone", []string{strings.Join(w, " ")}, []role.Role{g}
			default:
				kind, words, want = "surname alone", []string{strings.Join(w, " ")}, []role.Role{f}
			}
			if slices.Contains(words, "") {
				continue
			}
			total[kind]++
			if slices.Equal(decide(words, false, lists), want) {
				right[kind]++
			}
		}
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	for kind, floor := range map[string]float64{
		"first name first": .97, "surname first": .95, "first name alone": .90, "surname alone": .93,
	} {
		if total[kind] < 100 {
			t.Fatalf("%s: only %d names read", kind, total[kind])
		}
		share := float64(right[kind]) / float64(total[kind])
		t.Logf("%s: %d of %d (%.1f%%)", kind, right[kind], total[kind], 100*share)
		if share < floor {
			t.Errorf("%s: %d of %d, under %.0f%%", kind, right[kind], total[kind], 100*floor)
		}
	}
}
