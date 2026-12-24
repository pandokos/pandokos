package pattern

import (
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

func localRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || strings.ContainsRune("._%+-", r)
}

func domainRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || r == '.' || r == '-'
}

// emails gives the e-mail addresses of a text, each read from its @ outwards. No more is read than an address can
// hold, so that the cost stays in proportion to the text.
func emails(text string, add func(from, to int)) {
	for at := 0; at < len(text); at++ {
		i := strings.IndexByte(text[at:], '@')
		if i < 0 {
			return
		}
		at += i
		from := at
		for from > 0 && at-from <= longestEmail {
			r, size := utf8.DecodeLastRuneInString(text[:from])
			if !localRune(r) {
				break
			}
			from -= size
		}
		// A second @ before makes it no address.
		if at-from > longestEmail || from > 0 && text[from-1] == '@' {
			continue
		}
		to := at + 1
		for to < len(text) && to-at <= longestEmail {
			r, size := utf8.DecodeRuneInString(text[to:])
			if !domainRune(r) {
				break
			}
			to += size
		}
		if to < len(text) && text[to] == '@' {
			continue
		}
		local := strings.TrimLeft(text[from:at], ".-")
		domain := strings.TrimRight(text[at+1:to], ".-")
		if local == "" || utf8.RuneCountInString(local) > longestLocal ||
			utf8.RuneCountInString(domain) > longestDomain || len(local)+1+len(domain) > longestEmail ||
			!domainShape(domain) {
			continue
		}
		add(at-len(local), at+1+len(domain))
	}
}

// domainShape: labels parted by dots, the last one of 2 to 24 letters.
func domainShape(domain string) bool {
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
	}
	last := labels[len(labels)-1]
	n := utf8.RuneCountInString(last)
	return n >= 2 && n <= 24 && strings.IndexFunc(last, func(r rune) bool { return !unicode.IsLetter(r) }) < 0
}
