//go:build recognizer2

package recognizer2_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pandokos/pandokos/test/recognizer2/score"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestT2738Titles is T-2738: in each language, a title of words.toml before the name of an invented person is never in
// a part of the name, being a part with the role title or outside the person, and the name has its parts.
func TestT2738Titles(t *testing.T) {
	c := start(t, startOptions{})
	for _, x := range []struct {
		language, country, before, title, given, family, after string
	}{
		{"it", "IT", "Buongiorno, ho parlato con il ", "dott.", "Mario", "Rossi", " della pratica."},
		{"it", "IT", "La pratica è della ", "sig.ra", "Anna", "Conti", ", che richiama domani."},
		{"en", "GB", "I spoke with ", "Mr", "John", "Smith", " about the invoice."},
		{"en", "US", "Please call ", "Dr.", "Mary", "Jones", " back tomorrow."},
		{"fr", "FR", "J'ai parlé avec ", "Mme", "Marie", "Dupont", " du dossier."},
		{"fr", "FR", "Le dossier est suivi par ", "Monsieur", "Pierre", "Martin", " depuis lundi."},
		{"de", "DE", "Ich habe mit ", "Herrn", "Hans", "Schmidt", " über die Rechnung gesprochen."},
		{"de", "DE", "Die Akte gehört ", "Frau", "Greta", "Müller", " aus Bonn."},
		{"es", "ES", "He hablado con la ", "Sra.", "Lucía", "García", " sobre la factura."},
		{"es", "ES", "El expediente es de ", "don", "Carlos", "López", ", que llama mañana."},
	} {
		t.Run(x.language+" "+x.title, func(t *testing.T) {
			text := x.before + x.title + " " + x.given + " " + x.family + x.after
			r := c.ask(t, []string{text}, []string{"person"}, fields{"language": x.language, "country": x.country})[0]
			var got []string
			for _, f := range r.Findings {
				for _, p := range f.Parts {
					word := cut(text, p.Start, p.End)
					if p.Role == "title" {
						word = strings.TrimSuffix(word, ".") // a title is written with or without its period
					}
					got = append(got, word+"/"+p.Role)
				}
			}
			// A title that the model leaves out of the person is not added: it is then outside every finding.
			if title := strings.TrimSuffix(x.title, ".") + "/title"; len(got) > 0 && got[0] == title {
				got = got[1:]
			} else {
				from := utf8.RuneCountInString(x.before)
				to := from + utf8.RuneCountInString(x.title)
				for _, f := range r.Findings {
					if f.Start < to && from < f.End {
						t.Errorf("the title is in the person and is no part with the role title: %v", got)
					}
				}
			}
			if want := []string{x.given + "/given", x.family + "/family"}; !slices.Equal(got, want) {
				t.Errorf("%v, want %v", got, want)
			}
		})
	}
}

// languageOf is the language of a pair.
func languageOf(pair string) string {
	language, _, _ := strings.Cut(pair, "-")
	return language
}

// floorsOf reads one section of test/recognizer2/floors.json: nothing while there is none.
func floorsOf(t *testing.T, section string) map[string]map[string]float64 {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "test", "recognizer2", "floors.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	var out map[string]map[string]float64
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatalf("floors.json: %v", err)
	}
	if err := json.Unmarshal(all[section], &out); err != nil || len(out) == 0 {
		t.Fatalf("floors.json has no %s: %v", section, err)
	}
	return out
}

func holdFloors(t *testing.T, section string, got map[string]map[string]float64) {
	t.Helper()
	for language, figures := range floorsOf(t, section) {
		for name, floor := range figures {
			if got[language][name] < floor {
				t.Errorf("%s %s: %.1f, the floor is %.1f", language, name, got[language][name], floor)
			}
		}
	}
}

// detailed asks for the findings of every text, with their parts.
func (c *container) detailed(t *testing.T, rows []score.Row, kinds []string, language, country string, candidates [][]candidate) []result {
	t.Helper()
	var out []result
	for from := 0; from < len(rows); {
		to, chars, pointed := from, 0, 0
		var texts []string
		for to < len(rows) && to-from < 64 {
			n := len([]rune(rows[to].Text))
			if to > from && (chars+n > 8000 || candidates != nil && pointed+len(candidates[to]) > 4096) {
				break
			}
			chars += n
			if candidates != nil {
				pointed += len(candidates[to])
			}
			texts = append(texts, rows[to].Text)
			to++
		}
		more := fields{"language": language, "country": country, "timeout_ms": 120000}
		if candidates != nil {
			more["candidates"] = candidates[from:to]
		}
		out = append(out, c.ask(t, texts, kinds, more)...)
		from = to
	}
	return out
}

// holding are the texts that have at least one value of want, and want for each of them: a text without one adds
// nothing to a figure.
func holding[T any](rows []score.Row, want func(int) []T) ([]score.Row, [][]T) {
	var texts []score.Row
	var values [][]T
	for i := range rows {
		if v := want(i); len(v) > 0 {
			texts, values = append(texts, rows[i]), append(values, v)
		}
	}
	return texts, values
}

// particles are the words that go with the next one in a name, as the international module of the recognizer holds
// them.
func particles(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "recognizer2", "modules", "international", "names.toml"))
	if err != nil {
		t.Fatal(err)
	}
	quoted := strings.Split(string(b), `"""`)
	if len(quoted) != 3 {
		t.Fatal("names.toml holds no list of particles")
	}
	return strings.Fields(quoted[1])
}

// TestT2739Parts is T-2739: on the people of the texts, the share with the parts of the truth and the share with the
// right roles, by language. The parts of the truth are taken word by word. The log holds counts alone.
func TestT2739Parts(t *testing.T) {
	c := start(t, startOptions{})
	together := particles(t)
	people, parts, roles := map[string]int{}, map[string]int{}, map[string]int{}
	for _, pair := range pairs {
		language, country, _ := strings.Cut(pair, "-")
		every := texts(t, pair+"-measure.jsonl")
		rows, _ := holding(every, func(i int) []score.Entity {
			return slices.DeleteFunc(slices.Clone(every[i].Entities), func(e score.Entity) bool { return e.Label != "person" })
		})
		for i, r := range c.detailed(t, rows, []string{"person"}, language, country, nil) {
			text := []rune(rows[i].Text)
			for _, e := range rows[i].Entities {
				if e.Label != "person" {
					continue
				}
				truth := score.Words(text, e.Parts, together)
				if len(truth) == 0 {
					continue
				}
				got := map[[2]int]string{}
				for _, f := range r.Findings {
					for _, p := range f.Parts {
						if p.Role != "title" && p.Start < e.End && e.Start < p.End {
							got[[2]int{p.Start, p.End}] = p.Role
						}
					}
				}
				same, right := len(got) == len(truth), true
				for _, p := range truth {
					role, ok := got[[2]int{p.Start, p.End}]
					same = same && ok
					right = right && role == p.Part
				}
				people[languageOf(pair)]++
				if same {
					parts[languageOf(pair)]++
					if right {
						roles[languageOf(pair)]++
					}
				}
			}
		}
	}
	c.running(t)
	var text strings.Builder
	data := map[string]map[string]float64{}
	for _, language := range languageCodes {
		n := people[language]
		data[language] = map[string]float64{"parts": score.Percent(parts[language], n), "roles": score.Percent(roles[language], n)}
		fmt.Fprintf(&text, "%s: %d people, %.1f with the parts, %.1f with the roles\n", language, n, data[language]["parts"], data[language]["roles"])
		if n == 0 || roles[language] == 0 {
			t.Errorf("%s: %d people, %d with the right roles", language, n, roles[language])
		}
	}
	report(t, "T2739", text.String(), data)
	holdFloors(t, "parts", data)
}
