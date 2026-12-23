//nolint:revive // Not written yet: these are the signatures the tests are written for.
package role

import "github.com/pandokos/pandokos/internal/modules/pseudonymization/names"

// Role says whether a word of a name is a first name or a surname.
type Role uint8

// The two roles.
const (
	Given Role = iota
	Family
)

// Decide gives the role of words[i].
func Decide(words []string, i int, afterTitle bool, l *names.Lists) Role { return Given }
