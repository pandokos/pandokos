//go:build load

package load_test

// event-relay: the claim of the relay over many destinations, the delivery to fifty tenants when the receiver of one
// is slow, and the retention of a long event log.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/load/hist"
	"github.com/pandokos/pandokos/test/load/report"
)

const (
	claimDestinations = 10_000
	claimRuns         = 20
	// tenantDestinations is how many destinations a tenant may have.
	tenantDestinations = 8
	// claimSize is what the relay asks for when the four slots of its default are free.
	claimSize     = 4
	relayTenants  = 50
	relayRate     = 20 // events a second for each tenant
	relayDuration = 3 * time.Minute
	slowReceiver  = 5 * time.Second
	eventRows     = 1_000_000
	eventsLimit   = 15 * time.Minute
)

func eventRelay(t *testing.T, x *experiment) {
	ctx := limit(t, eventsLimit)
	for _, part := range []struct {
		name string
		run  func(context.Context, *testing.T, *experiment)
	}{{"claim", relayClaim(1)}, {"claim-several-destinations", relayClaim(tenantDestinations)},
		{"all-receivers-fast", relayDelivery(false)}, {"slow-receiver", relayDelivery(true)}, {"retention", relayRetention}} {
		if ctx.Err() != nil {
			t.Logf("%s was not run: the limit of the experiment passed", part.name)
			continue
		}
		t.Run(part.name, func(t *testing.T) { part.run(ctx, t, x) })
	}
}

var errRollback = errors.New("rolled back")

// claimStates are the states that a claim is timed in, one after the other: what each changes in the one before.
var claimStates = []struct{ name, change string }{
	{"all due", ""},
	{"none due", "UPDATE pandokos.event_destination SET next_attempt_at = now() + interval '1 hour'"},
	// The state of most destinations at most times: due, with every event received.
	{"nothing new", "UPDATE pandokos.event_destination SET next_attempt_at = now(), cursor_seq = 1"},
	// Ten tenants have an event for one destination, and those were claimed last: the walk comes to them after the others.
	{"few due", `WITH d AS (UPDATE pandokos.event_destination SET cursor_seq = 0
			WHERE id IN (SELECT md5('destination-' || g || '-1')::uuid FROM generate_series(1, 10) g) RETURNING id)
		UPDATE pandokos.event_destination_directory SET claimed_at = now() WHERE destination_id IN (SELECT id FROM d)`},
}

// relayClaim times the claim of the product over many destinations, perTenant for each tenant. Each claim is rolled
// back, so that the next one finds the same destinations.
func relayClaim(perTenant int) func(context.Context, *testing.T, *experiment) {
	return func(ctx context.Context, t *testing.T, x *experiment) { claimDestinationsOf(ctx, t, x, perTenant) }
}

func claimDestinationsOf(ctx context.Context, t *testing.T, x *experiment, perTenant int) {
	t.Helper()
	n := claimDestinations
	if x.short {
		n /= 10
	}
	tenants := n / perTenant
	w := x.world(t, worldOptions{})
	template := w.plainTenants(t, "claim-template", 1)[0]
	w.proc.Stop(t)
	w.proc = nil
	conn := w.db.Super(t)
	triggersOff(ctx, t, conn)
	err := x.seed(ctx, t, conn, "claim_tenants.sql", tenants, 1000, []any{template.id})
	if err == nil {
		err = x.seed(ctx, t, conn, "claim_streams.sql", tenants, 1000, nil)
	}
	if err == nil {
		err = x.seed(ctx, t, conn, "claim_destinations.sql", tenants, 1000, nil, perTenant)
	}
	db := w.db.Open(t, store.RoleWorker)
	for _, state := range claimStates {
		rec := x.record(t, "claim, "+state.name, fmt.Sprintf("%d destinations of %d tenants", tenants*perTenant, tenants), nil)
		if err == nil && state.change != "" {
			_, err = conn.Exec(ctx, state.change)
		}
		if err == nil {
			_, err = conn.Exec(ctx, "VACUUM ANALYZE pandokos.event_destination, pandokos.event_destination_directory, pandokos.outbox_stream")
		}
		if rec.check(ctx, t, "seed", eventsLimit, err) {
			claims(ctx, t, rec, db)
		}
		rec.done(t)
	}
}

func claims(ctx context.Context, t *testing.T, rec *record, db *store.DB) {
	t.Helper()
	h := &hist.Hist{}
	claimed := 0
	for range claimRuns {
		begun := time.Now()
		err := db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
			rows, err := queries.New(tx).ClaimOutboxDestinations(ctx, queries.ClaimOutboxDestinationsParams{Token: newUUID(t), LeaseSeconds: 60, Max: claimSize})
			if err != nil {
				return err
			}
			claimed = len(rows)
			h.Record(time.Since(begun))
			return errRollback
		})
		if errors.Is(err, errRollback) {
			err = nil
		}
		if !rec.check(ctx, t, "claim", eventsLimit, err) {
			return
		}
	}
	rec.latency("claim", h)
	rec.figure("destinations claimed", float64(claimed), "destinations")
	rec.figure("claim, p50", float64(h.Quantile(0.5))/float64(time.Millisecond), "ms")
	rec.figure("claim, highest", float64(h.Max())/float64(time.Millisecond), "ms")
}

func newUUID(t *testing.T) string {
	t.Helper()
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// oldest is, for each destination, the age of the oldest event it has not been given.
const oldest = `SELECT d.tenant_id::text, COALESCE(EXTRACT(EPOCH FROM now() - e.recorded_at), 0)::double precision
	FROM pandokos.event_destination d
	LEFT JOIN LATERAL (SELECT o.recorded_at FROM pandokos.outbox_event o WHERE o.tenant_id = d.tenant_id AND o.seq > d.cursor_seq ORDER BY o.seq LIMIT 1) e ON true`

// relayDelivery writes events for fifty tenants, each with a destination, and follows the age of the oldest event not
// delivered. With slow, the receiver of the first tenant takes five seconds for each request, and the figures are of
// the other tenants; without it, the same load shows what the relay does when no receiver is slow.
func relayDelivery(slow bool) func(context.Context, *testing.T, *experiment) {
	return func(ctx context.Context, t *testing.T, x *experiment) { deliverEvents(ctx, t, x, slow) }
}

func deliverEvents(ctx context.Context, t *testing.T, x *experiment, slow bool) {
	t.Helper()
	duration := relayDuration
	if x.short {
		duration = 20 * time.Second
	}
	rcv := newReceiver(t, slowReceiver)
	w := x.world(t, worldOptions{env: []string{receiverEnv}})
	tenants := w.plainTenants(t, "relay", relayTenants)
	ids := make([]tenant.ID, len(tenants))
	for i, tn := range tenants {
		path := "/fast"
		if i == 0 && slow {
			path = "/slow"
		}
		w.cli(t, tn.keyFile, "event-destination", "create", "--tenant", tn.id, "--url", rcv.url+path, "load")
		var err error
		if ids[i], err = tenant.ParseID(tn.id); err != nil {
			t.Fatal(err)
		}
	}
	conn := w.db.Super(t)
	variant := "every receiver fast"
	if slow {
		variant = "one receiver of 5 s"
	}
	rec := x.record(t, variant, fmt.Sprintf("%d tenants, %d events a second each for %v", relayTenants, relayRate, duration), nil,
		report.Named{Name: "pandokos", PID: w.proc.Pid()})
	defer rec.done(t)

	// The events are those of usage records, written by the ledger writer of the product.
	events := relayTenants * relayRate * int(duration/time.Second)
	writer := w.writer(t, w.db.OpenSized(t, store.RoleGateway, 4), events, 500, 100*time.Millisecond)
	go writer.Run(ctx)
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		writer.Close(c)
	}()
	// The service account of a record is not looked up: any identifier serves.
	account := newUUID(t)
	highest := map[string]float64{}
	begun := time.Now()
	tick := time.NewTicker(time.Second / relayRate)
	defer tick.Stop()
	sampled := time.Time{}
	for time.Since(begun) < duration && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
		for _, id := range ids {
			if writer.Admit(id) == nil {
				writer.Record(usageRecord(t, id, account))
			}
		}
		if time.Since(sampled) >= time.Second {
			sampled = time.Now()
			if !rec.check(ctx, t, "ages", eventsLimit, sampleAges(ctx, conn, highest)) {
				break
			}
		}
	}
	if ctx.Err() != nil {
		rec.check(ctx, t, "delivery", eventsLimit, nil)
	}
	var others []float64
	for id, age := range highest {
		if id != tenants[0].id || !slow {
			others = append(others, age)
		}
	}
	slices.Sort(others)
	if len(others) == 0 {
		return
	}
	stats := writer.Stats()
	rec.figure("events written", float64(stats.Written), "events")
	rec.figure("records refused by the writer or the database", float64(stats.Refused+stats.Rejected), "records")
	rec.figure("requests to the fast receivers", float64(rcv.fast.Load()), "requests")
	rec.figure("oldest event not delivered of a tenant with a fast receiver, highest seen", others[len(others)-1], "s")
	rec.figure("oldest event not delivered of a tenant with a fast receiver, median of the tenants", others[len(others)/2], "s")
	if slow {
		rec.figure("oldest event not delivered of the slow tenant, highest seen", highest[tenants[0].id], "s")
	}
}

func sampleAges(ctx context.Context, conn *pgx.Conn, highest map[string]float64) error {
	rows, err := conn.Query(ctx, oldest)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var age float64
		if err := rows.Scan(&id, &age); err != nil {
			return err
		}
		highest[id] = max(highest[id], age)
	}
	return rows.Err()
}

// relayRetention removes the older half of a long event log by the janitor of the product.
func relayRetention(ctx context.Context, t *testing.T, x *experiment) {
	n := x.rows(t, eventRows)
	w := x.world(t, worldOptions{})
	tn := w.plainTenants(t, "retention", 1)[0]
	w.proc.Stop(t)
	w.proc = nil
	conn := w.db.Super(t)
	rec := x.record(t, "retention of half the log", fmt.Sprintf("%d events", n), map[string]string{"events.retention": "24h"})
	defer rec.done(t)
	triggersOff(ctx, t, conn)
	err := x.seed(ctx, t, conn, "event_log.sql", n, 100_000, []any{tn.id}, n/2)
	if err == nil {
		_, err = conn.Exec(ctx, "INSERT INTO pandokos.outbox_stream (tenant_id, last_seq) VALUES ($1::uuid, $2) ON CONFLICT (tenant_id) DO UPDATE SET last_seq = $2", tn.id, n)
	}
	if err == nil {
		_, err = conn.Exec(ctx, "ANALYZE pandokos.outbox_event")
	}
	if !rec.check(ctx, t, "seed", eventsLimit, err) {
		return
	}
	janitor := &outbox.Janitor{DB: w.db.Open(t, store.RoleWorker), Retention: 24 * time.Hour}
	// A pass gives a tenant 30 s: passes are made until the old half is gone.
	begun := time.Now()
	passes := 0
	for janitor.Stats().Events < uint64(n/2) {
		err := janitor.Pass(ctx)
		passes++
		if !rec.check(ctx, t, "retention", eventsLimit, err) {
			rec.figure("events removed before the limit", float64(janitor.Stats().Events), "events")
			return
		}
	}
	took := time.Since(begun)
	rec.figure("events removed", float64(janitor.Stats().Events), "events")
	rec.figure("events removed a second", float64(janitor.Stats().Events)/took.Seconds(), "rows/s")
	rec.figure("time", took.Seconds(), "s")
	rec.figure("passes", float64(passes), "passes")
}
