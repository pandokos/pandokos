package pattern

import (
	"cmp"
	"slices"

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
	// decides says that a value with a wrong checksum is no finding.
	decides bool
}

// checks has a row for each kind, in the order in which two kinds on one span of the same length are preferred.
// Phones and e-mail addresses are cut by scans of their own, and VAT numbers can be announced by a word.
var checks = [...]check{
	{kind: canon.IBAN, shape: ibanShape, sum: IBANChecked, decides: true},
	{kind: canon.TaxCode, shape: taxCodeShape, sum: TaxCodeChecked, decides: true},
	{kind: canon.Card, shape: cardShape, sum: CardChecked, decides: true},
	{kind: canon.VAT, shape: vatShape, sum: VATChecked, decides: true},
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
	return longest(candidates(text, start, end, kinds, work), start, end)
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
		// One cut of the text serves the four kinds that are groups of letters and digits.
		canon.Spans(canon.IBAN, part, func(from, to int) {
			*work++
			// The shortest of the four, a VAT number, has eleven characters.
			if to-from < 11 {
				return
			}
			written := part[from:to]
			for i, row := range checks {
				if row.shape == nil || kinds&(1<<i) == 0 || !row.shape(written) {
					continue
				}
				key := canon.Key(row.kind, canon.Normalized, written)
				if row.sum(key) && (row.kind != canon.VAT || officeKnown(key) || vatAnnounced(f.groups[:first+from])) ||
					!row.decides {
					add(from, to, row.kind)
				}
			}
		})
	}
	return all
}

// longest keeps, of the matches that overlap, the longest, and of two of one length the one whose kind has the
// earlier row. What it gives is sorted.
func longest(all []Match, start, end int) []Match {
	if len(all) == 0 {
		return nil
	}
	slices.SortFunc(all, func(a, b Match) int {
		return cmp.Or(cmp.Compare(b.End-b.Start, a.End-a.Start), cmp.Compare(Of(a.Kind), Of(b.Kind)),
			cmp.Compare(a.Start, b.Start))
	})
	taken := make([]bool, end-start)
	out := all[:0]
	for _, m := range all {
		// A match that overlaps one already taken, which is no shorter, covers one of its ends.
		if taken[m.Start-start] || taken[m.End-1-start] {
			continue
		}
		for i := m.Start - start; i < m.End-start; i++ {
			taken[i] = true
		}
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b Match) int { return cmp.Compare(a.Start, b.Start) })
	return out
}
