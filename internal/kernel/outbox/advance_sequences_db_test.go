package outbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// psqlLogin is where psql connects and as whom.
type psqlLogin struct {
	host, database, user, password string
	port                           int
}

// advanceSequences runs deploy/postgres/advance-event-sequences.sql with psql, as the guide does, and
// returns what it printed and the error of psql.
func advanceSequences(t *testing.T, login psqlLogin, args ...string) (string, error) {
	t.Helper()
	full := append([]string{"-X", "-At", "-h", login.host, "-p", strconv.Itoa(login.port), "-U", login.user, "-d", login.database}, args...)
	full = append(full, "-f", filepath.Join(testutil.RepoRoot(t), "deploy", "postgres", "advance-event-sequences.sql"))
	cmd := exec.CommandContext(context.Background(), "psql", full...) //nolint:gosec // the arguments are the test's own
	cmd.Env = append(os.Environ(), "PGPASSWORD="+login.password)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// After a restore the log of events is behind the one that was lost, and a system that pulls keeps a
// cursor past its head. The script moves every stream past the numbers that were issued.
func TestAdvanceEventSequences(t *testing.T) {
	const billion = 1_000_000_000
	secretText := newSecret(t)
	orgRecv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	o := newOrgRig(t, orgRecv, secretText)
	d := o.d
	cfg := d.Super(t).Config()
	super := psqlLogin{host: cfg.Host, port: int(cfg.Port), database: cfg.Database, user: cfg.User, password: cfg.Password}

	// The database as a backup holds it: a tenant whose destination lacks one event, a tenant that never
	// had an event, a tenant that is being deleted, an organization with one numbered and undelivered
	// event and one with no stream, and the platform's log.
	busy := d.SeedTenant(t, "advance-busy")
	quiet := d.SeedTenant(t, "advance-quiet")
	closed := d.SeedTenant(t, "advance-closed")
	d.BeginDeletion(t, closed)
	recv := newSink(t, nil)
	dest, _ := d.SeedEventDestination(t, busy, recv.url("/busy"))
	d.SeedUsageRecords(t, busy, 2)
	o.drain()
	d.SeedUsageRecords(t, busy, 1)
	o.append(t, 2)
	if _, err := o.relay.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	o.append(t, 1)
	if err := o.admin.WithOrganization(context.Background(), o.org, func(c context.Context, tx store.Tx) error {
		_, err := queries.New(tx).SequenceOrganizationEvents(c)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	silent := dbtest.NewOrganization(t, d)
	platformEvent := func() {
		t.Helper()
		superExec(t, d, `SELECT pandokos.platform_outbox_append('io.pandokos.kek.version_retired.v1', NULL, '', '{}'::jsonb)`)
	}
	platformEvent()

	head := func(table, column, id string) int64 {
		t.Helper()
		var n int64
		d.SuperQueryRow(t, `SELECT COALESCE(max(last_seq), -1) FROM pandokos.`+table+` WHERE `+column+`::text = $1`, &n, id)
		return n
	}
	tenantHead := func(id tenant.ID) int64 { return head("outbox_stream", "tenant_id", id.String()) }
	orgHead := func() int64 { return head("organization_outbox_stream", "organization_id", o.org.String()) }
	platformHead := func() int64 { return head("platform_outbox_stream", "id", "1") }
	// pull is what "event export --after" reads.
	pull := func(after int64) []int64 {
		t.Helper()
		var seqs []int64
		if err := o.admin.WithTenant(context.Background(), busy, func(c context.Context, tx store.Tx) error {
			rows, err := queries.New(tx).ListOutboxEventsAfter(c, queries.ListOutboxEventsAfterParams{After: after, Types: []string{}, Max: 100})
			for _, r := range rows {
				seqs = append(seqs, r.Seq)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return seqs
	}
	before := map[string]int64{"busy": tenantHead(busy), "org": orgHead(), "platform": platformHead()}
	if before["busy"] != 3 || before["org"] != 3 || tenantHead(quiet) != -1 || tenantHead(closed) != -1 || head("organization_outbox_stream", "organization_id", silent.String()) != -1 {
		t.Fatalf("the world is not the one described: %v, quiet %d, closed %d", before, tenantHead(quiet), tenantHead(closed))
	}
	// The puller had read four events that were recorded after the backup: they are lost with it.
	cursor := before["busy"] + 4
	cursorOfDestination := readDest(t, d, dest).Cursor

	t.Run("refused", func(t *testing.T) {
		opts := d.ConnOptions("owner")
		owner := super
		owner.user, owner.password = opts.User, opts.Password.Reveal()
		for name, run := range map[string]struct {
			cfg  psqlLogin
			args []string
			says string
		}{
			"zero":                                 {super, []string{"-v", "advance=0"}, "advance must be 1 or more"},
			"a negative number":                    {super, []string{"-v", "advance=-5"}, "advance must be 1 or more"},
			"not a number":                         {super, []string{"-v", "advance=many"}, "invalid input syntax"},
			"a role that row-level security binds": {owner, nil, "row-level security"},
		} {
			out, err := advanceSequences(t, run.cfg, run.args...)
			if err == nil || !strings.Contains(out, run.says) {
				t.Errorf("%s: %v, want a failure that says %q\n%s", name, err, run.says, out)
			}
		}
		if tenantHead(busy) != before["busy"] || orgHead() != before["org"] || platformHead() != before["platform"] || tenantHead(quiet) != -1 {
			t.Error("a refused run changed a stream")
		}
	})

	out, err := advanceSequences(t, super)
	if err != nil {
		t.Fatalf("the script: %v\n%s", err, out)
	}
	// Two organizations of the world (the one of the webhook and the silent one) and the organization of
	// the seeded tenants, if the helper made one.
	organizations := d.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE state <> 'deleted'`)
	for _, line := range []string{
		"tenant streams advanced|1",
		"tenant streams made|1",
		"organization streams advanced|1",
		"organization streams made|" + strconv.Itoa(organizations-1),
		"platform stream advanced|1",
	} {
		if !strings.Contains(out, line+"\n") {
			t.Errorf("the report lacks %q:\n%s", line, out)
		}
	}
	if got := tenantHead(closed); got != -1 {
		t.Errorf("a tenant that is being deleted has a stream at %d", got)
	}
	if got := head("organization_outbox_stream", "organization_id", silent.String()); got != billion {
		t.Errorf("the organization without a stream is at %d, want %d", got, int64(billion))
	}
	if got := readDest(t, d, dest).Cursor; got != cursorOfDestination {
		t.Errorf("the script moved the cursor of a destination from %d to %d", cursorOfDestination, got)
	}

	// New events have numbers that were never issued.
	platformBefore := platformHead()
	d.SeedUsageRecords(t, busy, 1)
	d.SeedUsageRecords(t, quiet, 1)
	o.append(t, 1)
	platformEvent()
	if got, want := tenantHead(busy), before["busy"]+billion+1; got != want {
		t.Errorf("the new event of a tenant took %d, want %d", got, want)
	}
	if got := tenantHead(quiet); got != billion+1 {
		t.Errorf("the first event of a tenant without a stream took %d, want %d", got, int64(billion+1))
	}
	if got := platformHead(); got != platformBefore+1 || platformBefore < before["platform"]+billion {
		t.Errorf("the platform's log: %d, then %d, then %d", before["platform"], platformBefore, got)
	}
	if got := pull(cursor); len(got) != 1 || got[0] != before["busy"]+billion+1 {
		t.Errorf("a puller with the cursor %d reads %v, want the new event", cursor, got)
	}

	// A destination receives what it lacked, then the new events.
	o.drain()
	if _, n := recv.ids("/busy"); n != 4 {
		t.Errorf("the destination received %d requests, want the 2 before, the 1 it lacked and the new one", n)
	}
	if got := readDest(t, d, dest).Cursor; got != tenantHead(busy) {
		t.Errorf("the cursor of the destination is %d, the head %d", got, tenantHead(busy))
	}
	if _, err := o.relay.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(orgRecv.Deliveries()); n != 4 {
		t.Errorf("the webhook of the organization received %d deliveries, want the 2 before, the 1 it lacked and the new one", n)
	}
	if got := orgHead(); got != before["org"]+billion+1 {
		t.Errorf("the new event of an organization left its stream at %d", got)
	}

	// A second run is harmless, and the number can be chosen.
	at := tenantHead(busy)
	if out, err := advanceSequences(t, super, "-v", "advance=10"); err != nil {
		t.Fatalf("a second run: %v\n%s", err, out)
	}
	d.SeedUsageRecords(t, busy, 1)
	if got := tenantHead(busy); got != at+11 {
		t.Errorf("after a second run with advance=10 the next event took %d, want %d", got, at+11)
	}
	o.drain()
	if _, n := recv.ids("/busy"); n != 5 {
		t.Errorf("the destination received %d requests after the second run, want 5", n)
	}
}
