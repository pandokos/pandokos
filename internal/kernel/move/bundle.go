package move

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
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The format of manifest.json (section 5.2).
const (
	ManifestFormat  = "pandokos-organization-move"
	ManifestVersion = 1

	// formatTenantMove is the format of the manifests of tenant-move, which v0.4 wrote.
	formatTenantMove = "pandokos-tenant-move"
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

// Keys describes how the organization's keys are wrapped in the bundle: OrganizationKeys is "installation" (by the
// cell's installation key) or "transit" (by the organization's own key in the key service), KEKVersions the versions
// of the installation key they name, KeyVersions the live versions of the organization's keys. After rewrap
// RewrappedFor names the destination and SourceSHA256 the digest of the manifest as exported.
type Keys struct {
	Provider         string        `json:"provider"`
	OrganizationKeys string        `json:"organization_keys"`
	KEKVersions      []string      `json:"kek_versions"`
	KeyVersions      []int32       `json:"organization_key_versions"`
	RewrappedAt      *time.Time    `json:"rewrapped_at,omitempty"`
	RewrappedFor     *RewrappedFor `json:"rewrapped_for,omitempty"`
	SourceSHA256     string        `json:"source_sha256,omitempty"`
}

// The ways the keys of an organization are wrapped in a bundle.
const (
	keysInstallation = "installation"
	keysTransit      = "transit"
)

// UsageRange is the first and the last month (YYYY-MM) of the tenant's usage records.
type UsageRange struct {
	FirstMonth string `json:"first_month"`
	LastMonth  string `json:"last_month"`
}

// OrganizationFiles are the organization's own files, the head of its audit chain and of its event log.
type OrganizationFiles struct {
	Files     []File    `json:"files"`
	AuditHead AuditHead `json:"audit_head"`
	EventHead int64     `json:"event_head"`
}

// TenantFiles are what the bundle holds of one tenant of the organization.
type TenantFiles struct {
	TenantID   string     `json:"tenant_id"`
	TenantName string     `json:"tenant_name"`
	State      string     `json:"state"`
	Files      []File     `json:"files"`
	AuditHead  AuditHead  `json:"audit_head"`
	Usage      UsageRange `json:"usage"`
}

// Manifest is manifest.json.
type Manifest struct {
	Format           string            `json:"format"`
	Version          int               `json:"version"`
	OrganizationID   string            `json:"organization_id"`
	OrganizationName string            `json:"organization_name"`
	CreatedAt        time.Time         `json:"created_at"`
	Source           Source            `json:"source"`
	Organization     OrganizationFiles `json:"organization"`
	Tenants          []TenantFiles     `json:"tenants"` // ordered by tenant ID
	Keys             Keys              `json:"keys"`
}

// Receipt is receipt.json, which import writes into the bundle when it commits and release asks for.
type Receipt struct {
	ManifestSHA256 string           `json:"manifest_sha256"`
	Destination    ReceiptCell      `json:"destination"`
	ImportedAt     time.Time        `json:"imported_at"`
	Rows           map[string]int64 `json:"rows"`
	AuditHead      AuditHead        `json:"audit_head"`
	Dropped        map[string]int   `json:"dropped,omitempty"`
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
	reHexDigest  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reOrgPath    = regexp.MustCompile(`^organization/tables/[a-z_]+\.copy$`)
	reTenantPath = regexp.MustCompile(`^tenants/[0-9a-f-]{36}/tables/[a-z_]+\.copy$`)
	reTableName  = regexp.MustCompile(`^[a-z_]+$`)
	reMonth      = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
)

// The names of the files of a bundle.
const (
	manifestFile    = "manifest.json"
	receiptFile     = "receipt.json"
	organizationDir = "organization"
	tenantsDir      = "tenants"
	tablesDir       = "tables"
	tailDir         = "tail"
)

// OrganizationTablePath is the path, in a bundle, of the file of a table of the organization.
func OrganizationTablePath(table string) string {
	return organizationDir + "/" + tablesDir + "/" + table + ".copy"
}

// TenantTablePath is the path, in a bundle, of the file of a table of a tenant.
func TenantTablePath(tenantID, table string) string {
	return tenantsDir + "/" + tenantID + "/" + tablesDir + "/" + table + ".copy"
}

// validateFiles refuses a list of files that names a table twice or not validly, a path other than the one
// pathOf and re give it, a digest that is not one, a count below zero, or a class that does not travel.
func validateFiles(files []File, re *regexp.Regexp, pathOf func(table string) string) error {
	seen := map[string]bool{}
	for _, f := range files {
		switch {
		case !reTableName.MatchString(f.Table) || seen[f.Table]:
			return errors.New("the manifest lists a table twice or one with no valid name")
		case !re.MatchString(f.File) || filepath.IsAbs(f.File) || f.File != pathOf(f.Table):
			return fmt.Errorf("the manifest names a file %q that is not %s", f.File, pathOf("<table>"))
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
	return nil
}

func (h AuditHead) validate() bool {
	return h.Seq >= 0 && h.AnchorSeq >= 0 && (h.Hash == "" || reHexDigest.MatchString(h.Hash))
}

// validate refuses a manifest that this version would not have written.
func (m *Manifest) validate() error {
	switch {
	case m.Format == formatTenantMove:
		return errors.New("a bundle of tenant-move: move the organization with organization-move")
	case m.Format != ManifestFormat:
		return errors.New("the manifest is not an organization-move manifest")
	case m.Version != ManifestVersion:
		return fmt.Errorf("the manifest has version %d, this version reads %d", m.Version, ManifestVersion)
	}
	if id, err := organization.ParseID(m.OrganizationID); err != nil || id.String() != m.OrganizationID || m.OrganizationName == "" {
		return errors.New("the manifest names no organization")
	}
	if err := validateFiles(m.Organization.Files, reOrgPath, OrganizationTablePath); err != nil {
		return err
	}
	if !m.Organization.AuditHead.validate() || m.Organization.EventHead < 0 {
		return errors.New("the head of the organization's audit chain or event log in the manifest is not valid")
	}
	previous := ""
	for _, t := range m.Tenants {
		if id, err := tenant.ParseID(t.TenantID); err != nil || id.String() != t.TenantID || t.TenantName == "" || t.State == "" {
			return errors.New("the manifest names a tenant that is not one")
		}
		if t.TenantID <= previous {
			return errors.New("the tenants of the manifest are not ordered by ID, or one is listed twice")
		}
		previous = t.TenantID
		tenantID := t.TenantID
		if err := validateFiles(t.Files, reTenantPath, func(table string) string { return TenantTablePath(tenantID, table) }); err != nil {
			return err
		}
		if !t.AuditHead.validate() {
			return errors.New("the head of the audit chain in the manifest is not valid")
		}
		if !reMonth.MatchString(t.Usage.FirstMonth) || !reMonth.MatchString(t.Usage.LastMonth) {
			return errors.New("the months of the usage in the manifest are not YYYY-MM")
		}
	}
	if m.Keys.OrganizationKeys != keysInstallation && m.Keys.OrganizationKeys != keysTransit {
		return errors.New("the manifest says neither installation nor transit for the organization's keys")
	}
	if slices.ContainsFunc(m.Keys.KeyVersions, func(v int32) bool { return v < 1 }) {
		return errors.New("a version of an organization key in the manifest is below 1")
	}
	if d := m.Keys.SourceSHA256; d != "" && !reHexDigest.MatchString(d) {
		return errors.New("source_sha256 is not 64 hexadecimal digits")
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
	var head struct {
		Format string `json:"format"`
	}
	if json.Unmarshal(b, &head) == nil && head.Format == formatTenantMove {
		return nil, "", errors.New("a bundle of tenant-move: move the organization with organization-move")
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

// sourceDigest is the digest of the manifest as the source exported it, the one the row organization.export_for_move of
// the source's platform log carries: the manifest's own digest when nothing re-wrapped it, the one the re-wrap kept as
// keys.source_sha256 when it did. sum is the digest of the manifest as read.
func (m *Manifest) sourceDigest(sum string) string {
	if m.Keys.SourceSHA256 != "" {
		return m.Keys.SourceSHA256
	}
	return sum
}

// writeReceipt writes DIR/receipt.json.
func writeReceipt(dir string, r *Receipt) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return errors.New("the receipt cannot be encoded")
	}
	return writeFileAtomic(filepath.Join(dir, receiptFile), append(b, '\n'))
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

// movesTable says whether a table of the inventory has a file in a bundle.
func movesTable(t Table) bool {
	return t.Class == ClassRecord || t.Class == ClassState || t.Class == ClassDependency
}

// checkInventory refuses a manifest whose files are not exactly those of the inventories, with the classes the
// inventories give them: a statement is only ever one of the inventories'.
func (m *Manifest) checkInventory(parts []Part) error {
	if err := checkFileSet(m.Organization.Files, OrganizationInventory(parts)); err != nil {
		return err
	}
	for _, t := range m.Tenants {
		if err := checkFileSet(t.Files, Inventory(parts)); err != nil {
			return fmt.Errorf("tenant %s: %w", t.TenantName, err)
		}
	}
	return nil
}

// checkFileSet refuses files that are not exactly the tables of the inventory that move, with their classes.
func checkFileSet(files []File, inventory []Table) error {
	byTable := map[string]File{}
	for _, f := range files {
		byTable[f.Table] = f
	}
	for _, t := range inventory {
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

// tenant returns the manifest's entry for a tenant.
func (m *Manifest) tenant(id string) (TenantFiles, bool) {
	for _, t := range m.Tenants {
		if t.TenantID == id {
			return t, true
		}
	}
	return TenantFiles{}, false
}

// file returns the entry of a table among files.
func fileOf(files []File, table string) (File, bool) {
	for _, f := range files {
		if f.Table == table {
			return f, true
		}
	}
	return File{}, false
}

// readFile reads a file of the bundle by its path in the manifest.
func readFile(dir string, f File) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.File))) //nolint:gosec // the bundle is the operator's
	if err != nil {
		return nil, fmt.Errorf("cannot read the file of %s: %w", f.Table, err)
	}
	return b, nil
}

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// checkFiles verifies that every file of the manifest is in the bundle and has the digest the manifest gives
// it, that no other file is in the directories of tables, and that no directory is of a tenant the manifest does not name.
func checkFiles(dir string, m *Manifest) error {
	if err := checkDirectory(dir, organizationDir, m.Organization.Files); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(dir, tenantsDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot read the bundle: %w", err)
	}
	for _, e := range entries {
		if _, ok := m.tenant(e.Name()); !ok || !e.IsDir() {
			return fmt.Errorf("%s/%s is not in the manifest", tenantsDir, e.Name())
		}
	}
	for _, t := range m.Tenants {
		if err := checkDirectory(dir, tenantsDir+"/"+t.TenantID, t.Files); err != nil {
			return err
		}
	}
	return nil
}

// checkDirectory verifies the files of one directory of the bundle (sub/tables) against the manifest's list.
func checkDirectory(dir, sub string, files []File) error {
	for _, f := range files {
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
	entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(sub), tablesDir))
	if err != nil {
		return fmt.Errorf("cannot read the bundle: %w", err)
	}
	for _, e := range entries {
		if _, ok := fileOf(files, trimCopy(e.Name())); !ok || e.IsDir() {
			return fmt.Errorf("%s/%s/%s is not in the manifest", sub, tablesDir, e.Name())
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
