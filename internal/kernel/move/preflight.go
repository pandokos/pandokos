package move

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// importPlan is what the preflight learned that the transaction needs: for each dependency table, the rows
// of the bundle's file the cell lacks (the others are equal and are left alone).
type importPlan struct {
	missing   map[string][]byte // table -> COPY text of the rows to insert
	issuerIDs []string          // the platform issuers of the bundle, for their directory rows
}

// Preflight accumulates the refusals of an import. A part's Preflight reads the bundle and the cell through it
// and adds its refusals and the rows its dependencies lack.
type Preflight struct {
	ctx     context.Context
	tx      pgx.Tx
	dir     string
	m       *Manifest
	org     organization.ID
	plan    *importPlan
	cols    map[string][]string
	reasons []string
}

// Refuse adds a refusal: a line of what the import would not do, and why.
func (p *Preflight) Refuse(format string, a ...any) { p.refuse(format, a...) }

func (p *Preflight) refuse(format string, a ...any) {
	p.reasons = append(p.reasons, fmt.Sprintf(format, a...))
}

// BundleRow is a row of a bundle file with its fields by column name; a NULL has no entry.
type BundleRow map[string]string

// Table returns the lines of a file of the organization in the bundle, each with its fields by column name.
func (p *Preflight) Table(name string) (lines [][]byte, out []BundleRow, err error) {
	return p.tableAt(OrganizationTablePath(name), name)
}

// tenantTable is Table for a file of a tenant.
func (p *Preflight) tenantTable(tenantID, name string) (lines [][]byte, out []BundleRow, err error) {
	return p.tableAt(TenantTablePath(tenantID, name), name)
}

func (p *Preflight) tableAt(path, name string) (lines [][]byte, out []BundleRow, err error) {
	cols, ok := p.cols[name]
	if !ok {
		if cols, err = columns(p.ctx, p.tx, name); err != nil {
			return nil, nil, err
		}
		p.cols[name] = cols
	}
	f, err := p.m.fileAt(path)
	if err != nil {
		return nil, nil, err
	}
	return bundleRows(p.dir, f, cols)
}

// TenantRows counts the rows of a table in the files of the bundle's tenants; a tenant with no file of it has none.
func (p *Preflight) TenantRows(table string) (int, error) {
	n := 0
	for _, t := range p.m.Tenants {
		if _, err := p.m.fileAt(TenantTablePath(t.TenantID, table)); err != nil {
			continue
		}
		_, rs, err := p.tenantTable(t.TenantID, table)
		if err != nil {
			return 0, err
		}
		n += len(rs)
	}
	return n, nil
}

// UpgradedTo reports whether the cell has a completed upgrade at a schema version or a later one. A module asks
// here: the record of the completed upgrades is the kernel's table.
func (p *Preflight) UpgradedTo(version int) (bool, error) {
	got, err := p.Clash("SELECT count(*)::text FROM pandokos.upgrade_completed WHERE schema_version >= $1", []any{version})
	if err != nil {
		return false, err
	}
	return len(got) == 1 && got[0][0] != "0", nil
}

// bundleRows reads a file of the bundle and decodes each row with the columns of the cell's table.
func bundleRows(dir string, file File, cols []string) (lines [][]byte, out []BundleRow, err error) {
	text, err := readFile(dir, file)
	if err != nil {
		return nil, nil, err
	}
	if lines, err = rows(text); err != nil {
		return nil, nil, err
	}
	for _, l := range lines {
		f := splitRow(l)
		if len(f) != len(cols) {
			return nil, nil, fmt.Errorf("a row of %s.copy has %d fields, the cell's table has %d columns", file.Table, len(f), len(cols))
		}
		r := BundleRow{}
		for i, c := range cols {
			v, null, err := decodeField(f[i])
			if err != nil {
				return nil, nil, err
			}
			if !null {
				r[c] = string(v)
			}
		}
		out = append(out, r)
	}
	return lines, out, nil
}

// Missing records the rows of a dependency file the cell lacks: the import inserts them.
func (p *Preflight) Missing(table string, lines [][]byte) { p.plan.missing[table] = joinRows(lines) }

// Dependency says how a dependency table of the bundle is checked against the cell: each row is looked up
// with Clash (a constant statement, with the arguments Args gives it), and is missing when the cell has no row,
// equal when it has one for which Equal holds, and a refusal otherwise.
type Dependency struct {
	Table string
	Clash string
	Args  func(r BundleRow) []any
	Equal func(got []string, r BundleRow) bool
	Label func(r BundleRow) string
	// Each, when set, is called for every row of the file after its lookup.
	Each func(p *Preflight, r BundleRow) error
}

// Dependency checks a dependency table of the bundle: the rows the cell lacks are kept for the import.
func (p *Preflight) Dependency(d Dependency) error {
	lines, rs, err := p.Table(d.Table)
	if err != nil {
		return err
	}
	return p.checkRows(d, lines, rs)
}

// checkRows is Dependency for rows already read.
func (p *Preflight) checkRows(d Dependency, lines [][]byte, rs []BundleRow) error {
	var missing [][]byte
	for i, r := range rs {
		got, err := p.Clash(d.Clash, d.Args(r))
		if err != nil {
			return err
		}
		switch {
		case len(got) == 0:
			missing = append(missing, lines[i])
		case len(got) == 1 && d.Equal(got[0], r):
		default:
			p.refuse("%s %s: the cell has a %s with the same identifier or the same name that is not this one", d.Table, d.Label(r), d.Table)
		}
		if d.Each != nil {
			if err := d.Each(p, r); err != nil {
				return err
			}
		}
	}
	p.Missing(d.Table, missing)
	return nil
}

// Clash runs a lookup of the cell (a constant statement) and returns the text of each row's columns.
func (p *Preflight) Clash(sql string, args []any) ([][]string, error) {
	rs, err := p.tx.Query(p.ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot read the cell: %w", err)
	}
	defer rs.Close()
	var out [][]string
	for rs.Next() {
		vals, err := rs.Values()
		if err != nil {
			return nil, err
		}
		row := make([]string, len(vals))
		for i, v := range vals {
			s, _ := v.(string)
			row[i] = s
		}
		out = append(out, row)
	}
	return out, rs.Err()
}

// CheckThere checks, after the dependencies were inserted, that every row of the bundle's file of a table of the
// organization is in the cell by identifier: sql is a constant statement that counts the rows that agree with the
// values of the columns named, in that order.
func CheckThere(ctx context.Context, tx pgx.Tx, dir, table, sql string, cols ...string) error {
	return checkThereAt(ctx, tx, dir, OrganizationTablePath(table), table, sql, cols)
}

func checkThereAt(ctx context.Context, tx pgx.Tx, dir, path, table, sql string, cols []string) error {
	cs, err := columns(ctx, tx, table)
	if err != nil {
		return err
	}
	_, rs, err := bundleRows(dir, File{Table: table, File: path}, cs)
	if err != nil {
		return err
	}
	for _, r := range rs {
		args := make([]any, len(cols))
		for i, c := range cols {
			args[i] = r[c]
		}
		var n int
		if err := tx.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			return fmt.Errorf("cannot read the cell: %w", err)
		}
		if n != 1 {
			return fmt.Errorf("a %s of the bundle is not in the cell after the import", table)
		}
	}
	return nil
}
