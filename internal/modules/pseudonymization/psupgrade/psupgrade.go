// Package psupgrade says what an upgrade of the vault's policies will refuse and what it will protect less. It
// judges what it is given: it reads no database and asks no recognizer.
package psupgrade

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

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

// Notes are counts of what the upgrade does by itself, where a nil count no longer applies, and what is lost that
// no database shows.
type Notes struct {
	Translated      *int `json:"translated,omitempty"`
	TenantsLanguage *int `json:"tenants_language,omitempty"`
	TenantsLabels   *int `json:"tenants_labels,omitempty"`
	// DirectKnownOnly is said of every installation: who calls protect naming no policy cannot be known.
	DirectKnownOnly bool `json:"direct_protect_known_only"`
}

// Report is the answer of the check.
type Report struct {
	Schema     int        `json:"schema"`
	Recognizer Recognizer `json:"recognizer"`
	Items      []Item     `json:"items"`
	Notes      Notes      `json:"notes"`
}

// Check judges the input. It refuses to answer rather than assume anything of a database or a recognizer.
func Check(in Input) (Report, error) {
	switch {
	case in.Schema < From:
		return Report{}, ErrSchemaTooOld
	case in.Recognizer && in.Catalogue == nil:
		return Report{}, ErrNoCatalogue
	}
	r := Report{Schema: in.Schema, Recognizer: Recognizer{State: NotConfigured}, Items: []Item{}}
	if in.Recognizer {
		r.Recognizer = Recognizer{State: Read, Contract: in.Catalogue.Contract, Digest: in.Catalogue.Digest}
	}
	var translated, language, labels int
	for _, t := range in.Tenants {
		add := func(i Item) {
			i.Tenant, i.TenantID = t.Name, t.ID
			r.Items = append(r.Items, i)
		}
		english := false
		for _, p := range t.Policies {
			kinds, renamed := translate(p.Kinds, in.Renamed)
			if renamed {
				translated++
			}
			english = english || p.Labels == "en"
			refuse := func(reason string, kinds, words []string) {
				add(Item{Class: Refused, Reason: reason, Policy: p.Name, Kinds: kinds, Words: words})
			}
			switch {
			case len(kinds) == 0:
			case !in.Recognizer:
				refuse(RecognizerNotConfigured, kinds, nil)
			default:
				if unknown := slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return slices.Contains(in.Catalogue.Kinds, k) }); len(unknown) > 0 {
					refuse(KindUnknown, unknown, nil)
				}
			}
			for _, w := range slices.Compact(slices.Sorted(slices.Values(p.Written))) {
				if kind, ok := in.KindOfWord(w); ok {
					refuse(LabelReserved, []string{kind}, []string{w})
				}
			}
			if p.Unread {
				refuse(Unread, nil, nil)
			}
			if p.OrdinaryWords == "always" && in.Recognizer {
				add(Item{Class: Less, Reason: OrdinaryWordsAlways, Policy: p.Name})
			}
		}
		for _, h := range t.Held {
			if kind, ok := in.KindOfWord(h.Label); ok {
				add(Item{Class: Refused, Reason: LabelHeld, Kinds: []string{kind}, Words: []string{h.Label}, Scopes: h.Scopes, Values: h.Values})
			}
		}
		if t.HasSettings || len(t.Policies) > 0 {
			language++
		}
		if english {
			labels++
		}
	}
	r.Notes.DirectKnownOnly = true
	// Stable: the items of one policy stay in the order they were judged in.
	slices.SortStableFunc(r.Items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(a.Tenant, b.Tenant), cmp.Compare(a.TenantID, b.TenantID), cmp.Compare(a.Policy, b.Policy))
	})
	if in.Schema < Upgraded {
		r.Notes.Translated, r.Notes.TenantsLanguage, r.Notes.TenantsLabels = &translated, &language, &labels
	}
	return r, nil
}

// translate gives the kinds with their names of this release, and whether one changed.
func translate(kinds []string, renamed map[string]string) (out []string, changed bool) {
	for _, k := range kinds {
		if n, ok := renamed[k]; ok {
			k, changed = n, true
		}
		out = append(out, k)
	}
	return out, changed
}

// ExitCode is the exit code of a check that was made.
func (r Report) ExitCode() int {
	if len(r.Items) > 0 {
		return ExitItems
	}
	return ExitClean
}

// Text writes the report, one item a line and the notes after them.
func (r Report) Text() string {
	var b strings.Builder
	count := map[string]int{}
	for _, i := range r.Items {
		count[i.Class]++
		fmt.Fprintf(&b, "%s %s tenant=%s tenant_id=%s", i.Class, i.Reason, i.Tenant, i.TenantID)
		if i.Policy != "" {
			fmt.Fprintf(&b, " policy=%s", i.Policy)
		}
		if len(i.Words) > 0 {
			fmt.Fprintf(&b, " word=%s", strings.Join(i.Words, ","))
		}
		if len(i.Kinds) > 0 {
			fmt.Fprintf(&b, " kind=%s", strings.Join(i.Kinds, ","))
		}
		if i.Values > 0 {
			fmt.Fprintf(&b, " scopes=%d values=%d", i.Scopes, i.Values)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "note: schema version %d\n", r.Schema)
	if r.Recognizer.State == NotConfigured {
		b.WriteString("note: recognizer: not configured\n")
	} else {
		fmt.Fprintf(&b, "note: recognizer: contract %s, digest %s\n", r.Recognizer.Contract, r.Recognizer.Digest)
	}
	for _, n := range []struct {
		what  string
		count *int
	}{
		{"policies whose kinds the upgrade renames", r.Notes.Translated},
		{"tenants that the upgrade gives Italian and Italy", r.Notes.TenantsLanguage},
		{"tenants whose new tokens change from English to Italian labels", r.Notes.TenantsLabels},
	} {
		if n.count != nil {
			fmt.Fprintf(&b, "note: %s: %d\n", n.what, *n.count)
		}
	}
	if r.Schema >= Upgraded {
		b.WriteString("note: the database is upgraded: what is protected less can no longer be told\n")
	}
	if r.Notes.DirectKnownOnly {
		b.WriteString("note: a call of protect that names no policy replaced names and addresses in v0.7 where a recognizer " +
			"was configured; this release replaces there only the values the scope knows\n")
	}
	fmt.Fprintf(&b, "refused: %d  less: %d\n", count[Refused], count[Less])
	return b.String()
}
