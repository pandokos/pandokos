//go:build failures

package failures

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// heard is what the calls of a tenant may read again after a notification that is not about the tenant or its
// organization: round trips to the database, beyond those of a call served from the caches.
type heard struct{ key, token, connection int }

// notifications are the payloads that the installation sends on the channel of the caches, "<kind>:" for one that
// names a tenant or an organization. The ones that name nobody are about what every tenant shares.
var notifications = map[string]heard{
	"tenant:": {}, "organization:": {}, "vault:": {}, "catalog:": {}, "limits:": {}, "pseudonymization:": {},
	"probe:":   {},                 // the listener's own
	"platform": {token: 4},         // who a token is: a service account of the platform
	"issuers":  {token: 4},         // the same: an issuer of the platform or its mappings
	"catalog":  {},                 // the first call after it reads the snapshot for everybody
	"limits":   {key: 8, token: 8}, // the rules: a ceiling of the platform on every organization
}

var (
	reSent    = regexp.MustCompile(`pg_notify\('pandokos_cache',\s*'([a-z]+:?)'`)
	reAnySent = regexp.MustCompile(`pg_notify\(`)
)

// sentPayloads reads the payloads in the functions of the migrated database and in the code of the product.
func sentPayloads(t *testing.T, w *world) []string {
	t.Helper()
	found := map[string]bool{}
	read := func(where, text string) {
		sent := reSent.FindAllStringSubmatch(text, -1)
		if n := len(reAnySent.FindAllString(text, -1)); n != len(sent) {
			t.Errorf("%s sends %d notifications and %d of them with a payload that can be read here", where, n, len(sent))
		}
		for _, m := range sent {
			found[m[1]] = true
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rows, err := w.db.Super(t).Query(ctx, `SELECT p.proname, p.prosrc FROM pg_catalog.pg_proc p
		JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'pandokos' AND p.prosrc LIKE '%pg_notify%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	functions := 0
	for rows.Next() {
		var name, body string
		if err := rows.Scan(&name, &body); err != nil {
			t.Fatal(err)
		}
		functions++
		read("the function "+name, body)
	}
	if err := rows.Err(); err != nil || functions == 0 {
		t.Fatalf("%d functions that notify: %v", functions, err)
	}
	root := testutil.RepoRoot(t)
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(b)
			if strings.HasSuffix(path, filepath.Join("store", "listen.go")) { // its payload is a parameter
				text = strings.ReplaceAll(text, "pg_notify('pandokos_cache', $1)", "pg_notify('pandokos_cache', 'probe:'")
			}
			read(path, text)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// TestNotificationsReachWhatTheyAreAbout counts what the calls of a tenant read again after each notification that the
// installation sends, when it is about another tenant, another organization or everybody: nothing for one that names
// somebody else, and one part of what is cached for the others. What another organization or tenant changes itself, its
// ceilings, its issuers and the identities that it maps, costs nothing either. A payload that no cache knows makes the call as cold as
// the first one: a gateway that hears a newer release keeps nothing that it may have to forget.
func TestNotificationsReachWhatTheyAreAbout(t *testing.T) {
	t.Parallel()
	const audience = "pandokos-notifications"
	idp := fakeidp.Start(t, fakeidp.Options{})
	w := newWorld(t, append(instance.BrokerEnv(), "PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost", "PANDOKOS_UPSTREAM_TLS_CA_FILE="+idp.CAFile())...)
	issuer := fixture.IDOf(t, w.cli(w.first.OrgKey, "organization-issuer", "create", "--organization", w.first.Organization,
		"--name", "idp", "--issuer", idp.Issuer(), "--audience", audience))
	// Three tenants of one organization, so that no call warms what another one needs.
	mapped, adapter := w.tenants.AddIn(w.first, "mapped"), w.tenants.AddIn(w.first, "adapter")
	w.cli(mapped.Admin, "subject-mapping", "create", "--tenant", mapped.ID, "--issuer", issuer, "--subject", "workload",
		"--service-account", mapped.SA)
	token := idp.Sign("ES256", idp.Standard("workload", audience, 30*time.Minute))
	w.inst.Canaries.Add(token)
	connected := w.connectionUser(adapter, newExternalAPI(t))
	witness := w.tenants.Add("witness")
	var organization string
	w.db.SuperQueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &organization, w.second.ID)

	if got, want := sentPayloads(t, w), slices.Sorted(maps.Keys(notifications)); !slices.Equal(got, want) {
		t.Fatalf("the installation sends %q, and this test knows %q: say what each new one makes the caches forget", got, want)
	}

	p := w.serve()
	defer p.Stop(t)
	client := newClient()
	calls := map[string]func() answer{
		"key":        func() answer { return call(client, p, "key", w.protected) },
		"token":      func() answer { return call(client, p, "token", token) },
		"connection": func() answer { return send(client, p, "adapter", connected, brokeredPath+"items", "") },
	}
	trips := func(name string, one func() answer) int {
		t.Helper()
		before := w.postgres.Bursts()
		if a := one(); a.status != http.StatusOK {
			t.Fatalf("the call with a %s: %+v", name, a)
		}
		return w.postgres.Bursts() - before
	}
	const quiet = 300 * time.Millisecond // the records of the calls before are written
	// after warms every call, runs the statements and returns what each call costs then. The witness's own payload is
	// sent after what they send, in one transaction: when the witness's call is cold, the others were heard too.
	after := func(statements []string) map[string]int {
		t.Helper()
		for name, one := range calls {
			trips(name, one)
		}
		trips("witness", func() answer { return call(client, p, "witness", witness.Key) })
		if len(statements) > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := pgx.BeginFunc(ctx, w.db.Super(t), func(tx pgx.Tx) error {
				for _, sql := range slices.Concat(statements, []string{"SELECT pg_notify('pandokos_cache', 'tenant:" + witness.ID + "')"}) {
					if _, err := tx.Exec(ctx, sql); err != nil {
						return fmt.Errorf("%s: %w", sql, err)
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, 20*time.Second, "the notifications to be heard", func() bool {
				return trips("witness", func() answer { return call(client, p, "witness", witness.Key) }) >= 10
			})
		}
		cost := map[string]int{}
		for name, one := range calls {
			time.Sleep(quiet)
			cost[name] = trips(name, one)
		}
		return cost
	}
	// What the process does on its own can only add to a count: the least of several rounds is the call's.
	least := func(statements []string, rounds int, enough map[string]int) map[string]int {
		t.Helper()
		var low map[string]int
		for range rounds {
			cost := after(statements)
			for name, n := range low {
				cost[name] = min(cost[name], n)
			}
			low = cost
			if enough != nil && !slices.ContainsFunc(slices.Collect(maps.Keys(low)), func(name string) bool { return low[name] > enough[name] }) {
				break
			}
		}
		return low
	}

	notify := func(payload string) []string {
		return []string{"SELECT pg_notify('pandokos_cache', '" + payload + "')"}
	}

	warm := least(nil, 4, nil)
	t.Logf("round trips of the warm calls: %v", warm)
	if warm["key"] > 1 || warm["token"] > 1 {
		t.Fatalf("a warm call reads: %v", warm)
	}
	for _, kind := range slices.Sorted(maps.Keys(notifications)) {
		payload, again := kind, notifications[kind]
		switch kind {
		case "organization:":
			payload += organization
		case "probe:":
			payload += "0123456789abcdef"
		default:
			if strings.HasSuffix(kind, ":") {
				payload += w.second.ID
			}
		}
		most := map[string]int{"key": warm["key"] + again.key, "token": warm["token"] + again.token, "connection": warm["connection"] + again.connection}
		cost := least(notify(payload), 5, most)
		t.Logf("%-18s %v", kind, cost)
		for name, n := range cost {
			if n > most[name] {
				t.Errorf("%s of another: the call with a %s makes %d round trips, want at most %d", kind, name, n, most[name])
			}
		}
	}

	const other = "0192f0f0-0000-7000-8000-0000000000c6" // the issuer of the other organization
	var account string
	w.db.SuperQueryRow(t, `SELECT id::text FROM pandokos.service_account WHERE tenant_id = $1::uuid ORDER BY id LIMIT 1`, &account, w.second.ID)
	inOrganization := "SELECT set_config('app.scope', 'organization', true), set_config('app.organization_id', '" + organization + "', true)"
	inTenant := "SELECT set_config('app.scope', '', true), set_config('app.tenant_id', '" + w.second.ID + "', true)"
	for _, change := range []struct {
		what       string
		statements []string
	}{
		{"a ceiling of an organization on its tenants", []string{inOrganization,
			"INSERT INTO pandokos.organization_limit_rule (organization_id, metric, limit_value) VALUES ('" + organization + "', 'requests_per_month', 1000000)",
			"DELETE FROM pandokos.organization_limit_rule WHERE organization_id = '" + organization + "' AND metric = 'requests_per_month'"}},
		{"the time zone of an organization", []string{inOrganization,
			"INSERT INTO pandokos.organization_limit_setting (organization_id, time_zone) VALUES ('" + organization + "', 'Europe/Rome')",
			"DELETE FROM pandokos.organization_limit_setting WHERE organization_id = '" + organization + "'"}},
		{"an issuer of an organization and an identity of its tenant", []string{inOrganization,
			"DELETE FROM pandokos.organization_issuer WHERE id = '" + other + "'",
			"INSERT INTO pandokos.organization_issuer (organization_id, id, name, issuer, audience) VALUES ('" + organization + "', '" + other + "', 'other', 'https://other.example.test', 'other')",
			inTenant,
			"INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id) VALUES ('" + organization + "', '" + other + "', 'other', '" + w.second.ID + "', '" + account + "')",
			"DELETE FROM pandokos.identity_mapping WHERE issuer_id = '" + other + "'"}},
	} {
		cost := least(change.statements, 5, warm)
		t.Logf("%s: %v", change.what, cost)
		for name, n := range cost {
			if n > warm[name] {
				t.Errorf("%s, another one: the call with a %s makes %d round trips, want the %d of a warm one", change.what, name, n, warm[name])
			}
		}
	}

	cold := least(notify("something:else"), 3, nil)
	t.Logf("%-18s %v", "an unknown payload", cold)
	// The key of the organization stays: no cache of the calls holds it.
	if cold["key"] < coldCallTrips-1 || cold["token"] < coldCallTrips-1 || cold["connection"] <= warm["connection"] {
		t.Errorf("after a payload that nobody knows the calls make %v round trips (warm: %v): something was kept", cold, warm)
	}
}
