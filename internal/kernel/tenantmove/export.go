package tenantmove

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// hashWriter writes to a file and to a SHA-256 at once, and counts the bytes.
type hashWriter struct {
	w io.Writer
	h hash.Hash
	n int64
}

func newHashWriter(w io.Writer) *hashWriter { return &hashWriter{w: w, h: sha256.New()} }

func (h *hashWriter) Write(p []byte) (int, error) {
	n, err := h.w.Write(p)
	_, _ = h.h.Write(p[:n])
	h.n += int64(n)
	return n, err
}

func (h *hashWriter) sum() string { return hex.EncodeToString(h.h.Sum(nil)) }

// Export copies a suspended tenant's rows into a bundle (section 5.6): one REPEATABLE READ READ ONLY
// transaction, one file per table, the head of the audit chain and the ledger of the migrations from the
// same snapshot; after it, one row in the platform's audit log.
func Export(ctx context.Context, o ExportOptions) (*ExportReport, error) {
	if o.Tenant.IsZero() {
		return nil, errors.New("tenantmove: no tenant to export")
	}
	if _, err := os.Lstat(o.OutDir); err == nil {
		return nil, &Refusal{Reasons: []string{"the output directory exists: export writes a new directory"}}
	}
	partial := o.OutDir + ".partial"
	if _, err := os.Lstat(partial); err == nil {
		return nil, &Refusal{Reasons: []string{"the directory " + filepath.Base(partial) + " exists from an export that did not end: remove it"}}
	}
	conn, closeConn, err := connect(ctx, o.Target)
	if err != nil {
		return nil, err
	}
	defer closeConn()
	reasons, err := checkRights(ctx, conn)
	if err != nil {
		return nil, err
	}
	if len(reasons) > 0 {
		return nil, &Refusal{Reasons: reasons}
	}

	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("cannot begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := settle(ctx, tx, o.Tenant); err != nil { // the first statement of the snapshot
		return nil, err
	}
	name, reasons, err := exportPreflight(ctx, tx, o.Tenant)
	if err != nil {
		return nil, err
	}
	if len(reasons) > 0 {
		return nil, &Refusal{Reasons: reasons}
	}
	if err := checkColumns(ctx, tx, o.Parts); err != nil {
		return nil, err
	}

	if err := os.Mkdir(partial, 0o700); err != nil {
		return nil, fmt.Errorf("cannot create the bundle directory: %w", err)
	}
	done := false
	defer func() {
		if !done {
			_ = os.RemoveAll(partial)
		}
	}()
	if err := os.Mkdir(filepath.Join(partial, tablesDir), 0o700); err != nil {
		return nil, fmt.Errorf("cannot create the bundle directory: %w", err)
	}

	m := &Manifest{Format: ManifestFormat, Version: ManifestVersion, TenantID: o.Tenant.String(), TenantName: name,
		CreatedAt: time.Now().UTC().Truncate(time.Second), Source: Source{CellName: o.CellName, PandokosVersion: o.Version}}
	rep := &ExportReport{}
	for _, t := range Inventory(o.Parts) {
		if !movesTable(t) {
			continue
		}
		f, err := os.OpenFile(filepath.Join(partial, filepath.FromSlash(tableFilePath(t.Name))), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the bundle is the operator's
		if err != nil {
			return nil, fmt.Errorf("cannot create the file of %s: %w", t.Name, err)
		}
		hw := newHashWriter(f)
		n, err := copyOut(ctx, tx, hw, t.Export)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		m.Files = append(m.Files, File{Table: t.Name, Class: t.Class, File: tableFilePath(t.Name), Rows: n, SHA256: hw.sum()})
		rep.Tables = append(rep.Tables, TableCount{Table: t.Name, Rows: n})
		if o.AfterTable != nil {
			o.AfterTable(t.Name)
		}
	}
	if err := exportOrganizationKEKs(ctx, tx, partial, m, rep); err != nil {
		return nil, err
	}
	if err := fillManifest(ctx, tx, m, o.Parts); err != nil {
		return nil, err
	}
	rep.AuditHead = m.AuditHead
	for _, p := range o.Parts {
		if p.ExportWarnings == nil {
			continue
		}
		w, err := p.ExportWarnings(ctx, tx)
		if err != nil {
			return nil, err
		}
		rep.Warnings = append(rep.Warnings, w...)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("cannot end the snapshot: %w", err)
	}

	sum, err := WriteManifest(partial, m)
	if err != nil {
		return nil, err
	}
	if err := os.Rename(partial, o.OutDir); err != nil {
		return nil, fmt.Errorf("cannot name the bundle directory: %w", err)
	}
	done = true
	rep.ManifestSHA256 = sum

	// The row of the platform's log, with the triggers on, after the snapshot: the bundle is the tenant's last
	// state and nothing is written in the tenant's own log.
	counts := map[string]int64{}
	for _, f := range m.Files {
		counts[f.Table] = f.Rows
	}
	detail := map[string]any{"manifest_sha256": sum, "rows": counts, "audit_seq": m.AuditHead.Seq, "cell": o.CellName}
	if err := platformAudit(ctx, conn, "tenant.export_for_move", o.Tenant, detail); err != nil {
		return nil, fmt.Errorf("the bundle %s was written, but its row in the platform's audit log was not: %w", o.OutDir, err)
	}
	return rep, nil
}

// exportOrganizationKEKs adds the rows of the keys of the tenant's organization to the bundle, when it has a link
// and its organization holds keys: verbatim, one file, and the manifest in version 2. The data keys of the tenant
// may be wrapped by them, and the re-wrap needs them to open those. Nothing is written for a tenant that has none.
func exportOrganizationKEKs(ctx context.Context, tx pgx.Tx, dir string, m *Manifest, rep *ExportReport) error {
	var b bytes.Buffer
	n, err := copyOut(ctx, tx, &b, sqlOrganizationKEKs)
	if err != nil {
		return fmt.Errorf("%s: %w", organizationKEKTable, err)
	}
	if n == 0 {
		return nil
	}
	if err := writeFileAtomic(filepath.Join(dir, filepath.FromSlash(tableFilePath(organizationKEKTable))), b.Bytes()); err != nil {
		return err
	}
	m.Version = ManifestVersionOrganizations
	m.Files = append(m.Files, File{Table: organizationKEKTable, Class: ClassDependency, File: tableFilePath(organizationKEKTable), Rows: n, SHA256: sumHex(b.Bytes())})
	rep.Tables = append(rep.Tables, TableCount{Table: organizationKEKTable, Rows: n})
	return nil
}

// exportPreflight returns the tenant's name and the reasons an export is refused: the tenant must exist, be
// suspended, have no deletion row and not be closed.
func exportPreflight(ctx context.Context, tx pgx.Tx, id tenant.ID) (name string, reasons []string, err error) {
	var closed, deleting int
	if err := tx.QueryRow(ctx, sqlTenantClosed, id.String()).Scan(&closed); err != nil {
		return "", nil, fmt.Errorf("cannot read the tenant: %w", err)
	}
	if err := tx.QueryRow(ctx, sqlTenantDeletion, id.String()).Scan(&deleting); err != nil {
		return "", nil, fmt.Errorf("cannot read the tenant: %w", err)
	}
	var state string
	switch err := tx.QueryRow(ctx, sqlTenantRow, id.String()).Scan(&name, &state); {
	case errors.Is(err, pgx.ErrNoRows):
		reasons = append(reasons, "the tenant does not exist in this cell")
	case err != nil:
		return "", nil, fmt.Errorf("cannot read the tenant: %w", err)
	case state != "suspended":
		reasons = append(reasons, "the tenant must be suspended before it is moved (its state is "+state+")")
	}
	if closed > 0 {
		reasons = append(reasons, "the tenant is closed: a closed tenant cannot be moved")
	}
	if deleting > 0 {
		reasons = append(reasons, "the tenant is being deleted: a tenant under deletion cannot be moved")
	}
	return name, reasons, nil
}

// fillManifest adds what the snapshot says besides the files: the ledger, the head of the chain, the key
// versions and what the parts add (the months of the usage).
func fillManifest(ctx context.Context, tx pgx.Tx, m *Manifest, parts []Part) error {
	rs, err := tx.Query(ctx, sqlLedger)
	if err != nil {
		return fmt.Errorf("cannot read the migration ledger: %w", err)
	}
	for rs.Next() {
		var r LedgerRow
		if err := rs.Scan(&r.Version, &r.Name, &r.Checksum); err != nil {
			rs.Close()
			return err
		}
		m.Source.Schema = append(m.Source.Schema, r)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return err
	}
	var hash []byte
	err = tx.QueryRow(ctx, sqlAuditHead).Scan(&m.AuditHead.Seq, &hash, &m.AuditHead.AnchorSeq)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		m.AuditHead = AuditHead{}
	case err != nil:
		return fmt.Errorf("cannot read the head of the audit chain: %w", err)
	default:
		m.AuditHead.Hash = hex.EncodeToString(hash)
	}
	// The months of the usage: the current one, unless a part that holds usage says otherwise.
	now := time.Now().UTC().Format("2006-01")
	m.Usage = UsageRange{FirstMonth: now, LastMonth: now}
	for _, p := range parts {
		if p.Manifest == nil {
			continue
		}
		if err := p.Manifest(ctx, tx, m); err != nil {
			return err
		}
	}

	// The key versions that wrap the tenant's data keys, from the file just written.
	versions, err := keyVersionsOf(ctx, tx)
	if err != nil {
		return err
	}
	m.DataKeys = versions
	return nil
}

// keyVersionsOf reads the key-encryption key versions of the data keys in the bundle's file and the provider
// that wrote them.
func keyVersionsOf(ctx context.Context, tx pgx.Tx) (DataKeys, error) {
	out := DataKeys{KEKVersions: []string{}}
	// Read in the same snapshot as the file, which is what the file holds.
	rs, err := tx.Query(ctx, sqlKEKVersions)
	if err != nil {
		return out, fmt.Errorf("cannot read the key versions: %w", err)
	}
	for rs.Next() {
		var v string
		if err := rs.Scan(&v); err != nil {
			rs.Close()
			return out, err
		}
		out.KEKVersions = append(out.KEKVersions, v)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return out, err
	}
	providers := map[string]bool{}
	for _, v := range out.KEKVersions {
		var p string
		if err := tx.QueryRow(ctx, sqlKEKProvider, v).Scan(&p); err != nil {
			return out, fmt.Errorf("cannot read the key provider: %w", err)
		}
		providers[p] = true
	}
	switch len(providers) {
	case 0:
	case 1:
		for p := range providers {
			out.Provider = p
		}
	default:
		out.Provider = "mixed"
	}
	return out, nil
}

// platformAudit writes one row of the platform's audit log, in its own transaction with the triggers on:
// the seal gives it its place in the chain. The detail is JSON and holds no secret.
func platformAudit(ctx context.Context, conn *pgx.Conn, action string, id tenant.ID, detail map[string]any) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return errors.New("the audit detail cannot be encoded")
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, sqlPlatformAudit, action, id.String(), string(b)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
