// Package events holds the event types of the llm-gateway module with their JSON Schemas (2020-12, envelope
// included), one file per type named by the type without its io.pandokos. prefix. The files are copied to
// docs/reference/events by make generate. The package declares data only.
package events

import (
	"embed"

	"github.com/pandokos/pandokos/internal/kernel/outbox"
)

//go:embed *.schema.json
var files embed.FS

// Types returns the event types of the module, sorted by name: the types of a tenant's log that its
// destinations can subscribe to.
func Types() []outbox.EventType { return outbox.ReadTypes(files) }
