// Command gen makes the data of the recognizer's tests, from the repository's root.
//
//	go run ./test/recognizer/gen edge              writes corpus/edge.jsonl, always the same
//	go run ./test/recognizer/gen final             writes corpus/final.jsonl from final/material.json
//	go run ./test/recognizer/gen long              writes corpus/long.jsonl from the long texts of the same
//	go run ./test/recognizer/gen medical           writes corpus/medical.jsonl
//	go run ./test/recognizer/gen alphabets         writes corpus/alphabets.jsonl
//	go run ./test/recognizer/gen record [set...]   asks a running recognizer for the sets and writes
//	                                               recorded/<digest>/<set>.jsonl.gz
//
// Everything it writes is invented.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const dir = "test/recognizer"

type entity struct {
	Start int      `json:"start"`
	End   int      `json:"end"`
	Label string   `json:"label"`
	Tags  []string `json:"tags"`
}

type row struct {
	ID       string   `json:"id"`
	Text     string   `json:"text"`
	Style    string   `json:"style"`
	Entities []entity `json:"entities"`
}

func main() {
	address := flag.String("url", "http://127.0.0.1:8090", "the recognizer that record asks")
	flag.Parse()
	var err error
	switch flag.Arg(0) {
	case "edge":
		err = edge()
	case "final", "long", "medical", "alphabets":
		err = write(flag.Arg(0))
	case "record":
		sets := flag.Args()[1:]
		if len(sets) == 0 {
			sets = []string{"tuning", "holdout", "structured", "edge"}
		}
		err = record(*address, sets)
	default:
		err = errors.New("say edge, final, long, medical, alphabets or record")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func corpus(set string) ([]row, error) {
	f, err := os.Open(filepath.Join(dir, "corpus", set+".jsonl")) // #nosec G304 -- a set of the corpus
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []row
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 1<<20), 16<<20)
	for s.Scan() {
		var r row
		if err := json.Unmarshal(s.Bytes(), &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, s.Err()
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return b.Bytes(), err
}

// part is a piece of a text; label says what it is, if it is a personal value.
type part struct{ text, label string }

// values are the names and addresses of the tuning half, each once, in the order of the file.
func values() (names, addresses []string, err error) {
	rows, err := corpus("tuning")
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rows {
		text := []rune(r.Text)
		for _, e := range r.Entities {
			v := string(text[e.Start:e.End])
			switch {
			case e.Label == "person" && !slices.Contains(names, v):
				names = append(names, v)
			case e.Label == "address" && !slices.Contains(addresses, v):
				addresses = append(addresses, v)
			}
		}
	}
	return names, addresses, nil
}

var (
	emoji = []string{"😀", "👍", "👨‍👩‍👧‍👦", "🇮🇹", "🧑🏽‍⚕️", "❤️", "1️⃣", "𝕏", "𠀋"}
	// Before and after a value: announcements, and words that are no name.
	openings = []string{"Sono ", "mi chiamo ", "Il signor ", "La dott.ssa ", "Intestatario: ", "Nome:\t", "Cognome e nome: ", "per conto di ",
		"ho parlato con ", "Buongiorno, ", "la pratica di ", "", "A NOME DI ", "Sig.ra ", "scrive "}
	closings = []string{"", ".", ", grazie", " ha chiamato ieri", " e Anna", "\r\nSaluti", "\tfine", "!", " (MI)", " - 20121 Milano", ": confermato",
		" di Coombs", " n. 12/b, scala A"}
	// Placeholders as other systems write them, and text that is shaped like a name and is none.
	tokens = []string{"<PERSON_1>", "[[PERSON_2]]", "{{nome}}", "[NOME]", "__ADDRESS_3__", "${customer}", "PERSON_4", "%s", "\\n", "NULL", "N/D"}
	// Characters that two languages may not treat alike: what is a letter, a digit, a capital or a space.
	odd = []string{"ß", "ẞ", "İ", "ı", "ſ", "ǅ", "ﬁ", "ª", "º", "²", "½", "Ⅳ", "ⅳ", "Ⓐ", "K", "Σ", "ς", "ǰ", "ŉ", "_", "\u00a0", "\u2028",
		"\u200d", "\u00ad", "\u02bc", "\u0345", "٣", "३", "Ａ", "ａ"}
)

// apart are texts on which a port of the rules to another language is likely to disagree with the prototype: each
// holds characters or constructions that the two treat alike only on purpose. They close the set, as written.
var apart = []string{
	// A civic number before a word of the name of a street, and "n." with signs between it and the number.
	"abito in via 4 Novembre 12, 20100 Milano", "via 1 a 2 b 3 c 4 d 12", "via a b c d e 12 n. 5", "via Roma n.° 5 bis", "via Roma nº 5",
	"contrada \u0663 e Mario00000intestatario lotto", "v.lo\u00aa 3 D'Angelo 00000", "piazza Verdi 12 n\u00b0 3, 2\u00b0 piano",
	// Letters that match i, s and k when case is ignored, and the Kelvin sign.
	"V\u0130A Roma 12", "v\u0131a Roma 12", "\u017ftrada Verdi 3", "PIAZZETTA \u212aing 4", "\u017fig. Verdi", "DOTT.\u017f\u017fA Porta", "M\u0130 CHIAMO porta",
	// Lower case of the dotted I and of a final sigma, and the capital sharp s.
	"sono \u0130lenia Rossi", "il sig. \u039f\u0394\u039f\u03a3 Rossi", "STRA\u1e9eE e MARIA ROSSI", "Ma\u1e9e Rossi",
	// What is upper case, lower case or a title beyond the letters.
	"il sig. \u24b6nna conti", "signor \u2160 \u2170 porta", "signora \u00aaRosa serra", "D'\u01c5abc e d'\u00aaonio", "Dell\u2019OLIO e Dell\u2019olio",
	// Digits that are no decimal digit keep a word from being a name.
	"Mario\u00b2 e Maria\u00bd Rossi", "Anna\u2460 Bianchi\u2163", "\u216b Mario \u0663\u0664 Rossi",
	// Separators that only one language calls white space, and marks and joiners inside words.
	"via\u001cRoma\u001d12", "dott.\u0085Mario\u001fRossi", "Mario\u200bRossi\u2028De\u00a0Luca", "via Roma\u00ad 12", "localit\u00c0 Fonte 3",
	// Letters that a newer Unicode moved or added.
	"sono \u0295ali Rossi", "il sig. \U0002ebf0 Verdi",
	// Particles that join a name one after the other.
	"chiede De La De La De La Rossi", "de de de de luca e Lo Lo Greco", "sig. de de de de rossi porta",
}

// vary changes the letters of a value or what stands between them.
func vary(r *rand.Rand, v string) (string, string) {
	pick := func(s []string) string { return s[r.IntN(len(s))] }
	// at is the place of a character of v, in bytes.
	at := func() int {
		i := r.IntN(len(v) + 1)
		for i < len(v) && !utf8.RuneStart(v[i]) {
			i++
		}
		return i
	}
	words := strings.Fields(v)
	switch r.IntN(12) {
	case 0:
		return strings.ToUpper(v), "capitals"
	case 1:
		return strings.ToLower(v), "lower"
	case 2:
		if strings.ContainsRune(v, '\'') {
			return strings.ReplaceAll(v, "'", "’"), "apostrophe"
		}
		return pick([]string{"D'", "D’", "Dell'", "dell’", "d'", "DALL'"}) + words[len(words)-1], "apostrophe"
	case 3:
		i := at()
		return v[:i] + pick(emoji) + v[i:], "emoji inside"
	case 4:
		return pick(emoji) + v + pick(emoji), "emoji around"
	case 5:
		// An accent written as a mark of its own after a vowel.
		marked := strings.NewReplacer("à", "a\u0300", "è", "e\u0300", "é", "e\u0301", "ì", "i\u0300", "ò", "o\u0300", "ù", "u\u0300").Replace(v)
		if marked == v {
			if i := strings.IndexAny(v, "aeiouAEIOU"); i >= 0 {
				marked = v[:i+1] + "\u0301" + v[i+1:]
			}
		}
		return marked, "combining accent"
	case 6:
		return strings.Join(words, pick([]string{"\r\n", "\t", "  ", "\n", ", ", ". ", " - "})), "separator"
	case 7:
		i := at()
		return v[:i] + pick(odd) + v[i:], "odd character inside"
	case 8:
		return v + " " + pick(odd) + pick(words), "odd character beside"
	case 9:
		return pick([]string{"de ", "De ", "di ", "Lo ", "la ", "van ", "Della ", "d "}) + v, "particle"
	case 10:
		return strings.Join(words, "") + pick([]string{"2", "_1", "99", "@example.com", ".rossi"}), "glued"
	default:
		return v, "as written"
	}
}

func edge() error {
	names, addresses, err := values()
	if err != nil {
		return err
	}
	r := rand.New(rand.NewPCG(16, 1)) // #nosec G404 -- the same corpus on every run
	pick := func(s []string) string { return s[r.IntN(len(s))] }
	var out bytes.Buffer
	for i := range 2000 {
		var parts []part
		var tags []string
		value := func() {
			label, from := "person", names
			if r.IntN(4) == 0 {
				label, from = "address", addresses
			}
			v, tag := vary(r, pick(from))
			parts = append(parts, part{v, label})
			tags = append(tags, tag)
		}
		if r.IntN(10) == 0 {
			parts = append(parts, part{text: pick(tokens) + " "})
		}
		parts = append(parts, part{text: pick(openings)})
		value()
		parts = append(parts, part{text: pick(closings)})
		if r.IntN(4) == 0 {
			parts = append(parts, part{text: pick([]string{" e ", "; ", "\r\n", " " + pick(tokens) + " ", pick(emoji)})}, part{text: pick(openings)})
			value()
		}
		e := row{ID: fmt.Sprintf("edge-%04d", i), Style: "edge", Entities: []entity{}}
		var text strings.Builder
		at, n := 0, 0
		for _, p := range parts {
			length := utf8.RuneCountInString(p.text)
			if p.label != "" {
				e.Entities = append(e.Entities, entity{Start: at, End: at + length, Label: p.label, Tags: []string{tags[n]}})
				n++
			}
			at += length
			text.WriteString(p.text)
		}
		e.Text = text.String()
		if r.IntN(12) == 0 {
			e.Text = strings.ToUpper(e.Text)
			if utf8.RuneCountInString(e.Text) != at {
				e.Text = text.String()
			}
		}
		line, err := marshal(e)
		if err != nil {
			return err
		}
		out.Write(line)
	}
	for i, text := range apart {
		line, err := marshal(row{ID: fmt.Sprintf("edge-apart-%02d", i), Style: "edge", Text: text, Entities: []entity{}})
		if err != nil {
			return err
		}
		out.Write(line)
	}
	return os.WriteFile(filepath.Join(dir, "corpus", "edge.jsonl"), out.Bytes(), 0o644) // #nosec G306 -- a file of the repository
}

// answer is what /v1/analyze returns.
type answer struct {
	Model struct {
		Digest string `json:"digest"`
	} `json:"model"`
	Results []struct {
		Spans []struct {
			Start int     `json:"start"`
			End   int     `json:"end"`
			Kind  string  `json:"kind"`
			Score float64 `json:"score"`
		} `json:"spans"`
	} `json:"results"`
}

// record writes, for each set, the spans of each text in code points and no text.
func record(address string, sets []string) error {
	client := &http.Client{Timeout: 3 * time.Minute}
	for _, set := range sets {
		rows, err := corpus(set)
		if err != nil {
			return err
		}
		var out bytes.Buffer
		z := gzip.NewWriter(&out)
		digest := ""
		for batch := range slices.Chunk(rows, 16) {
			texts := make([]string, len(batch))
			for i, r := range batch {
				texts[i] = r.Text
			}
			body, err := marshal(map[string]any{"texts": texts, "timeout_ms": 120000})
			if err != nil {
				return err
			}
			resp, err := client.Post(address+"/v1/analyze", "application/json", bytes.NewReader(body))
			if err != nil {
				return err
			}
			raw, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				return err
			}
			var a answer
			if err := json.Unmarshal(raw, &a); err != nil || resp.StatusCode != http.StatusOK || len(a.Results) != len(batch) {
				return fmt.Errorf("%s: %s: %s", set, resp.Status, raw)
			}
			digest = strings.TrimPrefix(a.Model.Digest, "sha256:")
			for i, result := range a.Results {
				spans := [][]any{}
				for _, s := range result.Spans {
					spans = append(spans, []any{s.Start, s.End, s.Kind, s.Score})
				}
				line, err := marshal(map[string]any{"id": batch[i].ID, "spans": spans})
				if err != nil {
					return err
				}
				if _, err := z.Write(line); err != nil {
					return err
				}
			}
		}
		if err := z.Close(); err != nil {
			return err
		}
		if len(digest) != 64 {
			return fmt.Errorf("%s: no digest of a model", set)
		}
		path := filepath.Join(dir, "recorded", digest)
		if err := os.MkdirAll(path, 0o755); err != nil { // #nosec G301 -- a directory of the repository
			return err
		}
		if err := os.WriteFile(filepath.Join(path, set+".jsonl.gz"), out.Bytes(), 0o644); err != nil { // #nosec G306 -- a file of the repository
			return err
		}
		fmt.Fprintf(os.Stdout, "%s: %d texts\n", set, len(rows))
	}
	return nil
}
