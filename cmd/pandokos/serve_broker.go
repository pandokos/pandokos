package main

// The brokered call of the module credential-broker on the inference listener (sprint 15.2): the gateway role, with
// credential-broker.call.enabled. The handler is the module's; here it gets the platform's parts.

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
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
	var err error
	p.gw.broker, err = call.NewResolver(call.ResolverOptions{
		DB: p.gatewayDB, Keyring: p.keys, Logger: p.logger,
		CredentialTTL: time.Duration(cfg.Cache.CredentialTTL), DataKeyTTL: time.Duration(cfg.Cache.DataKeyTTL),
	})
	return err
}

// brokerOptions builds the handler of brokered calls, after gatewayOptions: authentication and the audit of its
// failures are those of inference.
func (p *process) brokerOptions(o *server.Options, m *telemetry.Metrics, tracer trace.TracerProvider) error {
	if p.gw.broker == nil {
		return nil
	}
	c, networks := p.cfg.CredentialBroker.Call, p.cfg.CredentialBroker.PrivateNetworks
	h, err := call.New(call.Options{
		Logger:              p.logger,
		Authenticator:       gatewayAuth{p.gw.auth},
		Failures:            brokerFailures{o.Failures},
		Connections:         p.gw.broker,
		Recorder:            call.NewRecorder(p.gatewayDB),
		Public:              p.guard.Transport(false),
		Private:             p.guard.Within(networks),
		Timeout:             time.Duration(c.Timeout),
		MaxDuration:         time.Duration(c.MaxDuration),
		MaxRequestBodyBytes: c.MaxRequestBodyBytes,
		MaxConcurrent:       c.MaxConcurrent,
		Tracer:              tracer,
		PropagateTrace:      p.cfg.Telemetry.Traces.Propagate,
		Metrics:             brokerMetrics{m},
	})
	if err != nil {
		return err
	}
	o.Broker = h
	p.logger.Info("brokered calls enabled", "max_concurrent", c.MaxConcurrent, "private_networks", len(networks))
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
