package main

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psexport"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// setupProtection builds the protection of the calls of the gateway: one for the process, on the pool of the
// gateway role.
func (p *process) setupProtection(m *telemetry.Metrics) *psgateway.Gateway {
	limits := p.cfg.Pseudonymization.Gateway
	g := &gatewayProtection{store: psstore.New(psstore.Options{
		DB: p.gatewayDB, Keys: p.keys, Logger: p.logger, DataKeyTTL: time.Duration(p.cfg.Cache.DataKeyTTL),
	})}
	o := psgateway.Options{
		Store: psgateway.Database(g.store), PolicyTTL: time.Duration(p.cfg.Cache.PrincipalTTL),
		ProtectTimeout: time.Duration(limits.ProtectTimeout),
		MaxCharacters:  limits.MaxCharacters,
		MaxNewValues:   limits.MaxNewValues,
	}
	if p.recognizer != nil {
		o.Recognizer, o.Asks = p.recognizer.client, p.recognizer.asks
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
	asks   *psgateway.Recognizer // how the gateway and the direct API ask it: one for the process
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
		MaxRequestBytes: cfg.MaxRequestBytes, Digest: cfg.Digest, Logger: p.logger,
		Observe: func(outcome string, d time.Duration) { metrics().ObserveRecognizerRequest(outcome, d) },
	})
	limits := p.cfg.Pseudonymization.Gateway
	r.asks = psgateway.NewRecognizer(psgateway.RecognizerOptions{Client: r.client,
		Concurrency: limits.RecognizerConcurrency, CacheBytes: limits.RecognizerCache,
		Counted: func(hits, misses int) { metrics().PseudonymizationRecognizerCache(hits, misses) },
		Judged: func(m recognizer.Mark, v recognizer.Verdict) {
			metrics().PseudonymizationVerdict(m.String(), v.String())
		},
	})
	p.recognizer = r
	p.sources.Recognizer = func() telemetry.RecognizerStats { return telemetry.RecognizerStats{Up: r.up.Load()} }
	return nil
}

// probe reads the catalogue of the recognizer, which the client holds, at start and every 30 s until ctx ends. It
// writes one line at each change of the outcome: available, or unavailable with its outcome; and one when another
// recognizer than the last one read answers.
func (r *recognizerParts) probe(ctx context.Context) {
	t := time.NewTicker(recognizerProbeEvery)
	defer t.Stop()
	last, digest := "", ""
	for {
		catalogue, err := r.client.Info(ctx)
		if ctx.Err() != nil {
			return
		}
		outcome := recognizer.Outcome(err)
		r.up.Store(err == nil) // before the line: who reads it finds the metric in step
		switch {
		case outcome == last:
		case err == nil:
			r.logger.Info("recognizer available", "model", catalogue.Model.Name, "digest", catalogue.Digest, "contract", catalogue.Contract)
		default:
			r.logger.Warn("recognizer unavailable", "outcome", outcome)
		}
		last = outcome
		if err == nil {
			if digest != "" && digest != catalogue.Digest {
				r.logger.Warn("recognizer changed", "previous_digest", digest, "digest", catalogue.Digest)
			}
			digest = catalogue.Digest
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
