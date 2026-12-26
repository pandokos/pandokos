package authn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// ExpiringWithin is how long before its end an authority of an issuer counts as expiring.
const ExpiringWithin = 30 * 24 * time.Hour

const (
	authorityWatchInterval = time.Hour
	authorityWatchRetry    = time.Minute
	authorityWatchTimeout  = 30 * time.Second
)

// AuthorityCounts are numbers of enabled issuers: those with at least one authority near its end, and those with at
// least one that ended. An issuer that has both is in both.
type AuthorityCounts struct{ Expiring, Expired int64 }

// AuthorityStats is what the last pass of an AuthorityWatch found.
type AuthorityStats struct{ Platform, Organization AuthorityCounts }

// AuthorityWatch is the job of the worker role that counts the issuers whose certificate authorities expire: an
// expired authority refuses every token bound to a certificate it signed. It knows numbers only, never whose an
// issuer is.
type AuthorityWatch struct {
	DB       *store.DB // the worker pool
	Logger   *slog.Logger
	Interval time.Duration    // an hour when zero
	Now      func() time.Time // time.Now when nil

	last atomic.Pointer[AuthorityStats]
}

// Stats returns the numbers of the last pass that succeeded; ok is false before the first.
func (w *AuthorityWatch) Stats() (s AuthorityStats, ok bool) {
	if last := w.last.Load(); last != nil {
		return *last, true
	}
	return AuthorityStats{}, false
}

// Run passes at once and then every Interval until ctx ends; after a failure it tries again within a minute.
func (w *AuthorityWatch) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = authorityWatchInterval
	}
	for {
		wait := interval
		if err := w.Pass(ctx); err != nil && ctx.Err() == nil {
			w.Logger.Warn("issuer authority check failing", "error_class", authorityWatchClass(err))
			wait = min(interval, authorityWatchRetry)
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Pass reads the authorities once, keeps the numbers and logs them when one is not zero.
func (w *AuthorityWatch) Pass(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, authorityWatchTimeout)
	defer cancel()
	var rows []queries.ListIssuerAuthorityBundlesRow
	if err := w.DB.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListIssuerAuthorityBundles(c)
		return err
	}); err != nil {
		return fmt.Errorf("authn: read the authorities of the issuers: %w", err)
	}
	now := time.Now()
	if w.Now != nil {
		now = w.Now()
	}
	var s AuthorityStats
	for _, r := range rows {
		counts := &s.Organization
		if r.Scope == "platform" {
			counts = &s.Platform
		}
		expiring, expired := authorityStates(r.Bundle, now)
		if expiring {
			counts.Expiring++
		}
		if expired {
			counts.Expired++
		}
	}
	w.last.Store(&s)
	if s != (AuthorityStats{}) {
		w.Logger.Warn("issuer authorities near expiry", "platform_expiring", s.Platform.Expiring, "platform_expired", s.Platform.Expired,
			"organization_expiring", s.Organization.Expiring, "organization_expired", s.Organization.Expired)
	}
	return nil
}

// authorityStates says whether a bundle has an authority that ends within ExpiringWithin and whether it has one that
// ended. A bundle that cannot be read verifies nothing, as one that ended: it is expired.
func authorityStates(bundle string, now time.Time) (expiring, expired bool) {
	certs, err := LoadAuthorities(bundle)
	if err != nil {
		return false, true
	}
	for _, c := range certs {
		switch {
		case !now.Before(c.NotAfter):
			expired = true
		case !c.NotAfter.After(now.Add(ExpiringWithin)):
			expiring = true
		}
	}
	return expiring, expired
}

func authorityWatchClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case store.IsUnavailable(err):
		return "unavailable"
	case store.SQLState(err) != "":
		return "database"
	}
	return "other"
}
