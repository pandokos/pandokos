// Package tenantexport writes the export of a tenant's own data through the administration API
// (ADR 0069): one NDJSON file per kind of record, a manifest, and the JSON Schema of both.
package tenantexport

import (
	"context"
	_ "embed"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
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
	// D-3): the files are written in this order, whatever the order of the list.
	Order int
	// List is the list operation whose pages are the file; or
	List string
	// Write writes the whole file; a kind with neither List nor Write has no file to write.
	Write func(ctx context.Context, c *adminapi.Client, tenant string, w *File, m *Manifest, win Window) error
	// Stream is, for a kind with Write that copies a stream, the operation whose answer is a line of the file:
	// the generator of the schema reads it.
	Stream string
	// Option is empty for a kind that every export writes. A kind with an option is written only by an export
	// that was asked for it.
	Option string
}

// Window is the window of the usage ledger of an export: from the start of the usage to the instant of the
// export.
type Window struct{ From, To time.Time }

// Kinds are the kinds the kernel owns, in the order of the files they take (sprint 6.3, section 5.11); the
// modules' ExportKinds take theirs between. v0.4 wrote sixteen files in a fixed order, which the Order of the
// kernel's kinds and of llm-gateway's reproduce in steps of ten.
var Kinds = []Kind{
	{Name: "service_account", File: "service_accounts.ndjson", Def: "service_account", Order: 20, List: "listServiceAccounts"},
	{Name: "virtual_key", File: "virtual_keys.ndjson", Def: "virtual_key", Order: 30, List: "listVirtualKeys"},
	{Name: "token_issuer", File: "token_issuers.ndjson", Def: "token_issuer", Order: 50, List: "listTokenIssuers"},
	{Name: "subject_mapping", File: "subject_mappings.ndjson", Def: "subject_mapping", Order: 60, List: "listSubjectMappings"},
	{Name: "platform_issuer", File: "platform_issuers.ndjson", Def: "platform_issuer", Order: 70, List: "listTenantPlatformIssuers"},
	{Name: "member", File: "members.ndjson", Def: "member", Order: 120, List: "listMembers"},
	{Name: "role", File: "roles.ndjson", Def: "role", Order: 130, List: "listRoles"},
	{Name: "support_action", File: "support_actions.ndjson", Def: "support_action", Order: 140, List: "listSupportActions"},
	{Name: "audit_event", File: "audit_events.ndjson", Def: "audit_event", Order: 160, Write: writeAudit, Stream: "exportAuditEvents"},
}

// Options are the choices of an export.
type Options struct {
	// UsageFrom is the start of the usage window; zero means 60 months before Now.
	UsageFrom time.Time
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// PandokosVersion is recorded in the manifest.
	PandokosVersion string
	// Kinds are the kinds to write: the kernel's (Kinds) and those of the modules, in any order.
	Kinds []Kind
	// With are the options asked for.
	With []string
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
