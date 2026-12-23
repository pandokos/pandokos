package main

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/telemetry"
)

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
