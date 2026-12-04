package tenantmove

import (
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/tenant"
)

// Target is the cell a command works on: the direct database address with the transfer user (never a
// runtime role), the cell's name and its pin.
type Target struct {
	Conn     store.ConnOptions
	CellName string
	Pin      tenant.Pin
}

// TableCount is a number of rows of a table.
type TableCount struct {
	Table string `json:"table"`
	Rows  int64  `json:"rows"`
}

// ExportOptions are the options of Export.
type ExportOptions struct {
	Target
	Tenant  tenant.ID
	OutDir  string // the bundle directory; written as OutDir.partial and renamed
	Version string // the product version written in the manifest
}

// ExportReport is what Export did.
type ExportReport struct {
	ManifestSHA256 string       `json:"manifest_sha256"`
	Tables         []TableCount `json:"tables"`
	AuditHead      AuditHead    `json:"audit_head"`
}

// RewrapOptions are the options of Rewrap: the two configurations, of which only the vault.kek keys are
// read. It needs no database.
type RewrapOptions struct {
	From      *config.Config
	To        *config.Config
	FromCell  string
	ToCell    string
	BundleDir string
}

// RewrapReport is what Rewrap did.
type RewrapReport struct {
	Changed        bool   `json:"changed"` // false when the bundle was already re-wrapped for the destination
	ManifestSHA256 string `json:"manifest_sha256"`
	DataKeys       int    `json:"data_keys"`
	SecretsChecked int    `json:"secrets_checked"`
}

// ImportOptions are the options of Import.
type ImportOptions struct {
	Target
	BundleDir      string
	WithoutSecrets bool
	Version        string
}

// ImportReport is what Import did.
type ImportReport struct {
	ManifestSHA256 string         `json:"manifest_sha256"`
	Tables         []TableCount   `json:"tables"`
	Dropped        map[string]int `json:"dropped,omitempty"`
	LeftBehind     []string       `json:"left_behind,omitempty"` // with WithoutSecrets
	AuditHead      AuditHead      `json:"audit_head"`
}

// VerifyOptions are the options of Verify.
type VerifyOptions struct {
	Target
	BundleDir string
}

// VerifyReport is what Verify found: Differences is empty when the cell's copy is the bundle.
type VerifyReport struct {
	Tables      []TableCount `json:"tables"`
	Differences []string     `json:"differences,omitempty"`
}

// ReleaseOptions are the options of Release.
type ReleaseOptions struct {
	Target
	BundleDir string
	Confirm   string // the tenant's name
}

// ReleaseReport is what Release did.
type ReleaseReport struct {
	Removed   []TableCount `json:"removed"`
	TailRows  int64        `json:"tail_rows"` // audit rows after the manifest's head, saved in DIR/tail
	TailSaved string       `json:"tail_saved,omitempty"`
}
