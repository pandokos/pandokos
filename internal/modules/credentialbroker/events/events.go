// Package events holds the event types of the credential broker with their JSON Schemas (2020-12, envelope
// included), one file per type named by the type without its io.pandokos. prefix. The files are copied to
// docs/reference/events by make generate. The package declares data only.
package events

import "embed"

// FS holds the schemas.
//
//go:embed *.schema.json
var FS embed.FS
