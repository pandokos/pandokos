//nolint:revive // Not written yet: these are the signatures the tests are written for.
package token

// Word is one word of a token: its label and its number.
type Word struct {
	Label  string
	Number int
}

// Token is a token. Person 0 is a plain token of one word.
type Token struct {
	Person int
	Words  []Word
}

// Span is a token or a near miss in a text, as byte offsets. A near miss has an empty Token.
type Span struct {
	Start, End int
	Token      Token
	Near       bool
}

// The limits of a token.
const (
	MaxWords  = 8
	MaxDigits = 6
	MaxLen    = 120
)

// Scan finds what has the shape of a token, whatever its label, and the near misses.
func Scan(text string, near func(label string) bool) []Span { return nil }

// ScanBare finds LABEL_n without brackets.
func ScanBare(text string, near func(label string) bool) []Span { return nil }

// String writes the token.
func (t Token) String() string { return "" }

// Reserved gives the kind of a reserved label.
func Reserved(label string) (kind string, ok bool) { return "", false }

// Label is the label written for a kind.
func Label(kind string, family bool) string { return "" }
