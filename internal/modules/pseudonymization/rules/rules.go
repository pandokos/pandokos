package rules

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// Kind says what a finding is.
type Kind string

// The kinds of a finding.
const (
	Name    Kind = "name"
	Address Kind = "address"
)

// Finding is a part of a text to be replaced, as byte offsets.
type Finding struct {
	Start, End int
	Kind       Kind
}

const (
	sure = .5  // the score from which a span of the recognizer is taken as it is
	weak = .15 // the score from which a span is taken when the lists know the word
	// A title or a label announces at most this many words that are no particle.
	announced = 3
)

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var (
	// particles are the words of a surname or an address that do not stand for a name by themselves.
	particles = words("di de del dello della dei degli da dal dalla dalle lo la li le d dell dall el al ben bin van von san santa")
	// verbLike are words that follow a title or a label and are no name.
	verbLike = words("ha è e o che chi non ho sono sta viene arriva per con a in il i gli un una mi si ci ma se")
)

// finder holds what is known of each word of one text while the rules run over it.
type finder struct {
	*text
	lists       *names.Lists // nil: the rules alone
	low         []string     // each word in lower case
	name, place []bool
	hint        []float64 // the highest score of the recognizer on the word
}

// Find corrects the answer of a recognizer for one text and returns what is to be replaced: whole words, sorted,
// not overlapping, as byte offsets on rune boundaries. spans may be nil: the rules and the lists then work alone.
func Find(s string, spans []recognizer.Span, lists *names.Lists) []Finding {
	f := run(s, spans, lists)
	var out []Finding
	for i, m := range f.marks {
		// A name has no digits. Without this, the dates and times of structured data are taken for personal data.
		switch {
		case f.place[i]:
			out = append(out, Finding{f.off[m[0]], f.off[m[1]], Address})
		case f.name[i] && !hasDigit(f.word(i)):
			out = append(out, Finding{f.off[m[0]], f.off[m[1]], Name})
		}
	}
	return out
}

// run marks the words of a text that are a name or a part of an address.
func run(s string, spans []recognizer.Span, lists *names.Lists) *finder {
	t := read(s)
	n := len(t.marks)
	f := &finder{text: t, lists: lists, low: make([]string, n), name: make([]bool, n), place: make([]bool, n), hint: make([]float64, n)}
	for i := range n {
		f.low[i] = toLower(f.word(i))
	}
	f.recognized(spans)
	f.streets()
	f.announcedNames()
	shouted := isUpper(s) // the whole text is in capitals, which then say nothing
	if lists != nil {
		f.listed()
		f.pairs(shouted)
	}
	f.apostrophised()
	f.particled(shouted)
	return f
}

func (f *finder) word(i int) string { return f.slice(f.marks[i][0], f.marks[i][1]) }

// gap is what stands between a word and the next.
func (f *finder) gap(i int) string { return f.slice(f.marks[i][1], f.marks[i+1][0]) }

// apart reports whether punctuation or a new line stands between two words.
func (f *finder) apart(i, j int) bool {
	for ; i < j; i++ {
		if strings.ContainsAny(f.gap(i), ".,;:!?\n") {
			return true
		}
	}
	return false
}

func (f *finder) capitalised(i int) bool { return isUpper(f.slice(f.marks[i][0], f.marks[i][0]+1)) }

// cover makes an address of every word between two characters.
func (f *finder) cover(from, to int) {
	f.over(from, to, func(i int) { f.place[i] = true })
}

// recognized keeps the score of each word and takes the sure spans as a name, or as an address when they start
// with a word for a street. The kind that the recognizer gave is not used.
func (f *finder) recognized(spans []recognizer.Span) {
	for _, s := range spans {
		from, to := f.char(s.Start), f.char(s.End)
		if from >= to {
			continue
		}
		isStreet := startsStreet.MatchString(f.enc[from:to])
		f.over(from, to, func(i int) {
			f.hint[i] = max(f.hint[i], s.Score)
			if s.Score < sure {
				return
			}
			if isStreet {
				f.place[i] = true
			} else {
				f.name[i] = true
			}
		})
	}
}

// follow returns the end of what follows an address that ends at a character.
func (f *finder) follow(at int) (int, bool) {
	m := after.FindStringIndex(f.enc[at:])
	if m == nil {
		return at, false
	}
	return at + m[1], true
}

// streets makes addresses of streets with a number or with capitalised words, and gives to an address already
// found the number, staircase and town that follow it.
func (f *finder) streets() {
	for _, m := range numbered.FindAllStringIndex(f.enc, -1) {
		f.cover(m[0], m[1])
	}
	for _, m := range named.FindAllStringIndex(f.enc, -1) {
		f.cover(m[0], m[1])
		if end, ok := f.follow(m[1]); ok {
			f.cover(m[0], end)
		}
	}
	for i, m := range f.marks {
		if !f.place[i] || i+1 < len(f.marks) && f.place[i+1] {
			continue
		}
		if end, ok := f.follow(m[1]); ok && end > m[1] {
			f.cover(m[0], end)
		}
	}
}

// wordlike reports whether there is a word at i that starts with a letter and has more than one character.
func (f *finder) wordlike(i int) bool {
	if i >= len(f.marks) || f.marks[i][1]-f.marks[i][0] < 2 {
		return false
	}
	return startsWithLetter(f.word(i))
}

// announcedNames takes the words after a title or a label: one word, more if they have a capital or belong to a
// surname with a particle.
func (f *finder) announcedNames() {
	for _, m := range titles.FindAllStringIndex(f.enc, -1) {
		i := sort.Search(len(f.marks), func(k int) bool { return f.marks[k][0] >= m[1] })
		taken := 0
	run:
		for f.wordlike(i) && taken < announced && !verbLike[f.low[i]] && !atTitle.MatchString(f.enc[f.marks[i][0]:]) {
			switch {
			case particles[f.low[i]]:
				if !f.wordlike(i + 1) {
					break run
				}
			case f.capitalised(i) || taken == 0 && !f.ordinary(f.low[i]):
				taken++
			default:
				break run
			}
			f.name[i] = true
			i++
			if i < len(f.marks) && f.apart(i-1, i) {
				break
			}
		}
	}
}

// ordinary reports whether a word is an ordinary word and no name.
func (f *finder) ordinary(w string) bool {
	return f.lists != nil && f.lists.Common(w) && !f.lists.Known(w)
}

// listed takes the words that the lists know well enough, by one of four signs.
func (f *finder) listed() {
	n := len(f.marks)
	for i, low := range f.low {
		if f.place[i] || f.name[i] || len([]rune(low)) < 2 {
			continue
		}
		capital := f.capitalised(i) && !isUpper(f.word(i))
		inside := i > 0 && !strings.ContainsAny(f.gap(i-1), ".!?:\n")
		switch {
		// The recognizer doubted and the lists know the word.
		case f.hint[i] >= weak && f.lists.Known(low):
		case f.lists.SureFirst(low):
		case f.lists.SureLast(low) && (capital && i > 0 || n == 1):
		// A capital inside a sentence.
		case capital && inside && f.lists.Known(low) && !f.lists.Town(low) && !particles[low]:
		default:
			continue
		}
		f.name[i] = true
	}
}

// pairs takes a name and a surname side by side, either order, even when both are common words. A surname is
// here at most three words.
func (f *finder) pairs(shouted bool) {
	n := len(f.marks)
	// pair takes the words from i to j when the word first is a first name and those from from to to a surname.
	pair := func(i, j, first, from, to int) {
		capitals := !shouted && f.capitalised(first) && f.capitalised(to)
		if f.lists.Pair(f.low[first], f.low[from:to+1], capitals) {
			for k := i; k <= j; k++ {
				f.name[k] = true
			}
		}
	}
	for i := range n {
		for j := i + 1; j <= i+3 && j < n; j++ {
			if f.anyPlace(i, j) || f.apart(i, j) {
				continue
			}
			// The first name is the first word or the last, and the surname the others.
			pair(i, j, i, i+1, j)
			if j == i+1 {
				pair(i, j, j, i, i)
				continue
			}
			pair(i, j, j, i, j-1)
		}
	}
}

func (f *finder) anyPlace(i, j int) bool {
	for ; i <= j; i++ {
		if f.place[i] {
			return true
		}
	}
	return false
}

// apostrophised takes the surnames with an apostrophe. Two capitals are enough ("Dell'Olio", unlike "Dell'olio");
// in lower case the whole surname must be in the lists and its second part must not be an ordinary word.
func (f *finder) apostrophised() {
	for _, m := range apostrophes.FindAllStringSubmatchIndex(f.enc, -1) {
		prefix, rest := f.slice(m[2], m[3]), f.slice(m[4], m[5])
		listed := f.lists != nil && f.lists.LastWithApostrophe(toLower(prefix), toLower(rest))
		if initial, _ := utf8.DecodeRuneInString(prefix); !listed && (!upper(initial) || !isTitle(rest)) {
			continue
		}
		f.over(m[0], m[1], func(i int) {
			if !f.place[i] {
				f.name[i] = true
			}
		})
	}
}

// particled joins a particle to the name that follows it when it is written with a capital, stands before an
// apostrophe, or is between two parts of a name. A particle that becomes part of a name can join the one before
// it and the one after it, which are therefore looked at again.
func (f *finder) particled(shouted bool) {
	n := len(f.marks)
	todo := make([]int, 0, n)
	for i := n - 1; i >= 0; i-- {
		todo = append(todo, i)
	}
	for len(todo) > 0 {
		i := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if i < 0 || i+1 >= n || f.name[i] || !particles[f.low[i]] || !f.name[i+1] || f.apart(i, i+1) {
			continue
		}
		after := f.gap(i)
		glued := strings.HasPrefix(after, "'") || strings.HasPrefix(after, "’")
		if f.capitalised(i) && !shouted || glued || i > 0 && f.name[i-1] {
			f.name[i] = true
			todo = append(todo, i-1, i+1)
		}
	}
}
