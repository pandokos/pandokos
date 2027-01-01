package recognizer

// The types of a question and of its answer. Positions are byte offsets in the text,
// on rune boundaries: the code points of the contract do not leave the client.

// Question is what one request asks about its texts.
type Question struct {
	Texts      []string
	Kinds      []string      // names of the contract; empty asks for verdicts alone
	Language   string        // "" for none
	Country    string        // "" for none
	Candidates [][]Candidate // nil, or as long as Texts
}

// Candidate is a word of a text that the caller asks about. Those of a text are sorted and do not overlap.
type Candidate struct {
	Start, End int
	Mark       Mark
}

// Mark says why a word is asked about.
type Mark uint8

// The marks of the contract.
const (
	Known   Mark = iota // the word is one that the caller knows as part of a name
	Similar             // the word is one slip from such a word
)

// Finding is personal data found in a text.
type Finding struct {
	Start, End int
	Kind       string
	Canonical  string // "" when the recognizer gave none
	Parts      []Part // of a person
	// Verified is set where findings are joined, never by an answer: the finding holds what a rule verified, whose
	// canonical form does not cover the whole.
	Verified bool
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

// Result is what was found in one text.
type Result struct {
	Findings []Finding // sorted, not overlapping
	Verdicts []Verdict // as many as the candidates of the text
}

// Answer is what Ask returns: one result for each text, in order, and the digest of the recognizer that answered.
type Answer struct {
	Digest  string
	Results []Result
}
