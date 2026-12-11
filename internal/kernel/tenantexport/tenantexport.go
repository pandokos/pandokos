// Package tenantexport writes the export of a tenant's own data through the administration API
// (ADR 0069): one NDJSON file per kind of record, a manifest, and the JSON Schema of both.
package tenantexport

import (
	_ "embed"
	"time"
)

// Schema is the JSON Schema (draft 2020-12) of the manifest and of every kind; the file is
// generated from the administration API's specification by make generate.
//
//go:embed tenant-export.v1.schema.json
var Schema []byte

// Kind is one kind of record of the export: its name, the file it is written to and the entry of
// the schema's $defs that a line of the file validates against.
type Kind struct {
	Name, File, Def string
	// Order is the place of the kind among the files of an export, unique across owners (sprint 14.3,
	// D-3). Part C5 gives the kernel's kinds theirs and the module's kinds are checked by module.Check.
	Order int
	// List is the list operation whose pages are the file.
	List string
}

// Kinds are the kinds of the export, in the order of the files (sprint 6.3, section 5.11).
var Kinds = []Kind{
	{Name: "settings", File: "settings.json", Def: "settings"},
	{Name: "service_account", File: "service_accounts.ndjson", Def: "service_account"},
	{Name: "virtual_key", File: "virtual_keys.ndjson", Def: "virtual_key"},
	{Name: "credential", File: "credentials.ndjson", Def: "credential"},
	{Name: "token_issuer", File: "token_issuers.ndjson", Def: "token_issuer"},
	{Name: "subject_mapping", File: "subject_mappings.ndjson", Def: "subject_mapping"},
	{Name: "platform_issuer", File: "platform_issuers.ndjson", Def: "platform_issuer"},
	{Name: "limit", File: "limits.ndjson", Def: "limit"},
	{Name: "platform_limit", File: "platform_limits.ndjson", Def: "platform_limit"},
	{Name: "limit_event", File: "limit_events.ndjson", Def: "limit_event"},
	{Name: "price_list_version", File: "price_list_versions.ndjson", Def: "price_list_version"},
	{Name: "member", File: "members.ndjson", Def: "member"},
	{Name: "role", File: "roles.ndjson", Def: "role"},
	{Name: "support_action", File: "support_actions.ndjson", Def: "support_action"},
	{Name: "usage_record", File: "usage_records.ndjson", Def: "usage_record"},
	{Name: "audit_event", File: "audit_events.ndjson", Def: "audit_event"},
}

// Options are the choices of an export.
type Options struct {
	// UsageFrom is the start of the usage window; zero means 60 months before Now.
	UsageFrom time.Time
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// PandokosVersion is recorded in the manifest.
	PandokosVersion string
}

// ManifestFile is one entry of Manifest.Files.
type ManifestFile struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Records int64  `json:"records"`
	SHA256  string `json:"sha256"`
}

// ManifestAuditHead is the head of the audit chain at the time of the export.
type ManifestAuditHead struct {
	Seq       int64  `json:"seq"`
	Hash      string `json:"hash"`
	AnchorSeq int64  `json:"anchor_seq"`
}

// Manifest is manifest.json, written last.
type Manifest struct {
	Format          string            `json:"format"`
	Version         int               `json:"version"`
	TenantID        string            `json:"tenant_id"`
	CreatedAt       time.Time         `json:"created_at"`
	PandokosVersion string            `json:"pandokos_version"`
	Files           []ManifestFile    `json:"files"`
	AuditHead       ManifestAuditHead `json:"audit_head"`
	UsageFrom       time.Time         `json:"usage_from"`
	UsageTo         time.Time         `json:"usage_to"`
}
