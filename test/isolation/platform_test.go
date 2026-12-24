package isolation

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The canaries of the tests of what the platform does not see: improbable amounts, token counts and
// rates that must appear in no answer to the platform, no row of its audit log, no row it can read.
const (
	canaryTokens = 7654321
	canaryRate   = "6.54321"
)

var canaryTexts = []string{"7654321", "6.54321"}

// seedCanaries gives a tenant usage records, limit events and prices whose figures are canaries.
func seedCanaries(t *testing.T, d *dbtest.Database, id tenant.ID, provider, model string) {
	t.Helper()
	now := time.Now().UTC()
	d.SeedUsage(t, id,
		dbtest.UsageRow{StartedAt: now.Add(-time.Hour), KeyID: "k1", Provider: provider, Model: model, InputTokens: canaryTokens, OutputTokens: canaryTokens + 1, Cost: canaryRate, Currency: "EUR"},
		dbtest.UsageRow{StartedAt: now.Add(-2 * time.Hour), KeyID: "k1", Provider: provider, Model: model, InputTokens: 1, Cost: "0.65432", Currency: "EUR"})
	if _, err := d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.limit_event (tenant_id, kind, rule_id, rule_level, subject_kind, subject_id, provider, model, metric, currency,
			period_start, period_end, percent, limit_value, observed)
		VALUES ($1::uuid, 'threshold_reached', '00000000-0000-4000-8000-0000000000a1', 'tenant', 'key', 'k1', $4, $2, 'tokens_per_day', '',
			date_trunc('day', now()), date_trunc('day', now()) + interval '1 day', 80, 9000000, $3)`, id.String(), model, float64(canaryTokens), provider); err != nil {
		t.Fatal(err)
	}
	d.SeedTenantPrice(t, id, "EUR", provider, model, now.Add(2*time.Hour), dbtest.Rate{Category: "input", Rate: canaryRate}, dbtest.Rate{Category: "output", Rate: canaryRate})
}

// usageTables lists the tables that hold a tenant's usage and prices: the ledger, each of its
// partitions by name, the limit events and the two price tables.
func usageTables(t *testing.T, super *pgx.Conn) []string {
	t.Helper()
	rows, err := super.Query(ctx(t), `SELECT c.relname FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p') AND (c.relname = 'usage_record' OR c.relname LIKE 'usage_record\_%') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 3 {
		t.Fatalf("the ledger and its partitions: %v", names)
	}
	return append(names, "limit_event", "tenant_price_version", "tenant_price_rate")
}

// TestPlatformSeesNoTenantUsage is T-746: with usage records, limit events and prices of two tenants
// present, each runtime role in the platform scope and without scope, direct and pooled, reads zero rows
// or is refused on usage_record, on each of its partitions by name, on limit_event and on both price
// tables; the SECURITY DEFINER functions of the schema are the eleven of 5.3 with the result types the
// test pins, and the body of none names one of these tables except ensure_usage_partitions (partitions,
// no row).
func TestPlatformSeesNoTenantUsage(t *testing.T) {
	t.Parallel()
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		a, b := d.SeedTenant(t, "blind-a"), d.SeedTenant(t, "blind-b")
		model := seedModel(t, d, "blind-model")
		super := d.Super(t)
		seedCanaries(t, d, a, "openai", "blind-model")
		seedCanaries(t, d, b, "openai", "blind-model")
		tables := usageTables(t, super)

		t.Run("each runtime role reads nothing in the platform scope and without scope", func(t *testing.T) {
			blind := []session{{name: "platform", setting: "app.scope", value: "platform"}, noSession, {name: "empty", setting: "app.tenant_id", value: ""}}
			for _, role := range runtimeRoles {
				conn := d.Connect(t, role)
				for _, tbl := range tables {
					// The control: the tenant's own session reads its rows where the role may read the table at all.
					for _, s := range blind {
						var n int
						err := inSession(t, conn, s, func(c context.Context, tx pgx.Tx) error {
							return tx.QueryRow(c, `SELECT count(*) FROM `+table(tbl)).Scan(&n)
						})
						if err != nil && sqlstate(err) != insufficientPrivilege {
							t.Errorf("%s reads %s in %s: %v, want no row or 42501", role, tbl, s.name, err)
						}
						if err == nil && n != 0 {
							t.Errorf("%s reads %d rows of %s in the session %s", role, n, tbl, s.name)
						}
					}
				}
			}
			// The rows are there: the superuser counts them, and a tenant's own session reads its share.
			for _, tbl := range []string{"usage_record", "limit_event", "tenant_price_version", "tenant_price_rate"} {
				var n int
				if err := super.QueryRow(ctx(t), `SELECT count(*) FROM `+table(tbl)).Scan(&n); err != nil || n < 2 {
					t.Errorf("%s holds %d rows (%v): the test proves nothing", tbl, n, err)
				}
			}
			var n int
			if err := inSession(t, d.Connect(t, "admin"), sessions(a)[0], func(c context.Context, tx pgx.Tx) error {
				return tx.QueryRow(c, `SELECT count(*) FROM pandokos.tenant_price_version`).Scan(&n)
			}); err != nil || n != 1 {
				t.Errorf("tenant A reads %d price versions (%v), want its own one", n, err)
			}
		})

		t.Run("the definer functions are the eleven of sprint 5.3, the five of sprint 4.2, the four of sprint 6.2, the five of sprint 6.3 and the eight of sprint 6.4, with the result types pinned", func(t *testing.T) {
			rows, err := super.Query(ctx(t), `SELECT p.proname, pg_get_function_result(p.oid), p.prosrc FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
				WHERE n.nspname = 'pandokos' AND p.prosecdef ORDER BY 1`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			want := map[string]string{
				"delete_platform_issuer_limit_rules": "bigint",
				"ensure_usage_partitions":            "record",
				"issuer_directory_sync":              "trigger",
				"issuer_lookup":                      "TABLE(scope text, tenant_id uuid, issuer_id uuid)",
				"membership_directory_sync":          "trigger",
				"membership_guard":                   "trigger",
				"platform_role_assignment_guard":     "trigger",
				"platform_user_lookup":               "uuid",
				"user_tenants":                       "SETOF uuid",
				"platform_issuer_mapping_count":      "bigint",
				"platform_issuer_tenant_lookup":      "uuid",
				"record_auth_failure":                "void",
				"record_token_auth_failure":          "void",
				"record_unlimited_traffic":           "boolean",
				// Sprint 16.4: the two rows of the audit log that the gateway writes for pseudonymization.
				"pseudonymization_record_gateway_restoration": "void",
				"pseudonymization_record_exempt_traffic":      "boolean",
				"virtual_key_directory_add":                   "trigger",
				"virtual_key_lookup":                          "uuid",
				// Sprint 6.2: the two seals of the audit chain and the two retention functions.
				"audit_seal_tenant":   "trigger",
				"audit_seal_platform": "trigger",
				"platform_retention":  "record",
				"tenant_retention":    "record",
				// Sprint 6.3: the activation and retirement of key versions, the guard of reactivation, the
				// erasure step (it answers a step name) and the retention of a deleted tenant's records (it
				// names usage_record and returns two counts).
				"kek_activate":             "text",
				"kek_retire":               "integer",
				"tenant_deletion_holds":    "trigger",
				"tenant_erasure_step":      "text",
				"deleted_tenant_retention": "record",
				// Sprint 6.4: the five triggers that write events or the directory of destinations, the claim
				// of the relay (identifiers), the state of the relay (counts and one age) and the retention of
				// events (counts). The two triggers and the retention function may name the tables of the
				// facts they turn into events or remove: they return no row of them.
				"usage_record_outbox":              "trigger",
				"limit_event_outbox":               "trigger",
				"tenant_deletion_outbox":           "trigger",
				"kek_version_outbox":               "trigger",
				"event_destination_directory_sync": "trigger",
				"outbox_relay_claim":               "TABLE(tenant_id uuid, destination_id uuid)",
				"outbox_relay_state":               "record",
				"tenant_outbox_retention":          "record",
				// Sprint 15.3: the trigger that writes the event of a renewal that failed.
				"connection_grant_event": "trigger",
				// Sprint 15.3, second half: what a tenant's session reads of the applications and writes to mark one, the
				// consent that comes back and the queue of revocations, and the worker's job over them (counts).
				"tenant_oauth_applications":    "TABLE(id uuid, name text, description text, base_url text, scopes text[], enabled boolean)",
				"tenant_oauth_application":     "TABLE(id uuid, name text, enabled boolean, version integer, secret_version integer, base_url text, authorization_url text, token_url text, revocation_url text, client_id text, client_auth text, scopes text[], authorization_params jsonb, client_refused boolean)",
				"oauth_application_client":     "void",
				"connection_consent_record":    "void",
				"connection_grant_revoke":      "text",
				"connection_revocation_take":   "TABLE(tenant_id uuid, id uuid, lease_until timestamp with time zone)",
				"connection_revocation_finish": "void",
				"connection_hygiene":           "TABLE(revocations bigint, grants bigint)",
				// Sprint 15.4: the connections of the tenants of an organization that use one of its applications.
				"organization_oauth_application_connections": "TABLE(tenant_id uuid, connection_id uuid, connection_name text, enabled boolean, consented boolean)",
				// Sprint 8.3: the count of other tenants a pinned cell asks at start.
				"cell_other_tenants": "bigint",
				// Sprint 13.4: the three questions of a cell pinned to an organization.
				"cell_organization_of":      "uuid",
				"cell_organization_holds":   "boolean",
				"cell_outside_organization": "bigint",
				// Sprint 13.4: the user of a sign-in through the provider of an organization, and the adoption of federated users.
				"organization_signin_user":        "TABLE(o_user_id uuid, o_state text, o_created boolean, o_previous_roles text[])",
				"organization_signin_adopt_users": "integer",
				// Sprint 13.1: the sealing trigger of an organization's log, the functions through which an organization
				// administers its tenants (metadata only), the platform's operations on an organization, the keys of an
				// organization and the record of a completed upgrade.
				"audit_seal_organization":              "trigger",
				"organization_adopt_tenants":           "integer",
				"organization_erase":                   "text",
				"organization_kek_hold":                "void",
				"organization_kek_retire":              "integer",
				"organization_kek_open":                "void",
				"organization_kek_stale":               "bigint",
				"organization_kek_usage":               "TABLE(version integer, data_keys bigint)",
				"organization_key_lookup":              "uuid",
				"organization_retention":               "bigint",
				"organization_set_state":               "integer",
				"organization_tenant_cancel_deletion":  "boolean",
				"organization_tenant_create":           "uuid",
				"organization_tenant_request_deletion": "timestamp with time zone",
				"organization_tenant_set_state":        "text",
				"organization_tenant_update":           "void",
				"organization_tenants":                 "TABLE(id uuid, name text, display_name text, state text, external_reference text, time_zone text, created_at timestamp with time zone, updated_at timestamp with time zone, state_changed_at timestamp with time zone, suspended_by text, deletion_state text, deletion_not_before timestamp with time zone)",
				"record_organization_auth_failure":     "boolean",
				"tenant_organization_kek":              "TABLE(organization_id uuid, version integer, state text, kek_version text, wrapped_key bytea)",
				"tenant_organization_secret":           "TABLE(organization_id uuid, key_version integer, sealed bytea)",
				"upgrade_complete":                     "text",
				"identity_convert":                     "jsonb",
				"limit_rule_identity":                  "record",
				"limit_rule_identity_check":            "trigger",
				"organization_issuer_mapping_count":    "bigint",
				"identity_legacy":                      "TABLE(kind text, issuer_id uuid, issuer_name text, subject text, tenants bigint, organizations bigint, reason text)",
				"identity_split_pending":               "integer",
				"identity_lookup":                      "TABLE(organization_id uuid, tenant_id uuid, mapping_id uuid)",
				"identity_mapping_guard":               "trigger",
				"issuer_resolve":                       "TABLE(scope text, organization_id uuid, issuer_id uuid, legacy boolean)",
				"organization_issuer_directory":        "trigger",
				"organization_issuer_registration":     "TABLE(organization_id uuid, id uuid, name text, issuer text, audience text, jwks_uri text, algorithms text[], subject_claim text, required_claims jsonb, enabled boolean, require_certificate_binding boolean, client_certificate_authorities text)",
				"organization_support_open":            "uuid",
				"organization_user_create":             "uuid",
				"organization_user_release":            "integer",
				"organization_user_tenants":            "SETOF uuid",
				"organization_user_update":             "text",
				"organization_users":                   "TABLE(id uuid, display_name text, email text, state text, state_changed_at timestamp with time zone, roles text[], username text, must_change boolean, password_expires_at timestamp with time zone, split boolean, created_at timestamp with time zone, updated_at timestamp with time zone, sign_in text)",
				"platform_issuer_convert":              "text",
				"platform_key_account_sync":            "trigger",
				"platform_keys_adopt":                  "integer",
				"record_organization_token_failure":    "boolean",
				"tenant_organization_issuers":          "TABLE(id uuid, name text, description text, issuer text, audience text, subject_claim text, enabled boolean, require_certificate_binding boolean, created_at timestamp with time zone, updated_at timestamp with time zone)",
				// Sprint 13.3: the event log and the grants and ceilings of organizations, the totals of usage and the conversion of v0.4.
				"governance_convert":                           "jsonb",
				"governance_purge":                             "bigint",
				"organization_ceiling_event":                   "boolean",
				"organization_grant_set":                       "boolean",
				"organization_known":                           "boolean",
				"organization_outbox_retention":                "bigint",
				"organization_outbox_sequence":                 "bigint",
				"organization_session_kek":                     "TABLE(organization_id uuid, version integer, state text, kek_version text, wrapped_key bytea)",
				"organization_tenant_event":                    "void",
				"organization_tenant_grants":                   "TABLE(model_id uuid, tenant_id uuid, created_at timestamp with time zone)",
				"organization_tenant_outbox":                   "trigger",
				"organization_time_zones":                      "TABLE(organization_id uuid, time_zone text)",
				"organization_usage_for_limits":                "TABLE(minute bigint, provider_id text, model_id text, currency text, requests bigint, tokens numeric, cost numeric)",
				"organization_usage_report":                    "TABLE(tenant_id uuid, period_start timestamp with time zone, provider text, model text, currency text, requests bigint, input_tokens bigint, output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamp with time zone)",
				"organization_webhooks_due":                    "SETOF uuid",
				"platform_grant_revoke":                        "integer",
				"pseudonymization_organization_export_changed": "trigger",
				"platform_usage_report":                        "TABLE(organization_id uuid, period_start timestamp with time zone, provider text, model text, currency text, requests bigint, input_tokens bigint, output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamp with time zone)",
				"tenant_is_closed":                             "boolean",
				"tenant_organization":                          "TABLE(id uuid, name text, display_name text, billing_currency text)",
			}
			got := map[string]string{}
			for rows.Next() {
				var name, result, body string
				if err := rows.Scan(&name, &result, &body); err != nil {
					t.Fatal(err)
				}
				got[name] = result
				for _, tbl := range append([]string{"usage_record", "limit_event"}, "tenant_price_version", "tenant_price_rate") {
					// The two retention functions name usage_record: they return counts only, and the
					// platform one drops partitions (sprint 6.2, section 5.10).
					nameable := name == "ensure_usage_partitions" || name == "platform_retention" || name == "tenant_retention" || name == "deleted_tenant_retention" ||
						(tbl == "usage_record" && name == "usage_record_outbox") || (tbl == "limit_event" && (name == "limit_event_outbox" || name == "tenant_outbox_retention" || name == "organization_ceiling_event"))
					if strings.Contains(body, tbl) && !nameable {
						t.Errorf("the body of %s names %s", name, tbl)
					}
				}
				for _, tbl := range []string{"tenant_price_version", "tenant_price_rate", "limit_event"} {
					nameable := tbl == "limit_event" && (name == "limit_event_outbox" || name == "tenant_outbox_retention" || name == "organization_ceiling_event") // the last one calls organization_limit_event_append
					if strings.Contains(body, tbl) && !nameable {
						t.Errorf("the body of %s names %s", name, tbl)
					}
				}
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("the definer functions:\n got %v\nwant %v", got, want)
			}
			_ = model
		})

		t.Run("the functions of the erasure that only the owner calls are pinned, and none returns a ledger row", func(t *testing.T) {
			want := map[string]string{
				"tenant_erasure_access": "jsonb", "tenant_erasure_secrets": "record", "tenant_erasure_configuration": "jsonb", "tenant_erasure_usage": "record",
				"tenant_erasure_audit": "jsonb", "tenant_erasure_state": "void", "tenant_residue": "jsonb", "pseudonym": "text", "jsonb_counts_add": "jsonb",
				"tenant_open": "trigger", "tenant_open_row": "trigger", "tenant_data_key_kek_guard": "trigger", "tenant_deletion_guard": "trigger",
			}
			rows, err := super.Query(ctx(t), `SELECT p.proname, pg_get_function_result(p.oid), p.prosecdef,
					bool_or(has_function_privilege(r, p.oid, 'EXECUTE')) FILTER (WHERE true)
				FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace,
				     unnest(ARRAY['pandokos_gateway', 'pandokos_admin', 'pandokos_worker']) r
				WHERE n.nspname = 'pandokos' AND p.proname = ANY ($1) GROUP BY p.oid, p.proname ORDER BY 1`, mapKeys(want))
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			got := map[string]string{}
			for rows.Next() {
				var name, result string
				var definer, runtime bool
				if err := rows.Scan(&name, &result, &definer, &runtime); err != nil {
					t.Fatal(err)
				}
				got[name] = result
				if definer {
					t.Errorf("%s is a definer function: only the five of sprint 6.3 are", name)
				}
				if strings.Contains(result, "usage_record") {
					t.Errorf("%s returns %s: a ledger row", name, result)
				}
				if runtime && strings.HasPrefix(name, "tenant_erasure_") || runtime && name == "tenant_residue" {
					t.Errorf("a runtime role may execute %s: the owner alone may", name)
				}
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("the owner-only functions:\n got %v\nwant %v", got, want)
			}
		})
	})
}

// TestPlatformAPISeesNoTenantUsage is T-747: tenant A has records, events and prices with canary amounts,
// token counts and rates. A platform-admin key calls every operation of platform scope, with A wherever a
// path names a tenant: no answer and no row of the platform's audit log contains a canary; every
// tenant-scoped operation on A answers 403.
func TestPlatformAPISeesNoTenantUsage(t *testing.T) {
	t.Parallel()
	w := newAPIWorld(t)
	idA, err := tenant.ParseID(w.a.tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedCanaries(t, w.api.DB, idA, w.cat.Provider.Name, w.cat.All.Name)
	platformKey := w.api.PlatformKey()
	absent := func(what string, text string) {
		t.Helper()
		for _, c := range canaryTexts {
			if strings.Contains(text, c) {
				t.Errorf("%s contains the canary %s", what, c)
			}
		}
	}

	// Positive controls: the platform operations that name tenant A answer 2xx (before the loop: one of its operations suspends A) (so the absence of the canaries
	// is not an error page), and the tenant's own key does see the canaries in the three tenant operations
	// that hold them (so the canaries are in the data the platform key cannot read).
	for _, path := range []string{"/v1/tenants/" + w.a.tenant.ID, "/v1/tenants", "/v1/platform-limits?applies_to=" + w.a.tenant.ID, "/v1/models"} {
		if r := w.api.Do(t, "GET", path, platformKey, nil, nil); r.Status/100 != 2 {
			t.Errorf("GET %s with the platform key: %d %s", path, r.Status, r.Body)
		}
	}
	for path, canary := range map[string]string{
		"/v1/tenants/" + w.a.tenant.ID + "/usage-records?limit=100": "7654321",
		"/v1/tenants/" + w.a.tenant.ID + "/limit-events?limit=100":  "7654321",
		"/v1/tenants/" + w.a.tenant.ID + "/prices?limit=100":        "6.54321",
	} {
		r := w.api.Do(t, "GET", path, w.a.adminKey, nil, nil)
		if r.Status != 200 || !strings.Contains(string(r.Body), canary) {
			t.Errorf("GET %s with the key of tenant A: %d, canary %s present %v: %s", path, r.Status, canary, strings.Contains(string(r.Body), canary), r.Body)
		}
	}

	tenantOps, platformOps := 0, 0
	for _, op := range apiOperations() {
		switch scopeOf(t, op) {
		case authz.ScopeTenant:
			c := apitest.CallFor(t, op, w.fresh(t, w.a, op))
			r := w.api.Do(t, c.Method, c.Path, platformKey, c.Body, nil)
			expect403(t, op, r)
			absent(op.ID+" (a tenant operation, called with a platform key)", string(r.Body))
			tenantOps++
		}
	}
	for _, op := range apiOperations() {
		if scopeOf(t, op) != authz.ScopePlatform {
			continue
		}
		p := w.fresh(t, w.a, op)
		p.PlatformKey = "pabcdefghijklmnop" // a key that does not exist: revoking it harms nothing
		c := apitest.CallFor(t, op, p)
		r := w.api.Do(t, c.Method, c.Path, platformKey, c.Body, nil)
		absent(fmt.Sprintf("%s (%d)", op.ID, r.Status), string(r.Body)+fmt.Sprint(r.Header))
		platformOps++
	}
	if tenantOps < 45 || platformOps < 40 {
		t.Errorf("%d tenant operations and %d platform operations were called: too few", tenantOps, platformOps)
	}

	rows, err := w.api.Super(t).Query(ctx(t), `SELECT t::text FROM pandokos.platform_audit_event t`)
	if err != nil {
		t.Fatal(err)
	}
	texts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(texts) == 0 {
		t.Fatal("the platform's audit log is empty: the test proves nothing")
	}
	for _, text := range texts {
		absent("a row of the platform's audit log", text)
	}
	if !slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, w.a.tenant.ID) }) {
		t.Log("no row of the platform's log names tenant A: the calls on A changed nothing it logs")
	}
}

func mapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
