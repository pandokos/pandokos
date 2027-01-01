package detect

import (
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// folding is a way of writing a text so that a known value is found by its characters.
type folding int

const (
	asWritten folding = iota // the characters of the value
	composed                 // in NFC: a name word of a scope that keeps names exact
	words                    // no capitals, no accents, one apostrophe, each run of spaces one space
	joined                   // the letters and digits, no capitals, no accents: see fold
	caseless                 // as canon.Written writes: accents count
	foldings
)

// viewOf is the folding in which a value is looked for, by its key: one that holds a digit and was given is found
// whatever stands between its letters and digits.
func viewOf(key string, keptAsWritten bool) folding {
	if keptAsWritten || strings.IndexFunc(key, unicode.IsDigit) < 0 {
		return words
	}
	return joined
}

// wanted is a known value to look for.
type wanted struct {
	key  string // folded
	what piece  // its kind, label and rank
}

// search is what of a scope is looked for.
type search struct {
	mode canon.Mode
	// spelled are the values, and apart from them the name words, sorted by key in each folding: where a value ends
	// is not where a name does.
	spelled [foldings][2][]wanted
	// names are the name words as they are looked for.
	names map[string]bool
}

// nameFolding is how a name word is compared with the start of a word of a text.
func (s *search) nameFolding() folding {
	if s.mode == canon.Exact {
		return composed
	}
	return words
}

func newSearch(known scope.Known) *search {
	s := &search{mode: known.Mode, names: map[string]bool{}}
	exact := known.Mode == canon.Exact
	spell := func(how folding, list int, key string, what piece) {
		if key = fold(how, key).s; key != "" {
			s.spelled[how][list] = append(s.spelled[how][list], wanted{key: key, what: what})
		}
	}
	for i, v := range known.Values {
		if v.Ref.Kind == scope.KindText {
			continue // it has the shape of a token, and those are taken first
		}
		what := piece{kind: v.Ref.Kind, label: v.Ref.Label, rank: i + 1, given: !v.AsWritten}
		// Of two values for one span, one kept as written, which has every sign of it, answers before one that was given.
		if what.given {
			what.rank += len(known.Values)
		}
		how := asWritten
		if !exact {
			how = viewOf(v.Key, v.AsWritten)
		}
		spell(how, 0, v.Key, what)
	}
	for _, key := range known.Names {
		how := composed
		if !exact {
			how = viewOf(key, false)
		}
		spell(how, 1, key, piece{kind: scope.KindName, given: true})
		s.names[fold(s.nameFolding(), key).s] = true
	}
	for how := range s.spelled {
		for n, list := range s.spelled[how] {
			slices.SortFunc(list, func(a, b wanted) int {
				if c := strings.Compare(a.key, b.key); c != 0 {
					return c
				}
				return a.what.rank - b.what.rank
			})
			s.spelled[how][n] = slices.CompactFunc(list, func(a, b wanted) bool { return a.key == b.key })
		}
	}
	return s
}

// in gives the places of a view that are a known value. A region that holds a backslash is read twice, as it is and
// with its escapes decoded: a value that either reading holds is found. A number is taken whole.
func (s *search) in(f *finding) (out []piece) {
	for _, r := range f.parts {
		text := f.text[r.start:r.end]
		found := func(what piece, start, end int) {
			what.start, what.end = r.start+start, r.start+end
			if r.number {
				what.start, what.end, what.value = r.start, r.end, ""
			}
			out = append(out, what)
		}
		s.read(text, func(what piece, start, end int) {
			what.value = text[start:end]
			found(what, start, end)
		})
		if strings.IndexByte(text, '\\') < 0 {
			continue
		}
		if again := jsontext.Reading(text); again.Text() != text {
			s.read(again.Text(), func(what piece, start, end int) {
				what.value = again.Text()[start:end]
				from, to := again.Place(start, end)
				found(what, from, to)
			})
		}
	}
	return out
}

// matches are the places of a text, read as it stands, that are a known value.
func (s *search) matches(text string) (out []piece) {
	s.read(text, func(what piece, start, end int) {
		what.start, what.end, what.value = start, end, text[start:end]
		out = append(out, what)
	})
	return out
}

// read calls found with each place of text that is a known value.
func (s *search) read(text string, found func(what piece, start, end int)) {
	for how, lists := range s.spelled {
		if len(lists[0])+len(lists[1]) == 0 {
			continue
		}
		view := fold(folding(how), text)
		for _, list := range lists {
			if len(list) > 0 {
				spelled(list, text, view, found)
			}
		}
	}
}

// spelled finds the values written in text, on the boundaries of words and numbers. The values of a list are all
// name words, or none is.
func spelled(list []wanted, text string, view folded, found func(what piece, start, end int)) {
	name := list[0].what.kind == scope.KindName
	for at := 0; at < len(view.s); at++ {
		if !view.begins(at) {
			continue
		}
		start := view.start(at)
		if canon.Joined(text, start, name) {
			continue
		}
		// The keys that have the first d bytes of what is read are list[low:high]; one of d bytes is the first.
		low, high := 0, len(list)
		for d := 0; at+d < len(view.s) && low < high; d++ {
			c, from := view.s[at+d], low
			low += sort.Search(high-from, func(i int) bool { k := list[from+i].key; return len(k) > d && k[d] >= c })
			from = low
			high = from + sort.Search(high-from, func(i int) bool { return list[from+i].key[d] > c })
			if low == high || len(list[low].key) != d+1 || !view.ends(at+d) {
				continue
			}
			if end := view.end(at + d); !canon.Joined(text, end, name) {
				found(list[low].what, start, end)
			}
		}
	}
}

// folded is a folded text and, for each of its bytes, the part of the text it comes from. A text as written has no
// such record.
type folded struct {
	s        string
	from, to []int32
}

func (f folded) start(i int) int {
	if f.from == nil {
		return i
	}
	return int(f.from[i])
}

func (f folded) end(i int) int {
	if f.to == nil {
		return i + 1
	}
	return int(f.to[i])
}

// begins and ends report whether the byte i is the first, or the last, that its part of the text gave: a match
// does not cut through one character and its accents.
func (f folded) begins(i int) bool {
	if f.from == nil {
		return utf8.RuneStart(f.s[i])
	}
	return i == 0 || f.from[i] != f.from[i-1]
}

func (f folded) ends(i int) bool {
	if f.to == nil {
		return i+1 == len(f.s) || utf8.RuneStart(f.s[i+1])
	}
	return i+1 == len(f.s) || f.to[i] != f.to[i+1]
}

// foldCharacter writes one character, with its accents, in a folding.
func foldCharacter(how folding, part string) string {
	switch how {
	case composed:
		return canon.NFC(part)
	case words, joined:
		return canon.Plain(part)
	case caseless:
		// Composed again: some letters and marks compose only in lower case.
		return canon.NFC(canon.Lower(part))
	}
	return part
}

// foldedASCII is what foldCharacter gives for each ASCII character: most of a text is read from here, without the
// tables of Unicode. Which way a character is read depends on the character only, never on what is looked for.
var foldedASCII = func() (t [foldings][utf8.RuneSelf]string) {
	for how := range foldings {
		for c := range rune(utf8.RuneSelf) {
			t[how][c] = foldCharacter(how, string(c))
		}
	}
	return t
}()

// fold writes text in a folding, one character with its accents at a time. In the words and the caseless views a
// run of spaces is one space, and the apostrophes of a keyboard are the plain one. The joined view keeps letters and
// numbers, each with its marks: a run of anything else is dropped when it has at most maxBetween characters and no
// line break, and is one space otherwise, which no key holds. A percent escape is always such a space.
func fold(how folding, text string) folded {
	if how == asWritten {
		return folded{s: text}
	}
	out := folder{text: make([]byte, 0, len(text)), from: make([]int32, 0, len(text)), to: make([]int32, 0, len(text))}
	for i := 0; i < len(text); {
		if how == joined && percentEscape(text, i) {
			out.skip(i, i+percentLength)
			out.parted, out.kept = true, false
			i += percentLength
			continue
		}
		n := 1
		if text[i] >= utf8.RuneSelf || i+1 < len(text) && text[i+1] >= utf8.RuneSelf {
			if n = norm.NFC.NextBoundaryInString(text[i:], true); n <= 0 {
				n = len(text) - i
			}
		}
		var part string
		if n == 1 && text[i] < utf8.RuneSelf {
			part = foldedASCII[how][text[i]]
		} else {
			part = foldCharacter(how, text[i:i+n])
		}
		// A mark that the view drops, and that stands alone, stays with the letter before it.
		if part == "" {
			out.extend(i, i+n)
		}
		for _, r := range part {
			switch {
			case how == composed:
			case how == joined:
				out.join(r, i, i+n)
				continue
			case r == '’' || r == modifierApostrophe:
				r = '\''
			case unicode.IsSpace(r):
				if last := len(out.text) - 1; last >= 0 && out.text[last] == ' ' {
					continue
				}
				r = ' '
			}
			out.write(r, i, i+n)
		}
		i += n
	}
	return folded{s: string(out.text), from: out.from, to: out.to}
}

// modifierApostrophe is an apostrophe that a keyboard writes, although Unicode calls it a letter.
const modifierApostrophe = 'ʼ'

// maxBetween is the most characters between two letters or digits of one value that is found whatever stands between
// them.
const maxBetween = 3

// folder builds a folded text.
type folder struct {
	text     []byte
	from, to []int32
	// Of the joined view: kept says that a mark here belongs to a letter or a number; between counts the characters of
	// the run that is being dropped, which starts and ends at start and end; parted says that the run parts two values.
	kept, parted        bool
	between, start, end int
}

// write adds a character that comes from the text between from and to.
func (f *folder) write(r rune, from, to int) {
	size := len(f.text)
	f.text = utf8.AppendRune(f.text, r)
	for range len(f.text) - size {
		f.from, f.to = append(f.from, int32(from)), append(f.to, int32(to)) //nolint:gosec // a text is far under 2 GiB
	}
}

// extend makes what ends at from end at to.
func (f *folder) extend(from, to int) {
	for n := len(f.to) - 1; n >= 0 && int(f.to[n]) == from; n-- {
		f.to[n] = int32(to) //nolint:gosec // a text is far under 2 GiB
	}
}

// skip drops a part of the text.
func (f *folder) skip(from, to int) {
	if f.between == 0 && !f.parted {
		f.start = from
	}
	f.between, f.end = f.between+1, to
}

// join adds a character to the joined view.
func (f *folder) join(r rune, from, to int) {
	if !unicode.IsMark(r) {
		f.kept = r != modifierApostrophe && (unicode.IsLetter(r) || unicode.IsNumber(r))
	}
	if !f.kept {
		f.skip(from, to)
		f.parted = f.parted || f.between > maxBetween || lineBreak(r)
		return
	}
	if f.parted {
		f.write(' ', f.start, f.end)
	}
	f.between, f.parted = 0, false
	f.write(r, from, to)
}

// lineBreak reports whether r ends a line: a control character that is a space, the tab apart, or a separator of
// lines or paragraphs.
func lineBreak(r rune) bool {
	return r != '\t' && unicode.IsControl(r) && unicode.IsSpace(r) || unicode.In(r, unicode.Zl, unicode.Zp)
}

// percentLength is that of a percent escape of a URL, such as "%3D".
const percentLength = 3

func percentEscape(text string, i int) bool {
	hex := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
	return text[i] == '%' && i+percentLength <= len(text) && hex(text[i+1]) && hex(text[i+2])
}
