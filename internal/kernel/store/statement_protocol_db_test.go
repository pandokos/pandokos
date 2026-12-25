package store_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/dbtest"
)

const (
	setLocal    = "SELECT pg_catalog.set_config($1, $2, true)"
	readSetting = "SELECT COALESCE(pg_catalog.current_setting($1, true), '')"
)

// These two tests hold the behaviour of PostgreSQL, of PgBouncer and of the driver on which a transaction of one
// statement stands: the setting of the tenant and the statement in one write that ends with one Sync, with no BEGIN.
// They use the driver alone, so that they say which of the three changed when one does.

// TestFailedSettingSkipsStatement: when a setting fails, the server does not run what follows it in the same write.
// A sequence says whether the statement ran: what nextval does is not undone by a rollback.
func TestFailedSettingSkipsStatement(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, _ := seed(t, d)
		mustExec(t, d, "CREATE SEQUENCE pandokos.zz_ran")
		mustExec(t, d, "GRANT USAGE ON SEQUENCE pandokos.zz_ran TO pandokos_admin")
		super := d.Super(t)
		ran := func() (n int64) {
			t.Helper()
			if err := super.QueryRow(ctx(t), "SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM pandokos.zz_ran").Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		conn := d.Connect(t, "admin")
		send := func(settings [][2]string) error {
			b := &pgx.Batch{}
			for _, s := range settings {
				b.Queue(setLocal, s[0], s[1])
			}
			b.Queue("INSERT INTO pandokos.service_account (tenant_id, name) SELECT $1::uuid, 'ran-' || pg_catalog.nextval('pandokos.zz_ran')", a.String())
			return conn.SendBatch(ctx(t), b).Close()
		}
		check := func(what string, wantRan int64) {
			t.Helper()
			if got := conn.PgConn().TxStatus(); got != 'I' {
				t.Errorf("%s: the connection is in state %q, want idle", what, got)
			}
			if n := ran(); n != wantRan {
				t.Errorf("%s: the statement ran %d times in all, want %d", what, n, wantRan)
			}
			var got string
			if err := conn.QueryRow(ctx(t), readSetting, "app.tenant_id").Scan(&got); err != nil || got != "" {
				t.Errorf("%s: the next statement reads the setting %q, %v", what, got, err)
			}
		}

		if err := send([][2]string{{"app.tenant_id", a.String()}}); err != nil {
			t.Fatalf("the write with a good setting: %v", err)
		}
		check("a good setting", 1)
		for name, settings := range map[string][][2]string{
			"the only setting fails":   {{"not a name", "x"}},
			"the first setting fails":  {{"not a name", "x"}, {"app.tenant_id", a.String()}},
			"the second setting fails": {{"app.tenant_id", a.String()}, {"not a name", "x"}},
		} {
			for range 50 {
				if err := send(settings); sqlstate(err) != "42704" {
					t.Fatalf("%s: %v, want SQLSTATE 42704", name, err)
				}
			}
			check(name, 1)
		}
	})
}

// TestImplicitTransactionEndsAtSync: the setting and the statement are in one transaction, it is committed at the
// Sync, or rolled back when a part failed, and the setting ends with it. Through the pooler 16 clients share 4
// connections of the server, so that a setting that stayed would be read by another client.
func TestImplicitTransactionEndsAtSync(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, b := seed(t, d)
		super := d.Super(t)
		const clients, rounds = 16, 60
		conns := make([]*pgx.Conn, clients)
		for i := range conns {
			conns[i] = d.Connect(t, "admin")
		}
		var wg sync.WaitGroup
		for i, conn := range conns {
			wg.Add(1)
			go func() {
				defer wg.Done()
				id := a
				if i%2 == 1 {
					id = b
				}
				for n := range rounds {
					if err := oneRound(ctx(t), conn, id.String(), fmt.Sprintf("sync-%d-%d", i, n), n%3 == 2); err != nil {
						t.Errorf("client %d, round %d: %v", i, n, err)
						return
					}
				}
			}()
		}
		wg.Wait()
		var na, nb, other int
		if err := super.QueryRow(ctx(t), `SELECT count(*) FILTER (WHERE tenant_id = $1::uuid), count(*) FILTER (WHERE tenant_id = $2::uuid),
			count(*) FILTER (WHERE name LIKE 'sync-%-2') FROM pandokos.service_account WHERE name LIKE 'sync-%'`, a.String(), b.String()).Scan(&na, &nb, &other); err != nil {
			t.Fatal(err)
		}
		if want := clients / 2 * rounds * 2 / 3; na != want || nb != want || other != 0 {
			t.Errorf("rows of the two tenants: %d and %d, want %d each; %d rows of rounds that failed", na, nb, want, other)
		}
	})
}

// oneRound sends the setting and an insert that reads the setting, which fails after it wrote when fail is set, then a
// statement with no setting, and checks what each of them saw.
func oneRound(c context.Context, conn *pgx.Conn, id, name string, fail bool) error {
	b := &pgx.Batch{}
	b.Queue(setLocal+", pg_catalog.pg_current_xact_id()::text", "app.tenant_id", id)
	b.Queue(`WITH w AS (INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, $2) RETURNING name)
		SELECT pg_catalog.current_setting('app.tenant_id', true), pg_catalog.pg_current_xact_id()::text, 1 / (pg_catalog.length(name) * $3::int) FROM w`, id, name, map[bool]int{false: 1, true: 0}[fail])
	br := conn.SendBatch(c, b)
	var set, setXID, seen, xid string
	var one int
	if err := br.QueryRow().Scan(&set, &setXID); err != nil {
		return fmt.Errorf("the setting: %w", err)
	}
	err := br.QueryRow().Scan(&seen, &xid, &one)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	switch {
	case fail && sqlstate(err) != "22012":
		return fmt.Errorf("the failing statement: %w", err)
	case !fail && err != nil:
		return fmt.Errorf("the statement: %w", err)
	case !fail && (seen != id || xid != setXID):
		return fmt.Errorf("the statement saw the tenant %q in transaction %s, want %q in %s", seen, xid, id, setXID)
	}
	if s := conn.PgConn().TxStatus(); s != 'I' {
		return fmt.Errorf("the connection is in state %q after the Sync", s)
	}
	var after, afterXID string
	if err := conn.QueryRow(c, readSetting+", pg_catalog.pg_current_xact_id()::text", "app.tenant_id").Scan(&after, &afterXID); err != nil {
		return err
	}
	if after != "" || afterXID == setXID {
		return fmt.Errorf("after the Sync the setting is %q and the transaction %s, that of the setting was %s", after, afterXID, setXID)
	}
	return nil
}
