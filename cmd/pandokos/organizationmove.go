package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/cli"
	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// The exit codes of organization-move (sprint 13.4, section 5.4; those of tenant-move before it).
const (
	moveDone    = 0
	moveFailed  = 1 // an error: nothing was changed, or the command says what was
	moveUsage   = 2
	moveRefused = 3 // a preflight stopped the command; every reason is on a line of its own
)

const organizationMoveUsage = `usage:
  pandokos organization-move export  --config FILE --user USER --password-file FILE --organization ID --out DIR [-o json]
  pandokos organization-move rewrap  --config FILE --from-config FILE --bundle DIR --manifest-sha256 DIGEST [-o json]
  pandokos organization-move import  --config FILE --user USER --password-file FILE --bundle DIR --manifest-sha256 DIGEST [-o json]
  pandokos organization-move verify  --config FILE --user USER --password-file FILE --bundle DIR [-o json]
  pandokos organization-move release --config FILE --user USER --password-file FILE --bundle DIR --receipt-sha256 DIGEST --confirm NAME
                                 [--discard-platform-events] [--destroy-transit-key] [-o json]

DIGEST is what the command before printed: the manifest's from export for rewrap and from rewrap for import, the
receipt's from import for release.
`

// moveFlags are the flags of the five subcommands; each subcommand declares the ones it takes.
type moveFlags struct {
	fs           *flag.FlagSet
	config       string
	fromConfig   string
	user         string
	passwordFile string
	organization string
	out          string
	bundle       string
	digest       string
	receipt      string
	confirm      string
	discard      bool
	destroyKey   bool
	output       string
}

// runOrganizationMove is the command organization-move: the move of an organization and its tenants between two cells, in five steps. The
// database user is the transfer user, and its password is read from a file, never from a flag.
func runOrganizationMove(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, organizationMoveUsage)
		return moveUsage
	}
	sub, args := args[0], args[1:]
	f := &moveFlags{fs: flag.NewFlagSet("organization-move "+sub, flag.ContinueOnError)}
	f.fs.SetOutput(stderr)
	f.fs.StringVar(&f.config, "config", "", "configuration file of this cell")
	f.fs.StringVar(&f.output, "o", "text", "output format: text or json")
	database := func() {
		f.fs.StringVar(&f.user, "user", "", "the transfer user of the database")
		f.fs.StringVar(&f.passwordFile, "password-file", "", "file that holds the transfer user's password")
	}
	switch sub {
	case "export":
		database()
		f.fs.StringVar(&f.organization, "organization", "", "the ID of the organization to export")
		f.fs.StringVar(&f.out, "out", "", "the bundle directory to create")
	case "rewrap":
		f.fs.StringVar(&f.fromConfig, "from-config", "", "configuration file of the source cell")
		f.fs.StringVar(&f.bundle, "bundle", "", "the bundle directory")
		f.fs.StringVar(&f.digest, "manifest-sha256", "", "the digest of the manifest that export printed (for another rewrap, the one the last rewrap printed)")
	case "import":
		database()
		f.fs.StringVar(&f.bundle, "bundle", "", "the bundle directory")
		f.fs.StringVar(&f.digest, "manifest-sha256", "", "the digest of the manifest that rewrap printed")
	case "verify":
		database()
		f.fs.StringVar(&f.bundle, "bundle", "", "the bundle directory")
	case "release":
		database()
		f.fs.StringVar(&f.bundle, "bundle", "", "the bundle directory")
		f.fs.StringVar(&f.receipt, "receipt-sha256", "", "the digest of the receipt that import printed (or verify, when it wrote the receipt again)")
		f.fs.StringVar(&f.confirm, "confirm", "", "the name of the organization, to confirm the release")
		f.fs.BoolVar(&f.discard, "discard-platform-events", false, "remove the platform's events that name the organization's tenants (they are saved in the bundle first)")
		f.fs.BoolVar(&f.destroyKey, "destroy-transit-key", false, "destroy the organization's key in the source's key service")
	case "help", "-h", "--help":
		fmt.Fprint(stdout, organizationMoveUsage)
		return moveDone
	default:
		fmt.Fprintf(stderr, "pandokos: organization-move: unknown subcommand %q\n", sub)
		fmt.Fprint(stderr, organizationMoveUsage)
		return moveUsage
	}
	if err := f.fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return moveDone
		}
		return moveUsage
	}
	if f.fs.NArg() > 0 {
		fmt.Fprintf(stderr, "pandokos: organization-move %s takes no argument\n", sub)
		return moveUsage
	}
	if f.output != "text" && f.output != "json" {
		fmt.Fprintln(stderr, "pandokos: organization-move: -o is text or json")
		return moveUsage
	}
	if msg := f.missing(sub); msg != "" {
		fmt.Fprintf(stderr, "pandokos: organization-move %s: %s\n", sub, msg)
		return moveUsage
	}
	var id organization.ID
	if sub == "export" {
		var err error
		if id, err = organization.ParseID(f.organization); err != nil {
			fmt.Fprintln(stderr, "pandokos: organization-move export: --organization is the ID of the organization")
			return moveUsage
		}
	}

	// Before a configuration, a key or a password is read.
	var digestErr error
	switch sub {
	case "rewrap", "import":
		digestErr = move.CheckManifestDigest(f.bundle, f.digest)
	case "release":
		digestErr = move.CheckReceiptDigest(f.bundle, f.receipt)
	}
	if digestErr != nil {
		return moveError(sub, digestErr, stderr)
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, code := loadMoveConfig(f.config, environ, stderr)
	if cfg == nil {
		return code
	}
	var report any
	var err error
	// The move has no process: the parts are those of the modules with their zero options, which hold the
	// declarations only.
	parts := moveParts(composition.Declared())
	switch sub {
	case "rewrap":
		// The key-encryption keys of the source are the ones its file names: the environment of this process
		// is the destination's, and its vault settings must not replace the source's.
		from, code := loadMoveConfig(f.fromConfig, withoutVaultSettings(environ), stderr)
		if from == nil {
			return code
		}
		report, err = move.Rewrap(ctx, move.RewrapOptions{Parts: parts, From: from, To: cfg,
			FromCell: from.Tenancy.CellName, ToCell: cfg.Tenancy.CellName, BundleDir: f.bundle, ManifestSHA256: f.digest})
	default:
		target, err2 := f.target(cfg)
		if err2 != nil {
			fmt.Fprintf(stderr, "pandokos: organization-move %s: %v\n", sub, err2)
			return moveFailed
		}
		switch sub {
		case "export":
			report, err = move.Export(ctx, move.ExportOptions{Parts: parts, Target: target, Organization: id, OutDir: f.out, Version: buildinfo.Version})
		case "import":
			opts := move.ImportOptions{Parts: parts, Target: target, BundleDir: f.bundle, ManifestSHA256: f.digest, Version: buildinfo.Version, Config: cfg}
			provider, closeProvider, perr := move.Providers(ctx, cfg)
			if perr != nil {
				fmt.Fprintf(stderr, "pandokos: organization-move import: %v\n", perr)
				return moveFailed
			}
			defer closeProvider()
			opts.Provider = provider
			report, err = move.Import(ctx, opts)
		case "verify":
			report, err = move.Verify(ctx, move.VerifyOptions{Parts: parts, Target: target, BundleDir: f.bundle, Version: buildinfo.Version, Config: cfg})
		case "release":
			report, err = move.Release(ctx, move.ReleaseOptions{Parts: parts, Target: target, BundleDir: f.bundle, ReceiptSHA256: f.receipt, Confirm: f.confirm, DiscardPlatformEvents: f.discard,
				DestroyTransitKey: f.destroyKey, Config: cfg})
		}
	}
	if err != nil {
		if r, ok := report.(*move.ReleaseReport); ok && r != nil {
			// The release committed; what failed came after it.
			printMoveReport(sub, r, moveBundle(f), f.output, stdout, stderr)
		}
		return moveError(sub, err, stderr)
	}
	return printMoveReport(sub, report, moveBundle(f), f.output, stdout, stderr)
}

// moveError prints why a subcommand did not do its work and returns its exit code: a refusal has a line for each reason.
func moveError(sub string, err error, stderr io.Writer) int {
	var refusal *move.Refusal
	if errors.As(err, &refusal) {
		fmt.Fprintf(stderr, "pandokos: organization-move %s: refused, nothing was changed\n", sub)
		for _, r := range refusal.Reasons {
			fmt.Fprintf(stderr, "refused: %s\n", r)
		}
		return moveRefused
	}
	fmt.Fprintf(stderr, "pandokos: organization-move %s: %v\n", sub, err)
	return moveFailed
}

// missing names the flag a subcommand needs and was not given, or returns "".
func (f *moveFlags) missing(sub string) string {
	need := func(name, value string) string {
		if value == "" {
			return "--" + name + " is required"
		}
		return ""
	}
	digest := func(name, value string) string {
		if value != "" && !move.ValidDigest(value) {
			return "--" + name + " is the 64 hexadecimal digits that the command before printed"
		}
		return need(name, value)
	}
	var checks []string
	switch sub {
	case "export":
		checks = []string{need("user", f.user), need("password-file", f.passwordFile), need("organization", f.organization), need("out", f.out)}
	case "rewrap":
		checks = []string{need("config", f.config), need("from-config", f.fromConfig), need("bundle", f.bundle), digest("manifest-sha256", f.digest)}
	case "import":
		checks = []string{need("user", f.user), need("password-file", f.passwordFile), need("bundle", f.bundle), digest("manifest-sha256", f.digest)}
	case "verify":
		checks = []string{need("user", f.user), need("password-file", f.passwordFile), need("bundle", f.bundle)}
	case "release":
		checks = []string{need("user", f.user), need("password-file", f.passwordFile), need("bundle", f.bundle), digest("receipt-sha256", f.receipt), need("confirm", f.confirm)}
	}
	for _, c := range checks {
		if c != "" {
			return c
		}
	}
	return ""
}

// loadMoveConfig loads a configuration for the move. It returns nil and an exit code on failure.
func loadMoveConfig(file string, environ []string, stderr io.Writer) (*config.Config, int) {
	if file == "" {
		file = config.FileFromEnviron(environ)
	}
	cfg, warnings, err := config.Load(config.Source{File: file, Environ: environ, Purpose: config.PurposeServe})
	if err != nil {
		var ve *config.ValidationError
		if errors.As(err, &ve) {
			for _, p := range ve.Problems {
				fmt.Fprintf(stderr, "error: %s: %s\n", p.Key, p.Message)
			}
		} else {
			fmt.Fprintf(stderr, "error: %v\n", err)
		}
		return nil, moveFailed
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "warning: %s: %s\n", w.Key, w.Message)
	}
	return cfg, moveDone
}

// target is the cell the command works on: the database's own address (database.direct_address when it is
// set, never a pooler), as the transfer user whose password is in the file.
func (f *moveFlags) target(cfg *config.Config) (move.Target, error) {
	b, err := os.ReadFile(f.passwordFile)
	if err != nil {
		return move.Target{}, errors.New("cannot read the password file")
	}
	pw := strings.TrimRight(string(b), "\r\n")
	clear(b)
	if pw == "" {
		return move.Target{}, errors.New("the password file is empty")
	}
	conn := connOptions(cfg, f.user, secret.New(pw))
	conn.Host, conn.Port = cfg.Database.DirectHost, cfg.Database.DirectPort
	return move.Target{Conn: conn, CellName: cfg.Tenancy.CellName, Pin: cfg.Pin()}, nil
}

// moveBundle is the directory of the bundle the subcommand works on.
func moveBundle(f *moveFlags) string {
	if f.out != "" {
		return f.out
	}
	return f.bundle
}

// movedOrganization is the organization and its tenants as the bundle's manifest names them: the members every JSON
// report carries beside its own.
func movedOrganization(bundle string) (map[string]any, []map[string]any) {
	m, _, err := move.ReadManifest(bundle)
	if err != nil {
		return nil, nil
	}
	tenants := make([]map[string]any, 0, len(m.Tenants))
	for _, t := range m.Tenants {
		tenants = append(tenants, map[string]any{"id": t.TenantID, "name": t.TenantName, "state": t.State})
	}
	return map[string]any{"id": m.OrganizationID, "name": m.OrganizationName}, tenants
}

// printMoveReport writes the report of a subcommand: JSON with -o json, a few lines otherwise.
func printMoveReport(sub string, report any, bundle, output string, stdout, stderr io.Writer) int {
	org, tenants := movedOrganization(bundle)
	if output == "json" {
		doc, err := json.Marshal(report)
		var members map[string]any
		if err == nil {
			err = json.Unmarshal(doc, &members)
		}
		if err == nil && org != nil {
			members["organization"], members["tenants"] = org, tenants
		}
		if err == nil {
			err = cli.WriteJSON(stdout, members)
		}
		if err != nil {
			fmt.Fprintf(stderr, "pandokos: organization-move %s: %v\n", sub, err)
			return moveFailed
		}
		return reportExit(report)
	}
	if org != nil {
		fmt.Fprintf(stdout, "organization %s (%s), %d tenants\n", org["name"], org["id"], len(tenants))
	}
	tables := func(list []move.TableCount) {
		for _, c := range list {
			fmt.Fprintf(stdout, "  %-28s %d\n", c.Table, c.Rows)
		}
	}
	switch r := report.(type) {
	case *move.ExportReport:
		fmt.Fprintf(stdout, "exported: manifest %s, audit head %d\n", r.ManifestSHA256, r.AuditHead.Seq)
		tables(r.Tables)
	case *move.RewrapReport:
		if r.Changed {
			fmt.Fprintf(stdout, "re-wrapped %d data keys; %d secrets opened; manifest %s\n", r.DataKeys, r.SecretsChecked, r.ManifestSHA256)
		} else {
			fmt.Fprintf(stdout, "already re-wrapped for this cell: %d data keys; manifest %s\n", r.DataKeys, r.ManifestSHA256)
		}
	case *move.ImportReport:
		fmt.Fprintf(stdout, "imported: manifest %s, audit head %d\n", r.ManifestSHA256, r.AuditHead.Seq)
		fmt.Fprintf(stdout, "receipt %s\n", r.ReceiptSHA256)
		tables(r.Tables)
		for k, n := range r.Dropped {
			fmt.Fprintf(stdout, "dropped %s: %d (the user does not exist in this cell)\n", k, n)
		}
	case *move.VerifyReport:
		if len(r.Differences) == 0 {
			fmt.Fprintln(stdout, "verified: the cell's rows are the bundle's")
		}
		for _, d := range r.Differences {
			fmt.Fprintf(stdout, "differs: %s\n", d)
		}
		if r.ReceiptWritten {
			fmt.Fprintln(stdout, "receipt written again: the bundle had none and this cell holds the move_in row of its manifest")
			fmt.Fprintf(stdout, "receipt %s\n", r.ReceiptSHA256)
		}
		tables(r.Tables)
	case *move.ReleaseReport:
		fmt.Fprintf(stdout, "released: the organization's and its tenants' rows are removed from this cell; %d audit rows after the heads saved\n", r.TailRows)
		tables(r.Removed)
		if k := r.TransitKey; k != nil {
			if k.Destroyed {
				fmt.Fprintf(stdout, "the organization's key %s in the key service is destroyed\n", k.Name)
			} else {
				fmt.Fprintf(stdout, "the organization's key %s is still in the key service: destroy it with --destroy-transit-key, or delete it there\n", k.Name)
			}
		}
	}
	return reportExit(report)
}

// reportExit is 1 for a verification that found a difference, 0 for everything else.
func reportExit(report any) int {
	if r, ok := report.(*move.VerifyReport); ok && len(r.Differences) > 0 {
		return moveFailed
	}
	return moveDone
}

// withoutVaultSettings returns the environment without the variables that set the vault.
func withoutVaultSettings(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if !strings.HasPrefix(kv, "PANDOKOS_VAULT_") {
			out = append(out, kv)
		}
	}
	return out
}
