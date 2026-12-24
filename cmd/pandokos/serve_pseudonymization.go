package main

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psexport"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// protection is the gateway's port over the module: neither imports the other.
type protection struct{ gw *psgateway.Gateway }

// Begin implements gateway.Pseudonymizer.
func (a protection) Begin(ctx context.Context, c gateway.ProtectedCall) (gateway.Protection, error) {
	call := psgateway.Call{
		Tenant: c.Principal.TenantID, RequestID: c.RequestID, Provider: c.Provider, Model: c.Model,
		Operation: c.Operation, Scope: c.Scope, Marker: c.Marker, Unreadable: c.Unreadable,
		KeptAtProvider: c.KeptAtProvider, Reasoning: c.Reasoning, Searched: c.Searched, Metadata: c.Metadata,
		Fallbacks: c.Fallbacks, Unprotectable: c.Unprotectable,
		Texts: make([]psgateway.Input, len(c.Texts)), Identifiers: make([]psgateway.Identifier, len(c.Identifiers)),
	}
	call.Account = accountOf(c.Principal)
	for i, t := range c.Texts {
		call.Texts[i] = psgateway.Input{Value: t.Value}
	}
	for i, id := range c.Identifiers {
		call.Identifiers[i] = psgateway.Identifier{Member: id.Member, Value: id.Value}
	}
	s, err := a.gw.Begin(ctx, call)
	if err != nil {
		var refusal *psgateway.Refusal
		if errors.As(err, &refusal) {
			return nil, &gateway.ProtectionRefusal{Code: family.ErrorCode(refusal.Code), Reason: refusal.Reason, Member: refusal.Member}
		}
		return nil, err
	}
	return protectedSession{s}, nil
}

// MayProtect implements gateway.Pseudonymizer.
func (a protection) MayProtect(ctx context.Context, p authz.Principal) bool {
	return a.gw.MayProtect(ctx, p.TenantID, accountOf(p))
}

// accountOf is the account a binding can name: bindings are of service accounts, as in the direct API.
func accountOf(p authz.Principal) string {
	if p.Kind == authz.KindServiceAccount {
		return p.ID
	}
	return ""
}

// protectedSession is the gateway's view of one call of the module.
type protectedSession struct{ s *psgateway.Session }

func (s protectedSession) State() gateway.ProtectionState {
	return gateway.ProtectionState(s.s.State())
}

func (s protectedSession) Texts() []string {
	if s.State() != gateway.ProtectionProtected {
		return nil
	}
	return s.s.Texts()
}

func (s protectedSession) NewText(kind family.TextKind, echo bool) family.TextRestorer {
	if s.State() != gateway.ProtectionProtected {
		return nil
	}
	return s.s.NewText(kind == family.Document, echo)
}

func (s protectedSession) Report() gateway.ProtectionReport {
	r := s.s.Report()
	return gateway.ProtectionReport{
		ValuesProtected: r.ValuesProtected, TokensRestored: r.Restored + r.Bare,
		TokensNotRestored: r.Unknown + r.Incomplete, NotRestored: r.NotRestored, Held: r.Held,
	}
}

func (s protectedSession) End(ctx context.Context, delivered bool) error {
	return s.s.End(ctx, delivered)
}

// setupProtection builds the protection of the calls of the gateway: one for the process, on the pool of the
// gateway role.
func (p *process) setupProtection(m *telemetry.Metrics) *psgateway.Gateway {
	lists := names.Load()
	limits := p.cfg.Pseudonymization.Gateway
	g := &gatewayProtection{store: psstore.New(psstore.Options{
		DB: p.gatewayDB, Keys: p.keys, Lists: lists, Logger: p.logger, DataKeyTTL: time.Duration(p.cfg.Cache.DataKeyTTL),
	})}
	o := psgateway.Options{
		Store: psgateway.Database(g.store), Lists: lists, PolicyTTL: time.Duration(p.cfg.Cache.PrincipalTTL),
		Counted:        m.PseudonymizationRecognizerCache,
		ProtectTimeout: time.Duration(limits.ProtectTimeout),
		MaxCharacters:  limits.MaxCharacters,
		MaxNewValues:   limits.MaxNewValues,
		Concurrency:    limits.RecognizerConcurrency,
		CacheBytes:     limits.RecognizerCache,
	}
	if p.recognizer != nil {
		o.Recognizer = p.recognizer.client
	}
	g.gw = psgateway.New(o)
	g.out = p.newExport(g.store, m)
	p.protection = g
	return g.gw
}

// gatewayProtection is what the protection of calls keeps in memory: the notifications of the database reach both.
type gatewayProtection struct {
	gw    *psgateway.Gateway
	store *psstore.Store
	out   *psexport.Exporter // of the text of protected calls
}

// recognizerProbeEvery is the time between two probes of the recognizer.
const recognizerProbeEvery = 30 * time.Second

// recognizerParts is what a process with a recognizer holds of it. The recognizer is not a readiness check: only
// protected accounts depend on it, so its state is a metric and a log line.
type recognizerParts struct {
	client *recognizer.Client
	logger *slog.Logger
	up     atomic.Bool
}

// setupRecognizer builds the client of the recognizer for a process with the gateway or the admin role and a
// configured address. Otherwise it does nothing: no client, no probe, no instrument. metrics gives the meter
// once it exists.
func (p *process) setupRecognizer(metrics func() *telemetry.Metrics) error {
	cfg := p.cfg.Pseudonymization.Recognizer
	if cfg.URL == nil || !p.roles.Has(config.RoleGateway) && !p.roles.Has(config.RoleAdmin) {
		return nil
	}
	transport, err := p.guard.Recognizer(egress.RecognizerOptions{
		Roots: cfg.TLS.RootCAs, Certificate: cfg.TLS.Certificate, LocalNetworks: cfg.Networks,
	})
	if err != nil {
		return err
	}
	r := &recognizerParts{logger: p.logger}
	r.client = recognizer.New(recognizer.Options{
		Transport: transport, Address: cfg.URL, RequestTimeout: time.Duration(cfg.RequestTimeout),
		MaxRequestBytes: cfg.MaxRequestBytes, ModelDigest: cfg.ModelDigest, Logger: p.logger,
		Observe: func(outcome string, d time.Duration) { metrics().ObserveRecognizerRequest(outcome, d) },
	})
	p.recognizer = r
	p.sources.Recognizer = func() telemetry.RecognizerStats { return telemetry.RecognizerStats{Up: r.up.Load()} }
	return nil
}

// probe asks the recognizer for its description at start and every 30 s until ctx ends, and writes one line at
// each change of the answer: available, or unavailable with its outcome.
func (r *recognizerParts) probe(ctx context.Context) {
	t := time.NewTicker(recognizerProbeEvery)
	defer t.Stop()
	last := ""
	for {
		info, err := r.client.Info(ctx)
		if ctx.Err() != nil {
			return
		}
		outcome := recognizer.Outcome(err)
		r.up.Store(err == nil) // before the line: who reads it finds the metric in step
		switch {
		case outcome == last:
		case err == nil:
			r.logger.Info("recognizer available", "model", info.Model.Name, "model_digest", info.Model.Digest, "contract", info.Contract)
		default:
			r.logger.Warn("recognizer unavailable", "outcome", outcome)
		}
		last = outcome
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
