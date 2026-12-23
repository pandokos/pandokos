// Command namesgen writes the lists of names of the package names, data/*.txt and the outputs of sources.json,
// from the files that fetch.sh downloads. The same files give the same bytes.
//
//	go run ./internal/modules/pseudonymization/names/namesgen -raw local/names-raw
//
// A file whose SHA-256 is not the one of sources.json is refused; -update records the new sums and rows, for a
// new snapshot.
package main

import (
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"crypto/md5" //nolint:gosec // picks one sentence in four, as the prototype did; no security use
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// column says where the names are in a published table.
type column struct {
	first     bool // first names, else surnames
	separator rune
	index     int
	counted   bool // the table says how many residents have each name
}

var tables = map[string]column{
	"first-lecce":           {first: true, separator: ',', index: 0, counted: true},
	"first-vicenza":         {first: true, separator: ';', index: 1},
	"first-vittorio-veneto": {first: true, separator: ';', index: 1},
	"first-reggio-emilia":   {first: true, separator: ',', index: 0, counted: true},
	"last-barcellona":       {separator: ',', index: 1},
	"last-matera":           {separator: ',', index: 0},
	"last-lecce":            {separator: ',', index: 0, counted: true},
	"last-reggio-emilia":    {separator: ';', index: 0, counted: true},
	"last-firenze":          {separator: ',', index: 0, counted: true},
}

// maxWords is the most words of a surname that is kept: a longer one is the whole surname of one person.
const maxWords = 3

type source struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	Publisher   string `json:"publisher"`
	Licence     string `json:"licence"`
	LicencePage string `json:"licence_page"`
	Attribution string `json:"attribution"`
	Read        string `json:"read"`
	SHA256      string `json:"sha256"`
	Rows        int    `json:"rows"`
}

type output struct {
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
	Entries int    `json:"entries"`
}

type manifest struct {
	Sources []source `json:"sources"`
	Outputs []output `json:"outputs"`
}

// lists are what the sources give: each name with the residents who have it.
type lists struct {
	first, last, towns, common map[string]int
	longSurnames               int
}

func main() {
	raw := flag.String("raw", "local/names-raw", "the directory of the downloaded sources")
	dir := flag.String("dir", "internal/modules/pseudonymization/names", "the directory of sources.json and data/")
	update := flag.Bool("update", false, "record the sums and rows of the downloaded files in sources.json")
	flag.Parse()
	if err := run(*raw, *dir, *update, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "namesgen:", err)
		os.Exit(1)
	}
}

func run(raw, dir string, update bool, out io.Writer) error {
	path := filepath.Join(dir, "sources.json")
	b, err := os.ReadFile(path) //nolint:gosec // the directory of the command line
	if err != nil {
		return err
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	l := lists{first: map[string]int{}, last: map[string]int{}, towns: map[string]int{}, common: map[string]int{}}
	for i := range m.Sources {
		s := &m.Sources[i]
		data, err := os.ReadFile(filepath.Join(raw, s.Name)) //nolint:gosec // the directory of the command line
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != s.SHA256 && !update {
			return fmt.Errorf("%s: SHA-256 %s is not the one of sources.json (-update for a new snapshot)", s.Name, got)
		} else {
			s.SHA256 = got
		}
		rows, err := l.add(s.Name, data)
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
		if rows == 0 {
			return fmt.Errorf("%s: no row", s.Name)
		}
		s.Rows = rows
	}
	damaged := 0
	for _, entries := range []map[string]int{l.first, l.last, l.towns, l.common} {
		for name := range entries {
			// A character that the source had already lost: no text holds such a name.
			if strings.ContainsRune(name, utf8.RuneError) {
				delete(entries, name)
				damaged++
			}
		}
	}
	m.Outputs = nil
	for _, f := range []struct {
		name    string
		entries map[string]int
		counted bool
	}{{"first.txt", l.first, true}, {"last.txt", l.last, true}, {"towns.txt", l.towns, false}, {"common.txt", l.common, true}} {
		content := render(f.entries, f.counted)
		if err := os.WriteFile(filepath.Join(dir, "data", f.name), content, 0o644); err != nil { //nolint:gosec // a file of the repository
			return err
		}
		sum := sha256.Sum256(content)
		m.Outputs = append(m.Outputs, output{File: f.name, SHA256: hex.EncodeToString(sum[:]), Entries: len(f.entries)})
		fmt.Fprintf(out, "%-10s %d entries\n", f.name, len(f.entries))
	}
	fmt.Fprintf(out, "surnames of more than %d words left out: %d\n", maxWords, l.longSurnames)
	fmt.Fprintf(out, "entries with a replacement character left out: %d\n", damaged)
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(m); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644) //nolint:gosec // a file of the repository
}

// render writes one entry a line, sorted by bytes.
func render(entries map[string]int, counted bool) []byte {
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b bytes.Buffer
	for _, k := range keys {
		b.WriteString(k)
		if counted {
			b.WriteByte('\t')
			b.WriteString(strconv.Itoa(entries[k]))
		}
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// add takes the names or words of one source and returns how many rows it has.
func (l *lists) add(name string, data []byte) (int, error) {
	switch name {
	case "wikidata-first", "wikidata-last", "towns":
		labels, err := labels(data)
		if err != nil {
			return 0, err
		}
		for _, label := range labels {
			switch name {
			case "wikidata-first":
				l.addFirst(label, 0)
			case "wikidata-last":
				l.addLast(label, 0)
			default:
				if t := normal(label); t != "" {
					l.towns[t] = 0
				}
			}
		}
		return len(labels), nil
	case "sentences":
		return l.addSentences(data)
	}
	c, ok := tables[name]
	if !ok {
		return 0, errors.New("a source that namesgen does not know")
	}
	rows, err := table(data, c.separator)
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		if len(row) <= c.index {
			continue
		}
		value := strings.ToLower(strings.TrimSpace(row[c.index]))
		if value == "" {
			continue
		}
		holders := 0
		if c.counted {
			for _, cell := range row[1:] {
				if n, err := strconv.Atoi(strings.TrimSpace(cell)); err == nil && n >= 0 {
					holders = n
				}
			}
		}
		if c.first {
			l.addFirst(value, holders)
		} else {
			l.addLast(value, holders)
		}
	}
	return len(rows), nil
}

// addFirst adds the words of a first name of at most three of them.
func (l *lists) addFirst(value string, holders int) {
	words := strings.Fields(strings.ToLower(value))
	if len(words) > maxWords {
		return
	}
	for _, w := range words {
		l.first[w] += holders
	}
}

// addLast adds a surname, its apostrophes written as one space.
func (l *lists) addLast(value string, holders int) {
	s := normal(strings.NewReplacer("'", " ", "’", " ").Replace(value))
	switch {
	case s == "":
	case len(strings.Fields(s)) > maxWords:
		l.longSurnames++
	default:
		l.last[s] += holders
	}
}

// normal is a name in lower case with single spaces.
func normal(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// labels are the values of ?l in a result of a SPARQL query.
func labels(data []byte) ([]string, error) {
	var r struct {
		Results struct {
			Bindings []struct {
				L struct {
					Value string `json:"value"`
				} `json:"l"`
			} `json:"bindings"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	out := make([]string, len(r.Results.Bindings))
	for i, b := range r.Results.Bindings {
		out[i] = b.L.Value
	}
	return out, nil
}

// table reads a CSV file, or the first CSV file of a ZIP archive, and returns its rows without the header. A file
// that is not UTF-8 is read as Latin-1: two of the published tables are, with their accented capitals.
func table(data []byte, separator rune) ([][]string, error) {
	if bytes.HasPrefix(data, []byte("PK")) {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(z.File, func(f *zip.File) bool { return strings.HasSuffix(f.Name, ".csv") })
		if i < 0 {
			return nil, errors.New("the archive holds no CSV file")
		}
		f, err := z.File[i].Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		if data, err = io.ReadAll(io.LimitReader(f, 64<<20)); err != nil {
			return nil, err
		}
	}
	text := string(data)
	if !utf8.Valid(data) {
		runes := make([]rune, len(data))
		for i, b := range data {
			runes[i] = rune(b)
		}
		text = string(runes)
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes = separator, -1, true
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[1:], nil
}

// addSentences counts how often each word is written in lower case. One sentence in four is left out, to test on
// it, and so are the words seen once.
func (l *lists) addSentences(data []byte) (int, error) {
	text, err := io.ReadAll(io.LimitReader(bzip2.NewReader(bytes.NewReader(data)), 256<<20))
	if err != nil {
		return 0, err
	}
	count := map[string]int{}
	lines := strings.Split(strings.TrimRight(string(text), "\n"), "\n")
	for i, line := range lines {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		if len(fields) < 3 {
			return 0, fmt.Errorf("line %d has no sentence", i+1)
		}
		sum := md5.Sum([]byte(fields[2])) //nolint:gosec // not used for security
		if sum[len(sum)-1]%4 == 0 {
			continue
		}
		for _, w := range strings.FieldsFunc(fields[2], func(r rune) bool { return !letter(r) }) {
			if lower(w) {
				count[w]++
			}
		}
	}
	for w, n := range count {
		if n >= 2 {
			l.common[w] = n
		}
	}
	return len(lines), nil
}

// letter reports whether r is part of a word as the prototype's [^\W\d_] has it: a letter, or a number that is
// no decimal digit.
func letter(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) && !unicode.IsDigit(r) }

// lower reports what Python's str.islower does: a character in lower case and none in upper or title case.
func lower(w string) bool {
	found := false
	for _, r := range w {
		switch {
		case unicode.IsUpper(r), unicode.IsTitle(r), unicode.Is(unicode.Other_Uppercase, r):
			return false
		case unicode.IsLower(r), unicode.Is(unicode.Other_Lowercase, r):
			found = true
		}
	}
	return found
}
