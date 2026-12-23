package role

import (
	"math"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
)

// Role says whether a word of a name is a first name or a surname.
type Role uint8

// The two roles.
const (
	Given Role = iota
	Family
)

const (
	// maxWords is the length of the longest name: the words of a longer run are each judged alone.
	maxWords = 8
	// The share given to a word that is in a list and to one that is not, so that both can be compared.
	listed, unlisted = 1e-6, 1e-7
	// compound leans a surname of more than one word, or with an apostrophe, further to the surnames.
	compound = 1e-5
	// usualOrder is what the order "first name, surname" counts before the lists are asked.
	usualOrder = 1.5
	// oddSurnames is what each surname more or less than one costs.
	oddSurnames = 0.5
)

// Decide gives the role of words[i]. The words are those of one name, in lower case. A word alone follows the
// lists, and is a surname after a title. In a longer name the first names and the surnames are two blocks, and
// position decides unless the lists say clearly otherwise.
func Decide(words []string, i int, afterTitle bool, l *names.Lists) Role {
	if len(words) == 1 || len(words) > maxWords {
		if len(words) == 1 && afterTitle || lean(words[i], l) < 0 {
			return Family
		}
		return Given
	}
	leans := make([]float64, len(words))
	for n, w := range words {
		leans[n] = lean(w, l)
	}
	best, role := math.Inf(-1), Given
	// Every cut into two blocks, in both orders; the first of equals stays.
	for cut := 1; cut < len(words); cut++ {
		for _, order := range [2]struct {
			first, second Role
			bonus         float64
		}{{Given, Family, usualOrder}, {Family, Given, 0}} {
			value, surnames, mine := order.bonus, 0, order.first
			for n, x := range leans {
				r := order.first
				if n >= cut {
					r = order.second
				}
				if r == Family {
					surnames++
					value -= x
				} else {
					value += x
				}
				if n == i {
					mine = r
				}
			}
			value -= oddSurnames * math.Abs(float64(surnames-1))
			if value > best {
				best, role = value, mine
			}
		}
	}
	return role
}

// lean is above zero for a word that is rather a first name, below zero for one that is rather a surname, and zero
// for one the lists do not know.
func lean(word string, l *names.Lists) float64 {
	key := strings.NewReplacer("'", " ", "\u2019", " ").Replace(word)
	first, last := l.Holders(key)
	firsts, lasts := l.Totals()
	inFirst, inLast := l.Listed(key)
	a, b := share(inFirst, first, firsts), share(inLast, last, lasts)
	if strings.Contains(key, " ") {
		b += compound
	}
	return math.Log(a / b)
}

// share is the part of the holders of a list who have a word, never zero.
func share(isListed bool, holders, total int) float64 {
	if !isListed || total <= 0 {
		return unlisted
	}
	return float64(holders)/float64(total) + listed
}
