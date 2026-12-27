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

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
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
	// TransitKey says what that cell calls the organization's key in the key service. It is absent in a receipt
	// of a binary that did not write it.
	TransitKey *ReceiptTransitKey `json:"transit_key,omitempty"`
}

// ReceiptTransitKey is what a cell's configuration says of the organization's transit key: whether
// vault.kek.transit.organization_keys is enabled, and the name the cell gives the key, whether or not a key of
// that name exists.
type ReceiptTransitKey struct {
	OrganizationKeys bool   `json:"organization_keys"`
	Name             string `json:"name"`
}

var (
	reHexDigest  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reOrgPath    = regexp.MustCompile(`^organization/tables/[a-z_]+\.copy$`)
	reTenantPath = regexp.MustCompile(`^tenants/[0-9a-f-]{36}/tables/[a-z_]+\.copy$`)
	reTableName  = regexp.MustCompile(`^[a-z_]+$`)
	reMonth      = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
	// The names the columns organization.name and tenant.name take.
	reName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	// The names the column organization_transit_key.name takes.
	reTransitKeyName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,89}$`)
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
	if id, err := organization.ParseID(m.OrganizationID); err != nil || id.String() != m.OrganizationID || !reName.MatchString(m.OrganizationName) {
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
		if id, err := tenant.ParseID(t.TenantID); err != nil || id.String() != t.TenantID || !reName.MatchString(t.TenantName) || t.State == "" {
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
	b, err := readManifestFile(dir)
	if err != nil {
		return nil, "", err
	}
	return decodeManifest(b)
}

// readGivenManifest is ReadManifest for a manifest that must have the digest the operator was given by the command
// before: the bytes are compared before anything of them is read. The manifest names the digest of every file, so
// the digest given binds the whole bundle to what that command wrote.
func readGivenManifest(dir, given string) (m *Manifest, sha256Hex string, err error) {
	b, err := readManifestFile(dir)
	if err != nil {
		return nil, "", err
	}
	if err := checkGiven(b, given); err != nil {
		return nil, "", err
	}
	return decodeManifest(b)
}

// CheckManifestDigest refuses the bundle at dir when its manifest does not have the digest the operator was given. The
// commands ask it before they read a configuration, a key or a password; Rewrap and Import ask again, of the bytes
// they use.
func CheckManifestDigest(dir, given string) error {
	b, err := readManifestFile(dir)
	if err != nil {
		return err
	}
	return checkGiven(b, given)
}

// ValidDigest says whether s is written as the commands print a digest.
func ValidDigest(s string) bool { return reHexDigest.MatchString(s) }

func checkGiven(manifest []byte, given string) error {
	if !ValidDigest(given) {
		return errors.New("the digest of the manifest, as the command before printed it, is required")
	}
	if sumHex(manifest) != given {
		return &Refusal{Reasons: []string{"the manifest does not have the digest given: the bundle is not the one that the command before wrote (the digest is the one export printed for rewrap, and the one rewrap printed for import or for another rewrap); if it is, the bundle was changed: export again"}}
	}
	return nil
}

func readManifestFile(dir string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, manifestFile)) //nolint:gosec // the bundle is the operator's
	if err != nil {
		return nil, fmt.Errorf("cannot read the manifest: %w", err)
	}
	return b, nil
}

func decodeManifest(b []byte) (m *Manifest, sha256Hex string, err error) {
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
	return m, sumHex(b), nil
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

// writeReceipt writes DIR/receipt.json and returns its SHA-256 digest.
func writeReceipt(dir string, r *Receipt) (sha256Hex string, err error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", errors.New("the receipt cannot be encoded")
	}
	b = append(b, '\n')
	return sumHex(b), writeFileAtomic(filepath.Join(dir, receiptFile), b)
}

// CheckReceiptDigest refuses the bundle at dir when it has no receipt, or one that does not have the digest the operator
// was given. The command asks it before it reads a configuration, a key or a password; Release asks again, of the bytes it
// uses.
func CheckReceiptDigest(dir, given string) error {
	_, err := givenReceipt(dir, given)
	return err
}

// givenReceipt reads DIR/receipt.json, which must have the digest given.
func givenReceipt(dir, given string) (*Receipt, error) {
	if !ValidDigest(given) {
		return nil, errors.New("the digest of the receipt, as import printed it, is required")
	}
	b, err := readReceiptFile(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, &Refusal{Reasons: []string{"the bundle has no receipt: the organization was not imported from it (run organization-move import first)"}}
	case err != nil:
		return nil, err
	case sumHex(b) != given:
		return nil, &Refusal{Reasons: []string{"the receipt does not have the digest given: it is not the one that the import wrote (the digest is the one that import printed, or verify when it wrote the receipt again); if it is, the bundle was changed: do not release before the destination is checked"}}
	}
	r, err := decodeReceipt(b)
	if err != nil {
		return nil, &Refusal{Reasons: []string{"the receipt of the bundle is not valid"}}
	}
	return r, nil
}

// ReadReceipt reads DIR/receipt.json.
func ReadReceipt(dir string) (*Receipt, error) {
	b, err := readReceiptFile(dir)
	if err != nil {
		return nil, err
	}
	return decodeReceipt(b)
}

func readReceiptFile(dir string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, receiptFile)) //nolint:gosec // the bundle is the operator's
	if err != nil {
		return nil, fmt.Errorf("cannot read the receipt: %w", err)
	}
	return b, nil
}

func decodeReceipt(b []byte) (*Receipt, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	r := new(Receipt)
	if err := dec.Decode(r); err != nil || !reHexDigest.MatchString(r.ManifestSHA256) {
		return nil, errors.New("the receipt is not valid")
	}
	if k := r.Destination.TransitKey; k != nil && !reTransitKeyName.MatchString(k.Name) {
		return nil, errors.New("the receipt is not valid")
	}
	return r, nil
}

// receiptTransitKey is what a cell's configuration says of the organization's transit key. The name is computed,
// not asked of the key service. Without a configuration, or with a prefix that gives no name a key can have (only
// possible while the setting is off), the receipt says nothing.
func receiptTransitKey(cfg *config.Config, org organization.ID) *ReceiptTransitKey {
	if cfg == nil {
		return nil
	}
	s := cfg.Vault.KEK.Transit.OrganizationKeys
	name := vault.OrganizationKeyName(s.Prefix, org)
	if !reTransitKeyName.MatchString(name) {
		return nil
	}
	return &ReceiptTransitKey{OrganizationKeys: s.Enabled, Name: name}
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

// fileAt returns the entry of the file at a path, the organization's or a tenant's.
func (m *Manifest) fileAt(path string) (File, error) {
	lists := [][]File{m.Organization.Files}
	for _, t := range m.Tenants {
		lists = append(lists, t.Files)
	}
	for _, files := range lists {
		for _, f := range files {
			if f.File == path {
				return f, nil
			}
		}
	}
	return File{}, fmt.Errorf("%s is not in the manifest", path)
}

// readRows is ReadRows for a file of the manifest, whose digest the bytes read must have.
func (m *Manifest) readRows(dir, path string) ([]Row, error) {
	f, err := m.fileAt(path)
	if err != nil {
		return nil, err
	}
	return readRowsOf(dir, f)
}

// readFile reads a file of the bundle by its path in the manifest. The bytes returned have the digest of f, when it has
// one: checkFiles read the file before, and it can have been replaced since.
func readFile(dir string, f File) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.File))) //nolint:gosec // the bundle is the operator's
	if err != nil {
		return nil, fmt.Errorf("cannot read the file of %s: %w", f.Table, err)
	}
	if f.SHA256 != "" && sumHex(b) != f.SHA256 {
		return nil, digestError(f)
	}
	return b, nil
}

func digestError(f File) error {
	return fmt.Errorf("%s does not have the digest the manifest gives it", f.File)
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
			return digestError(f)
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
