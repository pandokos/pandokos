package tenantmove

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The format of manifest.json (section 5.6).
const (
	ManifestFormat  = "pandokos-tenant-move"
	ManifestVersion = 1
	// ManifestVersionOrganizations is the version of a manifest that lists the file organization_kek (sprint
	// 13.1, section 5.11): a bundle of a tenant whose organization holds keys. A tool that reads version 1 only
	// refuses it, as a bundle it does not know how to move.
	ManifestVersionOrganizations = 2
)

// organizationKEKTable is the table whose rows of the tenant's organization an export adds to the bundle when
// there are any. It is not in the inventory, which is the one of v0.4: the rows are the platform's, travel
// verbatim (the keys wrapped by the source's installation key, useless without it), serve the re-wrap of the data
// keys that the source wrapped in the organization form, and are not imported.
const organizationKEKTable = "organization_kek"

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

// sourceDigest is the digest of the manifest as the source exported it, the one the row tenant.export_for_move
// of the source's platform log carries: the manifest's own digest when nothing re-wrapped it, the one the
// re-wrap kept as data_keys.source_sha256 when it did. sum is the digest of the manifest as read.
func (m *Manifest) sourceDigest(sum string) string {
	if m.DataKeys.SourceSHA256 != "" {
		return m.DataKeys.SourceSHA256
	}
	return sum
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

// Receipt is receipt.json, which import writes into the bundle when it commits and release asks for.
type Receipt struct {
	ManifestSHA256 string           `json:"manifest_sha256"`
	Destination    ReceiptCell      `json:"destination"`
	ImportedAt     time.Time        `json:"imported_at"`
	Rows           map[string]int64 `json:"rows"`
	AuditHead      AuditHead        `json:"audit_head"`
	Dropped        map[string]int   `json:"dropped,omitempty"`
	WithoutSecrets bool             `json:"without_secrets,omitempty"`
	// Recreated is true for a receipt that verify wrote again from the destination's own rows, after the
	// import committed and its receipt was not written: the rows are the bundle's, the numbers of rows are
	// the manifest's, and the version is the one of the binary that wrote it.
	Recreated bool `json:"recreated,omitempty"`
}

// ReceiptCell names the cell that imported a bundle.
type ReceiptCell struct {
	CellName        string `json:"cell_name"`
	PandokosVersion string `json:"pandokos_version"`
}

var (
	reHexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reTablePath = regexp.MustCompile(`^tables/[a-z_]+\.copy$`)
	reTableName = regexp.MustCompile(`^[a-z_]+$`)
	reMonth     = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
)

// The names of the files of a bundle.
const (
	manifestFile = "manifest.json"
	receiptFile  = "receipt.json"
	tablesDir    = "tables"
	tailDir      = "tail"
)

func tableFilePath(table string) string { return tablesDir + "/" + table + ".copy" }

// validate refuses a manifest that this version would not have written.
func (m *Manifest) validate() error {
	switch {
	case m.Format != ManifestFormat:
		return errors.New("the manifest is not a tenant-move manifest")
	case m.Version != ManifestVersion && m.Version != ManifestVersionOrganizations:
		return fmt.Errorf("the manifest has version %d, this version reads %d and %d", m.Version, ManifestVersion, ManifestVersionOrganizations)
	}
	if _, err := tenant.ParseID(m.TenantID); err != nil {
		return errors.New("the manifest names no tenant")
	}
	if m.TenantName == "" {
		return errors.New("the manifest names no tenant")
	}
	seen := map[string]bool{}
	for _, f := range m.Files {
		switch {
		case !reTableName.MatchString(f.Table) || seen[f.Table]:
			return errors.New("the manifest lists a table twice or one with no valid name")
		case !reTablePath.MatchString(f.File) || filepath.IsAbs(f.File) || f.File != tableFilePath(f.Table):
			return fmt.Errorf("the manifest names a file %q that is not tables/<table>.copy", f.File)
		case !reHexDigest.MatchString(f.SHA256):
			return fmt.Errorf("the digest of %s is not 64 hexadecimal digits", f.Table)
		case f.Rows < 0:
			return fmt.Errorf("the row count of %s is negative", f.Table)
		}
		switch f.Class {
		case ClassRecord, ClassState, ClassDependency:
		default:
			return fmt.Errorf("the class %q of %s does not travel", f.Class, f.Table)
		}
		seen[f.Table] = true
	}
	if seen[organizationKEKTable] != (m.Version == ManifestVersionOrganizations) {
		return errors.New("the manifest lists organization_kek exactly when its version is 2")
	}
	if m.AuditHead.Seq < 0 || m.AuditHead.AnchorSeq < 0 || m.AuditHead.Hash != "" && !reHexDigest.MatchString(m.AuditHead.Hash) {
		return errors.New("the head of the audit chain in the manifest is not valid")
	}
	if !reMonth.MatchString(m.Usage.FirstMonth) || !reMonth.MatchString(m.Usage.LastMonth) {
		return errors.New("the months of the usage in the manifest are not YYYY-MM")
	}
	for _, d := range []string{m.DataKeys.SourceSHA256} {
		if d != "" && !reHexDigest.MatchString(d) {
			return errors.New("source_sha256 is not 64 hexadecimal digits")
		}
	}
	return nil
}

// ReadManifest reads and strictly decodes DIR/manifest.json and returns it with its SHA-256 digest, the
// name of the bundle in every audit row.
func ReadManifest(dir string) (m *Manifest, sha256Hex string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, manifestFile)) //nolint:gosec // the bundle is the operator's
	if err != nil {
		return nil, "", fmt.Errorf("cannot read the manifest: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	m = new(Manifest)
	if err := dec.Decode(m); err != nil {
		return nil, "", errors.New("the manifest is not valid JSON of the format")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, "", errors.New("the manifest has data after its object")
	}
	if err := m.validate(); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(b)
	return m, hex.EncodeToString(sum[:]), nil
}

// WriteManifest writes DIR/manifest.json (mode 0600) through a temporary name and returns its SHA-256
// digest.
func WriteManifest(dir string, m *Manifest) (sha256Hex string, err error) {
	if err := m.validate(); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", errors.New("the manifest cannot be encoded")
	}
	b = append(b, '\n')
	if err := writeFileAtomic(filepath.Join(dir, manifestFile), b); err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// writeFileAtomic writes the file through a temporary name in the same directory and renames it, mode 0600.
func writeFileAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // the bundle is the operator's
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", filepath.Base(path), err)
	}
	_, werr := f.Write(b)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot write %s: %w", filepath.Base(path), werr)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot write %s: %w", filepath.Base(path), err)
	}
	return nil
}

// ReadReceipt reads DIR/receipt.json.
func ReadReceipt(dir string) (*Receipt, error) {
	b, err := os.ReadFile(filepath.Join(dir, receiptFile)) //nolint:gosec // the bundle is the operator's
	if err != nil {
		return nil, fmt.Errorf("cannot read the receipt: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	r := new(Receipt)
	if err := dec.Decode(r); err != nil || !reHexDigest.MatchString(r.ManifestSHA256) {
		return nil, errors.New("the receipt is not valid")
	}
	return r, nil
}

// writeReceipt writes DIR/receipt.json.
func writeReceipt(dir string, r *Receipt) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return errors.New("the receipt cannot be encoded")
	}
	return writeFileAtomic(filepath.Join(dir, receiptFile), append(b, '\n'))
}

// movesTable says whether a table of the inventory has a file in a bundle.
func movesTable(t Table) bool {
	return t.Class == ClassRecord || t.Class == ClassState || t.Class == ClassDependency
}

// checkInventory refuses a manifest whose files are not exactly those of the inventory, with the classes
// the inventory gives them: a statement is only ever one of the inventory's.
func (m *Manifest) checkInventory(parts []Part) error {
	byTable := map[string]File{}
	for _, f := range m.Files {
		byTable[f.Table] = f
	}
	delete(byTable, organizationKEKTable) // validate allows it for version 2 only
	for _, t := range Inventory(parts) {
		if !movesTable(t) {
			continue
		}
		f, ok := byTable[t.Name]
		if !ok {
			return fmt.Errorf("the bundle has no file for %s", t.Name)
		}
		if f.Class != t.Class {
			return fmt.Errorf("the bundle has %s as %s, this version has it as %s", t.Name, f.Class, t.Class)
		}
		delete(byTable, t.Name)
	}
	for name := range byTable {
		return fmt.Errorf("the bundle has a file for %s, which this version does not move", name)
	}
	return nil
}

// file returns the manifest's entry for a table.
func (m *Manifest) file(table string) (File, bool) {
	for _, f := range m.Files {
		if f.Table == table {
			return f, true
		}
	}
	return File{}, false
}

// readTable reads a table's file of the bundle.
func readTable(dir, table string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, tablesDir, table+".copy")) //nolint:gosec // the bundle is the operator's
	if err != nil {
		return nil, fmt.Errorf("cannot read the file of %s: %w", table, err)
	}
	return b, nil
}

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// checkFiles verifies that every file of the manifest is in the bundle and has the digest the manifest
// gives it, and that no other file is in tables/.
func checkFiles(dir string, m *Manifest) error {
	for _, f := range m.Files {
		fh, err := os.Open(filepath.Join(dir, filepath.FromSlash(f.File))) //nolint:gosec // the bundle is the operator's
		if err != nil {
			return fmt.Errorf("cannot read %s: %w", f.File, err)
		}
		h := sha256.New()
		_, err = io.Copy(h, fh)
		_ = fh.Close()
		if err != nil {
			return fmt.Errorf("cannot read %s: %w", f.File, err)
		}
		if hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
			return fmt.Errorf("%s does not have the digest the manifest gives it", f.File)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, tablesDir))
	if err != nil {
		return fmt.Errorf("cannot read the bundle: %w", err)
	}
	for _, e := range entries {
		if _, ok := m.file(trimCopy(e.Name())); !ok || e.IsDir() {
			return fmt.Errorf("tables/%s is not in the manifest", e.Name())
		}
	}
	return nil
}

func trimCopy(name string) string {
	const suffix = ".copy"
	if len(name) > len(suffix) && name[len(name)-len(suffix):] == suffix {
		return name[:len(name)-len(suffix)]
	}
	return name
}
