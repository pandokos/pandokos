package recognizer

// The types of a question and of its answer in version 2 of the contract. Positions are byte offsets in the text,
// on rune boundaries: the code points of the contract do not leave the client.

// Question is what one request asks about its texts.
type Question struct {
	Texts      []string
	Kinds      []string      // names of the contract; empty asks for verdicts alone
	Language   string        // "" for none
	Country    string        // "" for none
	Candidates [][]Candidate // nil, or as long as Texts
}

// Candidate is a word of a text that the caller knows as part of a name and asks about. Those of a text are sorted
// and do not overlap.
type Candidate struct{ Start, End int }

// Finding is personal data found in a text.
type Finding struct {
	Start, End int
	Kind       string
	Canonical  string // "" when the recognizer gave none
	Parts      []Part // of a person
}

// Part is a word of the name of a person.
type Part struct {
	Start, End int
	Role       Role
	Canonical  string // "" when the recognizer gave none
}

// Role is what a word of a name is.
type Role string

// The roles of the contract.
const (
	Given  Role = "given"
	Family Role = "family"
	Name   Role = "name" // which of the two is not known
	Title  Role = "title"
)

// Verdict is what the recognizer says of a candidate.
type Verdict uint8

// The verdicts of the contract. The zero value is the one that protects.
const (
	VerdictName Verdict = iota
	VerdictMisspelled
	VerdictNotAName
)

// TextResult is what was found in one text.
type TextResult struct {
	Findings []Finding // sorted, not overlapping
	Verdicts []Verdict // as many as the candidates of the text
}

// Reply is what Ask returns: one result for each text, in order, and the digest of the recognizer that answered.
type Reply struct {
	Digest  string
	Results []TextResult
}
