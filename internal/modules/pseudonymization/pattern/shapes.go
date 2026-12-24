package pattern

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// What has the digits of a phone and is something else: a date, an amount, a time, and a part of a longer number.

const aTime = `(?:[01][0-9]|2[0-3])(?:[:.][0-5][0-9]){1,2}`

var (
	// A date or a time is written without spaces.
	dateOrTime = regexp.MustCompile(`[0-9]+(?:[/.:-][0-9]+)+`)
	// The groups of an amount stand after a dot or a space.
	grouped = regexp.MustCompile(`[0-9]+(?:[. ][0-9]+)*`)
	amount  = regexp.MustCompile(`^[0-9]{1,3}(?:[. ][0-9]{3})+$`)
	// A time, or two of them with a hyphen between.
	clock = regexp.MustCompile(`^` + aTime + `(?:-` + aTime + `)?$`)
	// What makes a number before or after it an amount of money.
	moneyBefore = regexp.MustCompile(`(?i)(?:\x{20ac}|\beur|\beuro)[ \x{a0}]?$`)
	moneyAfter  = regexp.MustCompile(`(?i)^(?:,[0-9]{2})?[ \x{a0}]?(?:\x{20ac}|eur\b|euro\b)`)
	// A run of groups of digits, each parted from the next by one character.
	digitRun = regexp.MustCompile(`[0-9]+(?:[ .-][0-9]+)*`)
)

const (
	// The fewest digits of a number that is a phone although only its spaces make it look like an amount.
	fewestSpaced = 9
	// The fewest digits of a card number, and the longest group in which a card number or an IBAN is written.
	longNumber   = 13
	longestGroup = 6
)

// spans are parts of a text, in order.
type spans [][]int

// matching are the parts of the text that expression finds and is accepts.
func matching(text string, expression *regexp.Regexp, is func(string) bool) spans {
	var out spans
	for _, s := range expression.FindAllStringIndex(text, -1) {
		if is(text[s[0]:s[1]]) {
			out = append(out, s)
		}
	}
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

// others are the dates and times, the amounts and the long numbers written in groups of a text. Each is judged once,
// however many candidates are cut from it.
type others struct{ dates, amounts, long spans }

func shapes(text string) others {
	return others{
		dates:   matching(text, dateOrTime, func(s string) bool { return isDate(s) || clock.MatchString(s) }),
		amounts: matching(text, grouped, amount.MatchString),
		long:    matching(text, digitRun, longInShortGroups),
	}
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
func (o others) hold(text string, c canon.Candidate, digits string, international bool) bool {
	written := text[c.Start:c.End]
	if o.cut(text, c) || stamped(text, c) {
		return true
	}
	if international {
		return false
	}
	// A candidate that starts or ends inside a date or a time.
	for _, at := range []int{c.Start, c.End - 1} {
		if _, _, ok := o.dates.around(at); ok {
			return true
		}
	}
	if _, _, ok := o.amounts.around(c.Start); ok && (len(digits) < fewestSpaced || strings.IndexByte(written, '.') >= 0) {
		return true
	}
	return moneyBefore.MatchString(text[max(0, c.Start-8):c.Start]) ||
		moneyAfter.MatchString(text[c.End:min(len(text), c.End+12)])
}

// cut reports whether the candidate is a piece of a long number made of short groups, as an IBAN or a card number
// written in groups is. A candidate that starts such a number with a + or 00 is not one.
func (o others) cut(text string, c canon.Candidate) bool {
	from, to, ok := o.long.around(c.End - 1)
	if !ok || text[c.Start] == '+' || c.Start <= from && c.End >= to {
		return false
	}
	return c.Start > from || !strings.HasPrefix(text[c.Start:c.End], "00")
}

// stamped reports whether an underscore joins the candidate to other digits, as in the stamp of a file.
func stamped(text string, c canon.Candidate) bool {
	return c.Start >= 2 && text[c.Start-1] == '_' && isDigit(text[c.Start-2]) ||
		c.End+1 < len(text) && text[c.End] == '_' && isDigit(text[c.End+1])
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
