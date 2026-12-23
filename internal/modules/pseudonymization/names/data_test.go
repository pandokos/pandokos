package names

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// sources is sources.json.
type sources struct {
	Sources []struct {
		Name        string `json:"name"`
		Address     string `json:"address"`
		Publisher   string `json:"publisher"`
		Licence     string `json:"licence"`
		LicencePage string `json:"licence_page"`
		Attribution string `json:"attribution"`
		Read        string `json:"read"`
		SHA256      string `json:"sha256"`
		Rows        int    `json:"rows"`
	} `json:"sources"`
	Outputs []struct {
		File    string `json:"file"`
		SHA256  string `json:"sha256"`
		Entries int    `json:"entries"`
	} `json:"outputs"`
}

func readSources(t *testing.T) sources {
	t.Helper()
	b, err := os.ReadFile("sources.json")
	if err != nil {
		t.Fatalf("%v (step C3 writes it)", err)
	}
	var s sources
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestDataFiles is T-1865: each data file has the SHA-256 and the entries of sources.json; it is sorted, in lower
// case, without duplicates or empty lines, and holds no surname of more than three words.
func TestDataFiles(t *testing.T) {
	outputs := map[string]struct {
		sum     string
		entries int
	}{}
	for _, o := range readSources(t).Outputs {
		outputs[o.File] = struct {
			sum     string
			entries int
		}{o.SHA256, o.Entries}
	}
	// The least entries of each file, and whether its lines have a count after a tab.
	for file, want := range map[string]struct {
		least   int
		counted bool
	}{"first.txt": {7000, true}, "last.txt": {70000, true}, "towns.txt": {7500, false}, "common.txt": {30000, true}} {
		t.Run(file, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("data", file))
			if err != nil {
				t.Fatalf("%v (step C3 writes it)", err)
			}
			sum := sha256.Sum256(b)
			o, ok := outputs[file]
			if !ok {
				t.Fatalf("sources.json has no output %s", file)
			}
			if got := hex.EncodeToString(sum[:]); got != o.sum {
				t.Errorf("SHA-256 %s, sources.json says %s", got, o.sum)
			}
			text, ok := strings.CutSuffix(string(b), "\n")
			if !ok || strings.Contains(text, "\r") {
				t.Error("the file does not end each line with one line feed")
			}
			lines := strings.Split(text, "\n")
			if len(lines) != o.entries || len(lines) < want.least {
				t.Errorf("%d entries, sources.json says %d, want at least %d", len(lines), o.entries, want.least)
			}
			var names []string
			for i, line := range lines {
				name, count, tab := strings.Cut(line, "\t")
				if tab != want.counted {
					t.Fatalf("line %d: a tab %v, want %v", i+1, tab, want.counted)
				}
				if want.counted {
					if n, err := strconv.Atoi(count); err != nil || n < 0 {
						t.Fatalf("line %d: the count is not a number", i+1)
					}
				}
				if name == "" || name != strings.TrimSpace(name) || name != strings.ToLower(name) {
					t.Fatalf("line %d: %q is empty, not trimmed or not in lower case", i+1, name)
				}
				if file == "last.txt" && (len(strings.Fields(name)) > 3 || strings.ContainsAny(name, "'’")) {
					t.Fatalf("line %d: %q has more than three words or an apostrophe", i+1, name)
				}
				names = append(names, name)
			}
			if !slices.IsSorted(names) {
				t.Error("the file is not sorted")
			}
			if n := len(slices.Compact(names)); n != len(lines) {
				t.Errorf("%d duplicates", len(lines)-n)
			}
		})
	}
}

// TestAttributions is T-1867: every attribution of sources.json is in NOTICE.md and in
// docs/reference/notices.md, and every source has a licence.
func TestAttributions(t *testing.T) {
	s := readSources(t)
	if len(s.Sources) < 10 {
		t.Errorf("%d sources", len(s.Sources))
	}
	root := testutil.RepoRoot(t)
	var documents []string
	for _, path := range []string{"NOTICE.md", filepath.Join(root, "docs", "reference", "notices.md")} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (steps C3 and E write it)", err)
		}
		documents = append(documents, strings.Join(strings.Fields(string(b)), " "))
	}
	for _, src := range s.Sources {
		if src.Name == "" || src.Address == "" || src.Publisher == "" || src.Licence == "" || src.LicencePage == "" ||
			src.Attribution == "" || src.Read == "" || len(src.SHA256) != 64 || src.Rows <= 0 {
			t.Errorf("source %q lacks a member", src.Name)
			continue
		}
		for i, d := range documents {
			if !strings.Contains(d, strings.Join(strings.Fields(src.Attribution), " ")) {
				t.Errorf("source %s: the attribution is not in document %d (0 NOTICE.md, 1 notices.md)", src.Name, i)
			}
		}
	}
}
