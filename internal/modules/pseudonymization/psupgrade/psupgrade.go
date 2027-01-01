// Package psupgrade says what an upgrade of the vault's policies will refuse and what it will protect less. It
// judges what it is given: it reads no database and asks no recognizer.
package psupgrade

import "errors"

// From is the oldest schema that is upgraded from, Upgraded the first whose policies are those of this release.
const (
	From     = 44
	Upgraded = 57
)

// The exit codes of the command, stable across releases.
const (
	ExitClean  = 0 // nothing is refused and nothing is protected less
	ExitFailed = 1 // the check could not be made
	ExitUsage  = 2
	ExitItems  = 3 // at least one item
)

// The classes of an item.
const (
	Refused = "refused"
	Less    = "less"
)

// The reasons of an item.
const (
	RecognizerNotConfigured = "recognizer_not_configured"
	KindUnknown             = "kind_unknown"
	LabelReserved           = "label_reserved"
	LabelHeld               = "label_held"
	Unread                  = "unread"
	OrdinaryWordsAlways     = "ordinary_words_always"
)

// The states of the recognizer.
const (
	NotConfigured = "not_configured"
	Read          = "read"
)

var (
	// ErrSchemaTooOld is a database of a release before the one that is upgraded from.
	ErrSchemaTooOld = errors.New("the database is older than v0.7: this release upgrades from v0.7 only")
	// ErrNoCatalogue is a configured recognizer whose kinds were not read: what it will find cannot be said.
	ErrNoCatalogue = errors.New("the recognizer cannot say what this release will find: start the recognizer of this release " +
		"beside the old one and give its address for this run (PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS)")
)

// Input is what the check judges.
type Input struct {
	Schema     int
	Recognizer bool       // one is configured
	Catalogue  *Catalogue // of that recognizer; nil when none was read
	// Renamed gives the kind that takes the place of a kind of v0.7.
	Renamed map[string]string
	// KindOfWord gives the kind that a label is a reserved word of.
	KindOfWord func(word string) (kind string, ok bool)
	Tenants    []Tenant
}

// Catalogue is what the check takes from the description of a recognizer.
type Catalogue struct {
	Contract, Digest string
	Kinds            []string
}

// Tenant is one tenant: its policies, the labels its values are stored under, and whether it has settings.
type Tenant struct {
	ID, Name    string
	HasSettings bool
	Policies    []Policy
	Held        []Held
}

// Policy is a stored policy. OrdinaryWords and Labels are empty where the schema has no such member. Written are
// the labels of its expressions and terms; Unread says that they could not be opened.
type Policy struct {
	Name                  string
	Kinds                 []string
	OrdinaryWords, Labels string
	Written               []string
	Unread                bool
}

// Held is a label that values are stored under, with the number of scopes and of values.
type Held struct {
	Label          string
	Scopes, Values int
}

// Recognizer is the recognizer the report was made against.
type Recognizer struct {
	State    string `json:"state"`
	Contract string `json:"contract,omitempty"`
	Digest   string `json:"digest,omitempty"`
}

// Item is one thing that the upgrade refuses or protects less. It holds names, kinds, reserved words, a fixed
// reason and counts, and nothing else.
type Item struct {
	Class    string   `json:"class"`
	Reason   string   `json:"reason"`
	Tenant   string   `json:"tenant"`
	TenantID string   `json:"tenant_id"`
	Policy   string   `json:"policy,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`
	Words    []string `json:"words,omitempty"`
	Scopes   int      `json:"scopes,omitempty"`
	Values   int      `json:"values,omitempty"`
}

// Notes are counts of what the upgrade does by itself. A nil count no longer applies.
type Notes struct {
	Translated      *int `json:"translated,omitempty"`
	TenantsLanguage *int `json:"tenants_language,omitempty"`
	TenantsLabels   *int `json:"tenants_labels,omitempty"`
}

// Report is the answer of the check.
type Report struct {
	Schema     int        `json:"schema"`
	Recognizer Recognizer `json:"recognizer"`
	Items      []Item     `json:"items"`
	Notes      Notes      `json:"notes"`
}

// Check judges the input. It refuses to answer rather than assume anything of a database or a recognizer.
func Check(Input) (Report, error) { return Report{}, nil }

// ExitCode is the exit code of a check that was made.
func (r Report) ExitCode() int { return ExitClean }

// Text writes the report, one item a line and the notes after them.
func (r Report) Text() string { return "" }
