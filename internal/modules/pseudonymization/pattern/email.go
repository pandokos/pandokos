package pattern

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The longest parts of an address, and the longest match.
const (
	longestLocal  = 64
	longestDomain = 253
	longestEmail  = longestLocal + 1 + longestDomain
)

// localRune: the characters that a local part takes wherever they stand.
func localRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || strings.ContainsRune("._%+-", r)
}

// elisions are the pieces of surnames and names, Italian and foreign, that an apostrophe follows in a local part.
var elisions = []string{"d", "dell", "dall", "l", "m", "n", "o", "sant", "de", "degl", "dagl"}

func apostrophe(r rune) bool { return r == '\'' || r == '\u2019' }

// elided reports whether before ends with one of the elisions, in any case, from the start of the local part or
// from . _ - + or %.
func elided(before string) bool {
	from := len(before)
	for from > 0 {
		r, size := utf8.DecodeLastRuneInString(before[:from])
		if !unicode.IsLetter(r) && !unicode.Is(unicode.Mn, r) {
			if localRune(r) && !strings.ContainsRune("._-+%", r) {
				return false
			}
			break
		}
		from -= size
	}
	return slices.ContainsFunc(elisions, func(piece string) bool { return strings.EqualFold(before[from:], piece) })
}

func domainRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || r == '.' || r == '-'
}

// emails gives the e-mail addresses of a text, each read from its @ outwards. No more is read than an address can
// hold, so that the cost stays in proportion to the text.
func emails(text string, add func(from, to int)) {
	taken := 0 // the end of the address found before: the next one does not reach into it
	for at := 0; at < len(text); at++ {
		i := strings.IndexByte(text[at:], '@')
		if i < 0 {
			return
		}
		at += i
		from := localStart(text, taken, at)
		if at-from > longestEmail {
			continue
		}
		local := strings.TrimLeft(text[from:at], ".-")
		if local == "" || utf8.RuneCountInString(local) > longestLocal {
			continue
		}
		domain := domainAfter(text, at, longestEmail-len(local)-1)
		if domain == "" {
			continue
		}
		taken = at + 1 + len(domain)
		add(at-len(local), taken)
	}
}

// localStart is where the local part that ends at the @ begins, not before low. An apostrophe is part of it only
// between an elided piece and another character of it, so that a quote around an address stays outside.
func localStart(text string, low, at int) int {
	from := at
	for from > low && at-from <= longestEmail {
		r, size := utf8.DecodeLastRuneInString(text[low:from])
		if !localRune(r) {
			next, _ := utf8.DecodeRuneInString(text[from:at])
			if !apostrophe(r) || from == at || !localRune(next) || !elided(text[low:from-size]) {
				break
			}
		}
		from -= size
	}
	return from
}

// domainAfter gives the longest part of what follows the @ that is written as a domain and ends where a label
// cannot go on: labels parted by dots, the last one of 2 to 24 letters. What is glued to it stays in the text. When
// no part is so, a last label of 2 to 24 letters that runs into a digit is taken whole, since the address would
// stay in clear. It gives "" when there is neither. A domain has at most longestDomain characters and room bytes.
func domainAfter(text string, at, room int) string {
	var domain, glued string
	start := at + 1
	label, dots := start, 0
	letters, onlyLetters, digitNext, hyphen := 0, true, false, false // of the label that is read
	for to, n := start, 0; to-start <= room && n <= longestDomain; n++ {
		r, size := utf8.DecodeRuneInString(text[to:])
		in := to < len(text) && domainRune(r)
		if !in || r == '.' || r == '-' {
			// A label can end here.
			if to == label || text[to-1] == '-' {
				if !in || r == '.' || to == label {
					break
				}
			} else if dots > 0 && letters >= 2 && letters <= 24 && (onlyLetters || digitNext && !hyphen) {
				if onlyLetters {
					domain = text[start:to]
				} else {
					glued = text[start:to]
				}
			}
			if !in {
				break
			}
			if r == '.' {
				label, dots = to+1, dots+1
				letters, onlyLetters, digitNext, hyphen = 0, true, false, false
				to += size
				continue
			}
			hyphen = true
		}
		if unicode.IsLetter(r) && onlyLetters {
			letters++
		} else {
			digitNext = digitNext || onlyLetters && unicode.IsDigit(r)
			onlyLetters = false
		}
		to += size
	}
	if domain == "" {
		return glued
	}
	return domain
}
