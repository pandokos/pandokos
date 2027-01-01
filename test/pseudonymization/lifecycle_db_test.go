package pseudonymization_test

// The deletion of a tenant, the move, the retention job and the recovery from a lost key: T-1955 to T-1958.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/lifecycle"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

const retentionName = "Pseudonymization retention"

// retentionJob is the job a process with the worker role registers.
func retentionJob(t testing.TB, d *dbtest.Database, to ...io.Writer) func(context.Context) {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	if len(to) > 0 {
		logger = telemetry.NewLogger(to[0], "debug")
	}
	reg := &registry{}
	if err := pseudonymization.New(pseudonymization.Options{}).Register(module.Kernel{Logger: logger, Now: time.Now,
		Roles: []module.Role{module.RoleWorker}, DB: map[module.Role]*store.DB{module.RoleWorker: d.Open(t, store.RoleWorker)}}, reg); err != nil {
		t.Fatal(err)
	}
	run := reg.jobs[retentionName]
	if run == nil {
		t.Fatalf("the worker has no job %q", retentionName)
	}
	return run
}

// start runs a job until the test ends.
func start(t testing.TB, run func(context.Context)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { run(ctx) })
	t.Cleanup(func() { cancel(); wg.Wait() })
}

func eventually(t testing.TB, d time.Duration, what string, cond func() bool) {
	t.Helper()
	testutil.Eventually(t, d, what, cond)
}

// vaultLifecycle is what the module of the binary gives the deleter and the move.
func vaultLifecycle(t testing.TB) module.Lifecycle {
	t.Helper()
	for _, m := range composition.Declared() {
		if m.Name() == moduleName {
			return m.Lifecycle()
		}
	}
	t.Fatal("the binary has no pseudonymization")
	return module.Lifecycle{}
}

// T-1955: the eraser removes a full vault in batches, without a cascade, before the data key goes; another
// tenant's rows stay.
func TestEraserRemovesAVault(t *testing.T) {
	t.Parallel()
	erase := vaultLifecycle(t).Erase
	if erase == nil {
		t.Fatal("the module has no eraser")
	}
	d := newDB(t)
	batched, gone, kept := d.SeedTenant(t, "batched"), d.SeedTenant(t, "gone"), d.SeedTenant(t, "kept")
	for _, id := range []tenant.ID{batched, gone, kept} {
		seedVault(t, d, id.String())
		d.SeedDataKey(t, id.String())
	}
	worker := d.Open(t, store.RoleWorker)
	total := func(m map[string]int) (n int) {
		for _, c := range m {
			n += c
		}
		return n
	}
	full := total(rows(t, d, kept.String()))
	for step := 0; ; step++ {
		if step > 100 {
			t.Fatal("the eraser does not end")
		}
		before := total(rows(t, d, batched.String()))
		var left int64
		if err := worker.WithTenant(ctxFor(t), batched, func(ctx context.Context, tx store.Tx) (err error) {
			left, err = erase(ctx, tx, 2)
			return err
		}); err != nil {
			t.Fatalf("step %d: %v", step, err)
		}
		after := total(rows(t, d, batched.String()))
		if (left > 0) != (after > 0) {
			t.Fatalf("step %d: %d reported, %d rows left", step, left, after)
		}
		if after == 0 {
			break
		}
		if before == after {
			t.Fatalf("step %d removed nothing", step)
		}
	}
	job := &lifecycle.Deleter{DB: worker, Interval: time.Minute, Logger: slog.New(slog.DiscardHandler),
		Erasers: []lifecycle.Eraser{{Owner: moduleName, Erase: erase}}}
	d.RequestDeletion(t, gone, time.Now().Add(-time.Minute))
	if err := job.Pass(ctxFor(t)); err != nil {
		t.Fatalf("the pass: %v", err)
	}
	if n := total(rows(t, d, gone.String())); n != 0 {
		t.Errorf("%d rows of the deleted tenant after the first step", n)
	}
	if n := total(rows(t, d, kept.String())); n != full {
		t.Errorf("the other tenant has %d rows of %d", n, full)
	}
}

// T-1956: the six tables are records of the move, in order; the rows travel as they are; CheckSecrets opens every
// entry of a bundle and fails on a swapped one.
func TestMoveCarriesTheVault(t *testing.T) {
	t.Parallel()
	part := vaultLifecycle(t).Move
	if part.Owner != moduleName || part.CheckSecrets == nil {
		t.Fatal("the module has no part of the move that checks its secrets")
	}
	var names []string
	var tables []move.Table
	for _, tb := range move.Inventory([]move.Part{part}) {
		if slices.Contains(vaultTables, tb.Name) {
			tables, names = append(tables, tb), append(names, tb.Name)
		}
	}
	if !slices.Equal(names, vaultTables) {
		t.Fatalf("the inventory has %v, want %v", names, vaultTables)
	}
	for i, tb := range tables {
		if tb.Order != 71+i || tb.Class != move.ClassRecord {
			t.Errorf("%s: order %d, class %q", tb.Name, tb.Order, tb.Class)
		}
		for what, sql := range map[string]string{"export": tb.Export, "delete": tb.Delete, "count": tb.Count} {
			if !strings.Contains(sql, "pandokos."+tb.Name) || !strings.Contains(sql, move.ByTenant) {
				t.Errorf("%s of %s names another table or filters no tenant", what, tb.Name)
			}
		}
		if !strings.HasPrefix(tb.Export, "COPY (SELECT") || !strings.HasSuffix(tb.Export, "TO STDOUT") || !strings.HasPrefix(tb.Import, "COPY pandokos."+tb.Name+" ") {
			t.Errorf("%s: the statements are not COPY with their columns", tb.Name)
		}
	}
	d := newDB(t)
	var catalogue []string
	r, err := d.Super(t).Query(ctxFor(t), `SELECT column_name FROM information_schema.columns WHERE table_schema = 'pandokos'
		AND table_name = 'pseudonymization_entry' ORDER BY ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		var c string
		if err := r.Scan(&c); err != nil {
			t.Fatal(err)
		}
		catalogue = append(catalogue, c)
	}
	r.Close()
	if !slices.Equal(part.Columns["pseudonymization_entry"], catalogue) {
		t.Errorf("the columns of the entry are %v, the catalogue's %v", part.Columns["pseudonymization_entry"], catalogue)
	}

	w := worldOn(t, d, newServer(t, d, newRecognizer(t)))
	d.CompleteUpgrade(t)
	w.detecting(t)
	w.rec.people("Mario", "Giulia")
	text := w.protected(t, "contact-1", "Mario e Giulia")
	w.register(t, "contact-1", person("person-1", "Mario"))
	id, err := tenant.ParseID(w.tid)
	if err != nil {
		t.Fatal(err)
	}
	dst := d.Copy(t)
	for _, tbl := range slices.Backward(vaultTables) {
		dst.SuperExecReplica(t, "empty "+tbl, `DELETE FROM pandokos.`+tbl)
	}
	files := map[string][]byte{}
	ctx := ctxFor(t)
	for _, tb := range tables {
		var buf bytes.Buffer
		for i, db := range []*dbtest.Database{d, dst} {
			tx, err := db.Super(t).Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{`SELECT pg_catalog.set_config('app.tenant_id', '` + w.tid + `', true)`, `SET LOCAL session_replication_role = replica`} {
				if _, err := tx.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			if i == 0 {
				_, err = tx.Conn().PgConn().CopyTo(ctx, &buf, tb.Export)
				files[tb.Name] = slices.Clone(buf.Bytes())
			} else {
				_, err = tx.Conn().PgConn().CopyFrom(ctx, &buf, tb.Import)
			}
			if err != nil {
				t.Fatalf("copy %s: %v", tb.Name, err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	src, got := d.TableDigests(t, id), dst.TableDigests(t, id)
	for _, tbl := range vaultTables {
		if src[tbl] == "" && tbl != "pseudonymization_person_entry" || src[tbl] != got[tbl] {
			t.Errorf("the rows of %s differ after the move", tbl)
		}
	}
	// At the destination the text restores with the data key that travelled.
	there := worldAt(dst, newServer(t, dst, w.rec), w.tid, w.owner)
	if there.restored(t, "contact-1", text) != "Mario e Giulia" {
		t.Error("the text does not restore at the destination")
	}

	keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, d), DB: d.Open(t, store.RoleAdmin)})
	if err != nil {
		t.Fatal(err)
	}
	open := opener(t, d, keys, id)
	bundle := func(entries []byte) string {
		dir := t.TempDir()
		for name, content := range files {
			if name == "pseudonymization_entry" {
				content = entries
			}
			path := filepath.Join(dir, filepath.FromSlash(move.TenantTablePath(w.tid, name)))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	entries := files["pseudonymization_entry"]
	if n, err := part.CheckSecrets(bundle(entries), w.tid, open); err != nil || n != 2 {
		t.Errorf("CheckSecrets opens %d entries: %v", n, err)
	}
	// The sealed values of the two entries exchanged.
	lines := strings.Split(strings.TrimRight(string(entries), "\n"), "\n")
	at := slices.Index(catalogue, "sealed")
	a, b := strings.Split(lines[0], "\t"), strings.Split(lines[1], "\t")
	a[at], b[at] = b[at], a[at]
	lines[0], lines[1] = strings.Join(a, "\t"), strings.Join(b, "\t")
	if _, err := part.CheckSecrets(bundle([]byte(strings.Join(lines, "\n")+"\n")), w.tid, open); err == nil {
		t.Error("CheckSecrets accepts a swapped value")
	} else if strings.Contains(err.Error(), "Mario") || strings.Contains(err.Error(), "Giulia") {
		t.Error("the error holds a value")
	}
}

// opener opens the data keys of a tenant, as the check of a bundle asks for them.
func opener(t *testing.T, d *dbtest.Database, keys *vault.Keyring, id tenant.ID) func(vault.Domain, string) (*vault.DataKey, error) {
	ctx := ctxFor(t)
	return func(domain vault.Domain, version string) (dk *vault.DataKey, err error) {
		v, err := strconv.Atoi(version)
		if err != nil {
			return nil, err
		}
		err = d.Open(t, store.RoleAdmin).WithTenant(ctx, id, func(ctx context.Context, tx store.Tx) error {
			var kek string
			var wrapped []byte
			if err := tx.QueryRow(ctx, `SELECT kek_version, wrapped_key FROM pandokos.tenant_data_key WHERE version = $1`, v).Scan(&kek, &wrapped); err != nil {
				return err
			}
			raw, err := keys.UnwrapDataKey(ctx, tx, id, int32(v), kek, wrapped) //nolint:gosec // a version of a key
			if err != nil {
				return err
			}
			dk, err = vault.NewDataKey(raw, domain, id, int32(v)) //nolint:gosec // as above
			return err
		})
		return dk, err
	}
}

func worldAt(d *dbtest.Database, s *server, tid, owner string) *world {
	return &world{server: s, d: d, tid: tid, owner: owner}
}

// T-1957: nothing goes without the setting; with it the old entries go, with the names that hold them and the
// similar words that point at them; a used one stays; in batches; the version is raised; the line.
func TestRetention(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	with, without := d.SeedTenant(t, "with").String(), d.SeedTenant(t, "without").String()
	for _, tid := range []string{with, without} {
		s := seedVault(t, d, tid)
		// The family name was used yesterday; the rest long ago. 2,500 more old entries: more than two batches.
		d.SuperExecReplica(t, "age", `UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 100 WHERE tenant_id = $1::uuid`, tid)
		d.SuperExecReplica(t, "use", `UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 1 WHERE id = $1::uuid`, s.family)
		d.SuperExecReplica(t, "many", `INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, number, lookup, key_version, sealed, last_used_on)
			SELECT $1::uuid, pandokos.uuid_v7(), $2::uuid, 'email', g, decode(md5(g::text), 'hex'), 1, decode(repeat('00', 61), 'hex'), CURRENT_DATE - 100
			FROM generate_series(1, 2500) g`, tid, s.scope)
		d.SuperExecReplica(t, "count", `UPDATE pandokos.pseudonymization_scope SET entries = entries + 2500 WHERE id = $1::uuid`, s.scope)
	}
	d.SuperExecReplica(t, "setting", `UPDATE pandokos.pseudonymization_settings SET unused_retention_days = 30 WHERE tenant_id = $1::uuid`, with)
	before := rows(t, d, without)
	log := &testutil.LogBuffer{}
	start(t, retentionJob(t, d, log))
	eventually(t, 60*time.Second, "the old entries are gone", func() bool { return rows(t, d, with)["pseudonymization_entry"] == 1 })
	if got := rows(t, d, without); got["pseudonymization_entry"] != before["pseudonymization_entry"] {
		t.Errorf("a tenant without the setting lost entries: %v", got)
	}
	if got := rows(t, d, with); got["pseudonymization_person_entry"] != 1 || got["pseudonymization_person"] != 1 {
		t.Errorf("the person and its remaining word: %v", got)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_person_entry WHERE tenant_id = $1::uuid AND form = 0`, with); n != 1 {
		t.Error("the word left of a declared name is not a value of the person")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid AND name = 'contact-1' AND entries = 1 AND version > 0`, with); n != 1 {
		t.Error("the scope's count or version did not change")
	}
	eventually(t, 10*time.Second, "the line", func() bool { return len(log.Find(t, "pseudonymization retention applied")) > 0 })
	line := log.Find(t, "pseudonymization retention applied")[0]
	if line["level"] != "INFO" || line["entries"] != float64(2503) || line["scopes"] != float64(1) || line["tenants"] != float64(1) {
		t.Errorf("the line: %v entries, %v scopes, %v tenants at %v", line["entries"], line["scopes"], line["tenants"], line["level"])
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE action LIKE 'pseudonymization%'`); n != 0 {
		t.Errorf("the job wrote %d audit rows", n)
	}
}

// T-1958: the recovery from a lost key removes what was sealed under it and the scopes that have only a
// fingerprint, with their counters.
func TestRecoveryFromALostKey(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	tid := d.SeedTenant(t, "lost").String()
	d.SeedDataKey(t, tid)
	seedVault(t, d, tid)
	report, err := d.RecoverLostKEK(t, d.KEKVersion(t))
	if err != nil {
		t.Fatalf("the recovery script: %v", err)
	}
	got := rows(t, d, tid)
	if got["pseudonymization_entry"] != 0 || got["pseudonymization_person_entry"] != 0 {
		t.Errorf("sealed entries or their links stay: %v", got)
	}
	if got["pseudonymization_scope"] != 2 || got["pseudonymization_counter"] != 2 {
		t.Errorf("want the two scopes with a clear name and their counters: %v", got)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_settings WHERE tenant_id = $1::uuid AND name_key_version IS NULL AND scopes = 2`, tid); n != 1 {
		t.Error("the settings keep the version of the key, or the count of scopes")
	}
	// The report prints how many erased scopes it deleted.
	told := false
	for what, n := range report {
		if strings.Contains(what, "scope") && n == "1" {
			told = true
		}
	}
	if !told {
		t.Error("the script does not report the erased scope it deleted")
	}
}

// T-2005, the eraser: bindings and policies are removed in batches, bindings first, and another tenant keeps its own.
func TestEraserRemovesThePolicies(t *testing.T) {
	t.Parallel()
	erase := vaultLifecycle(t).Erase
	d := newDB(t)
	gone, kept := seedPolicies(t, d, "gone"), seedPolicies(t, d, "kept")
	id, err := tenant.ParseID(gone.tid)
	if err != nil {
		t.Fatal(err)
	}
	count := func(tbl, tid string) int {
		return d.Count(t, `SELECT count(*)::int FROM pandokos.`+tbl+` WHERE tenant_id = $1::uuid`, tid)
	}
	worker := d.Open(t, store.RoleWorker)
	// Two bindings and then two policies, one row at a time.
	for step, want := range [][2]int{{1, 2}, {0, 2}, {0, 1}, {0, 0}} {
		var left int64
		if err := worker.WithTenant(ctxFor(t), id, func(ctx context.Context, tx store.Tx) (err error) {
			left, err = erase(ctx, tx, 1)
			return err
		}); err != nil {
			t.Fatalf("step %d: %v", step, err)
		}
		if b, p := count("pseudonymization_binding", gone.tid), count("pseudonymization_policy", gone.tid); b != want[0] || p != want[1] || (left > 0) != (b+p > 0) {
			t.Fatalf("step %d: %d bindings, %d policies, %d reported", step, b, p, left)
		}
	}
	if count("pseudonymization_binding", kept.tid) != 2 || count("pseudonymization_policy", kept.tid) != 2 {
		t.Error("the other tenant lost rows")
	}
}

// T-2005, the move: the two tables are records, orders 77 and 78, their rows travel as they are, and CheckSecrets
// opens the content of each policy and fails on a swapped one.
func TestMoveCarriesThePolicies(t *testing.T) {
	t.Parallel()
	part := vaultLifecycle(t).Move
	var tables []move.Table
	var names []string
	for _, tb := range move.Inventory([]move.Part{part}) {
		if slices.Contains(movedTableNames, tb.Name) {
			tables, names = append(tables, tb), append(names, tb.Name)
		}
	}
	if !slices.Equal(names, movedTableNames) {
		t.Fatalf("the inventory has %v", names)
	}
	for i, tb := range tables[6:] {
		if tb.Order != 77+i || tb.Class != move.ClassRecord {
			t.Errorf("%s: order %d, class %q", tb.Name, tb.Order, tb.Class)
		}
		for what, sql := range map[string]string{"export": tb.Export, "delete": tb.Delete, "count": tb.Count} {
			if !strings.Contains(sql, "pandokos."+tb.Name) || !strings.Contains(sql, move.ByTenant) {
				t.Errorf("%s of %s names another table or filters no tenant", what, tb.Name)
			}
		}
	}

	d := newDB(t)
	id := d.SeedTenant(t, "moved")
	account := d.SeedServiceAccount(t, id, "program")
	s, ctx := adminStore(t, d), asPlatform(t)
	for _, p := range []policy.Policy{named("main", asDefault, withTerms("Aurora")), named("second", withTerms("Boreale")), named("bare")} {
		if _, err := s.PutPolicy(ctx, id, p, true, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetBinding(ctx, id, account, psstore.Target{Policy: "second"}, true, nil); err != nil {
		t.Fatal(err)
	}
	dst := d.Copy(t)
	dst.SuperExecReplica(t, "empty bindings", `DELETE FROM pandokos.pseudonymization_binding`)
	dst.SuperExecReplica(t, "empty policies", `DELETE FROM pandokos.pseudonymization_policy`)
	files := map[string][]byte{}
	for _, tb := range tables {
		var buf bytes.Buffer
		databases := []*dbtest.Database{d, dst}
		if slices.Contains(vaultTables, tb.Name) {
			databases = databases[:1] // the destination has the rows of the vault already
		}
		for i, db := range databases {
			tx, err := db.Super(t).Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{`SELECT pg_catalog.set_config('app.tenant_id', '` + id.String() + `', true)`, `SET LOCAL session_replication_role = replica`} {
				if _, err := tx.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			if i == 0 {
				_, err = tx.Conn().PgConn().CopyTo(ctx, &buf, tb.Export)
				files[tb.Name] = slices.Clone(buf.Bytes())
			} else {
				_, err = tx.Conn().PgConn().CopyFrom(ctx, &buf, tb.Import)
			}
			if err != nil {
				t.Fatalf("copy %s: %v", tb.Name, err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	src, got := d.TableDigests(t, id), dst.TableDigests(t, id)
	for _, tbl := range policyTables {
		if src[tbl] == "" || src[tbl] != got[tbl] {
			t.Errorf("the rows of %s differ after the move", tbl)
		}
	}
	a, err := adminStore(t, dst).AppliedPolicy(ctx, id, account)
	if err != nil || a.Policy == nil || a.Policy.Name != "second" || len(a.Policy.Content.Terms) != 1 {
		t.Errorf("the policy does not apply at the destination: %v", err)
	}

	open := bundleKeys(t, d, id)
	const tbl = "pseudonymization_policy"
	rows := files[tbl]
	if n, err := part.CheckSecrets(writeBundle(t, id.String(), files), id.String(), open); err != nil || n != 2 {
		t.Errorf("CheckSecrets opens %d contents: %v", n, err)
	}
	// The contents of the two policies exchanged.
	at := slices.Index(part.Columns[tbl], "sealed")
	lines := strings.Split(strings.TrimRight(string(rows), "\n"), "\n")
	var with []int
	for i, l := range lines {
		if strings.Split(l, "\t")[at] != `\N` {
			with = append(with, i)
		}
	}
	if at < 0 || len(with) != 2 {
		t.Fatalf("%d policies with a content in the bundle", len(with))
	}
	x, y := strings.Split(lines[with[0]], "\t"), strings.Split(lines[with[1]], "\t")
	x[at], y[at] = y[at], x[at]
	lines[with[0]], lines[with[1]] = strings.Join(x, "\t"), strings.Join(y, "\t")
	files[tbl] = []byte(strings.Join(lines, "\n") + "\n")
	if _, err := part.CheckSecrets(writeBundle(t, id.String(), files), id.String(), open); err == nil {
		t.Error("CheckSecrets accepts a swapped content")
	} else if strings.Contains(err.Error(), "Aurora") || strings.Contains(err.Error(), "Boreale") {
		t.Error("the error holds a term")
	}
}

// bundleKeys opens the data keys of a tenant of the database, as the move gives them to CheckSecrets.
func bundleKeys(t testing.TB, d *dbtest.Database, id tenant.ID) func(vault.Domain, string) (*vault.DataKey, error) {
	t.Helper()
	db, ctx := d.Open(t, store.RoleAdmin), ctxFor(t)
	keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, d), DB: db})
	if err != nil {
		t.Fatal(err)
	}
	return func(domain vault.Domain, version string) (dk *vault.DataKey, err error) {
		v, err := strconv.ParseInt(version, 10, 32)
		if err != nil {
			return nil, err
		}
		err = db.WithTenant(ctx, id, func(ctx context.Context, tx store.Tx) error {
			var kek string
			var wrapped []byte
			if err := tx.QueryRow(ctx, `SELECT kek_version, wrapped_key FROM pandokos.tenant_data_key WHERE version = $1`, v).Scan(&kek, &wrapped); err != nil {
				return err
			}
			raw, err := keys.UnwrapDataKey(ctx, tx, id, int32(v), kek, wrapped)
			if err != nil {
				return err
			}
			dk, err = vault.NewDataKey(raw, domain, id, int32(v))
			return err
		})
		return dk, err
	}
}

// writeBundle writes the files of a tenant's tables as a bundle of a move holds them.
func writeBundle(t testing.TB, tid string, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(move.TenantTablePath(tid, name)))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// T-2006: the recovery from a lost key marks the policies whose content was sealed under it, keeps their bindings and
// counts, and reports them; a call under one is refused until it is written again.
func TestRecoveryMarksThePolicies(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	id := d.SeedTenant(t, "lost")
	account := d.SeedServiceAccount(t, id, "program")
	s, ctx := adminStore(t, d), asPlatform(t)
	for _, p := range []policy.Policy{named("main", asDefault, withTerms("Aurora", "Boreale")), named("bare")} {
		if _, err := s.PutPolicy(ctx, id, p, true, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetBinding(ctx, id, account, psstore.Target{Policy: "main"}, true, nil); err != nil {
		t.Fatal(err)
	}
	run := func() (told string) {
		report, err := d.RecoverLostKEK(t, d.KEKVersion(t))
		if err != nil {
			t.Fatalf("the recovery script: %v", err)
		}
		for what, n := range report {
			if strings.Contains(what, "policies") {
				told = n
			}
		}
		return told
	}
	if told := run(); told != "1" {
		t.Errorf("the script reports %q policies", told)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_policy
		WHERE name = 'main' AND content_lost AND sealed IS NULL AND key_version IS NULL AND terms = 2 AND version = 2 AND is_default`); n != 1 {
		t.Error("the policy is not marked, or lost its counts")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_policy WHERE name = 'bare' AND NOT content_lost AND version = 1`); n != 1 {
		t.Error("a policy with no content was touched")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_binding`); n != 1 {
		t.Error("the binding is gone")
	}
	var unusable *psstore.UnusableError
	if _, err := adminStore(t, d).AppliedPolicy(ctx, id, account); !errors.As(err, &unusable) || unusable.Cause != "lost" {
		t.Errorf("a call under the lost policy: %v", err)
	}
	// The next start activates a key; the policy is written again.
	d.ActivateKEK(t, d.KEKVersion(t))
	s = adminStore(t, d)
	if _, err := s.PutPolicy(ctx, id, named("main", asDefault, withTerms("Aurora")), true, nil); err != nil {
		t.Fatalf("write it again: %v", err)
	}
	if a, err := s.AppliedPolicy(ctx, id, account); err != nil || a.Policy == nil || len(a.Policy.Content.Terms) != 1 {
		t.Errorf("after it is written again: %v", err)
	}
}

// T-2825: a policy travels in a move with the columns of the schema, which has neither of the members that only 0.x
// used, and the check of a bundle reads its sealed content by those positions.
func TestMoveCarriesThePolicy(t *testing.T) {
	t.Parallel()
	part := vaultLifecycle(t).Move
	const table = "pseudonymization_policy"
	var policies move.Table
	for _, tb := range move.Inventory([]move.Part{part}) {
		if tb.Name == table {
			policies = tb
		}
	}
	d := newDB(t)
	w := worldOn(t, d, newServer(t, d, newRecognizer(t)))
	d.CompleteUpgrade(t)
	w.putPolicy(t, "main", obj{"default": true, "kinds": []string{"email"},
		"terms": []obj{{"label": "PROJECT", "values": []string{"Aurora"}}}})
	ctx := ctxFor(t)
	var catalogue []string
	if err := d.Super(t).QueryRow(ctx, `SELECT array_agg(column_name::text ORDER BY ordinal_position) FROM information_schema.columns
		WHERE table_schema = 'pandokos' AND table_name = $1`, table).Scan(&catalogue); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(part.Columns[table], catalogue) {
		t.Errorf("the columns of a policy are %v, the catalogue's %v", part.Columns[table], catalogue)
	}
	for _, gone := range []string{"ordinary_words", "labels"} {
		if slices.Contains(catalogue, gone) || strings.Contains(policies.Export+policies.Import, gone) {
			t.Errorf("a move still names %s", gone)
		}
	}
	id, err := tenant.ParseID(w.tid)
	if err != nil {
		t.Fatal(err)
	}
	dst := d.Copy(t)
	dst.SuperExecReplica(t, "empty the policies", `DELETE FROM pandokos.`+table)
	var buf bytes.Buffer
	copyIn := func(db *dbtest.Database, run func(tx pgx.Tx) error) {
		t.Helper()
		tx, err := db.Super(t).Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck // after a commit there is nothing to undo
		for _, q := range []string{`SELECT pg_catalog.set_config('app.tenant_id', '` + w.tid + `', true)`, `SET LOCAL session_replication_role = replica`} {
			if _, err := tx.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		if err := run(tx); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	copyIn(d, func(tx pgx.Tx) error {
		_, err := tx.Conn().PgConn().CopyTo(ctx, &buf, policies.Export)
		return err
	})
	exported := buf.String()
	copyIn(dst, func(tx pgx.Tx) error {
		_, err := tx.Conn().PgConn().CopyFrom(ctx, &buf, policies.Import)
		return err
	})
	if src, got := d.TableDigests(t, id)[table], dst.TableDigests(t, id)[table]; src == "" || src != got {
		t.Error("the policy differs after the move")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, filepath.FromSlash(move.TenantTablePath(w.tid, table)))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(exported), 0o600); err != nil {
		t.Fatal(err)
	}
	// The check reads the entries first: an empty file of them.
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), filepath.Base(move.TenantTablePath(w.tid, "pseudonymization_entry"))), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, d), DB: d.Open(t, store.RoleAdmin)})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := part.CheckSecrets(dir, w.tid, opener(t, d, keys, id)); err != nil || n != 1 {
		t.Errorf("CheckSecrets opens %d contents: %v", n, err)
	}
}
