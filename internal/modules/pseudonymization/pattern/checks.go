package pattern

import "strings"

func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// separator reports whether c can stand between two groups of an identifier.
func separator(c byte) bool { return c == ' ' || c == '.' || c == '-' }

// digitsOnly reports whether s is from low to high digits.
func digitsOnly(s string, low, high int) bool {
	if len(s) < low || len(s) > high {
		return false
	}
	for i := range len(s) {
		if !isDigit(s[i]) {
			return false
		}
	}
	return true
}

// The order of the Italian tax code: L is a letter, D a digit or the letter that stands for it in a code issued
// twice.
const (
	taxCodeOrder  = "LLLLLLDDLDDLDDDL"
	digitsInCodes = "LMNPQRSTUV"
)

// taxCodeShape: the sixteen characters, with no separator but a space between two of the four groups.
func taxCodeShape(written string) bool {
	if len(written) < len(taxCodeOrder) || len(written) > len(taxCodeOrder)+3 {
		return false
	}
	n := 0
	for i := range len(written) {
		c := written[i]
		switch {
		case c == ' ' && (n == 3 || n == 6 || n == 11) && written[i-1] != ' ':
			continue
		case n >= len(taxCodeOrder):
			return false
		case isLetter(c):
			if taxCodeOrder[n] == 'D' && strings.IndexByte(digitsInCodes, c&^0x20) < 0 {
				return false
			}
		case !isDigit(c) || taxCodeOrder[n] == 'L':
			return false
		}
		n++
	}
	return n == len(taxCodeOrder)
}

// oddValues are the values of the characters in the odd places of a tax code, the digits first and then the
// letters, by the decree of the Ministry of Finance of 23 December 1976.
var oddValues = [36]int{
	1, 0, 5, 7, 9, 13, 15, 17, 19, 21,
	1, 0, 5, 7, 9, 13, 15, 17, 19, 21, 2, 4, 18, 20, 11, 3, 6, 8, 12, 14, 16, 10, 22, 25, 24, 23,
}

// TaxCodeChecked reports whether the check character of the key of a tax code is right.
func TaxCodeChecked(key string) bool {
	if len(key) != len(taxCodeOrder) || !taxCodeShape(key) {
		return false
	}
	sum := 0
	for i := range len(key) - 1 {
		c := key[i] &^ 0x20
		value, place := 0, 0
		if isDigit(key[i]) {
			value = int(key[i] - '0')
			place = value
		} else {
			value = int(c - 'A')
			place = value + 10
		}
		// The first character is in an odd place.
		if i%2 == 0 {
			value = oddValues[place]
		}
		sum += value
	}
	return key[len(key)-1]&^0x20 == byte('A'+sum%26)
}

// ibanShape: two letters, two digits and letters and digits, with single separators between groups.
func ibanShape(written string) bool {
	// At most 34 characters, with a separator between each two.
	if len(written) < 15 || len(written) > 67 {
		return false
	}
	n := 0
	for i := range len(written) {
		c := written[i]
		switch {
		case separator(c) && i > 0 && !separator(written[i-1]):
			continue
		case n < 2 && !isLetter(c), n >= 2 && n < 4 && !isDigit(c), !isLetter(c) && !isDigit(c):
			return false
		}
		n++
	}
	return n >= 15 && n <= 34
}

// italianIBAN reports whether the key of an IBAN is written as an Italian one: IT, two check digits, the CIN letter,
// the ten digits of bank and branch, and the twelve characters of the account.
func italianIBAN(key string) bool {
	return len(key) == ibanLengths["IT"] && strings.EqualFold(key[:2], "IT") && digitsOnly(key[2:4], 2, 2) &&
		isLetter(key[4]) && digitsOnly(key[5:15], 10, 10)
}

// IBANChecked reports whether the key of an IBAN has the remainder and, for a country of the registry, its length.
func IBANChecked(key string) bool {
	if len(key) < 15 || len(key) > 34 || !ibanShape(key) {
		return false
	}
	if length, ok := ibanLengths[strings.ToUpper(key[:2])]; ok && length != len(key) {
		return false
	}
	rest := 0
	for i := range len(key) {
		c := key[(i+4)%len(key)]
		switch {
		case isDigit(c):
			rest = (rest*10 + int(c-'0')) % 97
		case isLetter(c):
			rest = (rest*100 + int(c&^0x20-'A') + 10) % 97
		default:
			return false
		}
	}
	return rest == 1
}

// cardShape: digits, with single separators between groups, and a right Luhn digit, which is asked here too so that
// no key is made for the many parts of a long run of digits that have none.
func cardShape(written string) bool {
	if len(written) < 13 || len(written) > 37 {
		return false
	}
	n := 0
	for i := range len(written) {
		c := written[i]
		switch {
		case separator(c) && i > 0 && !separator(written[i-1]):
		case isDigit(c):
			n++
		default:
			return false
		}
	}
	return n >= 13 && n <= 19 && luhn(written)
}

// luhn reports whether the last digit of the digits of s is the Luhn digit of the ones before it.
func luhn(s string) bool {
	sum, n := 0, 0
	for i := len(s) - 1; i >= 0; i-- {
		if !isDigit(s[i]) {
			continue
		}
		d := int(s[i] - '0')
		if n++; n%2 == 0 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// CardChecked reports whether the key of a card number has a right Luhn digit and the first digits and the length
// of a network.
func CardChecked(key string) bool {
	if !digitsOnly(key, 13, 19) || !luhn(key) {
		return false
	}
	for _, n := range cardNetworks {
		if len(key) < n.shortest || len(key) > n.longest {
			continue
		}
		if first := key[:len(n.from)]; first >= n.from && first <= n.to {
			return true
		}
	}
	return false
}

// vatNumber gives what follows an optional IT.
func vatNumber(s string) string {
	if len(s) > 2 && strings.EqualFold(s[:2], "IT") {
		return s[2:]
	}
	return s
}

// vatShape: eleven digits, with single separators between groups, and IT before them or not.
func vatShape(written string) bool {
	if len(written) < 11 || len(written) > 25 {
		return false
	}
	rest := vatNumber(written)
	if rest != written && separator(rest[0]) {
		rest = rest[1:]
	}
	n := 0
	for i := range len(rest) {
		c := rest[i]
		switch {
		case separator(c) && i > 0 && !separator(rest[i-1]):
		case isDigit(c):
			n++
		default:
			return false
		}
	}
	return n == 11 && luhn(rest)
}

// VATChecked reports whether the check digit of the key of a VAT number is right. It does not look at the first
// digit.
func VATChecked(key string) bool {
	// The check digit of the Italian number is the Luhn digit of the ten before it.
	number := vatNumber(key)
	return digitsOnly(number, 11, 11) && luhn(number)
}

// officeKnown reports whether the digits 8 to 10 of the key of a VAT number are the code of an office: 001 to 100,
// 120, 121, 888 or 999.
func officeKnown(key string) bool {
	office := vatNumber(key)[7:10]
	return office >= "001" && office <= "100" || office == "120" || office == "121" || office == "888" ||
		office == "999"
}
