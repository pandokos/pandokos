// Package schema holds the JSON Schemas of the kernel's event types (2020-12, envelope included), one file
// per type named by the type without its io.pandokos. prefix. A module holds the schemas of its own types in
// its own package. The package declares data only: it imports nothing but the event type of outbox.
package schema

import (
	"embed"

	"github.com/pandokos/pandokos/internal/kernel/outbox"
)

//go:embed *.schema.json
var files embed.FS

// Types returns the event types of the kernel, sorted by name.
func Types() []outbox.EventType { return outbox.ReadTypes(files) }
