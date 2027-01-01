package repo

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestRecipesOnlyRecognizer is T-R274: nothing a recipe makes is tracked for the recognizer, which means no
// list of names or words, no text of a measure and no file of a model.
func TestRecipesOnlyRecognizer(t *testing.T) {
	cmd := exec.Command("git", "ls-files", "-z", "--", "recognizer", "test/recognizer")
	cmd.Dir = root(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	files := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if len(files) < 10 {
		t.Fatalf("%d files tracked", len(files))
	}
	for _, f := range files {
		if strings.HasPrefix(f, "test/recognizer/corpus/") {
			continue // the Italian sets, written once and kept: no recipe makes them again
		}
		name, ext := path.Base(f), path.Ext(f)
		if slices.Contains([]string{"first.txt", "last.txt", "common.txt", "config.json", "tokenizer.json"}, name) ||
			slices.Contains([]string{".jsonl", ".onnx", ".bin", ".safetensors"}, ext) {
			t.Errorf("%s is made by a recipe and is tracked", f)
		}
	}
}

// TestNoticesRecognizer is T-R275: recognizer/NOTICE names every package of the image, the model and every source of
// a list, and each NOTICE.md of a module names a licence file that exists.
func TestNoticesRecognizer(t *testing.T) {
	notice := read(t, "recognizer/NOTICE")

	packages := regexp.MustCompile(`(?m)^([a-z0-9][a-z0-9._-]*)==`).FindAllStringSubmatch(read(t, "recognizer/requirements.txt"), -1)
	if len(packages) < 6 {
		t.Fatalf("%d packages in the requirements", len(packages))
	}
	for _, p := range packages {
		if !strings.Contains(notice, p[1]) {
			t.Errorf("recognizer/NOTICE does not name the package %s", p[1])
		}
	}
	model := regexp.MustCompile(`(?m)^source +huggingface\.co/(\S+)$`).FindStringSubmatch(read(t, "recognizer/model.lock"))
	if model == nil || !strings.Contains(notice, model[1]) {
		t.Errorf("recognizer/NOTICE does not name the model of model.lock")
	}

	// The publishers of the sources of the lists, by language, for each language that lists.lock holds.
	publishers := map[string][]string{
		"de": {"Bundesamt für Statistik", "Wikidata", "Tatoeba"},
		"en": {"Office for National Statistics", "Tatoeba"},
		"es": {"INE", "Tatoeba"},
		"fr": {"Insee", "Tatoeba"},
		"it": {"Comune di Lecce", "Comune di Vicenza", "Comune di Vittorio Veneto", "Comune di Reggio nell'Emilia",
			"Comune di Barcellona Pozzo di Gotto", "Comune di Matera", "Comune di Firenze", "Wikidata", "Tatoeba"},
	}
	held := regexp.MustCompile(`(?m)^[0-9a-f]{64}  ([a-z]{2})/`).FindAllStringSubmatch(read(t, "recognizer/lists.lock"), -1)
	if len(held) != 15 {
		t.Fatalf("%d files in lists.lock", len(held))
	}
	for _, h := range held {
		for _, p := range publishers[h[1]] {
			if !strings.Contains(notice, p) {
				t.Errorf("recognizer/NOTICE does not name %s, a source of the lists of %s", p, h[1])
				publishers[h[1]] = nil
				break
			}
		}
	}

	files, err := filepath.Glob(filepath.Join(root(t), "recognizer", "modules", "*", "NOTICE.md"))
	if err != nil {
		t.Fatal(err)
	}
	deeper, err := filepath.Glob(filepath.Join(root(t), "recognizer", "modules", "*", "*", "NOTICE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if files = append(files, deeper...); len(files) == 0 {
		t.Error("no module has a NOTICE.md")
	}
	licence := regexp.MustCompile(`licenses/[A-Za-z0-9._-]*[A-Za-z0-9]`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		named := licence.FindAllString(string(b), -1)
		if len(named) == 0 {
			t.Errorf("%s names no licence file", f)
		}
		for _, n := range named {
			if _, err := os.Stat(filepath.Join(root(t), "recognizer", n)); err != nil {
				t.Errorf("%s names %s, which is not there", f, n)
			}
		}
	}
}

// TestLocksRecognizer is T-R276: the locks have the form that the Makefile and the Dockerfile read, and the label of
// the Dockerfile and model.lock name one digest.
func TestLocksRecognizer(t *testing.T) {
	// lines are those of a lock that are neither empty nor a comment.
	lines := func(rel string) (out []string) {
		for _, l := range strings.Split(read(t, rel), "\n") {
			if l != "" && !strings.HasPrefix(l, "#") {
				out = append(out, l)
			}
		}
		return out
	}
	form := func(rel string, line *regexp.Regexp) (out [][]string) {
		for _, l := range lines(rel) {
			m := line.FindStringSubmatch(l)
			if m == nil {
				t.Errorf("%s: a line of no known form: %q", rel, l)
				continue
			}
			out = append(out, m[1:])
		}
		return out
	}

	values, sums := map[string]string{}, map[string]string{}
	var outputs strings.Builder
	for _, m := range form("recognizer/model.lock",
		regexp.MustCompile(`^(source|revision|name|digest|input|output) +(\S+)(?:(?: +(\d+))? +(\S+))?$`)) {
		switch m[0] {
		case "input", "output":
			if len(m[1]) != 64 || m[3] == "" || m[0] == "input" && m[2] == "" {
				t.Errorf("model.lock: %s without a sum, a name or, for an input, a size", m[0])
			}
			sums[m[0]+" "+m[3]] = m[1]
			if m[0] == "output" {
				fmt.Fprintf(&outputs, "%s  %s\n", m[1], m[3])
			}
		default:
			values[m[0]] = m[1]
		}
	}
	for _, key := range []string{"source", "revision", "name", "digest"} {
		if values[key] == "" {
			t.Errorf("model.lock has no %s", key)
		}
	}
	if len(sums) != 6 {
		t.Errorf("model.lock: %d input and output lines", len(sums))
	}
	if want := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(outputs.String()))); values["digest"] != want {
		t.Errorf("model.lock: digest %s, the outputs give %s", values["digest"], want)
	}
	label := regexp.MustCompile(`org\.pandokos\.recognizer\.model\.digest=(\S+)`).FindStringSubmatch(read(t, "recognizer/Dockerfile"))
	if label == nil || label[1] != values["digest"] {
		t.Errorf("the label of the Dockerfile and model.lock name two digests")
	}

	held := map[string]bool{}
	for _, m := range form("recognizer/lists.lock",
		regexp.MustCompile(`^(?:(https://\S+)|([0-9a-f]{64})  (\S+))(?: .*)?$`)) {
		if m[2] != "" {
			held[m[2]] = true
		}
	}
	for _, language := range []string{"de", "en", "es", "fr", "it"} {
		for _, file := range []string{"first.txt", "last.txt", "common.txt"} {
			if !held[language+"/"+file] {
				t.Errorf("lists.lock has no %s/%s", language, file)
			}
		}
	}

	texts := form("test/recognizer/texts.lock",
		regexp.MustCompile(`^[0-9a-f]{64}  ((?:it-IT|en-GB|en-US|fr-FR|de-DE|es-ES)-(?:choose|measure)\.jsonl)$`))
	if len(texts) != 12 {
		t.Errorf("texts.lock: %d lines", len(texts))
	}
}
