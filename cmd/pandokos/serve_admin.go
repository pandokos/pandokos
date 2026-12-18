package main

import (
	"context"
	"errors"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/orgjob"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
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
	authOpts := authn.Options{DB: db, Logger: logger, Kinds: []authn.Kind{authn.KindTenant, authn.KindPlatform, authn.KindOrganization}, Pin: db.Pin(), OnPinRefusal: p.cell.refused, OnLegacyToken: p.legacyToken}
	if cfg.Tokens.Enabled && cfg.Tokens.AdminListener {
		// The key cache is the gateway's when this process has that role, its own otherwise; the administration
		// listener keeps no principal cache either way.
		authOpts.Kinds = append(authOpts.Kinds, authn.KindToken)
		authOpts.Tokens = p.tokens
		authOpts.Tokens.Listener = authn.ListenerAdmin
	}
	var err error
	if a.auth, err = authn.New(authOpts); err != nil {
		return err
	}
	sealer, err := vault.NewSealer(p.keys, webhookDomain)
	if err != nil {
		return err
	}
	grace := time.Duration(cfg.TenantDeletion.GracePeriod)
	opts := admin.Options{
		Base: p.base, Parts: p.reg.parts(),
		TenantDeletionGrace: &grace,
		Authenticator:       a.auth, Sealer: sealer, Keyring: p.keys,
	}
	opts.Support.Enabled, opts.Support.MaxDuration = cfg.Support.Enabled, time.Duration(cfg.Support.MaxDuration)
	opts.Events.Source, opts.Events.PrivateHosts = cfg.Events.Source, cfg.Events.Webhook.PrivateHosts
	opts.Events.Types = outbox.Types(moduleEventTypes(p.modules))
	if a.people, err = newPeople(cfg, db); err != nil {
		return err
	}
	opts.Sessions, opts.Accounts, opts.Idempotency = a.people.sessions, a.people.accounts, a.people.idempotency
	opts.Origin, opts.Auth = adminOrigin(cfg), adminAuthOptions(cfg)
	opts.OrganizationOIDC = admin.OrganizationOIDCOptions{Enabled: cfg.OrganizationOIDCActive(), PrivateHosts: cfg.Auth.OrganizationOIDC.PrivateHosts, Guard: p.guard}
	j := cfg.Tokens.JWKS
	opts.OrganizationOIDC.JWKS.FetchTimeout, opts.OrganizationOIDC.JWKS.RefreshInterval = time.Duration(j.FetchTimeout), time.Duration(j.RefreshInterval)
	opts.OrganizationOIDC.JWKS.MinRefetchInterval, opts.OrganizationOIDC.JWKS.MaxStale = time.Duration(j.MinRefetchInterval), time.Duration(j.MaxStale)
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
	// A tenant that v0.4 created while the upgrade rolled has no organization, and a platform key it issued has no
	// service account: this gives them one now, the worker again within a minute, and the conversion of identity
	// runs as well. A failure is for the worker to retry; a key without an account keeps the role of its row meanwhile.
	actx, cancel := context.WithTimeout(ctx, 30*time.Second)
	if _, err := orgjob.AdoptTenants(actx, p.adminDB); err != nil {
		p.logger.Warn("tenant adoption failed", "error_class", adoptionErrorClass(err))
	}
	if _, err := p.adminDB.AdoptPlatformKeys(actx); err != nil {
		p.logger.Warn("platform key adoption failed", "error_class", adoptionErrorClass(err))
	}
	if _, err := p.adminDB.ConvertIdentity(actx); err != nil {
		p.logger.Warn("identity conversion failed", "error_class", adoptionErrorClass(err))
	}
	cancel()
	warnNoAdministrator(ctx, p.logger, p.cfg, p.adminDB)
	p.run(jobAdmin, "Purge of sessions", func(ctx context.Context) { a.people.runPurge(ctx, p.logger) })
	p.run(jobAdmin, "Bootstrap-key warning", func(ctx context.Context) { warnBootstrap(ctx, p.logger, p.adminDB) })
}

// webhookDomain is the key domain of the sealer of admin: the signing secrets of event destinations, a table of
// the kernel. The credentials of the providers are sealed by the llm-gateway's own sealer.
var webhookDomain = func() vault.Domain {
	d, err := vault.NewDomain("kernel", "webhook-secret")
	if err != nil {
		panic(err)
	}
	return d
}()

// adoptionErrorClass is the class of a failed adoption for the log line: never the text of the error.
func adoptionErrorClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case store.IsUnavailable(err):
		return "unavailable"
	case store.SQLState(err) != "":
		return "database"
	default:
		return "other"
	}
}
