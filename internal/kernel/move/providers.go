package move

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// keyService is what a configuration holds of the keys: the provider of the installation's key and, when
// vault.kek.transit.organization_keys is enabled, the service of the keys of organizations.
type keyService struct {
	provider vault.KeyProvider
	orgKeys  vault.OrganizationKeyService
}

// providersOf builds the key providers of a configuration as serve does, through vault.BuildProviders, and
// starts the transit provider when there is one. Only the vault.kek keys of the configuration (and the upstream
// settings the key service's transport shares) are read. The second result releases what was opened.
func providersOf(ctx context.Context, cfg *config.Config) (*keyService, func(), error) {
	if cfg == nil {
		return nil, nil, errors.New("move: no configuration")
	}
	guard, err := egress.New(egress.Options{
		ConnectTimeout: time.Duration(cfg.Upstream.ConnectTimeout),
		RootCAs:        cfg.Upstream.TLS.RootCAs,
		Proxy:          cfg.Upstream.Proxy.ParsedURL,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot build the key service transport: %w", err)
	}
	k := cfg.Vault.KEK
	settings := vault.ProviderSettings{Active: k.Provider, LocalKey: k.Local.Key, UnwrapKeys: k.Local.UnwrapKeys}
	if k.Transit.Configured() {
		t := k.Transit
		settings.Transit = &vault.TransitOptions{
			Transport: guard.KeyService(t.TLS.RootCAs), Address: t.URL, Namespace: t.Namespace,
			Mount: t.Mount, KeyName: t.KeyName, AuthMethod: t.Auth.Method, TokenFile: t.Auth.TokenFile,
			AppRoleMount: t.Auth.AppRole.Mount, RoleIDFile: t.Auth.AppRole.RoleIDFile, SecretIDFile: t.Auth.AppRole.SecretIDFile,
			StrictSecretFiles: cfg.Security.StrictSecretFiles,
			RequestTimeout:    time.Duration(t.RequestTimeout), MaxConcurrent: t.MaxConcurrentRequests, AllowExportable: t.AllowExportableKey,
			UserAgent: "pandokos/" + buildinfo.Version, Logger: slog.New(slog.DiscardHandler),
		}
		if t.OrganizationKeys.Enabled {
			settings.Transit.OrganizationKeyPrefix = t.OrganizationKeys.Prefix
		}
	}
	p, err := vault.BuildProviders(settings)
	if err != nil {
		guard.CloseIdleConnections()
		return nil, nil, fmt.Errorf("cannot build the key provider: %w", err)
	}
	if p.Transit != nil {
		if err := p.Transit.Start(ctx); err != nil {
			guard.CloseIdleConnections()
			return nil, nil, fmt.Errorf("cannot reach the key service: %w", err)
		}
	}
	if p.Provider == nil {
		guard.CloseIdleConnections()
		return nil, nil, errors.New("the configuration holds no key-encryption key")
	}
	ks := &keyService{provider: p.Provider}
	if p.Transit != nil {
		ks.orgKeys = p.Transit.OrganizationKeys()
	}
	return ks, guard.CloseIdleConnections, nil
}

// Providers is what Provider of ImportOptions needs: the key provider of the destination, to unwrap the data
// keys of a bundle before anything is written. The second result releases what was opened.
func Providers(ctx context.Context, cfg *config.Config) (vault.KeyProvider, func(), error) {
	ks, closeKeys, err := providersOf(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	return ks.provider, closeKeys, nil
}
