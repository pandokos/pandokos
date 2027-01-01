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
	asWritten   folding = iota // the characters of the value
	composed                   // in NFC: a name word of a scope that keeps names exact
	lowered                    // no capitals: e-mail addresses, and the letters of an identifier
	nameWord                   // no capitals, no accents, one apostrophe and no space after it
	addressText                // no capitals; spaces, the + of a query and , . ; are one space
	spaced                     // no capitals; a run of spaces is one space
	foldings
)

// wanted is a known value to look for.
type wanted struct {
	key  string // folded
	what piece  // its kind, label and rank
}

// search is what of a scope is looked for.
type search struct {
	mode canon.Mode
	// cut are the values found by the key of a part of a text that may be one, by kind and key.
	cut map[canon.Kind]map[string]piece
	// spelled are the values found by their characters, sorted by key in each folding.
	spelled [foldings][]wanted
	// names are the name words as they are looked for.
	names map[string]bool
}

func newSearch(known scope.Known) *search {
	s := &search{mode: known.Mode, cut: map[canon.Kind]map[string]piece{}, names: map[string]bool{}}
	exact := known.Mode == canon.Exact
	spell := func(how folding, key string, what piece) {
		if key = fold(how, key).s; key != "" {
			s.spelled[how] = append(s.spelled[how], wanted{key: key, what: what})
		}
	}
	for i, v := range known.Values {
		what := piece{kind: v.Ref.Kind, label: v.Ref.Label, rank: i + 1}
		switch v.Ref.Kind {
		case canon.Text:
			// It has the shape of a token, and those are taken first.
		case canon.Phone, canon.Email, canon.TaxCode, canon.IBAN, canon.BankAccount, canon.Card, canon.VAT:
			// The key as it stands is looked for too: it finds what no cut of the text gives.
			switch {
			case exact || what.kind == canon.Phone:
				spell(asWritten, v.Key, what)
			default:
				spell(lowered, v.Key, what)
			}
			// Only the known value says where an e-mail address ends.
			if exact || what.kind == canon.Email {
				continue
			}
			if s.cut[what.kind] == nil {
				s.cut[what.kind] = map[string]piece{}
			}
			if _, ok := s.cut[what.kind][v.Key]; !ok {
				s.cut[what.kind][v.Key] = what
			}
		case canon.Address:
			if exact {
				spell(asWritten, v.Key, what)
			} else {
				spell(addressText, v.Key, what)
			}
		case canon.Place, canon.IdentityDocument, canon.IDCode, canon.Date, canon.Organization, canon.Account,
			canon.Secret, canon.NetworkAddress, canon.URL, canon.Coordinates, canon.Vehicle:
			if exact {
				spell(asWritten, v.Key, what)
			} else {
				spell(spaced, v.Key, what)
			}
		default:
			spell(asWritten, v.Key, what)
		}
	}
	for _, key := range known.Names {
		how := nameWord
		if exact {
			how = composed
		}
		spell(how, key, piece{kind: canon.Name})
		s.names[fold(how, key).s] = true
	}
	for how := range s.spelled {
		list := s.spelled[how]
		slices.SortFunc(list, func(a, b wanted) int {
			if c := strings.Compare(a.key, b.key); c != 0 {
				return c
			}
			return a.what.rank - b.what.rank
		})
		s.spelled[how] = slices.CompactFunc(list, func(a, b wanted) bool { return a.key == b.key })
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
	for kind, keys := range s.cut {
		for _, c := range canon.Candidates(kind, s.mode, text) {
			if what, ok := keys[c.Key]; ok {
				found(what, c.Start, c.End)
			}
		}
	}
	for how, list := range s.spelled {
		if len(list) > 0 {
			spelled(list, text, fold(folding(how), text), found)
		}
	}
}

// spelled finds the values written in text, on the boundaries of words and numbers. The values of a list are all
// name words, or none is.
func spelled(list []wanted, text string, view folded, found func(what piece, start, end int)) {
	name := list[0].what.kind == canon.Name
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
	case nameWord:
		return canon.Plain(part)
	case lowered, addressText, spaced:
		return canon.Lower(part)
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

// fold writes text in a folding, one character with its accents at a time.
func fold(how folding, text string) folded {
	if how == asWritten {
		return folded{s: text}
	}
	out := make([]byte, 0, len(text))
	from, to := make([]int32, 0, len(text)), make([]int32, 0, len(text))
	for i := 0; i < len(text); {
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
		for _, r := range part {
			switch {
			case how == nameWord && r == '\u2019':
				r = '\''
			case how == nameWord && unicode.IsSpace(r):
				if last := len(out) - 1; last >= 0 && (out[last] == ' ' || out[last] == '\'') {
					continue
				}
				r = ' '
			case how == addressText && (unicode.IsSpace(r) || r == '+' || r == ',' || r == '.' || r == ';'):
				if last := len(out) - 1; last >= 0 && out[last] == ' ' {
					continue
				}
				r = ' '
			case how == spaced && unicode.IsSpace(r):
				if last := len(out) - 1; last >= 0 && out[last] == ' ' {
					continue
				}
				r = ' '
			}
			size := len(out)
			out = utf8.AppendRune(out, r)
			for range len(out) - size {
				from, to = append(from, int32(i)), append(to, int32(i+n)) //nolint:gosec // a text is far under 2 GiB
			}
		}
		i += n
	}
	return folded{s: string(out), from: from, to: to}
}
