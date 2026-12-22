// Package cbdeclare is the credential broker's part of a declarative document: the member connections of a
// tenant document (ADR 0066, ADR 0098).
package cbdeclare

import "github.com/pandokos/pandokos/internal/kernel/declare"

// Sections are the members of a document that the credential broker owns; none yet (sprint 15.1, part C6).
func Sections() []declare.Section { return nil }
