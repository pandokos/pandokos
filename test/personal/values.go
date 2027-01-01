package personal

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/big"
	mrand "math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Kind is a kind of personal value.
type Kind string

// The kinds of value of a set.
const (
	Name    Kind = "name" // a person that the application declares
	Unknown Kind = "unknown name"
	Address Kind = "address"
	Email   Kind = "email"
	Phone   Kind = "phone"
	TaxCode Kind = "tax code"
	IBAN    Kind = "iban"
	Card    Kind = "card"
	VAT     Kind = "vat"
	Term    Kind = "term"    // a term of a policy
	Labeled Kind = "labeled" // a value of a label of the application
	Match   Kind = "match"   // what an expression of a policy finds
	Allowed Kind = "allowed" // a value of the allow list of a policy
)

// The names that are not personal and that only some outputs may hold.
const (
	ScopeName Kind = "scope name"
	PersonID  Kind = "identifier of a person"
)

// Value is one invented personal value.
type Value struct {
	Kind Kind
	Text string
}

// Set is the values of one tenant and scope.
type Set struct {
	Tenant, Scope string
	// Literal is the fixed part of the expression that finds the Match value.
	Literal string
	values  []Value
}

// Values are the values of the set, one of each kind.
func (s Set) Values() []Value { return slices.Clone(s.values) }

// Value is the value of the kind.
func (s Set) Value(k Kind) Value {
	for _, v := range s.values {
		if v.Kind == k {
			return v
		}
	}
	panic("personal: no value of the kind " + string(k))
}

// seed differs from run to run: no value can be written in advance.
var seed = sync.OnceValue(func() (b [32]byte) {
	_, _ = rand.Read(b[:])
	return b
})

// For gives the values of the tenant and scope: the same on every call of one run, and different for every pair and
// every run. They hold an accent, an apostrophe, a space, a plus sign and an at sign.
func For(tenant, scope string) Set {
	run := seed()
	sum := sha256.Sum256(append(run[:], tenant+"\x00"+scope...))
	r := mrand.New(mrand.NewPCG(binary.BigEndian.Uint64(sum[:8]), binary.BigEndian.Uint64(sum[8:16])))
	letters := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte('a' + r.IntN(26))
		}
		return string(b)
	}
	upper := func(n int) string { return strings.ToUpper(letters(n)) }
	digits := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte('0' + r.IntN(10))
		}
		return string(b)
	}
	// A tax code that the recognizer takes for one: a day that a month has and the code of a town, A to M.
	taxCode := func() string {
		return upper(6) + digits(2) + "A" + fmt.Sprintf("%02d", 1+r.IntN(28)) + string(rune('A'+r.IntN(13))) + digits(3)
	}
	// Parts with an accent, and the apostrophe, joined at run time.
	title := func(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
	// Each word is searched alone, and one run makes hundreds of names: a word that two of them share would make one
	// that is hidden look like the other, which a place leaves in clear.
	name := func() string {
		return "Zo" + "è" + letters(10) + " " + "D" + "'" + "Ànv" + letters(10)
	}
	s := Set{Tenant: tenant, Scope: scope, Literal: "Vx" + letters(8)}
	add := func(k Kind, text string) { s.values = append(s.values, Value{Kind: k, Text: text}) }
	add(Name, name())
	add(Unknown, name())
	add(Address, "via dell'"+"Èlm"+letters(6)+" "+digits(3)+", "+title(letters(8)))
	add(Email, "nome"+"+"+"qz"+letters(7)+"@"+letters(8)+".example")
	add(Phone, "+39 3"+digits(2)+" "+digits(3)+" "+digits(4))
	add(TaxCode, checked(taxCode(), "ABCDEFGHIJKLMNOPQRSTUVWXYZ", TaxCodeChecked))
	add(IBAN, spaced(iban(upper(1)+digits(10)+digits(12))))
	add(Card, spaced(checked("4"+digits(14), "0123456789", LuhnChecked)))
	add(VAT, checked(digits(10), "0123456789", LuhnChecked))
	add(Term, "Progetto "+title(letters(9)))
	add(Labeled, "TK-"+upper(4)+"-"+digits(6))
	add(Match, s.Literal+"-"+digits(6))
	add(Allowed, title(letters(10)))
	return s
}

// checked gives base with the last character of alphabet that valid accepts.
func checked(base, alphabet string, valid func(string) bool) string {
	for _, c := range alphabet {
		if s := base + string(c); valid(s) {
			return s
		}
	}
	panic("personal: no check character for a generated value")
}

// iban puts the check digits of an Italian IBAN before the account.
func iban(account string) string {
	for n := 2; n <= 98; n++ {
		if s := fmt.Sprintf("IT%02d%s", n, account); IBANChecked(s) {
			return s
		}
	}
	panic("personal: no check digits for a generated value")
}

// The check characters of the values, which the recognizer verifies when it runs from its image: a value that fails
// its check may not be found. Nothing of the product reads them.

// LuhnChecked reports whether the digits of a card or of an Italian VAT number end in their check digit.
func LuhnChecked(s string) bool {
	sum := 0
	for i := range len(s) {
		d := int(s[len(s)-1-i] - '0')
		if i%2 == 1 {
			d = d*2 - d/5*9
		}
		sum += d
	}
	return sum%10 == 0
}

// IBANChecked reports whether the number of an IBAN, its country and check digits moved after the account and each
// letter read as a number from 10, leaves 1 divided by 97.
func IBANChecked(s string) bool {
	var digits strings.Builder
	for _, c := range s[4:] + s[:4] {
		n, _ := strconv.ParseInt(string(c), 36, 8)
		digits.WriteString(strconv.FormatInt(n, 10))
	}
	n, ok := new(big.Int).SetString(digits.String(), 10)
	return ok && n.Mod(n, big.NewInt(97)).Int64() == 1
}

// TaxCodeChecked reports whether the sixteenth character of an Italian tax code is that of the fifteen before it: in
// the odd places a character counts by a table, in the even ones by its position.
func TaxCodeChecked(s string) bool {
	odd := [26]int{1, 0, 5, 7, 9, 13, 15, 17, 19, 21, 2, 4, 18, 20, 11, 3, 6, 8, 12, 14, 16, 10, 22, 25, 24, 23}
	sum := 0
	for i := range 15 {
		n := int(s[i] - 'A')
		if s[i] <= '9' {
			n = int(s[i] - '0')
		}
		if i%2 == 0 {
			n = odd[n]
		}
		sum += n
	}
	return s[15] == byte('A'+sum%26)
}

// spaced writes s in groups of four, as a person does.
func spaced(s string) string {
	var out []string
	for len(s) > 4 {
		out, s = append(out, s[:4]), s[4:]
	}
	return strings.Join(append(out, s), " ")
}
