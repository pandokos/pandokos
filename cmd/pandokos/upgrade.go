package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/orgjob"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/governance"
)

const upgradeUsage = "usage: pandokos upgrade status [--config FILE]\n" +
	"       pandokos upgrade complete [--config FILE]\n"

// runUpgrade is the host commands of the rolling upgrade to organizations (sprint 13.1, section 5.1): status says
// where it stands, complete declares that no binary of the previous release runs any more, so that data keys may
// be wrapped by organization keys. Both work through the database with the admin role, like init.
func runUpgrade(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string) int {
	if len(args) == 0 || (args[0] != "status" && args[0] != "complete") {
		fmt.Fprint(stderr, upgradeUsage)
		return 2
	}
	command := args[0]
	fs := flag.NewFlagSet("upgrade "+command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("config", "", "configuration file")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprint(stderr, upgradeUsage)
		return 2
	}
	path := *file
	if path == "" {
		path = config.FileFromEnviron(environ)
	}
	cfg, warnings, err := config.Load(config.Source{File: path, Environ: environ, Purpose: config.PurposeInit})
	if err != nil {
		var ve *config.ValidationError
		if errors.As(err, &ve) {
			for _, p := range ve.Problems {
				fmt.Fprintf(stderr, "error: %s: %s\n", p.Key, p.Message)
			}
		} else {
			fmt.Fprintf(stderr, "error: %v\n", err)
		}
		return 1
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "warning: %s: %s\n", w.Key, w.Message)
	}
	ms, err := loadMigrations()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := store.Open(store.Options{Conn: connOptions(cfg, cfg.Database.Admin.User, cfg.Database.Admin.Password), Role: store.RoleAdmin, MaxConns: 2, Migrations: ms, Pin: cfg.Pin()})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer db.Close()
	cctx, cancel := context.WithTimeout(sigCtx, 5*time.Minute)
	defer cancel()
	if err := db.Check(cctx); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := db.ResolvePin(cctx); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	schema := len(ms) // the schema of this binary, which Check found the database at (or ahead of)

	if command == "complete" {
		var res string
		err := db.Platform(cctx, func(c context.Context, tx store.Tx) error {
			var err error
			res, err = queries.New(tx).CompleteUpgrade(c, queries.CompleteUpgradeParams{SchemaVersion: int32(schema), Actor: "cli"}) //nolint:gosec // the number of migrations
			return err
		})
		if err != nil {
			fmt.Fprintf(stderr, "error: cannot complete the upgrade: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "upgrade %s: schema version %d\n", res, schema)
		conv, err := db.ConvertIdentity(cctx)
		if err != nil {
			fmt.Fprintf(stderr, "error: cannot convert identity: %v\n", err)
			return 1
		}
		legacy, err := listLegacy(cctx, db)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if conv.Complete && conv.TenantIssuers+conv.PlatformIssuers+conv.Users == 0 {
			fmt.Fprintln(stdout, "converted: nothing left to convert (a worker already converted identity)")
		} else {
			fmt.Fprintf(stdout, "converted: %d tenant issuers, %d platform issuers, %d users split\n", conv.TenantIssuers, conv.PlatformIssuers, conv.Users)
		}
		split, err := db.IdentitySplitUsers(cctx)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		for _, r := range split {
			fmt.Fprintf(stdout, "  organization %s: %d users split\n", r.Organization, r.Users)
		}
		printLegacy(stdout, legacy)
		if err := convertModules(cctx, db, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}

	var completed int32
	var unlinked int
	err = db.Platform(cctx, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if completed, err = q.UpgradeCompleted(c); err != nil {
			return err
		}
		ids, err := q.ListUnlinkedTenantsForRewrap(c)
		unlinked = len(ids)
		return err
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	legacy, err := listLegacy(cctx, db)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	mirrored, toSplit, err := db.IdentityPending(cctx)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	installation, err := vault.InstallationDataKeys(cctx, db)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "schema version: %d\n", schema)
	if completed == 0 {
		fmt.Fprintln(stdout, "completed upgrade: none")
	} else {
		fmt.Fprintf(stdout, "completed upgrade: schema version %d\n", completed)
	}
	fmt.Fprintf(stdout, "tenants without an organization: %d\n", unlinked)
	fmt.Fprintf(stdout, "data keys in the installation form: %d\n", installation)
	var platform, identities, federated int
	for _, r := range legacy {
		switch {
		case r.Kind == "platform_issuer":
			platform++
		case r.Kind == "identity" && r.Reason == "several_tenants":
			identities++
		case r.Kind == "federated_users":
			federated = int(r.Tenants)
		}
	}
	fmt.Fprintf(stdout, "%d mirrored issuers\n", mirrored)
	fmt.Fprintf(stdout, "%d legacy platform issuers\n", platform)
	fmt.Fprintf(stdout, "%d identities in several tenants\n", identities)
	fmt.Fprintf(stdout, "%d federated members\n", federated)
	fmt.Fprintf(stdout, "%d users to split\n", toSplit)
	converted, err := governance.Converted(cctx, db)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if converted {
		fmt.Fprintln(stdout, "governance: converted")
	} else {
		fmt.Fprintln(stdout, "governance: mirrored")
	}
	mismatched, err := governance.CurrencyMismatches(cctx, db)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%d cost ceilings in a currency other than the billing currency of their organization\n", mismatched)
	return 0
}

// maxConversionPasses bounds the conversion of the modules' data: it completes in one pass once every tenant has
// an organization, so a few more only cover a tenant created while it runs.
const maxConversionPasses = 5

// convertModules gives the tenants that have no organization one and runs the conversion of each module until
// every module says it is done, printing what each pass converted.
func convertModules(ctx context.Context, db *store.DB, stdout io.Writer) error {
	printed := false
	for range maxConversionPasses {
		if _, err := orgjob.AdoptTenants(ctx, db); err != nil {
			return fmt.Errorf("cannot adopt the tenants: %w", err)
		}
		complete := true
		for _, m := range modules(llmgateway.Options{}) {
			convert := m.Lifecycle().Convert
			if convert == nil {
				continue
			}
			var summary string
			var done bool
			if err := db.Platform(ctx, func(c context.Context, tx store.Tx) error {
				var err error
				summary, done, err = convert(c, tx)
				return err
			}); err != nil {
				return fmt.Errorf("cannot convert %s: %w", m.Name(), err)
			}
			if summary != "" {
				fmt.Fprintf(stdout, "governance: %s\n", summary)
				printed = true
			}
			complete = complete && done
		}
		if complete {
			if !printed {
				fmt.Fprintln(stdout, "governance: nothing left to convert")
			}
			return nil
		}
	}
	return fmt.Errorf("the conversion is not complete after %d passes: a tenant keeps a ceiling or a grant without an organization", maxConversionPasses)
}

// listLegacy reads what stays in the model of v0.4 (the list of GET /v1/identity/legacy).
func listLegacy(ctx context.Context, db *store.DB) ([]queries.ListLegacyIdentitiesRow, error) {
	var rows []queries.ListLegacyIdentitiesRow
	err := db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListLegacyIdentities(c)
		return err
	})
	return rows, err
}

// printLegacy prints what stays, one line for each entry with its reason; nothing when nothing stays.
func printLegacy(w io.Writer, rows []queries.ListLegacyIdentitiesRow) {
	if len(rows) == 0 {
		fmt.Fprintln(w, "legacy: nothing stays in the model of v0.4")
		return
	}
	fmt.Fprintf(w, "legacy: %d entries stay in the model of v0.4\n", len(rows))
	for _, r := range rows {
		name := r.IssuerName
		if r.Subject != "" {
			name += " " + r.Subject
		}
		if r.Kind == "federated_users" {
			fmt.Fprintf(w, "  %s: %s (%d users)\n", r.Kind, r.Reason, r.Tenants)
			continue
		}
		fmt.Fprintf(w, "  %s %s: %s (tenants %d, organizations %d)\n", r.Kind, strings.TrimSpace(name), r.Reason, r.Tenants, r.Organizations)
	}
}
