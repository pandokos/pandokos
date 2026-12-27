package store_test

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// scopes runs a function in each kind of transaction, as a transaction and as a transaction of one statement.
type scopes struct {
	name        string
	transaction func(c context.Context, fn func(context.Context, store.Statement) error) error
	statement   func(c context.Context, fn func(context.Context, store.Statement) error) error
}

func scopesOf(db *store.DB, org organization.ID, tenants ...tenant.ID) []scopes {
	asTx := func(fn func(context.Context, store.Statement) error) func(context.Context, store.Tx) error {
		return func(c context.Context, tx store.Tx) error { return fn(c, tx) }
	}
	type run = func(context.Context, store.Statement) error
	out := []scopes{
		{"unscoped", func(c context.Context, fn run) error { return db.Unscoped(c, asTx(fn)) }, func(c context.Context, fn run) error { return db.UnscopedStatement(c, fn) }},
		{"platform", func(c context.Context, fn run) error { return db.Platform(c, asTx(fn)) }, func(c context.Context, fn run) error { return db.PlatformStatement(c, fn) }},
		{"organization", func(c context.Context, fn run) error { return db.WithOrganization(c, org, asTx(fn)) }, func(c context.Context, fn run) error { return db.OrganizationStatement(c, org, fn) }},
	}
	for i, id := range tenants {
		out = append(out, scopes{fmt.Sprintf("tenant %d", i), func(c context.Context, fn run) error { return db.WithTenant(c, id, asTx(fn)) },
			func(c context.Context, fn run) error { return db.TenantStatement(c, id, fn) }})
	}
	return out
}

// tap records what the client of a pool writes to its connections.
type tap struct {
	mu     sync.Mutex
	writes [][]byte
}

type tapped struct {
	net.Conn
	tap *tap
}

func (c tapped) Write(b []byte) (int, error) {
	c.tap.mu.Lock()
	c.tap.writes = append(c.tap.writes, slices.Clone(b))
	c.tap.mu.Unlock()
	return c.Conn.Write(b)
}

func (p *tap) all() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.writes)
}

func (p *tap) dial(c context.Context, network, addr string) (net.Conn, error) {
	conn, err := (&net.Dialer{}).DialContext(c, network, addr)
	if err != nil {
		return nil, err
	}
	return tapped{conn, p}, nil
}

// openThrough opens a pool whose connections pass the proxy (when not nil) and are recorded.
func openThrough(t *testing.T, d *dbtest.Database, role store.Role, size int, proxy *valkeytest.Proxy, edit func(*pgxpool.Config)) (*store.DB, *tap) {
	t.Helper()
	o := d.ConnOptions(string(role))
	if proxy != nil {
		host, port, err := net.SplitHostPort(proxy.Addr())
		if err != nil {
			t.Fatal(err)
		}
		o.Host = host
		if o.Port, err = strconv.Atoi(port); err != nil {
			t.Fatal(err)
		}
	}
	p := &tap{}
	db, err := store.OpenWith(store.Options{Conn: o, Role: role, MaxConns: size, Migrations: realSet(t)}, func(pc *pgxpool.Config) {
		pc.ConnConfig.DialFunc = p.dial
		if edit != nil {
			edit(pc)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db, p
}

func proxyOf(t *testing.T, d *dbtest.Database) *valkeytest.Proxy {
	t.Helper()
	return valkeytest.NewProxy(t, net.JoinHostPort(d.Host, strconv.Itoa(d.Port)))
}

const insertAccount = "INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, $2)"

func insertOf(id tenant.ID, name string) func(context.Context, store.Statement) error {
	return func(c context.Context, q store.Statement) error {
		_, err := q.Exec(c, insertAccount, id.String(), name)
		return err
	}
}

// accountTenant returns the tenant of the account with the name, or "" when there is none.
func accountTenant(t *testing.T, conn *pgx.Conn, name string) string {
	t.Helper()
	var id string
	if err := conn.QueryRow(ctx(t), "SELECT COALESCE((SELECT tenant_id::text FROM pandokos.service_account WHERE name = $1), '')", name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// strs reads the text column of every row.
func strs(c context.Context, q store.Statement, sql string, args ...any) ([]string, error) {
	rows, err := q.Query(c, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

const everythingVisible = `SELECT 'account ' || name FROM pandokos.service_account UNION ALL SELECT 'tenant ' || name FROM pandokos.tenant
	UNION ALL SELECT 'organization ' || name FROM pandokos.organization ORDER BY 1`

// TestStatementStaysInItsTenant: each kind of transaction of one statement reads what its twin reads and no row of
// another tenant; a write lands in its tenant, and one that names another tenant is refused and leaves nothing.
func TestStatementStaysInItsTenant(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, b := seed(t, d)
		super := d.Super(t)
		db := openSized(t, d, store.RoleAdmin, 2)
		for _, s := range scopesOf(db, d.OrganizationOf(t, a), a, b) {
			var want, got []string
			read := func(into *[]string) func(context.Context, store.Statement) error {
				return func(c context.Context, q store.Statement) (err error) {
					*into, err = strs(c, q, everythingVisible)
					return err
				}
			}
			if err := s.transaction(ctx(t), read(&want)); err != nil {
				t.Fatalf("%s: %v", s.name, err)
			}
			if err := s.statement(ctx(t), read(&got)); err != nil {
				t.Fatalf("%s: %v", s.name, err)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: the statement sees %q, the transaction %q", s.name, got, want)
			}
			if empty := s.name == "unscoped"; (len(got) == 0) != empty {
				t.Errorf("%s: sees %q", s.name, got)
			}
			for _, row := range got {
				if s.name == "tenant 0" && strings.HasPrefix(row, "account b-") || s.name == "tenant 1" && strings.HasPrefix(row, "account a-") {
					t.Errorf("%s: sees a row of another tenant: %q", s.name, row)
				}
			}
		}

		if err := db.TenantStatement(ctx(t), a, insertOf(a, "own")); err != nil {
			t.Fatal(err)
		}
		if got := accountTenant(t, super, "own"); got != a.String() {
			t.Errorf("the row of tenant A is of %q", got)
		}
		if err := db.TenantStatement(ctx(t), a, insertOf(b, "foreign")); sqlstate(err) != "42501" {
			t.Errorf("a row of another tenant: %v, want SQLSTATE 42501", err)
		}
		if got := accountTenant(t, super, "foreign"); got != "" {
			t.Errorf("the refused row exists, of %q", got)
		}
	})
}

// seen reads, in one statement, the tenant of the session and how many visible accounts are of another one.
func seen(c context.Context, q store.Statement, want string) error {
	var got string
	var total, foreign int
	if err := q.QueryRow(c, `SELECT COALESCE(pg_catalog.current_setting('app.tenant_id', true), ''), count(*), count(*) FILTER (WHERE tenant_id::text <> $1)
		FROM pandokos.service_account`, want).Scan(&got, &total, &foreign); err != nil {
		return err
	}
	if got != want || foreign != 0 || (total == 0) != (want == "") {
		return fmt.Errorf("LEAK: a statement of the tenant %q reads the setting %q, %d accounts, %d of them of others", want, got, total, foreign)
	}
	return nil
}

// TestStatementSettingNeverLeaks: many statements of two tenants on few connections: each reads its own tenant from
// the server, never an empty one and never the other; one without a tenant reads an empty one.
func TestStatementSettingNeverLeaks(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, b := seed(t, d)
		for _, size := range []int{1, 10} {
			db := openSized(t, d, store.RoleAdmin, size)
			var wg sync.WaitGroup
			for i := range 32 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
					defer cancel()
					id := []tenant.ID{a, b}[i%2]
					for n := range 150 {
						var err error
						switch n % 5 {
						case 3:
							err = db.UnscopedStatement(c, func(c context.Context, q store.Statement) error { return seen(c, q, "") })
						case 4: // a failed statement ends its setting too
							err = db.TenantStatement(c, id, func(c context.Context, q store.Statement) error {
								_, err := q.Exec(c, "SELECT 1 / (count(*) - count(*)) FROM pandokos.service_account")
								return err
							})
							if sqlstate(err) == "22012" {
								err = nil
							}
						default:
							err = db.TenantStatement(c, id, func(c context.Context, q store.Statement) error { return seen(c, q, id.String()) })
						}
						if err != nil {
							t.Errorf("pool of %d, statement %d: %v", size, n, err)
							return
						}
					}
				}()
			}
			wg.Wait()
		}
	})
}

// TestStatementSkippedWhenSettingFails: a setting that the server refuses leaves the statement not run, and the next
// statement of the connection finds no setting.
func TestStatementSkippedWhenSettingFails(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, _ := seed(t, d)
		db, _ := openThrough(t, d, store.RoleAdmin, 1, nil, nil)
		good, bad := [2]string{"app.tenant_id", a.String()}, [2]string{"not a name", "x"}
		for i, settings := range [][][2]string{{bad}, {bad, good}, {good, bad}} {
			name := fmt.Sprintf("skipped-%d", i)
			err := db.StatementWithSettings(ctx(t), settings, insertOf(a, name))
			if sqlstate(err) != "42704" || !strings.HasPrefix(err.Error(), "store: set the transaction context:") {
				t.Errorf("settings %d: %v", i, err)
			}
			if got := accountTenant(t, d.Super(t), name); got != "" {
				t.Errorf("settings %d: the statement ran", i)
			}
			if err := db.UnscopedStatement(ctx(t), func(c context.Context, q store.Statement) error { return seen(c, q, "") }); err != nil {
				t.Errorf("settings %d: %v", i, err)
			}
		}
	})
}

// boundaries returns the offsets at which the messages of a write of the client end.
func boundaries(t *testing.T, b []byte) (ends []int) {
	t.Helper()
	for at := 0; at < len(b); {
		if at+5 > len(b) {
			t.Fatal("a write that ends inside a message")
		}
		at += 1 + int(binary.BigEndian.Uint32(b[at+1:]))
		ends = append(ends, at)
	}
	return ends
}

// TestStatementCancelledAtEveryPoint holds the traffic after a number of bytes of the client, at each end of a
// message and at random places, and before and inside the answer, and ends the context there. Then the connection is
// cut, or the rest of the bytes arrives late. The caller has an error; the row is absent, or in the right tenant
// where the whole write arrived; and the statements of other tenants that follow see only their own rows.
func TestStatementCancelledAtEveryPoint(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, b := seed(t, d)
		super := d.Super(t)
		proxy := proxyOf(t, d)
		db, sent := openThrough(t, d, store.RoleAdmin, 2, proxy, nil)
		var s1, s2 = rand.Uint64(), rand.Uint64()
		t.Logf("seed %d %d", s1, s2)
		rnd := rand.New(rand.NewPCG(s1, s2)) //nolint:gosec // places in a stream of bytes, not a secret
		name := func(i int) string { return fmt.Sprintf("cut-%04d", i) }

		// One write and its answer, to know their lengths: every name has the same length.
		if err := db.TenantStatement(ctx(t), b, func(c context.Context, q store.Statement) error { return seen(c, q, b.String()) }); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond) // the proxy counts a chunk after it was written
		proxy.Set(valkeytest.Pass)
		if err := db.TenantStatement(ctx(t), a, insertOf(a, name(0))); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		question, answer := proxy.Passed()
		writes := sent.all()
		ends := boundaries(t, writes[len(writes)-1])
		if ends[len(ends)-1] != question || answer == 0 {
			t.Fatalf("the messages end at %v, the proxy passed %d bytes and %d of the answer", ends, question, answer)
		}

		type point struct {
			client, server int
			late           bool // the rest arrives after the cancellation, instead of never
		}
		var points []point
		for _, late := range []bool{false, true} {
			for _, k := range append([]int{0}, ends...) {
				points = append(points, point{k, 0, late})
			}
			for range 60 {
				points = append(points, point{rnd.IntN(question), 0, late}, point{question, rnd.IntN(answer), late})
			}
		}
		rnd.Shuffle(len(points), func(i, j int) { points[i], points[j] = points[j], points[i] })

		may := map[string]bool{name(0): true}
		for i, p := range points {
			// The connection is made before the hold, which would else count its start.
			if err := db.UnscopedStatement(ctx(t), func(c context.Context, q store.Statement) error { return seen(c, q, "") }); err != nil {
				t.Fatalf("point %d: %v", i, err)
			}
			time.Sleep(time.Millisecond)
			may[name(i+1)] = p.late || p.client == question
			before := len(sent.all())
			proxy.Set(valkeytest.Hold(p.client, p.server))
			c, cancel := context.WithCancel(ctx(t))
			done := make(chan error, 1)
			go func() { done <- db.TenantStatement(c, a, insertOf(a, name(i+1))) }()
			testutil.Eventually(t, 10*time.Second, fmt.Sprintf("the traffic to stop at %+v", p), func() bool {
				client, server := proxy.Passed()
				return len(sent.all()) > before && client == p.client && server == p.server
			})
			cancel()
			if err := <-done; !store.IsUnavailable(err) {
				t.Errorf("%+v: the caller got %v", p, err)
			}
			if !p.late {
				proxy.Set(valkeytest.Cut)
			}
			proxy.Set(valkeytest.Pass)
			for n := range 100 {
				var err error
				if n%4 == 3 {
					err = db.UnscopedStatement(ctx(t), func(c context.Context, q store.Statement) error { return seen(c, q, "") })
				} else {
					err = db.TenantStatement(ctx(t), b, func(c context.Context, q store.Statement) error { return seen(c, q, b.String()) })
				}
				if err != nil {
					t.Fatalf("%+v: statement %d after it: %v", p, n, err)
				}
			}
		}

		// What was under way in the server has ended.
		testutil.Eventually(t, 20*time.Second, "the sessions to be idle", func() bool {
			var n int
			err := super.QueryRow(ctx(t), "SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE datname = pg_catalog.current_database() AND usename = $1 AND state <> 'idle'", d.User("admin")).Scan(&n)
			return err == nil && n == 0
		})
		rows, err := super.Query(ctx(t), "SELECT name, tenant_id::text FROM pandokos.service_account WHERE name LIKE 'cut-%'")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		written := 0
		for rows.Next() {
			var name, id string
			if err := rows.Scan(&name, &id); err != nil {
				t.Fatal(err)
			}
			written++
			if id != a.String() {
				t.Errorf("the row %s is of the tenant %s", name, id)
			}
			if !may[name] {
				t.Errorf("the row %s was written, and a part of its write never arrived", name)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		t.Logf("%d points, %d bytes of a write and %d of its answer; %d rows written", len(points), question, answer, written)
	})
}

// TestStatementAfterFailure: a failed statement gives its SQLSTATE to the caller and leaves the connection usable, on
// the same session of the server, with no setting.
func TestStatementAfterFailure(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, b := seed(t, d)
		db := openSized(t, d, store.RoleAdmin, 1)
		pid := func() (n int) {
			t.Helper()
			if err := db.UnscopedStatement(ctx(t), func(c context.Context, q store.Statement) error {
				return q.QueryRow(c, "SELECT pg_catalog.pg_backend_pid()").Scan(&n)
			}); err != nil {
				t.Fatal(err)
			}
			return n
		}
		first := pid()
		for name, f := range map[string]struct {
			state string
			fn    func(context.Context, store.Statement) error
		}{
			"a duplicate":            {"23505", insertOf(a, "a-one")},
			"a check":                {"23514", insertOf(a, "Not A Name")},
			"a policy":               {"42501", insertOf(b, "foreign")},
			"a statement not parsed": {"42601", func(c context.Context, q store.Statement) error { _, err := q.Exec(c, "SELEC 1"); return err }},
			"a row in the middle": {"22012", func(c context.Context, q store.Statement) error {
				got, err := strs(c, q, "SELECT (1 / (2000 - g))::text FROM pg_catalog.generate_series(1, 3000) g")
				if err == nil {
					t.Errorf("%d rows and no error", len(got))
				}
				return err
			}},
			"one row": {"22012", func(c context.Context, q store.Statement) error {
				var n int
				return q.QueryRow(c, "SELECT 1 / count(*) FROM pandokos.service_account WHERE name = 'nobody'").Scan(&n)
			}},
			"an error that fn drops": {"23505", func(c context.Context, q store.Statement) error { _ = insertOf(a, "a-one")(c, q); return nil }},
		} {
			err := db.TenantStatement(ctx(t), a, f.fn)
			if sqlstate(err) != f.state || strings.HasPrefix(err.Error(), "store:") {
				t.Errorf("%s: %v, want the error of the statement, SQLSTATE %s", name, err, f.state)
			}
			if err := db.UnscopedStatement(ctx(t), func(c context.Context, q store.Statement) error { return seen(c, q, "") }); err != nil {
				t.Errorf("after %s: %v", name, err)
			}
			if now := pid(); strings.HasSuffix(t.Name(), "/direct") && now != first {
				t.Errorf("after %s the session is %d, it was %d", name, now, first)
			}
		}
	})
}

// TestStatementRefusesBusyConnection: a connection that is inside a transaction is refused before anything is sent,
// and so is a driver that would send the statement in more than one group.
func TestStatementRefusesBusyConnection(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	a, _ := seed(t, d)
	for name, edit := range map[string]func(*pgxpool.Config){
		"in a transaction": func(pc *pgxpool.Config) {
			pc.PrepareConn = func(c context.Context, conn *pgx.Conn) (bool, error) {
				_, err := conn.Exec(c, "BEGIN")
				return true, err
			}
		},
		"another mode": func(pc *pgxpool.Config) { pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeDescribeExec },
	} {
		db, sent := openThrough(t, d, store.RoleAdmin, 1, nil, edit)
		if err := db.TenantStatement(ctx(t), a, insertOf(a, "never")); err == nil || !strings.HasPrefix(err.Error(), "store: begin:") {
			t.Errorf("%s: %v", name, err)
		}
		for _, w := range sent.all() {
			if strings.Contains(string(w), "set_config") || strings.Contains(string(w), "INSERT") {
				t.Errorf("%s: the statement was sent", name)
			}
		}
		if got := accountTenant(t, d.Super(t), "never"); got != "" {
			t.Errorf("%s: the row exists", name)
		}
	}
}

// outcome is what a caller learns from one operation, as text.
func outcome(rows []string, err error) string {
	switch {
	case errors.Is(err, store.ErrNoRows):
		return "no rows"
	case err != nil && sqlstate(err) != "":
		return "SQLSTATE " + sqlstate(err) + " " + constraintName(err)
	case err != nil:
		return "error " + err.Error()
	}
	return strings.Join(rows, ",")
}

// TestStatementMatchesTransaction: random sequences of statements give the same rows, the same errors and the same
// tables through the transaction and through the transaction of one statement.
func TestStatementMatchesTransaction(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		twin := dbtest.NewMigrated(t)
		if strings.HasSuffix(t.Name(), "/pooler") {
			twin = twin.Pooled(t)
		}
		type side struct {
			d       *dbtest.Database
			tenants []tenant.ID
			run     []scopes
		}
		sides := [2]side{{d: d}, {d: twin}}
		for i := range sides {
			s := &sides[i]
			a, b := seed(t, s.d)
			s.tenants = []tenant.ID{a, b}
			s.run = scopesOf(openSized(t, s.d, store.RoleAdmin, 2), s.d.OrganizationOf(t, a), a, b)
		}
		var s1, s2 = rand.Uint64(), rand.Uint64()
		t.Logf("seed %d %d", s1, s2)
		rnd := rand.New(rand.NewPCG(s1, s2)) //nolint:gosec // a choice of operations, not a secret
		one := func(c context.Context, q store.Statement, sql string, args ...any) ([]string, error) {
			var s string
			err := q.QueryRow(c, sql, args...).Scan(&s)
			return []string{s}, err
		}
		tag := func(c context.Context, q store.Statement, sql string, args ...any) ([]string, error) {
			tag, err := q.Exec(c, sql, args...)
			return []string{tag.String()}, err
		}
		seenOutcomes := map[string]int{}
		for i := range 400 {
			scope, of, account, kind := rnd.IntN(5), rnd.IntN(2), fmt.Sprintf("n-%d", rnd.IntN(25)), rnd.IntN(9)
			if scope >= 3 && rnd.IntN(4) > 0 {
				of = scope - 3 // mostly the tenant's own rows
			}
			op := func(id tenant.ID) func(context.Context, store.Statement) ([]string, error) {
				return func(c context.Context, q store.Statement) ([]string, error) {
					switch kind {
					case 0:
						return strs(c, q, everythingVisible)
					case 1:
						return one(c, q, "SELECT name || ' ' || description FROM pandokos.service_account WHERE name = $1", account)
					case 2:
						return tag(c, q, insertAccount+" ON CONFLICT DO NOTHING", id.String(), account)
					case 3:
						return one(c, q, insertAccount+" RETURNING name", id.String(), account)
					case 4:
						return one(c, q, insertAccount+" ON CONFLICT DO NOTHING RETURNING name", id.String(), account)
					case 5:
						return strs(c, q, "UPDATE pandokos.service_account SET description = $1 WHERE name <= $2 RETURNING name", fmt.Sprint("d", i), account)
					case 6:
						return strs(c, q, "SELECT (1 / (2 - g))::text FROM pg_catalog.generate_series(1, 3) g")
					case 7:
						return tag(c, q, "UPDATE pandokos.service_account SET description = $1 WHERE name = $2", fmt.Sprint("e", i), account)
					}
					return strs(c, q, "SELECT name FROM pandokos.service_account WHERE name = 'nobody'")
				}
			}
			var got [2]string
			for j, s := range sides {
				run := s.run[scope].transaction
				if j == 1 {
					run = s.run[scope].statement
				}
				var rows []string
				err := run(ctx(t), func(c context.Context, q store.Statement) (err error) {
					rows, err = op(s.tenants[of])(c, q)
					return err
				})
				got[j] = outcome(rows, err)
			}
			if got[0] != got[1] {
				t.Fatalf("step %d, %s, operation %d on %s of tenant %d: the transaction gives %q, the statement %q", i, sides[0].run[scope].name, kind, account, of, got[0], got[1])
			}
			seenOutcomes[strings.SplitN(got[0], " ", 3)[0]]++
		}
		if seenOutcomes["SQLSTATE"] == 0 || seenOutcomes["no"] == 0 {
			t.Errorf("the operations never failed, or always found a row: %v", seenOutcomes)
		}
		var final [2]string
		for j, s := range sides {
			var rows string
			if err := s.d.Super(t).QueryRow(ctx(t), `SELECT string_agg(t.name || '/' || a.name || '/' || a.description, ' ' ORDER BY t.name, a.name)
				FROM pandokos.service_account a JOIN pandokos.tenant t ON t.id = a.tenant_id`).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			final[j] = rows
		}
		if final[0] != final[1] {
			t.Errorf("the tables differ:\n%s\n%s", final[0], final[1])
		}
	})
}

// TestStatementTakesOneStatement: a second statement is refused and not sent, and the first is committed.
func TestStatementTakesOneStatement(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	a, _ := seed(t, d)
	db, sent := openThrough(t, d, store.RoleAdmin, 1, nil, nil)
	for i, second := range []func(context.Context, store.Statement) error{
		insertOf(a, "second"),
		func(c context.Context, q store.Statement) error {
			_, err := strs(c, q, insertAccount+" RETURNING name", a.String(), "second")
			return err
		},
		func(c context.Context, q store.Statement) error {
			var s string
			return q.QueryRow(c, insertAccount+" RETURNING name", a.String(), "second").Scan(&s)
		},
	} {
		first := fmt.Sprintf("first-%d", i)
		err := db.TenantStatement(ctx(t), a, func(c context.Context, q store.Statement) error {
			if err := insertOf(a, first)(c, q); err != nil {
				return err
			}
			if err := second(c, q); !errors.Is(err, store.ErrSecondStatement) {
				t.Errorf("the second statement: %v", err)
			}
			return nil // dropped: the caller of the function learns it all the same
		})
		if !errors.Is(err, store.ErrSecondStatement) {
			t.Errorf("%s: %v", first, err)
		}
		if accountTenant(t, d.Super(t), first) != a.String() {
			t.Errorf("%s was not committed", first)
		}
	}
	for _, w := range sent.all() {
		if strings.Contains(string(w), "second") {
			t.Error("a second statement was sent")
		}
	}
}

// TestStatementReleasesOnce: whatever the function does with its statement, the connection comes back: with a pool of
// one the next statement runs.
func TestStatementReleasesOnce(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, _ := seed(t, d)
		db := openSized(t, d, store.RoleAdmin, 1)
		boom := errors.New("boom")
		const many = "SELECT g::text FROM pg_catalog.generate_series(1, 5000) g"
		var kept store.Statement
		var keptRows pgx.Rows
		for name, c := range map[string]struct {
			fn   func(context.Context, store.Statement) error
			want error
		}{
			"no statement":      {func(context.Context, store.Statement) error { return nil }, nil},
			"an error before":   {func(context.Context, store.Statement) error { return boom }, boom},
			"a statement kept":  {func(_ context.Context, q store.Statement) error { kept = q; return nil }, nil},
			"rows not read":     {func(c context.Context, q store.Statement) error { _, err := q.Query(c, many); return err }, nil}, //nolint:sqlclosecheck,rowserrcheck // the case
			"a row not scanned": {func(c context.Context, q store.Statement) error { q.QueryRow(c, many); return nil }, nil},
			"rows read in part": {func(c context.Context, q store.Statement) error {
				rows, err := q.Query(c, many) //nolint:sqlclosecheck,rowserrcheck // the case
				if err != nil {
					return err
				}
				keptRows = rows
				rows.Next()
				return boom
			}, boom},
			"rows closed twice": {func(c context.Context, q store.Statement) error {
				rows, err := q.Query(c, many)
				if err != nil {
					return err
				}
				rows.Next()
				rows.Close()
				rows.Close()
				return rows.Err()
			}, nil},
			"an error after a row": {func(c context.Context, q store.Statement) error {
				var s string
				if err := q.QueryRow(c, many).Scan(&s); err != nil {
					return err
				}
				return boom
			}, boom},
		} {
			if err := db.TenantStatement(ctx(t), a, c.fn); !errors.Is(err, c.want) || (err == nil) != (c.want == nil) {
				t.Errorf("%s: %v, want %v", name, err, c.want)
			}
			short, cancel := context.WithTimeout(ctx(t), 5*time.Second)
			if err := db.TenantStatement(short, a, func(c context.Context, q store.Statement) error { return seen(c, q, a.String()) }); err != nil {
				t.Errorf("after %s: %v", name, err)
			}
			cancel()
		}
		for _, use := range []string{"exec", "query", "query row"} {
			var recovered any
			func() {
				defer func() { recovered = recover() }()
				_ = db.TenantStatement(ctx(t), a, func(c context.Context, q store.Statement) error {
					switch use {
					case "exec":
						_, _ = q.Exec(c, many)
					case "query":
						rows, err := q.Query(c, many) //nolint:sqlclosecheck,rowserrcheck // the case
						if err == nil {
							rows.Next()
						}
					default:
						q.QueryRow(c, many)
					}
					panic("kaboom")
				})
			}()
			if recovered != "kaboom" {
				t.Errorf("%s: recovered %v", use, recovered)
			}
			if err := db.UnscopedStatement(ctx(t), func(c context.Context, q store.Statement) error { return seen(c, q, "") }); err != nil {
				t.Errorf("after a panic, %s: %v", use, err)
			}
		}

		// What outlives the function reaches no connection.
		if _, err := kept.Exec(ctx(t), "SELECT 1"); !errors.Is(err, store.ErrSecondStatement) {
			t.Errorf("a statement after its end: %v", err)
		}
		var s string
		if keptRows.Next() || keptRows.Scan(&s) == nil || keptRows.FieldDescriptions() != nil || keptRows.Conn() != nil {
			t.Error("rows after their end still answer")
		}
	})
}

// TestStatementCommitFailure: what the database checks at the commit fails the call, with its SQLSTATE and no row.
func TestStatementCommitFailure(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		mustExec(t, d, "CREATE TABLE pandokos.zz_deferred (n integer CONSTRAINT zz_once UNIQUE DEFERRABLE INITIALLY DEFERRED)")
		mustExec(t, d, "GRANT SELECT, INSERT ON pandokos.zz_deferred TO pandokos_admin")
		db := openSized(t, d, store.RoleAdmin, 1)
		const insert = "INSERT INTO pandokos.zz_deferred VALUES (1), (1) RETURNING n::text"
		for name, fn := range map[string]func(context.Context, store.Statement) error{
			"exec":  func(c context.Context, q store.Statement) error { _, err := q.Exec(c, insert); return err },
			"query": func(c context.Context, q store.Statement) error { _, err := strs(c, q, insert); return err },
			"query row": func(c context.Context, q store.Statement) error {
				var s string
				return q.QueryRow(c, insert).Scan(&s)
			},
			"an error that fn drops": func(c context.Context, q store.Statement) error { _, _ = q.Exec(c, insert); return nil },
			"no row found": func(c context.Context, q store.Statement) error {
				var s string
				err := q.QueryRow(c, "WITH w AS (INSERT INTO pandokos.zz_deferred VALUES (1), (1) RETURNING n) SELECT n::text FROM w WHERE n = 2").Scan(&s)
				if errors.Is(err, store.ErrNoRows) {
					t.Error("the caller is told that there is no row")
				}
				return err
			},
		} {
			err := db.PlatformStatement(ctx(t), fn)
			if sqlstate(err) != "23505" || constraintName(err) != "zz_once" || !strings.HasPrefix(err.Error(), "store: commit:") {
				t.Errorf("%s: %v", name, err)
			}
			var n int
			if err := db.UnscopedStatement(ctx(t), func(c context.Context, q store.Statement) error {
				return q.QueryRow(c, "SELECT count(*) FROM pandokos.zz_deferred").Scan(&n)
			}); err != nil || n != 0 {
				t.Errorf("%s: %d rows after it, %v", name, n, err)
			}
		}
	})
}

// TestStatementAnswerLost: the write arrives and its answer does not: the caller is told that the database is out of
// reach, and the row is there.
func TestStatementAnswerLost(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, _ := seed(t, d)
		proxy := proxyOf(t, d)
		db, _ := openThrough(t, d, store.RoleAdmin, 1, proxy, nil)
		if err := db.TenantStatement(ctx(t), a, insertOf(a, "before")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		proxy.Set(valkeytest.Hold(-1, 0))
		done := make(chan error, 1)
		go func() { done <- db.TenantStatement(ctx(t), a, insertOf(a, "lost")) }()
		super := d.Super(t)
		testutil.Eventually(t, 10*time.Second, "the row", func() bool { return accountTenant(t, super, "lost") == a.String() })
		proxy.Set(valkeytest.Cut)
		if err := <-done; !store.IsUnavailable(err) || sqlstate(err) != "" {
			t.Errorf("the caller got %v", err)
		}
		proxy.Set(valkeytest.Pass)
		if err := db.TenantStatement(ctx(t), a, insertOf(a, "after")); err != nil {
			t.Error(err)
		}
	})
}

// TestStatementIsOneRoundTrip counts the times the client begins to send: once in each scope, also when the statement
// fails, against four for a transaction of a tenant.
func TestStatementIsOneRoundTrip(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, _ := seed(t, d)
		proxy := proxyOf(t, d)
		db, _ := openThrough(t, d, store.RoleAdmin, 1, proxy, func(pc *pgxpool.Config) {
			pc.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
		})
		count := func(what string, want int, run func() error) {
			t.Helper()
			before := proxy.Bursts()
			_ = run()
			if n := proxy.Bursts() - before; n != want {
				t.Errorf("%s: %d round trips, want %d", what, n, want)
			}
		}
		read := func(c context.Context, q store.Statement) error { _, err := strs(c, q, everythingVisible); return err }
		fail := insertOf(a, "Not A Name")
		_ = db.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error { return read(c, tx) }) // connects
		want := map[string]int{"unscoped": 3, "platform": 4, "organization": 5, "tenant 0": 4}
		for _, s := range scopesOf(db, d.OrganizationOf(t, a), a) {
			count(s.name+", transaction", want[s.name], func() error { return s.transaction(ctx(t), read) })
			count(s.name+", statement", 1, func() error { return s.statement(ctx(t), read) })
			count(s.name+", a statement that fails", 1, func() error { return s.statement(ctx(t), fail) })
			count(s.name+", after it", 1, func() error { return s.statement(ctx(t), read) })
		}
	})
}

// TestStatementChecksBeforeSending: the checks of the transactions come first: no tenant, no scope for the role, a
// cell pinned elsewhere. The support action of an organization takes the way of the transaction.
func TestStatementChecksBeforeSending(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	org, other := d.NewOrganizationNamed(t, "acting", 5), d.NewOrganization(t)
	a, b := d.SeedOrganizationTenant(t, org, "acted-a"), d.SeedOrganizationTenant(t, org, "acted-b")
	foreign := d.SeedTenant(t, "foreign")
	never := func(context.Context, store.Statement) error { t.Error("the function ran"); return nil }

	t.Run("no tenant, no scope", func(t *testing.T) {
		gw, sent := openThrough(t, d, store.RoleGateway, 1, nil, nil)
		for name, c := range map[string]struct{ got, want error }{
			"no tenant":             {gw.TenantStatement(ctx(t), tenant.ID{}, never), store.ErrNoTenant},
			"no platform scope":     {gw.PlatformStatement(ctx(t), never), store.ErrNoPlatformScope},
			"no organization scope": {gw.OrganizationStatement(ctx(t), org, never), store.ErrNoOrganizationScope},
			"no organization":       {gw.OrganizationStatement(ctx(t), organization.ID{}, never), store.ErrNoOrganization},
		} {
			if !errors.Is(c.got, c.want) {
				t.Errorf("%s: %v, want %v", name, c.got, c.want)
			}
		}
		if n := len(sent.all()); n != 0 {
			t.Errorf("%d writes to the database", n)
		}
	})

	t.Run("a pinned cell", func(t *testing.T) {
		var refusals []string
		db := openPinned(t, d, store.RoleAdmin, tenant.PinToOrganization(org), func(g string) { refusals = append(refusals, g) })
		if err := db.TenantStatement(ctx(t), foreign, never); !errors.Is(err, store.ErrTenantNotPinned) {
			t.Errorf("a tenant of another organization: %v", err)
		}
		if err := db.OrganizationStatement(ctx(t), other, never); !errors.Is(err, store.ErrTenantNotPinned) {
			t.Errorf("another organization: %v", err)
		}
		if !slices.Equal(refusals, []string{"store", "store"}) {
			t.Errorf("refusals counted: %q", refusals)
		}
		if err := db.TenantStatement(ctx(t), a, insertOf(a, "pinned")); err != nil {
			t.Errorf("a tenant of the organization: %v", err)
		}
	})

	t.Run("a support action", func(t *testing.T) {
		db := openSized(t, d, store.RoleAdmin, 1)
		const actor = "0192f0f0-0000-7000-8000-000000000001"
		var id string
		if err := d.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.support_action (tenant_id, organization_id, actor_type, actor_id, reason, permissions, expires_at)
			VALUES ($1::uuid, $2::uuid, 'service_account', $3, 'a reason', '{member:read}', now() + interval '1 hour') RETURNING id::text`, a.String(), org.String(), actor).Scan(&id); err != nil {
			t.Fatal(err)
		}
		acting := store.WithSupportAction(ctx(t), store.SupportAction{ID: id, OrganizationID: org, TenantID: a, ActorType: "service_account", ActorID: actor})
		var scope, bound string
		if err := db.TenantStatement(acting, a, func(c context.Context, q store.Statement) error {
			return q.QueryRow(c, "SELECT pg_catalog.current_setting('app.scope', true), pg_catalog.current_setting('app.tenant_id', true)").Scan(&scope, &bound)
		}); err != nil || scope != "organization" || bound != a.String() {
			t.Errorf("under the action: scope %q, tenant %q, %v", scope, bound, err)
		}
		if err := db.TenantStatement(acting, b, never); !errors.Is(err, store.ErrNotInOrganization) {
			t.Errorf("another tenant under the action: %v", err)
		}
		if err := db.TenantStatement(acting, a, func(c context.Context, q store.Statement) error {
			if err := insertOf(a, "acted-first")(c, q); err != nil {
				return err
			}
			_ = insertOf(a, "acted-second")(c, q)
			return nil
		}); !errors.Is(err, store.ErrSecondStatement) {
			t.Errorf("two statements under the action: %v", err)
		}
		mustExec(t, d, "UPDATE pandokos.support_action SET closed_at = now(), closed_by = 'organization', closed_by_id = $2 WHERE id = $1::uuid", id, actor)
		if err := db.TenantStatement(acting, a, never); !errors.Is(err, store.ErrSupportActionGone) {
			t.Errorf("under a closed action: %v", err)
		}
	})
}

// TestStatementRowNotScanned: a write whose returned row does not fit where the caller scans it is committed, and the
// caller has an error of its own kind: with no SQLSTATE, and not of a database out of reach.
func TestStatementRowNotScanned(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, _ := seed(t, d)
		db := openSized(t, d, store.RoleAdmin, 1)
		const insert = insertAccount + " RETURNING name"
		for name, fn := range map[string]func(context.Context, store.Statement) error{
			"one-row": func(c context.Context, q store.Statement) error {
				var n int
				return q.QueryRow(c, insert, a.String(), "one-row").Scan(&n)
			},
			"rows": func(c context.Context, q store.Statement) error {
				rows, err := q.Query(c, insert, a.String(), "rows")
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					var n int
					if err := rows.Scan(&n); err != nil {
						return err
					}
				}
				return rows.Err()
			},
		} {
			err := db.TenantStatement(ctx(t), a, fn)
			if err == nil || sqlstate(err) != "" || store.IsUnavailable(err) || errors.Is(err, store.ErrNoRows) {
				t.Errorf("%s: %v, want an error of the scan", name, err)
			}
			if got := accountTenant(t, d.Super(t), name); got != a.String() {
				t.Errorf("%s: the row is of %q, want it committed in its tenant", name, got)
			}
			if err := db.UnscopedStatement(ctx(t), func(c context.Context, q store.Statement) error { return seen(c, q, "") }); err != nil {
				t.Errorf("after %s: %v", name, err)
			}
		}
	})
}

// TestStatementLockWait: a statement with a bound on its wait for a lock gives up with 55P03 and writes nothing, and the
// bound does not stay on the connection.
func TestStatementLockWait(t *testing.T) {
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		id := d.SeedTenant(t, "lock-wait")
		db := d.OpenSized(t, store.RoleAdmin, 1)
		show := func(c context.Context, q store.Statement) (v string, err error) {
			err = q.QueryRow(c, "SELECT pg_catalog.current_setting('lock_timeout')").Scan(&v)
			return v, err
		}
		insert := func(name string) func(context.Context, store.Statement) error {
			return func(c context.Context, q store.Statement) error {
				_, err := q.Exec(c, "INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, $2)", id.String(), name)
				return err
			}
		}
		for wait, want := range map[time.Duration]string{0: "1ms", time.Microsecond: "1ms", 250 * time.Millisecond: "250ms"} {
			var got string
			if err := db.TenantStatementLockWait(ctx(t), id, wait, func(c context.Context, q store.Statement) (err error) {
				got, err = show(c, q)
				return err
			}); err != nil || got != want {
				t.Errorf("a wait of %s: the setting is %q (%v), want %q", wait, got, err, want)
			}
		}
		hold, err := d.Super(t).Begin(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = hold.Rollback(context.WithoutCancel(t.Context())) }()
		if _, err := hold.Exec(ctx(t), "SELECT 1 FROM pandokos.tenant WHERE id = $1::uuid FOR UPDATE", id.String()); err != nil {
			t.Fatal(err)
		}
		if err := db.TenantStatementLockWait(ctx(t), id, 50*time.Millisecond, insert("bounded")); sqlstate(err) != "55P03" || store.IsUnavailable(err) {
			t.Errorf("behind a lock: %v, want SQLSTATE 55P03", err)
		}
		if err := hold.Rollback(ctx(t)); err != nil {
			t.Fatal(err)
		}
		var after string
		var rows int
		if err := db.TenantStatement(ctx(t), id, func(c context.Context, q store.Statement) (err error) {
			return q.QueryRow(c, "SELECT pg_catalog.current_setting('lock_timeout'), (SELECT count(*) FROM pandokos.service_account WHERE name = 'bounded')").Scan(&after, &rows)
		}); err != nil || after != "0" || rows != 0 {
			t.Errorf("the next statement: lock_timeout %q, %d rows (%v), want 0 and none", after, rows, err)
		}
	})
}
