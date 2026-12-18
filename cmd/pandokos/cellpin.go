package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// The pin of a cell at run time (sprint 8.3, sections 5.1 and 5.2): the line that says the tier, the count of
// tenants and organizations outside the pin at start and the job that repeats it, the readiness check, the source of M77 and the callback
// that counts and says what the pin refused.

const (
	// cellCheckEvery is the interval of the job cell-pin-check.
	cellCheckEvery = 60 * time.Second
	// cellRefusalLogEvery limits the line "tenant refused by the cell pin" for each guard.
	cellRefusalLogEvery = time.Minute
	// cellCheckTimeout bounds one count.
	cellCheckTimeout = 10 * time.Second

	// cellCheckIntervalVar is the test-only variable that shortens cellCheckEvery (a Go duration), as
	// PANDOKOS_TEST_REFRESH_DELAY shortens the first price refresh. It is not a configuration key.
	cellCheckIntervalVar = "PANDOKOS_TEST_CELL_CHECK_INTERVAL"
)

// errCellNotReady is what the readiness check answers while the database of a pinned cell holds something outside
// the pin.
var errCellNotReady = errors.New("the database holds tenants or organizations outside the pin")

// cellPin is the pin of one process. Its zero Pin is a pool cell: nothing here does anything then, except the line
// that says so.
type cellPin struct {
	cfg    *config.Config
	logger *slog.Logger
	every  time.Duration
	// pin is the pin of the configuration until start, then the one the pools resolved.
	pin tenant.Pin

	others  atomic.Int64 // the last count of tenants and organizations outside the pin
	counted atomic.Bool  // whether there is one
	metrics atomic.Pointer[telemetry.Metrics]

	mu      sync.Mutex
	lastSay map[string]time.Time // the guards whose refusal was last written
}

func newCellPin(cfg *config.Config, logger *slog.Logger, environ []string) *cellPin {
	c := &cellPin{cfg: cfg, logger: logger, pin: cfg.Pin(), every: cellCheckEvery, lastSay: map[string]time.Time{}}
	for i := len(environ) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(environ[i], cellCheckIntervalVar+"="); ok {
			if d, err := time.ParseDuration(v); err == nil && d > 0 {
				c.every = d
			}
			break
		}
	}
	return c
}

// pinned reports whether the cell serves one organization or one tenant.
func (c *cellPin) pinned() bool { return c.pin.Pinned() }

// tier is "silo" for a pinned cell and "pool" for any other.
func (c *cellPin) tier() string {
	if c.pinned() {
		return "silo"
	}
	return "pool"
}

// refused is the OnPinRefusal of the pools, the authenticator and the administration server: it counts the
// refusal (M76) and writes the line, at most once a minute for each guard. No tenant is named (ADR 0055).
func (c *cellPin) refused(guard string) {
	if m := c.metrics.Load(); m != nil {
		m.ObserveCellRefusal(guard)
	}
	c.mu.Lock()
	say := time.Since(c.lastSay[guard]) >= cellRefusalLogEvery
	if say {
		c.lastSay[guard] = time.Now()
	}
	c.mu.Unlock()
	if say {
		c.logger.Warn("tenant refused by the cell pin", "guard", guard)
	}
}

// legacyToken is the OnLegacyToken of the authenticators: it counts a token served by the path of v0.4 (M81).
func (p *process) legacyToken() {
	if m := p.cell.metrics.Load(); m != nil {
		m.LegacyToken()
	}
}

// start says the tier and, in a pinned cell, counts what is outside the pin: more than zero is the line
// "pinned cell holds other tenants" and false. A pin of a tenant is the deprecated one: the line says so, and
// names the organization the tenant resolved to, or that there is none. It runs after the schema check and the
// resolution of the pin, before a listener opens and before a job is registered.
func (c *cellPin) start(ctx context.Context, db *store.DB) (ok bool, err error) {
	c.pin = db.Pin()
	if c.cfg.Tenancy.PinnedTenant != "" && c.cfg.Tenancy.PinnedOrganization == "" {
		switch c.pin.Kind() {
		case tenant.PinOrganization:
			c.logger.Warn(deprecatedPin, "organization", c.pin.Organization().String())
		default:
			c.logger.Warn(deprecatedPin)
			c.logger.Warn("pinned tenant has no organization in this database")
		}
	}
	if c.pin.Kind() == tenant.PinOrganization {
		c.logger.Info("cell tier", "tier", c.tier(), "cell", c.cfg.Tenancy.CellName, "organization", c.pin.Organization().String())
	} else {
		c.logger.Info("cell tier", "tier", c.tier(), "cell", c.cfg.Tenancy.CellName)
	}
	if !c.pinned() {
		return true, nil
	}
	n, err := c.count(ctx, db)
	if err != nil {
		return false, err
	}
	return n == 0, nil
}

// deprecatedPin is the line that says that tenancy.pinned_tenant is on its way out.
const deprecatedPin = "tenancy.pinned_tenant is deprecated: set tenancy.pinned_organization"

// count asks the database how many tenants and organizations it holds outside the pin, keeps the answer for the
// readiness check and the gauge, and writes the line when there are some.
func (c *cellPin) count(ctx context.Context, db *store.DB) (int64, error) {
	qctx, cancel := context.WithTimeout(ctx, cellCheckTimeout)
	defer cancel()
	n, err := db.CellOutside(qctx)
	if err != nil {
		return 0, err
	}
	c.others.Store(n)
	c.counted.Store(true)
	if n > 0 {
		c.logger.Error("pinned cell holds other tenants", "other_tenants", n)
	}
	return n, nil
}

// run is the job cell-pin-check: the count again at each interval. A database error keeps the last verdict.
func (c *cellPin) run(db *store.DB) func(ctx context.Context) {
	return func(ctx context.Context) {
		t := time.NewTicker(c.every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, err := c.count(ctx, db); err != nil && ctx.Err() == nil {
					c.logger.Debug("cell pin check failed", "error", err.Error())
				}
			}
		}
	}
}

// ready is the readiness check "cell": it fails while the last count is above zero.
func (c *cellPin) ready(context.Context) error {
	if c.others.Load() > 0 {
		return errCellNotReady
	}
	return nil
}

// source is M77: the last count; absent in a pool cell and before the first count.
func (c *cellPin) source() func() (int64, bool) {
	if !c.pinned() {
		return nil
	}
	return func() (int64, bool) { return c.others.Load(), c.counted.Load() }
}

// printTier writes the tier of a configuration, for config check, when the cell is pinned. The database is not
// asked: a pin of a tenant is shown as the deprecated one.
func printTier(w io.Writer, cfg *config.Config) {
	pin := cfg.Pin()
	if !pin.Pinned() {
		return
	}
	name := cfg.Tenancy.CellName
	if name == "" {
		name = "unnamed"
	}
	if pin.Kind() == tenant.PinOrganization {
		fmt.Fprintf(w, "tier: silo (cell %s, organization %s)\n", name, pin.Organization())
		return
	}
	fmt.Fprintf(w, "tier: silo (cell %s, tenant %s, deprecated)\n", name, pin.ID())
	fmt.Fprintln(w, deprecatedPin)
}
