//go:build recognizer

// What is found of declared names by Pandokos and the recognizer together (T-2802), and the time it takes without the
// recognizer (T-2804).

package recognizer_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// protection is what a test reads of the answer of protect.
type protection struct {
	Text    string
	Similar []struct {
		Given    string `json:"given"`
		TakenFor string `json:"taken_for"`
	}
	OrdinaryLeft int
}

// answered protects one text in the scope; an empty language gives none.
func (d *deployment) answered(scope, text, language, country string) protection {
	d.t.Helper()
	in := map[string]any{"scope": scope, "texts": []any{map[string]string{"text": text}}}
	if language != "" {
		in["language"], in["country"] = language, country
	}
	status, _, body := d.send(http.MethodPost, d.admin+"/protect", d.adminKey, in, nil)
	var out struct {
		Texts   []struct{ Text string }
		Similar []struct {
			Given    string `json:"given"`
			TakenFor string `json:"taken_for"`
		} `json:"similar_words"`
		OrdinaryLeft int `json:"ordinary_left"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || len(out.Texts) != 1 {
		d.t.Fatalf("protect: %d %s", status, body)
	}
	return protection{out.Texts[0].Text, out.Similar, out.OrdinaryLeft}
}

func (d *deployment) register(scope string, people []any) {
	d.t.Helper()
	status, _, body := d.send(http.MethodPost, d.admin+"/people/register", d.adminKey, map[string]any{"scope": scope, "people": people}, nil)
	if status != http.StatusOK {
		d.t.Fatalf("register: %d %s", status, body)
	}
}

// restored puts the values back in one text.
func (d *deployment) restored(scope, text string) string {
	d.t.Helper()
	status, _, body := d.send(http.MethodPost, d.admin+"/restore", d.adminKey, map[string]any{"scope": scope, "texts": []string{text}}, nil)
	var out struct{ Texts []string }
	if status != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || len(out.Texts) != 1 {
		d.t.Fatalf("restore: %d %s", status, body)
	}
	return out.Texts[0]
}

// TestT2802Names is T-2802: a nickname declared as a text is judged, replaced where it is a person and left where the
// recognizer says it is no name; a misspelled
// declared name takes the token of that name, in a language with lists; in a text with no language no similar word is
// taken.
func TestT2802Names(t *testing.T) {
	d := deploy(t, "")
	d.policy([]string{}) // every question asked is about a declared or a similar word
	d.register("colour", []any{map[string]any{"id": "nickname", "names": []any{map[string]string{"text": "Rosa"}}}})
	const colour = "Vorrei la parete della cucina color rosa."
	if out := d.answered("colour", colour, "it", "IT"); out.Text != colour || out.OrdinaryLeft != 1 {
		t.Errorf("a nickname that is an ordinary word there: %q, %d left", out.Text, out.OrdinaryLeft)
	}
	status, _, body := d.send(http.MethodPatch, d.admin+"/settings", d.adminKey, map[string]any{"default_similar_words": true}, nil)
	if status != http.StatusOK {
		t.Fatalf("the settings: %d %s", status, body)
	}

	for _, s := range []struct {
		language, country, label string
		nickname, sentence       string
		given, family, slip      string
		misspelled               []string // sentences with %s for the family name
	}{
		{"it", "IT", "SURNAME", "Betta", "Ieri Betta mi ha chiamato per il referto.", "Giulia", "Bianchi", "Bianhci",
			[]string{"Ho mandato i documenti a %s ieri.", "Buongiorno, ha chiamato %s per la pratica.", "Domani sento %s e poi ti dico.", "Il signor %s ha firmato il modulo."}},
		{"en", "GB", "SURNAME", "Bobby", "Yesterday Bobby rang me about the report.", "Oliver", "Johnson", "Johsnon",
			[]string{"I sent the papers to %s yesterday.", "Good morning, %s called about the file.", "I will ask %s tomorrow.", "Mr %s signed the form."}},
	} {
		scope := "names-" + s.language
		d.register(scope, []any{map[string]any{"id": "nickname", "names": []any{map[string]string{"text": s.nickname}}},
			map[string]any{"id": "person", "names": []any{map[string]string{"given": s.given, "family": s.family}}}})

		// The nickname is a known word that the recognizer is asked about.
		before := d.asked()
		out := d.answered(scope, s.sentence, s.language, s.country)
		if n := d.asked() - before; n != 1 {
			t.Errorf("%s: %d questions for a sentence with a known nickname, want 1", s.language, n)
		}
		if strings.Contains(out.Text, s.nickname) || d.restored(scope, out.Text) != s.sentence {
			t.Errorf("%s: the nickname where it is a person: %q", s.language, out.Text)
		}
		family := d.answered(scope, s.family, s.language, s.country).Text

		// With no language, a slip is left as it stands, and none is listed.
		text := fmt.Sprintf(s.misspelled[0], s.slip)
		d.register("plain-"+s.language, []any{map[string]any{"id": "person", "names": []any{map[string]string{"given": s.given, "family": s.family}}}})
		out = d.answered("plain-"+s.language, text, "", "")
		if len(out.Similar) != 0 || strings.Contains(out.Text, family) {
			t.Errorf("%s: a slip taken with no language: %q", s.language, out.Text)
		}

		// Where the verdict is misspelled, the slip takes the token of the name. The count is reported; one at least
		// is asked for.
		taken := 0
		for i, frame := range s.misspelled {
			scope := fmt.Sprintf("slip-%s-%d", s.language, i)
			d.register(scope, []any{map[string]any{"id": "person", "names": []any{map[string]string{"given": s.given, "family": s.family}}}})
			known := d.answered(scope, s.family, s.language, s.country).Text
			text := fmt.Sprintf(frame, s.slip)
			out := d.answered(scope, text, s.language, s.country)
			if len(out.Similar) == 0 {
				continue
			}
			taken++
			if want := fmt.Sprintf(frame, known); out.Text != want || out.Similar[0].TakenFor != known {
				t.Errorf("%s: a misspelled name: %q, %+v, want %q", s.language, out.Text, out.Similar, want)
			}
			if got := d.restored(scope, out.Text); got != fmt.Sprintf(frame, s.family) {
				t.Errorf("%s: a misspelled name restores as %q", s.language, got)
			}
		}
		report(t, "T2802-"+s.language, fmt.Sprintf("the slip was judged misspelled in %d of %d sentences", taken, len(s.misspelled)),
			map[string]int{"misspelled": taken, "sentences": len(s.misspelled)})
		if taken == 0 {
			t.Errorf("%s: the slip was never taken for the declared name", s.language)
		}
	}
}

// invented is a word made of three of sixteen syllables: 4,096 words, none taken from a list of names.
func invented(n int) string {
	syllables := []string{"ba", "co", "du", "fe", "gi", "lo", "ma", "ne", "pi", "ra", "su", "to", "vu", "za", "ke", "mo"}
	word := syllables[n%16] + syllables[n/16%16] + syllables[n/256%16]
	return strings.ToUpper(word[:1]) + word[1:]
}

// textOf is a text of n characters that names one of the people every dozen words or so.
func textOf(n int) string {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		person := i * 37 % 1000
		fmt.Fprintf(&b, "Buongiorno, la pratica aperta per %s %s passa domani in ufficio. ", invented(person), invented(person+2000))
	}
	return b.String()[:n]
}

// TestT2804Time is T-2804: the time of protect with no recognizer, for a scope of 1,000 people and texts of 1,500,
// 14,000 and 60,000 characters. The times are reported; there is no bar.
func TestT2804Time(t *testing.T) {
	d := deploy(t, "  pandokos:\n    environment:\n      PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS: \"\"\n"+
		"      PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_LOCAL_NETWORKS: \"\"\n"+
		"      PANDOKOS_PSEUDONYMIZATION_PROTECT_TIMEOUT: 2m\n")
	d.policy([]string{})
	for first := 0; first < 1000; first += 100 {
		people := make([]any, 0, 100)
		for i := first; i < first+100; i++ {
			people = append(people, map[string]any{"id": fmt.Sprintf("person-%d", i),
				"names": []any{map[string]string{"given": invented(i), "family": invented(i + 2000)}}})
		}
		d.register("many", people)
	}
	text := machine() + "\n"
	data := map[string]any{}
	for _, n := range []int{1500, 14000, 60000} {
		// One text of a request holds at most 20,000 characters.
		var sent []any
		for rest := textOf(n); rest != ""; {
			part := rest[:min(len(rest), 20000)]
			sent, rest = append(sent, map[string]string{"text": part}), rest[len(part):]
		}
		var times []time.Duration
		for range 5 {
			begin := time.Now()
			status, _, body := d.send(http.MethodPost, d.admin+"/protect", d.adminKey, map[string]any{"scope": "many", "texts": sent}, nil)
			times = append(times, time.Since(begin))
			if status != http.StatusOK || !strings.Contains(body, "NAME_") {
				t.Fatalf("%d characters: %d, no name was replaced", n, status)
			}
		}
		slices.Sort(times)
		text += fmt.Sprintf("%6d characters: in %d texts: median %s, most %s, 5 calls\n", n, len(sent), times[2].Round(time.Millisecond), times[4].Round(time.Millisecond))
		data[fmt.Sprint(n)] = map[string]int64{"median_ms": times[2].Milliseconds(), "max_ms": times[4].Milliseconds()}
	}
	report(t, "T2804", text, data)
}
