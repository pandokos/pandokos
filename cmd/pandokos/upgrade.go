package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

const upgradeUsage = "usage: pandokos upgrade status [--config FILE]\n" +
	"       pandokos upgrade complete [--config FILE]\n"

// runUpgrade is the host commands of an upgrade (sprint 13.1, section 5.1): status says where it stands, complete
// declares that no binary of the previous release runs any more, so that data keys may be wrapped by organization
// keys. Both work through the database with the admin role, like init.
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
		colliding, err := collidingRoles(cctx, db)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if len(colliding) > 0 {
			printColliding(stdout, colliding)
			fmt.Fprintln(stderr, "error: replace these roles (create a role with another name, move the assignments, delete the old one) before completing the upgrade")
			return 1
		}
		var res string
		err = db.Platform(cctx, func(c context.Context, tx store.Tx) error {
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
	err = db.Platform(cctx, func(c context.Context, tx store.Tx) error {
		var err error
		completed, err = queries.New(tx).UpgradeCompleted(c)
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
	fmt.Fprintf(stdout, "data keys in the installation form: %d\n", installation)
	colliding, err := collidingRoles(cctx, db)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	printColliding(stdout, colliding)
	return 0
}

// collidingRole is a custom role of a tenant that has the name of a built-in role.
type collidingRole struct{ tenant, role string }

// collidingRoles lists the custom roles of the active and suspended tenants that have the name of a built-in
// role of this binary, by tenant name. A custom role could have a name before the release that made it built-in
// (the database refuses new ones only). A tenant being deleted keeps nothing, and one that this installation's
// pin does not serve is not its own.
func collidingRoles(ctx context.Context, db *store.DB) ([]collidingRole, error) {
	var tenants []queries.PandokosTenant
	err := db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		tenants, err = queries.New(tx).ListTenants(c, queries.ListTenantsParams{Sort: "name", AfterID: tenant.ID{}.String(), PageSize: math.MaxInt32})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("cannot list the tenants: %w", err)
	}
	var out []collidingRole
	for _, t := range tenants {
		if s := tenant.State(t.State); s != tenant.StateActive && s != tenant.StateSuspended {
			continue
		}
		id, err := tenant.ParseID(t.ID)
		if err != nil {
			return nil, err
		}
		var names []string
		err = db.WithTenant(ctx, id, func(c context.Context, tx store.Tx) error {
			var err error
			names, err = queries.New(tx).ListTenantRoleNames(c)
			return err
		})
		switch {
		case errors.Is(err, store.ErrTenantNotPinned):
			continue
		case err != nil:
			return nil, fmt.Errorf("cannot list the roles of tenant %s: %w", t.Name, err)
		}
		for _, n := range names {
			if _, builtin := authz.RoleByName(n); builtin {
				out = append(out, collidingRole{t.Name, n})
			}
		}
	}
	return out, nil
}

// printColliding prints the count of the colliding roles and one line for each.
func printColliding(w io.Writer, rows []collidingRole) {
	fmt.Fprintf(w, "custom roles with the name of a built-in role: %d\n", len(rows))
	for _, r := range rows {
		fmt.Fprintf(w, "  tenant %s: %s\n", r.tenant, r.role)
	}
}
