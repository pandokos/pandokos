package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/vault"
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
	return 0
}
