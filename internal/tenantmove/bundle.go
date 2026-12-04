package tenantmove

import "time"

// The format of manifest.json (section 5.6).
const (
	ManifestFormat  = "pandokos-tenant-move"
	ManifestVersion = 1
)

// LedgerRow is one row of the migration ledger a manifest carries.
type LedgerRow struct {
	Version  int    `json:"version"`
	Name     string `json:"name"`
	Checksum string `json:"checksum"`
}

// Source describes the cell a bundle was exported from.
type Source struct {
	CellName        string      `json:"cell_name"`
	PandokosVersion string      `json:"pandokos_version"`
	Schema          []LedgerRow `json:"schema"`
}

// File describes one file of tables/.
type File struct {
	Table  string `json:"table"`
	Class  Class  `json:"class"`
	File   string `json:"file"`
	Rows   int64  `json:"rows"`
	SHA256 string `json:"sha256"`
}

// AuditHead is the head of the tenant's audit chain at the export.
type AuditHead struct {
	Seq       int64  `json:"seq"`
	Hash      string `json:"hash"`
	AnchorSeq int64  `json:"anchor_seq"`
}

// RewrappedFor names the destination a bundle's data keys were re-wrapped for.
type RewrappedFor struct {
	CellName   string `json:"cell_name"`
	KEKVersion string `json:"kek_version"`
}

// DataKeys describes the wrapping of the tenant's data keys.
type DataKeys struct {
	Provider     string        `json:"provider"`
	KEKVersions  []string      `json:"kek_versions"`
	RewrappedAt  *time.Time    `json:"rewrapped_at,omitempty"`
	RewrappedFor *RewrappedFor `json:"rewrapped_for,omitempty"`
	SourceSHA256 string        `json:"source_sha256,omitempty"`
}

// UsageRange is the first and the last month (YYYY-MM) of the tenant's usage records.
type UsageRange struct {
	FirstMonth string `json:"first_month"`
	LastMonth  string `json:"last_month"`
}

// Manifest is manifest.json.
type Manifest struct {
	Format     string     `json:"format"`
	Version    int        `json:"version"`
	TenantID   string     `json:"tenant_id"`
	TenantName string     `json:"tenant_name"`
	CreatedAt  time.Time  `json:"created_at"`
	Source     Source     `json:"source"`
	Files      []File     `json:"files"`
	AuditHead  AuditHead  `json:"audit_head"`
	DataKeys   DataKeys   `json:"data_keys"`
	Usage      UsageRange `json:"usage"`
}

// ReadManifest reads and strictly decodes DIR/manifest.json and returns it with its SHA-256 digest, the
// name of the bundle in every audit row.
func ReadManifest(dir string) (m *Manifest, sha256Hex string, err error) {
	_ = dir
	return nil, "", ErrNotImplemented
}

// WriteManifest writes DIR/manifest.json (mode 0600) and returns its SHA-256 digest.
func WriteManifest(dir string, m *Manifest) (sha256Hex string, err error) {
	_, _ = dir, m
	return "", ErrNotImplemented
}
