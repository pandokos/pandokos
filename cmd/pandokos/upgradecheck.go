package main

// pandokos upgrade check: run by this binary while the previous release still serves, it says what this release
// will refuse and what it will protect less. It reads the database with the administration's user, every
// transaction read only, and writes nothing. It opens the sealed content of policies, never a value of the vault.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psupgrade"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

const upgradeCheckUsage = "usage: pandokos upgrade check [--config FILE] [-o text|json]\n"

// upgradeCheckSources is what the check before an upgrade takes from the rest of the binary.
type upgradeCheckSources struct {
	renamed    map[string]string
	kindOfWord func(word string) (kind string, ok bool)
	// catalogue reads the description of the configured recognizer.
	catalogue func(ctx context.Context, cfg *config.Config) (*psupgrade.Catalogue, error)
}

// upgradeCheckDefaults are those of this build, whose client of the recognizer reads no catalogue of kinds: with a
// recognizer configured the check is not made.
func upgradeCheckDefaults() upgradeCheckSources {
	return upgradeCheckSources{
		renamed:    map[string]string{"name": "person", "iban": "bank_account"},
		kindOfWord: token.Reserved,
		catalogue: func(context.Context, *config.Config) (*psupgrade.Catalogue, error) {
			return nil, psupgrade.ErrNoCatalogue
		},
	}
}

// readingOnly makes the transaction that fn runs in write nothing.
func readingOnly(fn func(context.Context, store.Tx) error) func(context.Context, store.Tx) error {
	return func(ctx context.Context, tx store.Tx) error {
		if err := queries.New(tx).UpgradeCheckReadOnly(ctx); err != nil {
			return err
		}
		return fn(ctx, tx)
	}
}

// runUpgradeCheck makes the check and gives its exit code, which psupgrade names.
func runUpgradeCheck(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string, src upgradeCheckSources) int {
	fs := flag.NewFlagSet("upgrade check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("config", "", "configuration file")
	output := fs.String("o", "text", "output: text or json")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return psupgrade.ExitClean
		}
		return psupgrade.ExitUsage
	}
	if fs.NArg() > 0 || (*output != "text" && *output != "json") {
		fmt.Fprint(stderr, upgradeCheckUsage)
		return psupgrade.ExitUsage
	}
	path := *file
	if path == "" {
		path = config.FileFromEnviron(environ)
	}
	// Loaded as config check loads it: the configuration this release will serve with.
	cfg, warnings, err := config.Load(config.Source{File: path, Environ: environ, Purpose: config.PurposeServe})
	if err != nil {
		var ve *config.ValidationError
		if errors.As(err, &ve) {
			for _, p := range ve.Problems {
				fmt.Fprintf(stderr, "error: %s: %s\n", p.Key, p.Message)
			}
		} else {
			fmt.Fprintf(stderr, "error: %v\n", err)
		}
		return psupgrade.ExitFailed
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "warning: %s: %s\n", w.Key, w.Message)
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	cctx, cancel := context.WithTimeout(sigCtx, 5*time.Minute)
	defer cancel()
	report, err := checkUpgrade(cctx, cfg, src, stderr)
	if err == nil && *output == "json" {
		err = json.NewEncoder(stdout).Encode(report)
	} else if err == nil {
		_, err = io.WriteString(stdout, report.Text())
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return psupgrade.ExitFailed
	}
	return report.ExitCode()
}

// checkUpgrade reads what psupgrade judges: the schema, the recognizer and, tenant by tenant, the database.
func checkUpgrade(ctx context.Context, cfg *config.Config, src upgradeCheckSources, stderr io.Writer) (psupgrade.Report, error) {
	var none psupgrade.Report
	ms, err := loadMigrations()
	if err != nil {
		return none, err
	}
	db, err := store.Open(store.Options{Conn: connOptions(cfg, cfg.Database.Admin.User, cfg.Database.Admin.Password), Role: store.RoleAdmin, MaxConns: 2, Migrations: ms, Pin: cfg.Pin()})
	if err != nil {
		return none, err
	}
	defer db.Close()
	// An older schema is what the check is for: the last thing Check judges, after the database user and the ledger.
	if err := db.Check(ctx); err != nil && !errors.Is(err, migrate.ErrSchemaOlder) {
		return none, err
	}
	in := psupgrade.Input{Recognizer: cfg.Pseudonymization.Recognizer.URL != nil, Renamed: src.renamed, KindOfWord: src.kindOfWord}
	err = db.Platform(ctx, readingOnly(func(ctx context.Context, tx store.Tx) error {
		status, err := migrate.ReadStatus(ctx, tx, ms)
		in.Schema = status.Version
		return err
	}))
	if err != nil {
		return none, fmt.Errorf("cannot read the schema version: %w", err)
	}
	if in.Schema < psupgrade.From {
		return none, psupgrade.ErrSchemaTooOld
	}
	if in.Recognizer {
		if in.Catalogue, err = src.catalogue(ctx, cfg); err != nil {
			return none, err
		}
	}
	open, err := policyOpener(ctx, cfg, db, stderr)
	if err != nil {
		return none, err
	}
	if in.Tenants, err = upgradeTenants(ctx, db, open); err != nil {
		return none, err
	}
	return psupgrade.Check(in)
}

// openPolicy gives the labels of the expressions and terms of a sealed content; unread says that it could not be
// opened. An error is the database, which says nothing of the content.
type openPolicy func(ctx context.Context, t tenant.ID, r queries.UpgradeCheckPoliciesRow) (labels []string, unread bool, err error)

// upgradeTenants reads the active and suspended tenants that this installation serves, by name.
func upgradeTenants(ctx context.Context, db *store.DB, open openPolicy) ([]psupgrade.Tenant, error) {
	var tenants []kqueries.PandokosTenant
	err := db.Platform(ctx, readingOnly(func(ctx context.Context, tx store.Tx) error {
		var err error
		tenants, err = kqueries.New(tx).ListTenants(ctx, kqueries.ListTenantsParams{Sort: "name", AfterID: tenant.ID{}.String(), PageSize: math.MaxInt32})
		return err
	}))
	if err != nil {
		return nil, fmt.Errorf("cannot list the tenants: %w", err)
	}
	var out []psupgrade.Tenant
	for _, t := range tenants {
		if s := tenant.State(t.State); s != tenant.StateActive && s != tenant.StateSuspended {
			continue
		}
		id, err := tenant.ParseID(t.ID)
		if err != nil {
			return nil, err
		}
		got := psupgrade.Tenant{ID: t.ID, Name: t.Name}
		var rows []queries.UpgradeCheckPoliciesRow
		err = db.WithTenant(ctx, id, readingOnly(func(ctx context.Context, tx store.Tx) error {
			q := queries.New(tx)
			var err error
			if rows, err = q.UpgradeCheckPolicies(ctx); err != nil {
				return err
			}
			held, err := q.UpgradeCheckStoredLabels(ctx)
			if err != nil {
				return err
			}
			got.Held = nil
			for _, h := range held {
				got.Held = append(got.Held, psupgrade.Held{Label: h.Label, Scopes: int(h.Scopes), Values: int(h.HeldValues)})
			}
			got.HasSettings, err = q.UpgradeCheckHasSettings(ctx)
			return err
		}))
		switch {
		case errors.Is(err, store.ErrTenantNotPinned):
			continue
		case err != nil:
			return nil, fmt.Errorf("cannot read the policies of tenant %s: %w", t.Name, err)
		}
		// The contents are opened after the transaction: a data key is read in one of its own.
		for _, r := range rows {
			p := psupgrade.Policy{Name: r.Name, Kinds: slices.Clone(r.Kinds), OrdinaryWords: r.OrdinaryWords, Labels: r.Labels}
			if r.Patterns+r.Terms > 0 {
				if p.Written, p.Unread, err = open(ctx, id, r); err != nil {
					return nil, fmt.Errorf("cannot read the data key of tenant %s: %w", t.Name, err)
				}
			}
			got.Policies = append(got.Policies, p)
		}
		out = append(out, got)
	}
	return out, nil
}

// policyOpener starts what opens the content of a policy, with the keys of the configuration. It neither activates
// nor verifies a key version, which would write: a key that is not there is a content not read.
func policyOpener(ctx context.Context, cfg *config.Config, db *store.DB, stderr io.Writer) (openPolicy, error) {
	unread := func(context.Context, tenant.ID, queries.UpgradeCheckPoliciesRow) ([]string, bool, error) {
		return nil, true, nil
	}
	logger := slog.New(slog.DiscardHandler)
	guard, err := newGuard(cfg)
	if err != nil {
		return nil, err
	}
	providers, err := buildKeyProviders(cfg, guard, logger, nil)
	if err != nil {
		return nil, err
	}
	if tp := providers.Transit; tp != nil {
		if err := tp.Start(ctx); err != nil {
			fmt.Fprintf(stderr, "warning: vault.kek: %v\n", err)
			return unread, nil
		}
	}
	keys, err := vault.NewKeyring(vault.KeyringOptions{
		Provider: providers.Provider, DB: db, TTL: time.Duration(cfg.Cache.DataKeyTTL), Logger: logger,
		OrganizationKeys: providers.Transit.OrganizationKeys(),
	})
	if err != nil {
		return nil, err
	}
	// The key domain of the vault of the module, where the content of a policy is sealed.
	domain, err := vault.NewDomain("pseudonymization", "token-vault")
	if err != nil {
		return nil, err
	}
	unsealer, err := vault.NewUnsealer(vault.UnsealerOptions{
		Domain: domain, Source: readOnlyDataKeys{db}, Keyring: keys, Logger: logger, DataKeyTTL: time.Duration(cfg.Cache.DataKeyTTL),
	})
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, t tenant.ID, r queries.UpgradeCheckPoliciesRow) ([]string, bool, error) {
		if r.ContentLost || r.KeyVersion == nil {
			return nil, true, nil
		}
		value, err := unsealer.Unseal(ctx, t, r.ID.String(), *r.KeyVersion, r.Sealed)
		var ue *vault.UnsealError
		switch {
		case errors.As(err, &ue):
			return nil, true, nil
		case err != nil:
			return nil, false, err
		}
		content, err := policy.Decode([]byte(value.Reveal()))
		if err != nil {
			return nil, true, nil //nolint:nilerr // that it cannot be read is the answer
		}
		var labels []string
		for _, p := range content.Patterns {
			labels = append(labels, p.Label)
		}
		for _, l := range content.Terms {
			labels = append(labels, l.Label)
		}
		return labels, false, nil
	}, nil
}

// readOnlyDataKeys reads the data key of a tenant in a transaction of that tenant that writes nothing.
type readOnlyDataKeys struct{ db *store.DB }

func (s readOnlyDataKeys) DataKey(ctx context.Context, id tenant.ID, version int32) (out vault.DataKeyRow, err error) {
	err = s.db.WithTenant(ctx, id, readingOnly(func(ctx context.Context, tx store.Tx) error {
		row, err := kqueries.New(tx).GetDataKey(ctx, version)
		out = vault.DataKeyRow{Version: row.Version, KEKVersion: row.KekVersion, Wrapped: row.WrappedKey}
		return err
	}))
	return out, err
}
