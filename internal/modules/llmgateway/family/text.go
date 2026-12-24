package family

// TextKind says how a text of a body is read.
type TextKind uint8

// The kinds of a text.
const (
	Prose    TextKind = iota // words
	Document                 // the arguments of a tool, or an input written as an object: it stays valid JSON
)

// Text is one string of a body that is not structure.
type Text struct {
	Value string // as the body holds it, JSON-decoded
	Kind  TextKind
	Role  string // of the message that holds it, "" where the body says none
}

// TextRestorer puts the values back into one text that arrives in pieces.
type TextRestorer interface {
	// Feed returns what can be written now. It is an error to hold more than a call may hold.
	Feed(piece string) (string, error)
	// End returns what was held.
	End() string
}
