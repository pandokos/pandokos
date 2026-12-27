package move

import (
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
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
	Parts        []Part // what the modules bring to the move
	Organization organization.ID
	OutDir       string // the bundle directory; written as OutDir.partial and renamed
	Version      string // the product version written in the manifest
	// AfterTable is a test hook, never set by the command: it is called after each table has been copied,
	// inside the snapshot, so that a test can commit a write the snapshot must not see.
	AfterTable func(table string)
}

// ExportReport is what Export did.
type ExportReport struct {
	ManifestSHA256 string       `json:"manifest_sha256"`
	Tables         []TableCount `json:"tables"`
	AuditHead      AuditHead    `json:"audit_head"` // the organization's
}

// RewrapOptions are the options of Rewrap: the two configurations, of which only the vault.kek keys are
// read. It needs no database.
type RewrapOptions struct {
	Parts     []Part
	From      *config.Config
	To        *config.Config
	FromCell  string
	ToCell    string
	BundleDir string
	// ManifestSHA256 is the digest that export printed, as the operator carried it; the manifest must have it. For a
	// bundle that is re-wrapped again it is the one the last rewrap printed.
	ManifestSHA256 string
}

// RewrapReport is what Rewrap did.
type RewrapReport struct {
	Changed        bool   `json:"changed"` // false when the bundle was already re-wrapped for the destination
	ManifestSHA256 string `json:"manifest_sha256"`
	DataKeys       int    `json:"data_keys"`
	SecretsChecked int    `json:"secrets_checked"`
}

// Hooks are test hooks of Import: a nil member does nothing. They are never set by the command.
type Hooks struct {
	// AfterTable is called inside the import's transaction after the table has been copied; an error it
	// returns fails the import at that point, so that a test proves that nothing is left behind.
	AfterTable func(table string) error
	// BeforeVerify is called after the last table and before the comparison with the manifest.
	BeforeVerify func() error
}

// ImportOptions are the options of Import.
type ImportOptions struct {
	Target
	Parts     []Part
	BundleDir string
	// ManifestSHA256 is the digest that rewrap printed, as the operator carried it; the manifest must have it.
	ManifestSHA256 string
	Version        string
	Hooks          *Hooks
	// Provider is the destination's key provider. When it is set, the preflight unwraps every data key of
	// the bundle with it; the command sets it from the configuration.
	Provider vault.KeyProvider
	// Config is the destination's configuration. The receipt says what this cell calls the organization's key in
	// the key service; nothing is asked of the service. Without it the receipt does not say.
	Config *config.Config
}

// ImportReport is what Import did.
type ImportReport struct {
	ManifestSHA256 string         `json:"manifest_sha256"`
	ReceiptSHA256  string         `json:"receipt_sha256"` // of receipt.json as the import wrote it: release asks for it
	Tables         []TableCount   `json:"tables"`
	Dropped        map[string]int `json:"dropped,omitempty"`
	AuditHead      AuditHead      `json:"audit_head"`
}

// VerifyOptions are the options of Verify.
type VerifyOptions struct {
	Target
	Parts     []Part
	BundleDir string
	Version   string // the version of this binary, for a receipt that verify writes again
	// Config is the cell's configuration, for a receipt that verify writes again, as in ImportOptions.
	Config *config.Config
}

// VerifyReport is what Verify found: Differences is empty when the cell's copy is the bundle.
type VerifyReport struct {
	Tables      []TableCount `json:"tables"`
	Differences []string     `json:"differences,omitempty"`
	// ReceiptWritten is true when the bundle had no receipt, the cell holds the organization.move_in row of this
	// manifest and the comparison passed: verify wrote receipt.json again.
	ReceiptWritten bool `json:"receipt_written,omitempty"`
	// ReceiptSHA256 is the digest of the receipt that verify wrote, empty when it wrote none.
	ReceiptSHA256 string `json:"receipt_sha256,omitempty"`
}

// ReleaseOptions are the options of Release.
type ReleaseOptions struct {
	Target
	Parts     []Part
	BundleDir string
	// ReceiptSHA256 is the digest that import printed (or verify, when it wrote the receipt again), as the operator
	// carried it; the receipt must have it.
	ReceiptSHA256         string
	Confirm               string // the organization's name
	DiscardPlatformEvents bool
	// DestroyTransitKey destroys the organization's key in the source's key service; Config says which service.
	DestroyTransitKey bool
	Config            *config.Config
}

// ReleaseReport is what Release did.
type ReleaseReport struct {
	Removed        []TableCount `json:"removed"`
	TailRows       int64        `json:"tail_rows"` // audit rows after the manifest's head, saved in DIR/tail
	TailSaved      string       `json:"tail_saved,omitempty"`
	PlatformEvents int64        `json:"platform_events,omitempty"`
	// TransitKey names the organization's key in the key service when it has one, and whether release destroyed it.
	TransitKey *TransitKeyReport `json:"transit_key,omitempty"`
}

// TransitKeyReport is what release says of the organization's key in the key service.
type TransitKeyReport struct {
	Name      string `json:"name"`
	Destroyed bool   `json:"destroyed"`
}
