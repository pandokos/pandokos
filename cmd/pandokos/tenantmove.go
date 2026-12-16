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
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
)

// The exit codes of tenant-move (sprint 8.3, section 5.6).
const (
	moveDone    = 0
	moveFailed  = 1 // an error: nothing was changed, or the command says what was
	moveUsage   = 2
	moveRefused = 3 // a preflight stopped the command; every reason is on a line of its own
)

const tenantMoveUsage = `usage:
  pandokos tenant-move export  --config FILE --user USER --password-file FILE --tenant ID --out DIR [-o json]
  pandokos tenant-move rewrap  --config FILE --from-config FILE --bundle DIR [-o json]
  pandokos tenant-move import  --config FILE --user USER --password-file FILE --bundle DIR [--without-secrets] [-o json]
  pandokos tenant-move verify  --config FILE --user USER --password-file FILE --bundle DIR [-o json]
  pandokos tenant-move release --config FILE --user USER --password-file FILE --bundle DIR --confirm NAME [--discard-platform-events] [-o json]
`

// moveFlags are the flags of the five subcommands; each subcommand declares the ones it takes.
type moveFlags struct {
	fs           *flag.FlagSet
	config       string
	fromConfig   string
	user         string
	passwordFile string
	tenantID     string
	out          string
	bundle       string
	confirm      string
	discard      bool
	output       string
	noSecrets    bool
}

// runTenantMove is the command tenant-move: the move of a tenant between two cells, in five steps. The
// database user is the transfer user, and its password is read from a file, never from a flag.
func runTenantMove(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, tenantMoveUsage)
		return moveUsage
	}
	sub, args := args[0], args[1:]
	f := &moveFlags{fs: flag.NewFlagSet("tenant-move "+sub, flag.ContinueOnError)}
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
		f.fs.StringVar(&f.tenantID, "tenant", "", "the tenant to export")
		f.fs.StringVar(&f.out, "out", "", "the bundle directory to create")
	case "rewrap":
		f.fs.StringVar(&f.fromConfig, "from-config", "", "configuration file of the source cell")
		f.fs.StringVar(&f.bundle, "bundle", "", "the bundle directory")
	case "import":
		database()
		f.fs.StringVar(&f.bundle, "bundle", "", "the bundle directory")
		f.fs.BoolVar(&f.noSecrets, "without-secrets", false, "do not import the secrets: credentials arrive revoked")
	case "verify":
		database()
		f.fs.StringVar(&f.bundle, "bundle", "", "the bundle directory")
	case "release":
		database()
		f.fs.StringVar(&f.bundle, "bundle", "", "the bundle directory")
		f.fs.StringVar(&f.confirm, "confirm", "", "the name of the tenant, to confirm the release")
		f.fs.BoolVar(&f.discard, "discard-platform-events", false, "remove the platform's events that name the tenant (they are saved in the bundle first)")
	case "help", "-h", "--help":
		fmt.Fprint(stdout, tenantMoveUsage)
		return moveDone
	default:
		fmt.Fprintf(stderr, "pandokos: tenant-move: unknown subcommand %q\n", sub)
		fmt.Fprint(stderr, tenantMoveUsage)
		return moveUsage
	}
	if err := f.fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return moveDone
		}
		return moveUsage
	}
	if f.fs.NArg() > 0 {
		fmt.Fprintf(stderr, "pandokos: tenant-move %s takes no argument\n", sub)
		return moveUsage
	}
	if f.output != "text" && f.output != "json" {
		fmt.Fprintln(stderr, "pandokos: tenant-move: -o is text or json")
		return moveUsage
	}
	if msg := f.missing(sub); msg != "" {
		fmt.Fprintf(stderr, "pandokos: tenant-move %s: %s\n", sub, msg)
		return moveUsage
	}
	var id tenant.ID
	if sub == "export" {
		var err error
		if id, err = tenant.ParseID(f.tenantID); err != nil {
			fmt.Fprintln(stderr, "pandokos: tenant-move export: --tenant is the tenant's ID")
			return moveUsage
		}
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
	parts := moveParts(modules(llmgateway.Options{}))
	switch sub {
	case "rewrap":
		// The key-encryption keys of the source are the ones its file names: the environment of this process
		// is the destination's, and its vault settings must not replace the source's.
		from, code := loadMoveConfig(f.fromConfig, withoutVaultSettings(environ), stderr)
		if from == nil {
			return code
		}
		report, err = tenantmove.Rewrap(ctx, tenantmove.RewrapOptions{Parts: parts, From: from, To: cfg,
			FromCell: from.Tenancy.CellName, ToCell: cfg.Tenancy.CellName, BundleDir: f.bundle})
	default:
		target, err2 := f.target(cfg)
		if err2 != nil {
			fmt.Fprintf(stderr, "pandokos: tenant-move %s: %v\n", sub, err2)
			return moveFailed
		}
		switch sub {
		case "export":
			report, err = tenantmove.Export(ctx, tenantmove.ExportOptions{Parts: parts, Target: target, Tenant: id, OutDir: f.out, Version: buildinfo.Version})
		case "import":
			opts := tenantmove.ImportOptions{Parts: parts, Target: target, BundleDir: f.bundle, WithoutSecrets: f.noSecrets, Version: buildinfo.Version}
			if !f.noSecrets {
				provider, closeProvider, perr := tenantmove.Providers(ctx, cfg)
				if perr != nil {
					fmt.Fprintf(stderr, "pandokos: tenant-move import: %v\n", perr)
					return moveFailed
				}
				defer closeProvider()
				opts.Provider = provider
			}
			report, err = tenantmove.Import(ctx, opts)
		case "verify":
			report, err = tenantmove.Verify(ctx, tenantmove.VerifyOptions{Parts: parts, Target: target, BundleDir: f.bundle, Version: buildinfo.Version})
		case "release":
			report, err = tenantmove.Release(ctx, tenantmove.ReleaseOptions{Parts: parts, Target: target, BundleDir: f.bundle, Confirm: f.confirm, DiscardPlatformEvents: f.discard})
		}
	}
	if err != nil {
		var refusal *tenantmove.Refusal
		if errors.As(err, &refusal) {
			fmt.Fprintf(stderr, "pandokos: tenant-move %s: refused, nothing was changed\n", sub)
			for _, r := range refusal.Reasons {
				fmt.Fprintf(stderr, "refused: %s\n", r)
			}
			return moveRefused
		}
		fmt.Fprintf(stderr, "pandokos: tenant-move %s: %v\n", sub, err)
		return moveFailed
	}
	return printMoveReport(sub, report, f.output, stdout, stderr)
}

// missing names the flag a subcommand needs and was not given, or returns "".
func (f *moveFlags) missing(sub string) string {
	need := func(name, value string) string {
		if value == "" {
			return "--" + name + " is required"
		}
		return ""
	}
	var checks []string
	switch sub {
	case "export":
		checks = []string{need("user", f.user), need("password-file", f.passwordFile), need("tenant", f.tenantID), need("out", f.out)}
	case "rewrap":
		checks = []string{need("config", f.config), need("from-config", f.fromConfig), need("bundle", f.bundle)}
	case "import", "verify":
		checks = []string{need("user", f.user), need("password-file", f.passwordFile), need("bundle", f.bundle)}
	case "release":
		checks = []string{need("user", f.user), need("password-file", f.passwordFile), need("bundle", f.bundle), need("confirm", f.confirm)}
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
	cfg, _, err := config.Load(config.Source{File: file, Environ: environ, Purpose: config.PurposeServe})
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
	return cfg, moveDone
}

// target is the cell the command works on: the database's own address (database.direct_address when it is
// set, never a pooler), as the transfer user whose password is in the file.
func (f *moveFlags) target(cfg *config.Config) (tenantmove.Target, error) {
	b, err := os.ReadFile(f.passwordFile)
	if err != nil {
		return tenantmove.Target{}, errors.New("cannot read the password file")
	}
	pw := strings.TrimRight(string(b), "\r\n")
	clear(b)
	if pw == "" {
		return tenantmove.Target{}, errors.New("the password file is empty")
	}
	conn := connOptions(cfg, f.user, secret.New(pw))
	conn.Host, conn.Port = cfg.Database.DirectHost, cfg.Database.DirectPort
	return tenantmove.Target{Conn: conn, CellName: cfg.Tenancy.CellName, Pin: cfg.Pin()}, nil
}

// printMoveReport writes the report of a subcommand: JSON with -o json, a few lines otherwise.
func printMoveReport(sub string, report any, output string, stdout, stderr io.Writer) int {
	if output == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(stderr, "pandokos: tenant-move %s: %v\n", sub, err)
			return moveFailed
		}
		return reportExit(report)
	}
	tables := func(list []tenantmove.TableCount) {
		for _, c := range list {
			fmt.Fprintf(stdout, "  %-28s %d\n", c.Table, c.Rows)
		}
	}
	switch r := report.(type) {
	case *tenantmove.ExportReport:
		fmt.Fprintf(stdout, "exported: manifest %s, audit head %d\n", r.ManifestSHA256, r.AuditHead.Seq)
		tables(r.Tables)
		for _, w := range r.Warnings {
			fmt.Fprintf(stdout, "warning: %s\n", w)
		}
	case *tenantmove.RewrapReport:
		if r.Changed {
			fmt.Fprintf(stdout, "re-wrapped %d data keys; %d secrets opened; manifest %s\n", r.DataKeys, r.SecretsChecked, r.ManifestSHA256)
		} else {
			fmt.Fprintf(stdout, "already re-wrapped for this cell: %d data keys; manifest %s\n", r.DataKeys, r.ManifestSHA256)
		}
	case *tenantmove.ImportReport:
		fmt.Fprintf(stdout, "imported: manifest %s, audit head %d\n", r.ManifestSHA256, r.AuditHead.Seq)
		tables(r.Tables)
		for k, n := range r.Dropped {
			fmt.Fprintf(stdout, "dropped %s: %d (the user does not exist in this cell)\n", k, n)
		}
		for _, l := range r.LeftBehind {
			fmt.Fprintf(stdout, "left behind: %s\n", l)
		}
	case *tenantmove.VerifyReport:
		if len(r.Differences) == 0 {
			fmt.Fprintln(stdout, "verified: the cell's rows are the bundle's")
		}
		for _, d := range r.Differences {
			fmt.Fprintf(stdout, "differs: %s\n", d)
		}
		if r.ReceiptWritten {
			fmt.Fprintln(stdout, "receipt written again: the bundle had none and this cell holds the move_in row of its manifest")
		}
		tables(r.Tables)
	case *tenantmove.ReleaseReport:
		fmt.Fprintf(stdout, "released: the tenant's rows are removed from this cell; %d audit rows after the head saved\n", r.TailRows)
		tables(r.Removed)
	}
	return reportExit(report)
}

// reportExit is 1 for a verification that found a difference, 0 for everything else.
func reportExit(report any) int {
	if r, ok := report.(*tenantmove.VerifyReport); ok && len(r.Differences) > 0 {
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
