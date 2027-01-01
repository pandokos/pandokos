package recognizer

// Span is a part of a text, as byte offsets, with its kind: what the rules for the words of a name are given. No
// answer of a recognizer is one.
type Span struct {
	Start, End int
	Kind       Kind
	Score      float64
}

// Kind is the kind of a span.
type Kind string

// The kinds those rules tell apart.
const (
	Person  Kind = "person"
	Address Kind = "address"
	Other   Kind = "other"
)
