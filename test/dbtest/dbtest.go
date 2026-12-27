package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/store/migrations"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	cbmigrations "github.com/pandokos/pandokos/internal/modules/credentialbroker/migrations"
	gwmigrations "github.com/pandokos/pandokos/internal/modules/llmgateway/migrations"
	psmigrations "github.com/pandokos/pandokos/internal/modules/pseudonymization/migrations"
	"github.com/pandokos/pandokos/test/testutil"
)

var roleNames = []string{"owner", "gateway", "admin", "worker"}

// shared is what a Database and its pooled view have in common.
type shared struct {
	admin     *pgx.ConnConfig // superuser, direct, to the maintenance database
	users     map[string]string
	passwords map[string]string
	extra     []string // logins created by CreateLogin
	// moveSecrets are the passwords of the users of TransferUser and PlainOwnerMember.
	moveSecrets []string
	root        testing.TB
	kekFile     string // made by the first call of Env, for the life of the database
	mu          sync.Mutex
	helper      *pgx.Conn // the connection of Count, made by its first call
	adminDB     *store.DB // the admin pool of the people seeds, made by the first of them
	workerDB    *store.DB // the worker pool of the deletion helpers, made by the first of them
}

// Database is one test database with its four login users.
type Database struct {
	Name string
	Host string // where the product connects: PostgreSQL, or PgBouncer for a pooled view
	Port int

	s  *shared
	ms []migrate.Migration // the kernel's migrations and those of the modules the database was made for
}

func randHex(tb testing.TB, n int) string {
	tb.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		tb.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func ctx30() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

func ident(parts ...string) string { return pgx.Identifier(parts).Sanitize() }

// New creates an empty database and four login users, and registers their removal.
// It fails or skips the test according to the gate.
func New(tb testing.TB, opts ...Option) *Database {
	tb.Helper()
	return create(tb, false, opts)
}

// Require skips or fails the test as New would when there is no database, for a test that has something to start
// before its database.
func Require(tb testing.TB) {
	tb.Helper()
	switch act, msg := gate(EnvDatabaseURL, EnvNoDatabase, os.Getenv(EnvDatabaseURL), os.Getenv(EnvNoDatabase), os.Getenv("CI")); act {
	case skip:
		tb.Skip(msg)
	case fail:
		tb.Fatal(msg)
	}
}

// create is New; with migrated it copies the database from the template that holds the schema of
// every embedded migration (see template.go) instead of leaving it empty.
func create(tb testing.TB, migrated bool, opts []Option) *Database {
	tb.Helper()
	ms := migrationsOf(tb, opts)
	Require(tb)
	cfg, err := pgx.ParseConfig(os.Getenv(EnvDatabaseURL))
	if err != nil {
		tb.Fatal("PANDOKOS_TEST_DATABASE_URL is not a valid PostgreSQL URL")
	}
	ctx, cancel := ctx30()
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		tb.Fatalf("cannot reach the test database: %v", err)
	}
	tb.Cleanup(func() {
		c, cancel := ctx30()
		defer cancel()
		_ = admin.Close(c)
	})

	rolesSQL, err := os.ReadFile(filepath.Join(testutil.RepoRoot(tb), "deploy", "postgres", "roles.sql"))
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := admin.Exec(ctx, string(rolesSQL)); err != nil {
		tb.Fatalf("roles.sql: %v", err)
	}

	name := "pdk_t_" + randHex(tb, 4)
	createDB := "CREATE DATABASE " + ident(name) + " OWNER pandokos_owner"
	if migrated {
		createDB += " TEMPLATE " + ident(migratedTemplate(tb, cfg, string(rolesSQL), ms))
	}
	for _, q := range []string{
		createDB,
		"REVOKE ALL ON DATABASE " + ident(name) + " FROM PUBLIC",
		"GRANT CONNECT ON DATABASE " + ident(name) + " TO pandokos_gateway, pandokos_admin, pandokos_worker",
	} {
		if _, err := admin.Exec(ctx, q); err != nil {
			tb.Fatalf("%s: %v", q, err)
		}
	}

	s := &shared{admin: cfg, users: map[string]string{}, passwords: map[string]string{}, root: tb}
	d := &Database{Name: name, Host: cfg.Host, Port: int(cfg.Port), s: s, ms: ms}
	tb.Cleanup(func() {
		c, cancel := ctx30()
		defer cancel()
		if _, err := admin.Exec(c, "DROP DATABASE IF EXISTS "+ident(name)+" WITH (FORCE)"); err != nil {
			tb.Logf("cleanup: drop database: %v", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, u := range s.users {
			if _, err := admin.Exec(c, "DROP ROLE IF EXISTS "+ident(u)); err != nil {
				tb.Logf("cleanup: drop role: %v", err)
			}
		}
		for _, u := range s.extra {
			if _, err := admin.Exec(c, "DROP ROLE IF EXISTS "+ident(u)); err != nil {
				tb.Logf("cleanup: drop role: %v", err)
			}
		}
	})

	for _, r := range roleNames {
		pw := randHex(tb, 16)
		user := name + "_" + r
		var stmt string
		if err := admin.QueryRow(ctx,
			`SELECT format('CREATE ROLE %I LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L IN ROLE %I', $1::text, $2::text, $3::text)`,
			user, pw, "pandokos_"+r).Scan(&stmt); err != nil {
			tb.Fatalf("building the CREATE ROLE statement: %v", err)
		}
		if _, err := admin.Exec(ctx, stmt); err != nil {
			tb.Fatalf("creating the login for %s: %v", r, err)
		}
		s.users[r], s.passwords[r] = user, pw
	}
	return d
}

// NewMigrated is New followed by Migrate. The schema is not built by running the migrations in
// every test: the database is a copy of a template database that holds the schema of the embedded
// migrations (CREATE DATABASE ... TEMPLATE, see template.go); Migrate then finds nothing pending,
// checks the ledger against the embedded migrations, and activates the key of the database.
func NewMigrated(tb testing.TB, opts ...Option) *Database {
	tb.Helper()
	d := create(tb, true, opts)
	d.Migrate(tb)
	return d
}

// Module is what the helpers need of a module of the contract to find its migrations. It is
// module.Module's methods that name no kernel package, so that this package, which the tests of every
// kernel package import, does not import internal/kernel/module.
type Module interface {
	Name() string
	Migrations() fs.FS
}

// Option changes how a database is made.
type Option func(*config)

type config struct {
	modules []Module
	set     bool // WithModules was given: modules is the whole list, even when empty
}

// gatewayMigrations stands for the llm-gateway when no list is given, under the name of its module. This list
// repeats the one of internal/composition: this package cannot import it, because the internal tests of the
// modules it composes import this package.
type gatewayMigrations struct{}

func (gatewayMigrations) Name() string      { return "llm-gateway" }
func (gatewayMigrations) Migrations() fs.FS { return gwmigrations.FS() }

// brokerMigrations stands for the credential broker when no list is given.
type brokerMigrations struct{}

func (brokerMigrations) Name() string      { return "credential-broker" }
func (brokerMigrations) Migrations() fs.FS { return cbmigrations.FS() }

// pseudonymizationMigrations stands for pseudonymization when no list is given.
type pseudonymizationMigrations struct{}

func (pseudonymizationMigrations) Name() string      { return "pseudonymization" }
func (pseudonymizationMigrations) Migrations() fs.FS { return psmigrations.FS() }

// WithModules makes the database for a list of modules: the kernel's migrations and theirs, merged as
// the binary merges them. Without the option the list is the one of the binary: the kernel's migrations and
// each module's (their directories are leaf packages, so this package needs not import the modules).
// A list with a module that has migrations gets its own template database.
func WithModules[M Module](ms ...M) Option {
	return func(c *config) {
		c.modules, c.set = nil, true
		for _, m := range ms {
			c.modules = append(c.modules, m)
		}
	}
}

// loadedMigrations holds the merged migrations by the names of the modules, parsed once per test process:
// parsing them takes regular expressions over every file, which is slow under the race detector, and every
// Open asks.
var loadedMigrations struct {
	mu sync.Mutex
	by map[string][]migrate.Migration
}

func migrationsOf(tb testing.TB, opts []Option) []migrate.Migration {
	tb.Helper()
	var c config
	for _, o := range opts {
		o(&c)
	}
	if !c.set {
		c.modules = []Module{gatewayMigrations{}, brokerMigrations{}, pseudonymizationMigrations{}}
	}
	names := make([]string, len(c.modules))
	owners := make([]migrations.Owner, len(c.modules))
	for i, m := range c.modules {
		names[i] = m.Name()
		owners[i] = migrations.Owner{Name: m.Name(), FS: m.Migrations()}
	}
	key := strings.Join(names, ",")
	loadedMigrations.mu.Lock()
	defer loadedMigrations.mu.Unlock()
	ms, ok := loadedMigrations.by[key]
	if !ok {
		var err error
		if ms, err = migrations.Merge(owners); err != nil {
			tb.Fatal(err)
		}
		if loadedMigrations.by == nil {
			loadedMigrations.by = map[string][]migrate.Migration{}
		}
		loadedMigrations.by[key] = ms
	}
	return slices.Clone(ms) // a caller may reslice or reorder its own copy
}

func (d *Database) embedded(tb testing.TB) []migrate.Migration {
	tb.Helper()
	return slices.Clone(d.ms)
}

// Migrate applies the embedded migrations with the owner user (store.Migrate) and activates the
// version of the database's key (KEKFile), as serve does at its start, when none is active.
func (d *Database) Migrate(tb testing.TB) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	if _, err := store.Migrate(ctx, d.ConnOptions("owner"), d.embedded(tb), "test"); err != nil {
		tb.Fatalf("migrate: %v", err)
	}
	d.activateKEK(tb)
}

// MigrateTo applies the first n embedded migrations with the owner user, for tests of an upgrade
// that need the schema as it was before the last ones.
func (d *Database) MigrateTo(tb testing.TB, n int) {
	tb.Helper()
	ms := d.embedded(tb)
	if n < 0 || n > len(ms) {
		tb.Fatalf("MigrateTo(%d): there are %d migrations", n, len(ms))
	}
	ctx, cancel := ctx30()
	defer cancel()
	if _, err := store.Migrate(ctx, d.ConnOptions("owner"), ms[:n], "test"); err != nil {
		tb.Fatalf("migrate to %d: %v", n, err)
	}
}

// Pooled returns a view of the same database reached through PgBouncer. It fails or skips the
// test according to the pooler gate.
func (d *Database) Pooled(tb testing.TB) *Database {
	tb.Helper()
	addr := os.Getenv(EnvPoolerAddr)
	switch act, msg := gate(EnvPoolerAddr, EnvNoPooler, addr, os.Getenv(EnvNoPooler), os.Getenv("CI")); act {
	case skip:
		tb.Skip(msg)
	case fail:
		tb.Fatal(msg)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		tb.Fatalf("%s is not host:port", EnvPoolerAddr)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		tb.Fatalf("%s has no valid port", EnvPoolerAddr)
	}
	cp := *d
	cp.Host, cp.Port = host, n
	return &cp
}

// CAFile returns the file with the certificate authority of the test PostgreSQL. It fails or
// skips the test according to the gate (missing variable: fail; opt-out variable outside CI: skip).
func CAFile(tb testing.TB) string {
	tb.Helper()
	f := os.Getenv(EnvDatabaseCAFile)
	switch act, msg := gate(EnvDatabaseCAFile, EnvNoDatabaseTLS, f, os.Getenv(EnvNoDatabaseTLS), os.Getenv("CI")); act {
	case skip:
		tb.Skip(msg)
	case fail:
		tb.Fatal(msg)
	}
	return f
}

// EachMode runs fn in a sub-test "direct" and in a sub-test "pooler", each with its own
// migrated database; the pooler one is reached through PgBouncer.
func EachMode(t *testing.T, fn func(t *testing.T, d *Database)) {
	t.Helper()
	t.Run("direct", func(t *testing.T) {
		fn(t, NewMigrated(t))
	})
	t.Run("pooler", func(t *testing.T) {
		d := create(t, true, nil)
		p := d.Pooled(t)
		d.Migrate(t)
		fn(t, p)
	})
}

// User returns the login name for "owner", "gateway", "admin" or "worker".
func (d *Database) User(role string) string {
	u, ok := d.s.users[role]
	if !ok {
		panic("dbtest: unknown role " + role)
	}
	return u
}

// Passwords returns the four passwords, then those of the users of TransferUser and PlainOwnerMember made
// so far, for assertions that they never appear in an output.
func (d *Database) Passwords() []string {
	var out []string
	for _, r := range roleNames {
		out = append(out, d.s.passwords[r])
	}
	d.s.mu.Lock()
	defer d.s.mu.Unlock()
	return append(out, d.s.moveSecrets...)
}

func (d *Database) options(user, password string) store.ConnOptions {
	return store.ConnOptions{
		Host: d.Host, Port: d.Port, Database: d.Name, User: user,
		Password: secret.New(password), TLSMode: "disable", ConnectTimeout: 5 * time.Second,
	}
}

// ConnOptions returns the product's connection options for that user (TLS mode "disable",
// connect timeout 5 s), towards d.Host and d.Port.
func (d *Database) ConnOptions(role string) store.ConnOptions {
	return d.options(d.User(role), d.s.passwords[role])
}

// Open returns a checked store.DB for the role (store.Open, then Check), closed at cleanup.
func (d *Database) Open(tb testing.TB, role store.Role) *store.DB {
	tb.Helper()
	return d.OpenSized(tb, role, 4)
}

// OpenPinned is Open for a cell pinned to one tenant (sprint 8.3, section 5.1): the store carries the pin and
// calls onRefusal (when not nil) with the guard each time it refuses another tenant.
func (d *Database) OpenPinned(tb testing.TB, role store.Role, pin tenant.Pin, onRefusal func(guard string)) *store.DB {
	tb.Helper()
	db, err := store.Open(store.Options{
		Conn: d.ConnOptions(string(role)), Role: role, MaxConns: 4, Migrations: d.migrationsInPlace(tb), Pin: pin, OnPinRefusal: onRefusal,
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(db.Close)
	ctx, cancel := ctx30()
	defer cancel()
	if err := db.Check(ctx); err != nil {
		tb.Fatalf("check: %v", err)
	}
	return db
}

// migrationsInPlace returns the migrations that a store of this database is checked against: the embedded ones, or,
// while the schema is older (MigrateTo, the upgrade tests), those it holds, so that a test can read and write as the
// previous release did.
func (d *Database) migrationsInPlace(tb testing.TB) []migrate.Migration {
	tb.Helper()
	ms := d.embedded(tb)
	var version int
	var err error
	d.WithSuper(tb, func(ctx context.Context, c *SuperConn) {
		err = c.QueryRow(ctx, `SELECT COALESCE(max(version), 0) FROM pandokos.schema_migration`).Scan(&version)
	})
	if err == nil && version > 0 && version < len(ms) {
		return ms[:version]
	}
	return ms
}

// OpenSized is Open with a pool of at most maxConns connections.
func (d *Database) OpenSized(tb testing.TB, role store.Role, maxConns int) *store.DB {
	tb.Helper()
	db, err := store.Open(store.Options{
		Conn: d.ConnOptions(string(role)), Role: role, MaxConns: maxConns, Migrations: d.migrationsInPlace(tb),
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(db.Close)
	ctx, cancel := ctx30()
	defer cancel()
	if err := db.Check(ctx); err != nil {
		tb.Fatalf("check: %v", err)
	}
	return db
}

func (d *Database) rawConfig(tb testing.TB, user, password, host string, port int) *pgx.ConnConfig {
	tb.Helper()
	cfg, err := pgx.ParseConfig(fmt.Sprintf("host=%s port=%d dbname=%s user=%s sslmode=disable", host, port, d.Name, user))
	if err != nil {
		tb.Fatal(err)
	}
	cfg.Password = password
	cfg.RuntimeParams = map[string]string{"application_name": "pandokos-test"}
	return cfg
}

func (d *Database) connect(tb testing.TB, cfg *pgx.ConnConfig) *pgx.Conn {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		tb.Fatalf("connect as %s: %v", cfg.User, err)
	}
	tb.Cleanup(func() {
		c, cancel := ctx30()
		defer cancel()
		_ = conn.Close(c)
	})
	return conn
}

// Connect returns a raw connection logged in as that user, towards d.Host and d.Port, in
// QueryExecModeExec, closed at cleanup. Tests use it to play code that bypasses the helper.
func (d *Database) Connect(tb testing.TB, role string) *pgx.Conn {
	tb.Helper()
	cfg := d.rawConfig(tb, d.User(role), d.s.passwords[role], d.Host, d.Port)
	cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.StatementCacheCapacity = 0
	cfg.DescriptionCacheCapacity = 0
	return d.connect(tb, cfg)
}

// ConnectWith returns a raw connection for connection options made by CreateLogin (or
// ConnOptions), in QueryExecModeExec, closed at cleanup.
func (d *Database) ConnectWith(tb testing.TB, o store.ConnOptions) *pgx.Conn {
	tb.Helper()
	cfg := d.rawConfig(tb, o.User, o.Password.Reveal(), o.Host, o.Port)
	cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.StatementCacheCapacity = 0
	cfg.DescriptionCacheCapacity = 0
	return d.connect(tb, cfg)
}

// Super returns a superuser connection to this database (always direct). It bypasses
// row-level security: tests use it to arrange data and to verify.
func (d *Database) Super(tb testing.TB) *pgx.Conn {
	tb.Helper()
	cfg := d.s.admin.Copy()
	cfg.Database = d.Name
	return d.connect(tb, cfg)
}

// SuperConn is the connection of the superuser that WithSuper gives its callback: a test outside the store names the type through it.
type SuperConn = pgx.Conn

// WithSuper calls fn with a superuser connection to this database (always direct) and closes the
// connection when fn returns. Super keeps its connection until the test ends, which is too long
// for a helper that a test calls in a polling loop, and for one that writes a seed: the packages
// share one server, and their parallel tests used up its connections (SQLSTATE 53300).
func (d *Database) WithSuper(tb testing.TB, fn func(ctx context.Context, c *SuperConn)) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	cfg := d.s.admin.Copy()
	cfg.Database = d.Name
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		tb.Fatalf("connect as %s: %v", cfg.User, err)
	}
	defer func() { _ = conn.Close(ctx) }()
	fn(ctx, conn)
}

// superTx runs fn in a transaction of the superuser on a connection of its own, closed when fn returns.
func (d *Database) superTx(ctx context.Context, tb testing.TB, fn func(tx pgx.Tx) error) error {
	tb.Helper()
	var err error
	d.WithSuper(tb, func(_ context.Context, c *SuperConn) { err = pgx.BeginFunc(ctx, c, fn) })
	return err
}

// CreateLogin creates one more login user "<database>_<suffix>" with the given attribute
// clause (for example "SUPERUSER" or "") and memberships, removed at cleanup, and returns
// connection options for it.
func (d *Database) CreateLogin(tb testing.TB, suffix, attributes string, memberOf ...string) store.ConnOptions {
	tb.Helper()
	user := d.Name + "_" + suffix
	pw := randHex(tb, 16)
	ctx, cancel := ctx30()
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, d.s.admin)
	if err != nil {
		tb.Fatalf("cannot reach the test database: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	var stmt string
	if err := admin.QueryRow(ctx, `SELECT format('CREATE ROLE %I LOGIN '||$3::text||' PASSWORD %L', $1::text, $2::text)`, user, pw, attributes).Scan(&stmt); err != nil {
		tb.Fatalf("building the CREATE ROLE statement: %v", err)
	}
	if _, err := admin.Exec(ctx, stmt); err != nil {
		tb.Fatalf("creating the login %s: %v", suffix, err)
	}
	d.s.mu.Lock()
	d.s.extra = append(d.s.extra, user)
	d.s.mu.Unlock()
	for _, m := range memberOf {
		if _, err := admin.Exec(ctx, "GRANT "+ident(m)+" TO "+ident(user)); err != nil {
			tb.Fatalf("granting %s: %v", m, err)
		}
	}
	d.s.mu.Lock()
	d.s.passwords["extra:"+suffix] = pw
	d.s.mu.Unlock()
	return d.options(user, pw)
}

// InsertLinkedTenant inserts a tenant whose name is $1, in an organization of its own under a random name, and
// returns its ID. It is for the tests that write the tenant with their own connection, in state provisioning.
const InsertLinkedTenant = `WITH o AS (INSERT INTO pandokos.organization (name, max_tenants) VALUES ('o-' || substr(md5(random()::text), 1, 16), 1) RETURNING id),
	t AS (INSERT INTO pandokos.tenant (name) VALUES ($1) RETURNING id),
	l AS (INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) SELECT t.id, o.id FROM t, o)
	SELECT id::text FROM t`

// SeedTenant inserts an active tenant through Super, in an organization of its own that has the tenant's name and
// may hold that one tenant, as the adoption of a tenant made it. The tenant has no data key.
func (d *Database) SeedTenant(tb testing.TB, name string) tenant.ID {
	tb.Helper()
	return d.seedActiveTenant(tb, name, `WITH o AS (INSERT INTO pandokos.organization (name, max_tenants) VALUES ($1, 1) RETURNING id),
		t AS (INSERT INTO pandokos.tenant (name) VALUES ($1) RETURNING id),
		l AS (INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) SELECT t.id, o.id FROM t, o)
		SELECT id::text FROM t`, name)
}

// SeedTenantBare inserts an active tenant and nothing else through Super: no organization and no link. It is for
// the tests of a schema that has no organizations yet.
func (d *Database) SeedTenantBare(tb testing.TB, name string) tenant.ID {
	tb.Helper()
	return d.seedActiveTenant(tb, name, `INSERT INTO pandokos.tenant (name) VALUES ($1) RETURNING id::text`, name)
}

// seedActiveTenant runs an insert of one tenant that returns its ID, and makes the tenant active.
func (d *Database) seedActiveTenant(tb testing.TB, name, insert string, args ...any) tenant.ID {
	tb.Helper()
	conn := d.Super(tb)
	ctx, cancel := ctx30()
	defer cancel()
	var id string
	if err := conn.QueryRow(ctx, insert, args...).Scan(&id); err != nil {
		tb.Fatalf("seed tenant %s: %v", name, err)
	}
	if _, err := conn.Exec(ctx, "UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid", id); err != nil {
		tb.Fatalf("activate tenant %s: %v", name, err)
	}
	tid, err := tenant.ParseID(id)
	if err != nil {
		tb.Fatal(err)
	}
	return tid
}

// SetAcceptingConnections makes the database refuse (and drop) or accept connections.
func (d *Database) SetAcceptingConnections(tb testing.TB, accept bool) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, d.s.admin)
	if err != nil {
		tb.Fatalf("cannot reach the test database: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if accept {
		if _, err := admin.Exec(ctx, "ALTER DATABASE "+ident(d.Name)+" WITH ALLOW_CONNECTIONS true"); err != nil {
			tb.Fatal(err)
		}
		return
	}
	if _, err := admin.Exec(ctx, "ALTER DATABASE "+ident(d.Name)+" WITH ALLOW_CONNECTIONS false"); err != nil {
		tb.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "SELECT pg_catalog.pg_terminate_backend(pid) FROM pg_catalog.pg_stat_activity WHERE datname = $1 AND pid <> pg_catalog.pg_backend_pid()", d.Name); err != nil {
		tb.Fatal(err)
	}
}

// Env returns the PANDOKOS_DATABASE_* variables for a process: address, name, TLS mode
// "disable", the three runtime users with password files, and the owner user with its
// password file, and PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE with the key-encryption key file of the
// database (made with testutil.WriteKEK on the first call and the same on every later call, so a
// process restarted on the same database finds the key that sealed its data). Password files are
// created with testutil.WriteSecret. It also sets PANDOKOS_PRICING_IMPORT_AT_START=false, so that
// the price import of the first start does not write the audit rows that the tests count; a test
// that wants the import asks for it with EnvWith.
func (d *Database) Env(tb testing.TB) []string {
	tb.Helper()
	return d.EnvWith(tb, nil)
}

// EnvWith is Env with the variables of extra added after it (so that they win), for example
// {"PANDOKOS_PRICING_IMPORT_AT_START": "true"}.
func (d *Database) EnvWith(tb testing.TB, extra map[string]string) []string {
	tb.Helper()
	env := []string{
		"PANDOKOS_DATABASE_ADDRESS=" + net.JoinHostPort(d.Host, strconv.Itoa(d.Port)),
		"PANDOKOS_DATABASE_NAME=" + d.Name,
		"PANDOKOS_DATABASE_TLS_MODE=disable",
	}
	env = append(env, "PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE="+d.KEKFile(tb))
	for _, r := range []string{"gateway", "admin", "worker", "owner"} {
		up := strings.ToUpper(r)
		env = append(env,
			"PANDOKOS_DATABASE_"+up+"_USER="+d.User(r),
			"PANDOKOS_DATABASE_"+up+"_PASSWORD_FILE="+testutil.WriteSecret(tb, "db_"+r, d.s.passwords[r]),
		)
	}
	env = append(env, "PANDOKOS_PRICING_IMPORT_AT_START=false")
	names := make([]string, 0, len(extra))
	for k := range extra {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		env = append(env, k+"="+extra[k])
	}
	return env
}

// StateError returns an error the driver reports for the SQLSTATE code, as the database would
// answer with it; for tests of the code that classifies errors.
func StateError(code string) error {
	return &pgconn.PgError{Code: code, Message: "synthetic " + code}
}
