package names

import "errors"

// Lists are the lists of names, surnames, towns and ordinary words, ready for lookups.
type Lists struct{}

// Load returns the lists embedded in the binary, built on the first call.
func Load() *Lists { return &Lists{} }

// Loaded reports whether Load has built the lists in this process.
func Loaded() bool { return false }

// Parse builds Lists from the contents of the four data files, in their format.
func Parse(_, _, _, _ []byte) (*Lists, error) { return nil, errors.New("not implemented") }

// Known reports whether w is a first name or a surname.
func (l *Lists) Known(_ string) bool { return false }

// SureFirst reports whether w is a first name that is no ordinary word and no town.
func (l *Lists) SureFirst(_ string) bool { return false }

// SureLast reports whether w is a surname that is no ordinary word and no town.
func (l *Lists) SureLast(_ string) bool { return false }

// Pair reports whether a first name and the words of a surname, side by side, are a person.
func (l *Lists) Pair(_ string, _ []string, _ bool) bool { return false }

// Town reports whether w is the name of a town.
func (l *Lists) Town(_ string) bool { return false }

// Common reports whether w is also an ordinary word.
func (l *Lists) Common(_ string) bool { return false }

// LastWithApostrophe reports whether prefix and rest ("d", "angelo") are a listed surname whose second part is
// no ordinary word.
func (l *Lists) LastWithApostrophe(_, _ string) bool { return false }
