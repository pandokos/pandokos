package pattern

import (
	"cmp"
	"slices"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// Kinds is a set of the six kinds that have a checked pattern.
type Kinds uint8

// The bits of the set, one for each row of checks and in its order.
const (
	ibanBit Kinds = 1 << iota
	taxCodeBit
	cardBit
	vatBit
	phoneBit
	emailBit
)

// All is the six kinds.
const All = ibanBit | taxCodeBit | cardBit | vatBit | phoneBit | emailBit

// check is how one kind is written and checked.
type check struct {
	kind canon.Kind
	// shape says whether what stands in a text is written as the kind is.
	shape func(written string) bool
	// sum says whether the key of a value passes the checksum; nil when the kind has none.
	sum func(key string) bool
	// near says whether a key with a wrong checksum is a finding all the same: its shape alone tells what it is, so
	// that a value with one mistyped character is not left in clear. nil where the checksum decides.
	near func(key string) bool
}

// checks has a row for each kind, in the order in which two kinds on one span of the same length are preferred.
// Phones and e-mail addresses are cut by scans of their own, and VAT numbers can be announced by a word.
var checks = [...]check{
	{kind: canon.IBAN, shape: ibanShape, sum: IBANChecked, near: italianIBAN},
	{kind: canon.TaxCode, shape: taxCodeShape, sum: TaxCodeChecked, near: taxCodeShape},
	{kind: canon.Card, shape: cardShape, sum: CardChecked},
	{kind: canon.VAT, shape: vatShape, sum: VATChecked},
	{kind: canon.Phone},
	{kind: canon.Email},
}

// Of gives the set of the kinds listed; a kind without a checked pattern is left out.
func Of(kinds ...canon.Kind) Kinds {
	var out Kinds
	for _, kind := range kinds {
		for i, c := range checks {
			if c.kind == kind {
				out |= 1 << i
			}
		}
	}
	return out
}

// Has reports whether the set holds the kind.
func (k Kinds) Has(kind canon.Kind) bool { return k&Of(kind) != 0 }

// Match is a value found: byte offsets in the text given to Find.
type Match struct {
	Start, End int
	Kind       canon.Kind
}

// Find gives the values of the kinds asked for in text[start:end], sorted and not overlapping. It reads the text
// before start only for a word that announces a phone or a VAT number. The groups of a value can be parted by a tab,
// a line break or a space of any width as by a plain space.
func Find(text string, start, end int, kinds Kinds) []Match {
	var work int
	return find(text, start, end, kinds, &work)
}

// find is Find, and counts in work the parts of the text that it judges.
func find(text string, start, end int, kinds Kinds, work *int) []Match {
	if start >= end || kinds&All == 0 {
		return nil
	}
	return longest(text, candidates(text, start, end, kinds, work), start, end)
}

// candidates are all that each kind takes from text[start:end], before one of two that overlap is chosen.
func candidates(text string, start, end int, kinds Kinds, work *int) []Match {
	var all []Match
	if kinds&emailBit != 0 {
		emails(text[start:end], func(from, to int) {
			all = append(all, Match{Start: start + from, End: start + to, Kind: canon.Email})
		})
	}
	// The other five kinds are written in groups, and are read in the flat form of the text.
	f := flatten(text[:end])
	first := f.index(start)
	part := f.groups[first:]
	add := func(from, to int, kind canon.Kind) {
		all = append(all, Match{Start: f.source(first + from), End: f.source(first + to), Kind: kind})
	}
	if kinds&phoneBit != 0 {
		phoneNumbers(f, first, work, func(from, to int) { add(from, to, canon.Phone) })
	}
	if kinds&(ibanBit|taxCodeBit|cardBit|vatBit) != 0 {
		// The digits of a date and those beside it pass the check of a VAT number or a card now and then.
		var dates spans
		if kinds&(cardBit|vatBit) != 0 {
			dates = matching(f.lines[first:], inDates, dateOrTime)
		}
		// One cut of the text serves the four kinds that are groups of letters and digits.
		canon.Spans(canon.IBAN, part, func(from, to int) {
			*work++
			// The shortest of the four, a VAT number, has eleven characters.
			if to-from < 11 {
				return
			}
			written := part[from:to]
			for i, row := range checks {
				if row.shape == nil || kinds&(1<<i) == 0 || !row.shape(written) ||
					(row.kind == canon.VAT || row.kind == canon.Card) && dates.touches(from, to) {
					continue
				}
				key := canon.Key(row.kind, canon.Normalized, written)
				if row.sum(key) && (row.kind != canon.VAT || officeKnown(key) || vatAnnounced(f.groups[:first+from])) ||
					row.near != nil && row.near(key) {
					add(from, to, row.kind)
				}
			}
		})
	}
	return all
}

// longest keeps, of the matches that overlap, the longest, and of two of one length the one whose kind has the
// earlier row. When a letter or a digit of another is covered by no kept match, it is kept too: joined with those it
// overlaps, under the kind of the longest of them. What it gives is sorted.
func longest(text string, all []Match, start, end int) []Match {
	if len(all) == 0 {
		return nil
	}
	slices.SortFunc(all, func(a, b Match) int {
		return cmp.Or(cmp.Compare(b.End-b.Start, a.End-a.Start), cmp.Compare(Of(a.Kind), Of(b.Kind)),
			cmp.Compare(a.Start, b.Start))
	})
	// owner is, for each byte, one more than the place in out of the match that has it.
	owner := make([]int32, end-start)
	var out, lost []Match
	give := func(m Match, n int) {
		for i := m.Start - start; i < m.End-start; i++ {
			owner[i] = int32(n + 1) //nolint:gosec // a text is far under 2 GiB
		}
	}
	for _, m := range all {
		// A match that overlaps one already taken, which is no shorter, covers one of its ends.
		if owner[m.Start-start] != 0 || owner[m.End-1-start] != 0 {
			lost = append(lost, m)
			continue
		}
		give(m, len(out))
		out = append(out, m)
	}
	for _, m := range lost {
		if !uncovered(text, m, owner, start) {
			continue
		}
		join(text, m, &out, owner, start, give)
	}
	// What was joined into another is left empty.
	out = slices.DeleteFunc(out, func(m Match) bool { return m.Start == m.End })
	slices.SortFunc(out, func(a, b Match) int { return cmp.Compare(a.Start, b.Start) })
	return out
}

// uncovered reports whether a letter or a digit of m is in no match of owner.
func uncovered(text string, m Match, owner []int32, start int) bool {
	for i, r := range text[m.Start:m.End] {
		if (unicode.IsLetter(r) || unicode.IsDigit(r)) && owner[m.Start+i-start] == 0 {
			return true
		}
	}
	return false
}

// join adds to out what of m no match has: as one match with those m overlaps, under the kind of the first of them,
// which is the longest; or, when that would be longer than a match can be, as matches of its own of that kind.
func join(text string, m Match, out *[]Match, owner []int32, start int, give func(Match, int)) {
	lo, hi, first := m.Start, m.End, -1
	var over []int
	for i := m.Start; i < m.End; i++ {
		n := int(owner[i-start]) - 1
		if n < 0 || len(over) > 0 && over[len(over)-1] == n {
			continue
		}
		over = append(over, n)
		lo, hi = min(lo, (*out)[n].Start), max(hi, (*out)[n].End)
		if first < 0 || n < first {
			first = n
		}
	}
	kind := (*out)[first].Kind
	if hi-lo <= longestEmail {
		for _, n := range over {
			(*out)[n].End = (*out)[n].Start
		}
		(*out)[first] = Match{Start: lo, End: hi, Kind: kind}
		give((*out)[first], first)
		return
	}
	for i := m.Start; i < m.End; i++ {
		if owner[i-start] != 0 {
			continue
		}
		j := i + 1
		for j < m.End && owner[j-start] == 0 {
			j++
		}
		if rest := (Match{Start: i, End: j, Kind: kind}); uncovered(text, rest, owner, start) {
			give(rest, len(*out))
			*out = append(*out, rest)
		}
		i = j
	}
}
