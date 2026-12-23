package main

// The brokered call of the module credential-broker on the inference listener (sprint 15.2): the gateway role, with
// credential-broker.call.enabled. The handler is the module's; here it gets the platform's parts.

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/application"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/server"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// setupBroker builds the resolver of connections, which the notification listener invalidates with the other caches.
func (p *process) setupBroker() error {
	cfg := p.cfg
	if !cfg.CredentialBroker.Call.Enabled {
		return nil
	}
	// The gateway role seals what a token request obtains, in the module's key domain.
	sealer, err := vault.NewSealer(p.keys, connection.CredentialDomain())
	if err != nil {
		return err
	}
	timeout := time.Duration(cfg.CredentialBroker.OAuth.TokenTimeout)
	client := p.tokenClient(p.guard.Transport(false), cfg.CredentialBroker.PrivateNetworks, timeout)
	apps := brokerApplications{p.keys}
	p.gw.brokerParts = brokerParts{client: client, sealer: sealer, apps: apps}
	p.gw.broker, err = call.NewResolver(call.ResolverOptions{
		DB: p.gatewayDB, Keyring: p.keys, Logger: p.logger,
		CredentialTTL: time.Duration(cfg.Cache.CredentialTTL), DataKeyTTL: time.Duration(cfg.Cache.DataKeyTTL),
		OAuth: client, Sealer: sealer, TokenTimeout: timeout, Applications: apps,
	})
	return err
}

// brokerParts are what the return of a consent and the sender of revocations take besides the resolver's keys.
type brokerParts struct {
	client *oauth.Client
	sealer call.Sealer
	apps   call.Applications
}

// brokerApplications opens the client secret of an application of the tenant's organization.
type brokerApplications struct{ keys *vault.Keyring }

// ClientSecret implements call.Applications.
func (a brokerApplications) ClientSecret(ctx context.Context, tx store.Tx, applicationID string) (secret.Secret, error) {
	return a.keys.OpenTenantOrganizationSecret(ctx, tx, application.Purpose, applicationID)
}

// tokenClient sends the token requests of renewing connections, through the transports of their two classes. Each
// request is measured when it ends and has its line once its result was stored or recorded.
func (p *process) tokenClient(public http.RoundTripper, private []netip.Prefix, timeout time.Duration) *oauth.Client {
	return oauth.NewClient(public, p.guard.Within(private), timeout,
		func(ctx context.Context, grant, outcome string, status int, d time.Duration) oauth.Report {
			p.gw.brokerMeter.TokenRequest(context.WithoutCancel(ctx), grant, outcome, d)
			level, span := slog.LevelInfo, trace.SpanContextFromContext(ctx)
			if outcome != "ok" {
				level = slog.LevelWarn
			}
			return func(requestID string, settled bool, rotated ...bool) {
				attrs := []any{"request_id", requestID, "grant", grant, "outcome", outcome, "status", status,
					"duration_ms", d.Milliseconds(), "settled", settled}
				if grant == oauth.GrantRefreshToken {
					attrs = append(attrs, "rotated", len(rotated) > 0 && rotated[0])
				}
				if span.HasTraceID() {
					attrs = append(attrs, "trace_id", span.TraceID().String())
				}
				p.logger.Log(context.WithoutCancel(ctx), level, "token request", attrs...)
			}
		})
}

// brokerOptions builds the handler of brokered calls, after gatewayOptions: authentication and the audit of its
// failures are those of inference.
func (p *process) brokerOptions(o *server.Options, m *telemetry.Metrics, tracer trace.TracerProvider) error {
	if p.gw.broker == nil {
		return nil
	}
	c, networks := p.cfg.CredentialBroker.Call, p.cfg.CredentialBroker.PrivateNetworks
	p.gw.brokerMeter = m // set before the listener serves, so before any token request
	// The return of a consent takes no Pandokos credential and is served wherever brokered calls are; the sender of
	// revocations starts with the gateway role's jobs.
	parts := p.gw.brokerParts
	callback := call.NewCallback(call.CallbackOptions{
		DB: p.gatewayDB, Unsealer: p.gw.broker.Unsealer(), Sealer: parts.sealer, Applications: parts.apps, OAuth: parts.client,
		Logger: p.logger, Metrics: m,
		Invalidate: func(tid tenant.ID) { p.gw.broker.Invalidate("vault:" + tid.String()) },
	})
	p.gw.revoker = call.NewRevoker(call.RevokerOptions{
		DB: p.gatewayDB, Unsealer: p.gw.broker.Unsealer(), Applications: parts.apps, OAuth: parts.client, Logger: p.logger,
	})
	h, err := call.New(call.Options{
		Callback:               callback,
		Logger:                 p.logger,
		Authenticator:          gatewayAuth{p.gw.auth},
		Failures:               brokerFailures{o.Failures},
		Connections:            p.gw.broker,
		Recorder:               call.NewRecorder(p.gatewayDB),
		Public:                 p.guard.Transport(false),
		Private:                p.guard.Within(networks),
		Timeout:                time.Duration(c.Timeout),
		MaxDuration:            time.Duration(c.MaxDuration),
		MaxRequestBodyBytes:    c.MaxRequestBodyBytes,
		MaxConcurrent:          c.MaxConcurrent,
		MaxConcurrentPerTenant: c.MaxConcurrentPerTenant,
		Tracer:                 tracer,
		PropagateTrace:         p.cfg.Telemetry.Traces.Propagate,
		Metrics:                brokerMetrics{m},
	})
	if err != nil {
		return err
	}
	o.Broker = h
	p.logger.Info("brokered calls enabled", "max_concurrent", c.MaxConcurrent,
		"max_concurrent_per_tenant", min(c.MaxConcurrentPerTenant, c.MaxConcurrent), "private_networks", len(networks))
	return nil
}

// brokerFailures audits a failed authentication of a brokered call as one of inference, in the same rate.
type brokerFailures struct{ to gateway.FailureRecorder }

// Record implements call.FailureRecorder.
func (b brokerFailures) Record(ctx context.Context, f call.AuthFailure) bool {
	return b.to.Record(ctx, gateway.AuthFailure(f))
}

// brokerMetrics hands the observations of brokered calls to telemetry.
type brokerMetrics struct{ m *telemetry.Metrics }

// Observe implements call.Metrics.
func (b brokerMetrics) Observe(o call.Observation) { b.m.ObserveBrokerCall(telemetry.BrokerCall(o)) }

// Active implements call.Metrics.
func (b brokerMetrics) Active(delta int64) { b.m.BrokerActive(delta) }
