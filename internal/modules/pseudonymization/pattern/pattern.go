package pattern

import "github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"

// Kinds is a set of the six kinds that have a checked pattern.
type Kinds uint8

// All is the six kinds.
const All Kinds = 0

// Of gives the set of the kinds listed; a kind without a checked pattern is left out.
func Of(_ ...canon.Kind) Kinds { return 0 }

// Has reports whether the set holds the kind.
func (k Kinds) Has(_ canon.Kind) bool { return false }

// Match is a value found: byte offsets in the text given to Find.
type Match struct {
	Start, End int
	Kind       canon.Kind
}

// Find gives the values of the kinds asked for in text[start:end], sorted and not overlapping. It reads the text
// before start only for a word that announces a phone or a VAT number.
func Find(_ string, _, _ int, _ Kinds) []Match { return nil }

// TaxCodeChecked reports whether the check character of the key of a tax code is right.
func TaxCodeChecked(_ string) bool { return false }

// IBANChecked reports whether the key of an IBAN has the remainder and the length of its country.
func IBANChecked(_ string) bool { return false }

// CardChecked reports whether the key of a card number has a right Luhn digit and the shape of a network.
func CardChecked(_ string) bool { return false }

// VATChecked reports whether the check digit of the key of a VAT number is right. It does not look at the first
// digit.
func VATChecked(_ string) bool { return false }
