package names

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// The four lists, as namesgen writes them: one entry a line, in lower case and sorted; after a tab, the residents
// who have the name, or how often the word is written in lower case. Sources and notices: NOTICE.md.
var (
	//go:embed data/first.txt
	firstData string
	//go:embed data/last.txt
	lastData string
	//go:embed data/towns.txt
	townData string
	//go:embed data/common.txt
	commonData string
)

// particles are the words of a surname or an address that are never a first name and never end a surname.
var particles = set("di de del dello della dei degli da dal dalla dalle lo la li le d dell dall el al ben bin van von san santa")

func set(words string) map[string]struct{} {
	m := map[string]struct{}{}
	for _, w := range strings.Fields(words) {
		m[w] = struct{}{}
	}
	return m
}

// Lists are the lists of names, surnames, towns and ordinary words, ready for lookups. Every word given to them
// is in lower case. A surname of more than one word has one space between them, also where it is written with an
// apostrophe ("d angelo"). Lists are not changed after they are built.
type Lists struct {
	first, last map[string]int // how many residents have the word as first name, as surname
	firsts      int            // the holders of all the first names
	lasts       int            // the holders of all the surnames
	towns       map[string]struct{}
	common      map[string]int // how often the word is written in lower case
}

var (
	loaded atomic.Bool
	load   = sync.OnceValue(func() *Lists {
		l, err := parse(firstData, lastData, townData, commonData)
		if err != nil {
			panic("names: the embedded lists: " + err.Error()) // TestDataFiles keeps this from happening
		}
		loaded.Store(true)
		return l
	})
)

// Load returns the lists embedded in the binary, built on the first call.
func Load() *Lists { return load() }

// Loaded reports whether Load has built the lists in this process.
func Loaded() bool { return loaded.Load() }

// Parse builds Lists from the contents of the four data files, in their format.
func Parse(first, last, towns, common []byte) (*Lists, error) {
	return parse(string(first), string(last), string(towns), string(common))
}

// parse keeps parts of its arguments as keys, so that the embedded text is not copied.
func parse(first, last, towns, common string) (*Lists, error) {
	l := &Lists{
		first:  make(map[string]int, strings.Count(first, "\n")),
		last:   make(map[string]int, strings.Count(last, "\n")),
		towns:  make(map[string]struct{}, strings.Count(towns, "\n")),
		common: make(map[string]int, strings.Count(common, "\n")),
	}
	for _, f := range []struct {
		file, data string
		counted    bool
		add        func(name string, count int)
	}{
		{"first.txt", first, true, func(name string, n int) {
			if _, ok := particles[name]; !ok && utf8.RuneCountInString(name) > 1 {
				l.first[name] = n
			}
		}},
		{"last.txt", last, true, func(name string, n int) { l.last[name] = n }},
		{"towns.txt", towns, false, func(name string, _ int) { l.towns[name] = struct{}{} }},
		{"common.txt", common, true, func(name string, n int) { l.common[name] = n }},
	} {
		line := 0
		for entry := range strings.Lines(f.data) {
			line++
			name, count, tab := strings.Cut(strings.TrimSuffix(entry, "\n"), "\t")
			n := 0
			if f.counted {
				var err error
				if n, err = strconv.Atoi(count); err != nil {
					return nil, fmt.Errorf("%s line %d: no count", f.file, line)
				}
			}
			if name == "" || tab != f.counted {
				return nil, fmt.Errorf("%s line %d: not an entry", f.file, line)
			}
			f.add(name, n)
		}
	}
	for _, n := range l.first {
		l.firsts += n
	}
	for _, n := range l.last {
		l.lasts += n
	}
	return l, nil
}

// Known reports whether w is a first name or a surname.
func (l *Lists) Known(w string) bool {
	if _, ok := l.first[w]; ok {
		return true
	}
	_, ok := l.last[w]
	return ok
}

// SureFirst reports whether w is a first name that is no ordinary word and no town.
func (l *Lists) SureFirst(w string) bool {
	_, ok := l.first[w]
	return ok && utf8.RuneCountInString(w) > 2 && !l.Common(w) && !l.Town(w)
}

// SureLast reports whether w is a surname that is no ordinary word and no town.
func (l *Lists) SureLast(w string) bool {
	_, ok := l.last[w]
	return ok && utf8.RuneCountInString(w) > 3 && !l.Common(w) && !l.Town(w)
}

// Pair reports whether a first name and the words of a surname, side by side, are a person. Common words pass
// only when they are rare in lower case, and both written with a capital (capitals) or not both common.
func (l *Lists) Pair(first string, last []string, capitals bool) bool {
	if len(last) == 0 {
		return false
	}
	end := last[len(last)-1]
	if _, ok := l.first[first]; !ok {
		return false
	}
	if _, ok := l.last[strings.Join(last, " ")]; !ok {
		return false
	}
	if _, ok := particles[end]; ok {
		return false
	}
	seen := max(l.common[end], l.common[first])
	return capitals && seen < 2000 || seen < 300 && (!l.Common(first) || !l.Common(end))
}

// Holders gives how many residents have the word as first name and as surname.
func (l *Lists) Holders(w string) (first, last int) { return l.first[w], l.last[w] }

// Listed reports whether w is in the list of first names and in that of surnames. A word can be in a list with no
// holder counted.
func (l *Lists) Listed(w string) (first, last bool) {
	_, first = l.first[w]
	_, last = l.last[w]
	return first, last
}

// Totals gives the holders of all first names and of all surnames of the lists.
func (l *Lists) Totals() (first, last int) { return l.firsts, l.lasts }

// Particle reports whether w, in lower case, is a particle of a surname or an address.
func Particle(w string) bool {
	_, ok := particles[w]
	return ok
}

// Town reports whether w is the name of a town.
func (l *Lists) Town(w string) bool {
	_, ok := l.towns[w]
	return ok
}

// Common reports whether w is also an ordinary word.
func (l *Lists) Common(w string) bool {
	_, ok := l.common[w]
	return ok
}

// LastWithApostrophe reports whether prefix and rest ("d", "angelo") are a listed surname whose second part is
// no ordinary word.
func (l *Lists) LastWithApostrophe(prefix, rest string) bool {
	_, ok := l.last[prefix+" "+rest]
	return ok && !l.Common(rest)
}
