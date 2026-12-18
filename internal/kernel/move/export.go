package move

import (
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
	"github.com/pandokos/pandokos/internal/kernel/vault"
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

// Export copies a suspended organization and its tenants into a bundle (section 5.2): one REPEATABLE READ READ ONLY
// transaction, one file per table, the organization's files with the organization set for the transaction and each
// tenant's with the tenant set, the heads of the audit chains and the ledger of the migrations from the same
// snapshot; after it, one row in the platform's audit log.
func Export(ctx context.Context, o ExportOptions) (*ExportReport, error) {
	if o.Organization.IsZero() {
		return nil, errors.New("move: no organization to export")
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
	if err := settle(ctx, tx, o.Organization); err != nil { // the first statement of the snapshot
		return nil, err
	}
	name, tenants, reasons, err := exportPreflight(ctx, tx)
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

	m := &Manifest{Format: ManifestFormat, Version: ManifestVersion, OrganizationID: o.Organization.String(), OrganizationName: name,
		CreatedAt: time.Now().UTC().Truncate(time.Second), Source: Source{CellName: o.CellName, PandokosVersion: o.Version},
		Tenants: []TenantFiles{}}
	rep := &ExportReport{}
	w := &bundleWriter{ctx: ctx, tx: tx, dir: partial, rep: rep, after: o.AfterTable}

	if m.Organization.Files, err = w.copyTables(OrganizationInventory(o.Parts), OrganizationTablePath); err != nil {
		return nil, err
	}
	if err := organizationHeads(ctx, tx, &m.Organization); err != nil {
		return nil, err
	}
	for _, t := range tenants {
		id, err := tenant.ParseID(t.id)
		if err != nil {
			return nil, errors.New("move: the cell holds a tenant that has no valid identifier")
		}
		if err := setTenant(ctx, tx, id); err != nil {
			return nil, err
		}
		tf := TenantFiles{TenantID: t.id, TenantName: t.name, State: t.state}
		if tf.Files, err = w.copyTables(Inventory(o.Parts), func(table string) string { return TenantTablePath(t.id, table) }); err != nil {
			return nil, err
		}
		if err := tenantHead(ctx, tx, &tf, o.Parts); err != nil {
			return nil, err
		}
		m.Tenants = append(m.Tenants, tf)
	}
	if err := fillManifest(ctx, tx, m); err != nil {
		return nil, err
	}
	rep.AuditHead = m.Organization.AuditHead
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

	// The row of the platform's log, with the triggers on, after the snapshot: the bundle is the organization's last
	// state and nothing is written in its own log.
	detail := map[string]any{"manifest_sha256": sum, "tenants": len(m.Tenants), "cell": o.CellName}
	if err := platformAudit(ctx, conn, "organization.export_for_move", o.Organization.String(), detail); err != nil {
		return nil, fmt.Errorf("the bundle %s was written, but its row in the platform's audit log was not: %w", o.OutDir, err)
	}
	return rep, nil
}

// bundleWriter copies the tables of an inventory, in the snapshot, into the directories of a bundle.
type bundleWriter struct {
	ctx   context.Context
	tx    pgx.Tx
	dir   string
	rep   *ExportReport
	after func(table string)
}

// copyTables writes one file for each table of the inventory that moves, at the path pathOf gives it, and
// returns what the manifest lists.
func (w *bundleWriter) copyTables(inventory []Table, pathOf func(table string) string) ([]File, error) {
	files := []File{}
	for _, t := range inventory {
		if !movesTable(t) {
			continue
		}
		rel := pathOf(t.Name)
		path := filepath.Join(w.dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("cannot create the bundle directory: %w", err)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the bundle is the operator's
		if err != nil {
			return nil, fmt.Errorf("cannot create the file of %s: %w", t.Name, err)
		}
		hw := newHashWriter(f)
		n, err := copyOut(w.ctx, w.tx, hw, t.Export)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		files = append(files, File{Table: t.Name, Class: t.Class, File: rel, Rows: n, SHA256: hw.sum()})
		w.rep.Tables = append(w.rep.Tables, TableCount{Table: t.Name, Rows: n})
		if w.after != nil {
			w.after(t.Name)
		}
	}
	return files, nil
}

// tenantOf is a tenant of the organization as the cell lists it.
type tenantOf struct{ id, name, state string }

// exportPreflight returns the organization's name, its tenants and the reasons an export is refused, all of them: the
// upgrade is complete, the organization exists and is suspended, no tenant is active, provisioning or being deleted,
// no key version retires, no data key of its tenants is in a form of v0.4, and no lease is held on its webhook.
func exportPreflight(ctx context.Context, tx pgx.Tx) (name string, tenants []tenantOf, reasons []string, err error) {
	var complete int
	if err := tx.QueryRow(ctx, sqlUpgradeComplete).Scan(&complete); err != nil {
		return "", nil, nil, fmt.Errorf("cannot read the cell: %w", err)
	}
	if complete == 0 {
		reasons = append(reasons, "the upgrade is not complete in this cell: an organization is moved after it")
	}
	var id, state string
	if err := tx.QueryRow(ctx, sqlCurrentOrganization).Scan(&id); err != nil {
		return "", nil, nil, fmt.Errorf("cannot read the cell: %w", err)
	}
	switch err := tx.QueryRow(ctx, sqlOrganizationRow, id).Scan(&name, &state); {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil, append(reasons, "the organization does not exist in this cell"), nil
	case err != nil:
		return "", nil, nil, fmt.Errorf("cannot read the organization: %w", err)
	case state != "suspended":
		reasons = append(reasons, "the organization must be suspended before it is moved (its state is "+state+")")
	}
	rs, err := tx.Query(ctx, sqlOrganizationTenants)
	if err != nil {
		return "", nil, nil, fmt.Errorf("cannot read the tenants of the organization: %w", err)
	}
	for rs.Next() {
		var t tenantOf
		var deleting bool
		if err := rs.Scan(&t.id, &t.name, &t.state, &deleting); err != nil {
			rs.Close()
			return "", nil, nil, err
		}
		tenants = append(tenants, t)
		switch {
		case t.state == "deleting" || deleting && t.state != "deleted":
			reasons = append(reasons, "tenant "+t.name+" is deleting: an organization with a tenant under deletion cannot be moved")
		case t.state != "suspended" && t.state != "deleted":
			reasons = append(reasons, "tenant "+t.name+" must be suspended before its organization is moved (its state is "+t.state+")")
		}
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return "", nil, nil, err
	}
	for _, c := range []struct{ sql, reason string }{
		{sqlRetiringKeys, "a key version of the organization is retiring: wait until it is retired"},
		{sqlOldFormDataKeys, "a data key of a tenant is in a form of v0.4: complete the upgrade of the organization before it is moved"},
		{sqlWebhookLeaseTaken, "the organization's event webhook is leased by a worker: stop the workers of the cell or wait"},
	} {
		var n int
		if err := tx.QueryRow(ctx, c.sql).Scan(&n); err != nil {
			return "", nil, nil, fmt.Errorf("cannot read the cell: %w", err)
		}
		if n > 0 {
			reasons = append(reasons, c.reason)
		}
	}
	return name, tenants, reasons, nil
}

// organizationHeads reads the head of the organization's audit chain and of its event log.
func organizationHeads(ctx context.Context, tx pgx.Tx, o *OrganizationFiles) error {
	var hash []byte
	switch err := tx.QueryRow(ctx, sqlOrganizationAuditHead).Scan(&o.AuditHead.Seq, &hash, &o.AuditHead.AnchorSeq); {
	case errors.Is(err, pgx.ErrNoRows):
		o.AuditHead = AuditHead{}
	case err != nil:
		return fmt.Errorf("cannot read the head of the organization's audit chain: %w", err)
	default:
		o.AuditHead.Hash = hex.EncodeToString(hash)
	}
	if err := tx.QueryRow(ctx, sqlOrganizationEventHead).Scan(&o.EventHead); err != nil {
		return fmt.Errorf("cannot read the head of the organization's event log: %w", err)
	}
	return nil
}

// tenantHead reads the head of a tenant's audit chain and the months of its usage, the current one unless a part that
// holds usage says otherwise. The transaction has the tenant set.
func tenantHead(ctx context.Context, tx pgx.Tx, t *TenantFiles, parts []Part) error {
	var hash []byte
	switch err := tx.QueryRow(ctx, sqlAuditHead).Scan(&t.AuditHead.Seq, &hash, &t.AuditHead.AnchorSeq); {
	case errors.Is(err, pgx.ErrNoRows):
		t.AuditHead = AuditHead{}
	case err != nil:
		return fmt.Errorf("cannot read the head of the audit chain: %w", err)
	default:
		t.AuditHead.Hash = hex.EncodeToString(hash)
	}
	now := time.Now().UTC().Format("2006-01")
	t.Usage = UsageRange{FirstMonth: now, LastMonth: now}
	for _, p := range parts {
		if p.Manifest == nil {
			continue
		}
		if err := p.Manifest(ctx, tx, t); err != nil {
			return err
		}
	}
	return nil
}

// fillManifest adds what the snapshot says besides the files: the ledger and the keys.
func fillManifest(ctx context.Context, tx pgx.Tx, m *Manifest) error {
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
	// Read in the same snapshot as the files, which is what they hold.
	m.Keys, err = keysOf(ctx, tx)
	return err
}

// keysOf reads the versions of the installation key that wrap the organization's keys and its tenants' data keys, the
// live versions of the organization's keys, the provider of the installation key and how the keys are wrapped.
func keysOf(ctx context.Context, tx pgx.Tx) (Keys, error) {
	out := Keys{KEKVersions: []string{}, KeyVersions: []int32{}, OrganizationKeys: keysInstallation}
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
	if rs, err = tx.Query(ctx, sqlKeyVersions); err != nil {
		return out, fmt.Errorf("cannot read the key versions: %w", err)
	}
	for rs.Next() {
		var v int32
		if err := rs.Scan(&v); err != nil {
			rs.Close()
			return out, err
		}
		out.KeyVersions = append(out.KeyVersions, v)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return out, err
	}
	var transit int
	if err := tx.QueryRow(ctx, sqlTransitKeys, int(vault.FormatOrganizationTransit)).Scan(&transit); err != nil {
		return out, fmt.Errorf("cannot read the form of the keys: %w", err)
	}
	if transit > 0 {
		out.OrganizationKeys = keysTransit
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
func platformAudit(ctx context.Context, conn *pgx.Conn, action, resourceID string, detail map[string]any) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return errors.New("the audit detail cannot be encoded")
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, sqlPlatformAudit, action, resourceID, string(b)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
