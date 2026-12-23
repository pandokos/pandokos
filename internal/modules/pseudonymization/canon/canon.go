//nolint:revive // Not written yet: these are the signatures the tests are written for.
package canon

// Kind is the kind of a value.
type Kind string

// Mode says how a scope keeps the written form of a value.
type Mode uint8

// The two modes.
const (
	Normalized Mode = iota
	Exact
)

// NFC is s in the composed normal form of Unicode.
func NFC(s string) string { return "" }

// Lower is s in NFC and lower case.
func Lower(s string) string { return "" }

// Plain is Lower without accents.
func Plain(s string) string { return "" }

// Key is the key of identity of a written value.
func Key(k Kind, m Mode, written string) string { return "" }

// Shown is the text to restore.
func Shown(k Kind, m Mode, written string) string { return "" }

// Words splits a name into its words.
func Words(name string) []string { return nil }

// Candidate is a part of a text that may be a known value.
type Candidate struct {
	Start, End int
	Key        string
}

// Candidates cuts a text into the candidates of a kind.
func Candidates(k Kind, m Mode, text string) []Candidate { return nil }
