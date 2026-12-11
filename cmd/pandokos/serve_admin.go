package main

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/credentials"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing/genaiprices"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// adminParts are the components of the administration role: its authenticator, the services of sign-in, and
// the handler of the administration API. Everything here uses the admin role's database pool.
type adminParts struct {
	auth    *authn.Authenticator
	people  *people
	handler *admin.Handler
}

// setupAdmin builds the administration API.
func (p *process) setupAdmin() error {
	cfg, logger, db := p.cfg, p.logger, p.adminDB
	a := &adminParts{}
	p.adm = a
	authOpts := authn.Options{DB: db, Logger: logger, Kinds: []authn.Kind{authn.KindTenant, authn.KindPlatform}, Pin: cfg.Pin(), OnPinRefusal: p.cell.refused}
	if cfg.Tokens.Enabled && cfg.Tokens.AdminListener {
		// The key cache is the gateway's when this process has that role, its own otherwise; the administration
		// listener keeps no principal cache either way.
		authOpts.Kinds = append(authOpts.Kinds, authn.KindToken)
		authOpts.Tokens = p.tokens
	}
	var err error
	if a.auth, err = authn.New(authOpts); err != nil {
		return err
	}
	sealer, err := vault.NewSealer(p.kp, credentialDomain)
	if err != nil {
		return err
	}
	refresh := admin.RefreshOptions{}
	if cfg.Pricing.Refresh.Enabled {
		refresh = admin.RefreshOptions{Enabled: true, URL: cfg.Pricing.Refresh.ParsedURL.String(), Fetch: p.fetchPrices}
	}
	grace := time.Duration(cfg.TenantDeletion.GracePeriod)
	opts := admin.Options{
		TenantDeletionGrace: &grace,
		Logger:              logger, DB: db, Authenticator: a.auth, Sealer: sealer,
		Validator: credentials.NewValidator(p.guard.Transport(false), p.guard.Transport(true), 10*time.Second),
		Snapshot:  genaiprices.Snapshot(),
		Refresh:   refresh,
		Pin:       cfg.Pin(), OnPinRefusal: p.cell.refused,
	}
	opts.Limits.Zones, opts.Limits.OnUnknownPrice = p.zones, cfg.Limits.OnUnknownPrice
	opts.DefaultCurrency = cfg.Pricing.DefaultCurrency
	opts.Support.Enabled, opts.Support.MaxDuration = cfg.Support.Enabled, time.Duration(cfg.Support.MaxDuration)
	// The capability check reads the ledger with the admin role's own grant, in every topology (design D-4).
	opts.Limits.Ledger = limits.NewLedger(p.adminDB)
	opts.Events.Source, opts.Events.PrivateHosts = cfg.Events.Source, cfg.Events.Webhook.PrivateHosts
	opts.Events.Types = outbox.Types(moduleEventTypes(p.modules))
	if a.people, err = newPeople(cfg, db); err != nil {
		return err
	}
	opts.Sessions, opts.Accounts, opts.Idempotency = a.people.sessions, a.people.accounts, a.people.idempotency
	opts.Origin, opts.Auth = adminOrigin(cfg), adminAuthOptions(cfg)
	if opts.OIDC, opts.Auth.GroupRules, err = newOIDC(cfg, p.guard, logger); err != nil {
		return err
	}
	if a.handler, err = admin.New(opts); err != nil {
		return err
	}
	if p.sources.Authn == nil {
		p.sources.Authn = map[string]func() telemetry.AuthnStats{}
	}
	p.sources.Authn["admin"] = authnSource(a.auth)
	p.sources.SignIn = signInSource(a.people.accounts, a.handler)
	p.sources.Sessions = a.people.sessionsOpen
	p.sources.Hashes = hashSource(a.people.hasher)
	p.sources.Idempotency = idempotencySource(a.people.idempotency)
	p.sources.Admin = adminSource(a.handler)
	return nil
}

// startAdmin starts the jobs of the administration role.
func (p *process) startAdmin(ctx context.Context) {
	a := p.adm
	warnNoAdministrator(ctx, p.logger, p.cfg, p.adminDB)
	p.run(jobAdmin, "Purge of sessions", func(ctx context.Context) { a.people.runPurge(ctx, p.logger) })
	p.run(jobAdmin, "Bootstrap-key warning", func(ctx context.Context) { warnBootstrap(ctx, p.logger, p.adminDB) })
}

// credentialDomain is the key domain of the sealer of admin until C4 gives the gateway its own: provider
// credentials. SealNamed takes the kernel's webhook domain inside.
var credentialDomain = func() vault.Domain {
	d, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		panic(err)
	}
	return d
}()
