package pattern

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What has the digits of a phone and is something else: a date, an amount, a time, and a part of a longer number.

const aTime = `(?:[01][0-9]|2[0-3])(?:[:.][0-5][0-9]){1,2}`

const euroSign = "\u20ac"

var currencies = []string{"eur", "euro"}

// The characters that part two groups of digits, one at a time, in each kind of chain.
const (
	// A date or a time is written without spaces.
	inDates = "/.:-"
	// The groups of an amount stand after a dot or a space.
	inAmounts = ". "
	// A long number written in groups.
	inNumbers = " .-"
	// A run in which phones can follow each other: a slash also parts two groups.
	inPhones = " ./-"
)

var (
	amount = regexp.MustCompile(`^[0-9]{1,3}(?:[. ][0-9]{3})+$`)
	// A time, or two of them with a hyphen between.
	clock = regexp.MustCompile(`^` + aTime + `(?:-` + aTime + `)?$`)
)

const (
	// The fewest digits of a number that is a phone although only its spaces make it look like an amount.
	fewestSpaced = 9
	// The most digits of a phone.
	mostDigits = 15
	// The fewest digits of a card number, and the longest group in which a card number or an IBAN is written.
	longNumber   = 13
	longestGroup = 6
)

// spans are parts of a text, in order.
type spans [][]int

// chains gives the longest runs of groups of digits of the text, each group parted from the next by one of the
// separators. With plus, a + can also stand before a group, after the separator or in place of it.
func chains(text, separators string, plus bool, yield func(from, to int)) {
	for i := 0; i < len(text); i++ {
		if !isDigit(text[i]) {
			continue
		}
		from := i
		for {
			for i < len(text) && isDigit(text[i]) {
				i++
			}
			next := i
			if next < len(text) && strings.IndexByte(separators, text[next]) >= 0 {
				next++
			}
			if plus && next < len(text) && text[next] == '+' {
				next++
			}
			if next == i || next >= len(text) || !isDigit(text[next]) {
				break
			}
			i = next
		}
		yield(from, i)
	}
}

// matching are the chains of the text that is accepts.
func matching(text, separators string, is func(string) bool) spans {
	var out spans
	chains(text, separators, false, func(from, to int) {
		if is(text[from:to]) {
			out = append(out, []int{from, to})
		}
	})
	return out
}

// around gives the span that holds the byte i, if one does.
func (s spans) around(i int) (from, to int, ok bool) {
	at, _ := slices.BinarySearchFunc(s, i, func(span []int, i int) int { return cmp.Compare(span[1], i+1) })
	if at == len(s) || s[at][0] > i {
		return 0, 0, false
	}
	return s[at][0], s[at][1], true
}

// others are what a text holds that bears on its candidates. Each part is judged once, however many candidates are
// cut from it: the dates and times, the amounts, the long numbers written in short groups, the runs that are phones
// one after another and those phones.
type others struct{ dates, amounts, long, split, phones spans }

func shapes(text string, announced func(int) bool, work *int) others {
	out := others{
		dates:   matching(text, inDates, dateOrTime),
		amounts: matching(text, inAmounts, amount.MatchString),
		long:    matching(text, inNumbers, longInShortGroups),
	}
	out.splitRuns(text, announced, work)
	return out
}

func dateOrTime(run string) bool { return isDate(run) || clock.MatchString(run) }

// touches reports whether the part from from to to starts or ends inside one of the spans.
func (s spans) touches(from, to int) bool {
	_, _, first := s.around(from)
	_, _, last := s.around(to - 1)
	return first || last
}

// longInShortGroups reports whether a run is as long as a card number and made of short groups.
func longInShortGroups(run string) bool {
	n, group, longest := 0, 0, 0
	for i := range len(run) {
		if !isDigit(run[i]) {
			group = 0
			continue
		}
		n, group = n+1, group+1
		longest = max(longest, group)
	}
	return n >= longNumber && longest <= longestGroup
}

// hold reports whether the candidate is, or is cut from, something that is not a phone. A number with a prefix is a
// phone whatever its shape of date, amount or time.
func (o others) hold(text string, from, to int, digits []byte, international bool) bool {
	written := text[from:to]
	if o.cut(text, from, to) || stamped(text, from, to) {
		return true
	}
	if international {
		return false
	}
	// A candidate that starts or ends inside a date or a time.
	if o.dates.touches(from, to) {
		return true
	}
	if _, _, ok := o.amounts.around(from); ok && (len(digits) < fewestSpaced || strings.IndexByte(written, '.') >= 0) {
		return true
	}
	return money(text, from, to)
}

// cut reports whether the candidate is a piece of a long number made of short groups, as an IBAN or a card number
// written in groups is. A candidate that starts such a number with a + or 00 is not one.
func (o others) cut(text string, from, to int) bool {
	start, end, ok := o.long.around(to - 1)
	// Neither is one that starts before it, with its prefix in brackets.
	if !ok || text[from] == '+' || from <= start && to >= end || from > 0 && from < start && text[from-1] == '(' {
		return false
	}
	return from > start || !strings.HasPrefix(text[from:to], "00")
}

// money reports whether the sign or the name of the euro stands beside the part, before it or after it and its
// cents.
func money(text string, from, to int) bool {
	before := strings.TrimSuffix(text[:from], " ")
	if strings.HasSuffix(before, euroSign) || endsWithWord(before, currencies) {
		return true
	}
	after := text[to:]
	if len(after) >= 3 && after[0] == ',' && isDigit(after[1]) && isDigit(after[2]) {
		after = after[3:]
	}
	after = strings.TrimPrefix(after, " ")
	if strings.HasPrefix(after, euroSign) {
		return true
	}
	return slices.ContainsFunc(currencies, func(name string) bool {
		if len(after) < len(name) || !strings.EqualFold(after[:len(name)], name) {
			return false
		}
		r, size := utf8.DecodeRuneInString(after[len(name):])
		return size == 0 || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// stamped reports whether an underscore joins the part to other digits, as in the stamp of a file.
func stamped(text string, from, to int) bool {
	return from >= 2 && text[from-1] == '_' && isDigit(text[from-2]) ||
		to+1 < len(text) && text[to] == '_' && isDigit(text[to+1])
}

// isDate reports whether s is a day, a month and a year, or a year, a month and a day, with one same separator.
func isDate(s string) bool {
	i := strings.IndexAny(s, "/.-")
	if i < 0 {
		return false
	}
	parts := strings.Split(s, s[i:i+1])
	if len(parts) != 3 {
		return false
	}
	day, month, year := parts[0], parts[1], parts[2]
	if len(day) == 4 {
		day, year = year, day
	}
	within := func(s string, low, high int) bool {
		n, err := strconv.Atoi(s)
		return err == nil && len(s) <= 2 && n >= low && n <= high
	}
	if !within(day, 1, 31) || !within(month, 1, 12) {
		return false
	}
	if len(year) == 2 {
		return digitsOnly(year, 2, 2)
	}
	return digitsOnly(year, 4, 4) && year >= "1900" && year <= "2099"
}
