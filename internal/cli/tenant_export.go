package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// exportSchema is pandokos tenant-export schema: the embedded JSON Schema, from no server.
func (a *app) exportSchema(args []string) error {
	fs := a.flags("tenant-export schema")
	if _, err := parse(fs, args, 0); err != nil {
		return err
	}
	_, err := a.stdout.Write(tenantexport.Schema)
	return err
}

// tenantExport is pandokos tenant-export (section 5.11).
func (a *app) tenantExport(args []string) error {
	fs := a.flags("tenant-export")
	tenant := fs.String("tenant", "", "ID of the tenant (required)")
	out := fs.String("out", "", "the new directory to write the export to (required)")
	usageFrom := fs.String("usage-from", "", "start of the usage ledger, RFC 3339 (default: 60 months ago)")
	var with multi
	fs.Var(&with, "with", "also write what an option names, with its own permissions (repeatable)")
	if _, err := parse(fs, args, 0); err != nil {
		return err
	}
	// The options are those of the kinds of the binary; an unknown one is refused before any request.
	var options, asked []string
	for _, k := range a.kinds {
		if k.Option == "" {
			continue
		}
		if !slices.Contains(options, k.Option) {
			options = append(options, k.Option)
		}
		if slices.Contains(with, k.Option) {
			asked = append(asked, k.File)
		}
	}
	for _, w := range with {
		if !slices.Contains(options, w) {
			return usagef("tenant-export --with takes one of: %s", strings.Join(options, ", "))
		}
	}
	if !reUUID.MatchString(*tenant) {
		return usagef("tenant-export needs --tenant with the tenant ID")
	}
	if *out == "" {
		return usagef("tenant-export needs --out, a directory that does not exist")
	}
	from, err := parseTime("--usage-from", *usageFrom)
	if err != nil {
		return err
	}
	if err := a.connect(); err != nil {
		return err
	}
	if len(asked) > 0 {
		fmt.Fprintf(a.stderr, "warning: the files %s hold the personal data of the vault in clear: keep the export as a backup is kept\n",
			strings.Join(asked, ", "))
	}
	opts := tenantexport.Options{PandokosVersion: buildinfo.Version, Kinds: a.kinds, With: with}
	if from != nil {
		opts.UsageFrom = *from
	}
	m, err := tenantexport.Write(a.ctx, a.client, *tenant, *out, opts)
	if err != nil {
		return incomplete(err, filepath.Clean(*out)+".partial holds a part of it and has no manifest")
	}
	if a.output == "json" {
		return a.printJSON(m)
	}
	var records int64
	for _, f := range m.Files {
		records += f.Records
	}
	fmt.Fprintf(a.stdout, "export of %s written to %s: %d files, %d records, audit head seq %d\n", m.TenantID, *out, len(m.Files), records, m.AuditHead.Seq)
	return nil
}
