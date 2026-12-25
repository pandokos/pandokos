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

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/telemetry"
)

func runMigrate(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string) int {
	status := len(args) > 0 && args[0] == "status"
	if status {
		args = args[1:]
	}
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("config", "", "configuration file")
	rollingOnly := fs.Bool("rolling-only", false, "apply nothing unless every pending migration allows the binaries that run on the schema now; exit 3 otherwise")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if status && *rollingOnly {
		fmt.Fprintln(stderr, "pandokos: --rolling-only applies to migrate, not to migrate status")
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pandokos: migrate takes no argument other than status")
		fmt.Fprint(stderr, usage)
		return 2
	}
	path := *file
	if path == "" {
		path = config.FileFromEnviron(environ)
	}

	cfg, warnings, err := config.Load(config.Source{File: path, Environ: environ, Purpose: config.PurposeMigrate})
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
	opts := connOptions(cfg, cfg.Database.Owner.User, cfg.Database.Owner.Password)

	if status {
		st, err := store.MigrationStatus(sigCtx, opts, ms)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		applied := map[int]time.Time{}
		for _, a := range st.Applied {
			applied[a.Version] = a.AppliedAt
		}
		for _, m := range ms {
			if t, ok := applied[m.Version]; ok {
				fmt.Fprintf(stdout, "%s  applied %s\n", m.ID(), t.UTC().Format(time.RFC3339))
			} else {
				fmt.Fprintf(stdout, "%s  pending\n", m.ID())
			}
		}
		fmt.Fprintf(stdout, "schema is at version %d; this binary needs version %d\n", st.Version, st.Want)
		if len(st.Pending) > 0 {
			return 1
		}
		return 0
	}

	res, err := store.MigrateWith(sigCtx, opts, ms, buildinfo.Version, migrate.Options{RollingOnly: *rollingOnly})
	for _, m := range res.Applied {
		fmt.Fprintf(stdout, "applied %s\n", m.ID())
	}
	var nr *migrate.NotRollingError
	if errors.As(err, &nr) {
		telemetry.NewLogger(stderr, cfg.Log.Level).Error("migration refused", "migration", nr.Migration.ID(),
			"compatible_from", nr.CompatibleFrom, "schema_version", nr.SchemaVersion, "error", nr.Error())
		return 3
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		// A refusal of a migration lists in its detail what stands in the way, one item per line.
		detail, hint := store.DetailAndHint(err)
		if detail != "" {
			for _, line := range strings.Split(detail, "\n") {
				fmt.Fprintf(stderr, "  %s\n", line)
			}
		}
		if hint != "" {
			fmt.Fprintf(stderr, "hint: %s\n", hint)
		}
		return 1
	}
	fmt.Fprintf(stdout, "schema is at version %d\n", res.Version)
	// A schema created from nothing has no binary of the previous release to wait for: the upgrade is complete.
	// This run created it when it applied every migration there is, that is, when the number it applied equals
	// the version it reached. A first run that failed part way leaves a schema that this test no longer takes
	// for a fresh one: the next run applies the rest only, so the operator completes the upgrade with
	// `pandokos upgrade complete`.
	if res.Version > 0 && len(res.Applied) == res.Version {
		if _, err := store.RecordUpgradeComplete(sigCtx, opts, res.Version, "migrate"); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}
	return 0
}
