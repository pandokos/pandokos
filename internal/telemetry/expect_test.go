package telemetry_test

import (
	"time"

	"github.com/pandokos/pandokos/internal/telemetry"
)

// want is one row of the table of section 5.3 of the sprint, written here independently of
// telemetry.Catalogue() so that the catalogue is checked against the design and not against itself.
// Kind is the letter of the table: H histogram, C counter, G gauge, OC observable counter. Attrs are
// the attribute keys of the instrument (the optional ones included, without the question mark).
type want struct {
	ID, Name, Kind, Unit string
	Attrs                []string
	Prom                 string // the Prometheus name of rule R
}

var wantCatalogue = []want{
	{"M1", "http.server.request.duration", "H", "s", []string{"http.request.method", "url.scheme", "http.response.status_code", "http.route", "error.type"}, "http_server_request_duration_seconds"},
	{"M2", "pandokos.gateway.requests", "C", "{request}", []string{"pandokos.outcome", "pandokos.error_code", "pandokos.limit_state", "gen_ai.provider.name", "pandokos.api_family", "gen_ai.operation.name", "gen_ai.request.model"}, "pandokos_gateway_requests_total"},
	{"M3", "gen_ai.client.operation.duration", "H", "s", []string{"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.request.model", "error.type"}, "gen_ai_client_operation_duration_seconds"},
	{"M4", "gen_ai.client.operation.time_to_first_chunk", "H", "s", []string{"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.request.model"}, "gen_ai_client_operation_time_to_first_chunk_seconds"},
	{"M5", "gen_ai.client.token.usage", "H", "{token}", []string{"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.token.type", "gen_ai.request.model"}, "gen_ai_client_token_usage"},
	{"M6", "pandokos.gen_ai.client.estimated_tokens", "C", "{token}", []string{"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.token.type", "gen_ai.request.model"}, "pandokos_gen_ai_client_estimated_tokens_total"},
	{"M7", "pandokos.gen_ai.client.cost", "C", "{cost}", []string{"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.request.model", "pandokos.currency"}, "pandokos_gen_ai_client_cost_total"},
	{"M8", "pandokos.gen_ai.client.cost_unknown", "C", "{request}", []string{"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.request.model", "pandokos.cost.reason"}, "pandokos_gen_ai_client_cost_unknown_total"},
	{"M9", "pandokos.provider.rate_limited", "C", "{response}", []string{"gen_ai.provider.name", "pandokos.credential.id"}, "pandokos_provider_rate_limited_total"},
	{"M10", "pandokos.limits.refusals", "C", "{request}", []string{"pandokos.limit.code", "pandokos.limit.metric", "pandokos.limit.level", "pandokos.limit.subject", "pandokos.limit.scope"}, "pandokos_limits_refusals_total"},
	{"M11", "pandokos.limits.estimate_ratio", "H", "1", []string{"pandokos.limit.quantity"}, "pandokos_limits_estimate_ratio"},
	{"M12", "pandokos.ledger.records", "OC", "{record}", []string{"pandokos.result"}, "pandokos_ledger_records_total"},
	{"M13", "pandokos.ledger.admission_refused", "OC", "{request}", nil, "pandokos_ledger_admission_refused_total"},
	{"M14", "pandokos.ledger.buffer.usage", "G", "{record}", []string{"pandokos.ledger.state"}, "pandokos_ledger_buffer_usage"},
	{"M15", "pandokos.ledger.buffer.limit", "G", "{record}", nil, "pandokos_ledger_buffer_limit"},
	{"M16", "pandokos.egress.blocked", "OC", "{connection}", []string{"pandokos.egress.reason"}, "pandokos_egress_blocked_total"},
	{"M17", "pandokos.authn.attempts", "OC", "{attempt}", []string{"pandokos.listener", "pandokos.authn.kind", "pandokos.authn.result", "pandokos.authn.reason"}, "pandokos_authn_attempts_total"},
	{"M18", "pandokos.jwks.fetches", "OC", "{fetch}", []string{"pandokos.jwks.document", "pandokos.result"}, "pandokos_jwks_fetches_total"},
	{"M19", "pandokos.jwks.sources", "G", "{source}", []string{"pandokos.jwks.state"}, "pandokos_jwks_sources"},
	{"M20", "pandokos.jwks.staleness", "G", "s", nil, "pandokos_jwks_staleness_seconds"},
	{"M21", "pandokos.signin.attempts", "OC", "{attempt}", []string{"pandokos.signin.method", "pandokos.result"}, "pandokos_signin_attempts_total"},
	{"M22", "pandokos.account.locks", "OC", "{lock}", nil, "pandokos_account_locks_total"},
	{"M23", "pandokos.sessions.open", "G", "{session}", nil, "pandokos_sessions_open"},
	{"M24", "pandokos.password.hashes", "G", "{hash}", []string{"pandokos.password.state"}, "pandokos_password_hashes"},
	{"M25", "pandokos.idempotency.replays", "OC", "{request}", nil, "pandokos_idempotency_replays_total"},
	{"M26", "pandokos.authz.grants_refused", "OC", "{request}", nil, "pandokos_authz_grants_refused_total"},
	{"M27", "pandokos.support_actions.opened", "OC", "{action}", nil, "pandokos_support_actions_opened_total"},
	{"M28", "pandokos.support_actions.ended", "OC", "{action}", []string{"pandokos.support.cause"}, "pandokos_support_actions_ended_total"},
	{"M29", "pandokos.limits.reservations", "G", "{reservation}", nil, "pandokos_limits_reservations"},
	{"M30", "pandokos.limits.counters", "G", "{counter}", nil, "pandokos_limits_counters"},
	{"M31", "pandokos.limits.reservations_expired", "OC", "{reservation}", nil, "pandokos_limits_reservations_expired_total"},
	{"M32", "pandokos.limits.reconciliations", "OC", "{run}", []string{"pandokos.result"}, "pandokos_limits_reconciliations_total"},
	{"M33", "pandokos.limits.reconciliation.last_duration", "G", "s", nil, "pandokos_limits_reconciliation_last_duration_seconds"},
	{"M34", "pandokos.limits.cut_lag", "G", "s", nil, "pandokos_limits_cut_lag_seconds"},
	{"M35", "pandokos.limits.events", "OC", "{event}", []string{"pandokos.result"}, "pandokos_limits_events_total"},
	{"M36", "pandokos.limits.rule_loads", "OC", "{load}", []string{"pandokos.result"}, "pandokos_limits_rule_loads_total"},
	{"M37", "pandokos.limits.admitted_unpriced", "OC", "{request}", nil, "pandokos_limits_admitted_unpriced_total"},
	{"M38", "pandokos.limits.unlimited_traffic", "OC", "{row}", []string{"pandokos.result"}, "pandokos_limits_unlimited_traffic_total"},
	{"M39", "pandokos.telemetry.spans", "OC", "{span}", []string{"pandokos.telemetry.state"}, "pandokos_telemetry_spans_total"},
	{"M40", "pandokos.telemetry.export_failures", "OC", "{export}", []string{"pandokos.telemetry.signal", "error.type"}, "pandokos_telemetry_export_failures_total"},
	{"M41", "pandokos.log.redactions", "OC", "{value}", nil, "pandokos_log_redactions_total"},
	{"M42", "pandokos.reports.rollups", "OC", "{run}", []string{"pandokos.result"}, "pandokos_reports_rollups_total"},
	{"M43", "pandokos.reports.rollup.lag", "G", "s", nil, "pandokos_reports_rollup_lag_seconds"},
	{"M44", "pandokos.retention.removed", "OC", "{item}", []string{"pandokos.retention.kind"}, "pandokos_retention_removed_total"},
	{"M45", "pandokos.retention.runs", "OC", "{run}", []string{"pandokos.result"}, "pandokos_retention_runs_total"},
	{"M46", "pandokos.exports", "OC", "{export}", []string{"pandokos.export.kind", "pandokos.result"}, "pandokos_exports_total"},
	{"M47", "pandokos.tenant_deletion.steps", "OC", "{step}", []string{"pandokos.deletion.step", "pandokos.result"}, "pandokos_tenant_deletion_steps_total"},
	{"M48", "pandokos.tenant_deletion.open", "G", "{deletion}", []string{"pandokos.deletion.state"}, "pandokos_tenant_deletion_open"},
	{"M49", "pandokos.vault.rewraps", "OC", "{key}", []string{"pandokos.result"}, "pandokos_vault_rewraps_total"},
	{"M50", "pandokos.vault.kek.versions", "G", "{version}", []string{"pandokos.kek.state"}, "pandokos_vault_kek_versions"},
	{"M51", "pandokos.vault.erasures.pending", "G", "{deletion}", nil, "pandokos_vault_erasures_pending"},
	{"M52", "pandokos.events.deliveries", "OC", "{delivery}", []string{"pandokos.delivery.outcome"}, "pandokos_events_deliveries_total"},
	{"M53", "pandokos.events.delivery.duration", "H", "s", []string{"pandokos.result"}, "pandokos_events_delivery_duration_seconds"},
	{"M54", "pandokos.events.dead_letters", "OC", "{event}", nil, "pandokos_events_dead_letters_total"},
	{"M55", "pandokos.events.expired", "OC", "{event}", nil, "pandokos_events_expired_total"},
	{"M56", "pandokos.events.destinations", "G", "{destination}", []string{"pandokos.destination.state"}, "pandokos_events_destinations"},
	{"M57", "pandokos.events.lag", "G", "s", nil, "pandokos_events_lag_seconds"},
	{"M58", "pandokos.events.relay.passes", "OC", "{pass}", []string{"pandokos.result"}, "pandokos_events_relay_passes_total"},
	{"M59", "pandokos.vault.provider.requests", "OC", "{request}", []string{"pandokos.kek.operation", "pandokos.kek.outcome"}, "pandokos_vault_provider_requests_total"},
	{"M60", "pandokos.vault.provider.request.duration", "H", "s", []string{"pandokos.kek.operation"}, "pandokos_vault_provider_request_duration_seconds"},
	{"M61", "pandokos.vault.provider.up", "G", "{provider}", nil, "pandokos_vault_provider_up"},
	{"M62", "pandokos.vault.provider.token.ttl", "G", "s", nil, "pandokos_vault_provider_token_ttl_seconds"},
	// Sprint 8.1, section 5.19: the counter store. The attribute values are closed lists; no tenant, no key.
	{"M63", "pandokos.limits.store.calls", "C", "{call}", []string{"pandokos.store.operation", "pandokos.result"}, "pandokos_limits_store_calls_total"},
	{"M64", "pandokos.limits.store.duration", "H", "s", []string{"pandokos.store.operation"}, "pandokos_limits_store_duration_seconds"},
	{"M65", "pandokos.limits.store.degraded", "G", "1", nil, "pandokos_limits_store_degraded_ratio"},
	{"M66", "pandokos.limits.store.mode_changes", "C", "{change}", []string{"pandokos.store.mode"}, "pandokos_limits_store_mode_changes_total"},
	{"M67", "pandokos.limits.store.generation_changes", "C", "{change}", nil, "pandokos_limits_store_generation_changes_total"},
	{"M68", "pandokos.limits.store.members", "G", "{instance}", nil, "pandokos_limits_store_members"},
	{"M69", "pandokos.limits.store.clock_skew", "G", "s", nil, "pandokos_limits_store_clock_skew_seconds"},
	{"M70", "pandokos.limits.store.deferred", "C", "{settle}", []string{"pandokos.result"}, "pandokos_limits_store_deferred_total"},
	{"M71", "pandokos.installation.settings_mismatch", "G", "{setting}", nil, "pandokos_installation_settings_mismatch"},
	// Sprint 8.2, section 5.8: the load across processes and the schema ahead.
	{"M72", "pandokos.limits.load.duration", "H", "s", []string{"pandokos.load.result"}, "pandokos_limits_load_duration_seconds"},
	{"M73", "pandokos.limits.load.served", "C", "{request}", []string{"pandokos.load.result"}, "pandokos_limits_load_served_total"},
	{"M74", "pandokos.limits.workers", "G", "{worker}", nil, "pandokos_limits_workers"},
	{"M75", "pandokos.database.schema.versions_ahead", "G", "{version}", []string{"pandokos.database.role"}, "pandokos_database_schema_versions_ahead"},
	// Sprint 8.3, section 5.2: the pin of a silo cell.
	{"M76", "pandokos.cell.refusals", "C", "{refusal}", []string{"pandokos.cell.guard"}, "pandokos_cell_refusals_total"},
	{"M77", "pandokos.cell.other_tenants", "G", "{tenant}", nil, "pandokos_cell_other_tenants"},
	// Sprint 13.1, section 5.1: the upgrade to organizations.
	{"M78", "pandokos.upgrade.pending", "G", "{upgrade}", nil, "pandokos_upgrade_pending"},
	{"M79", "pandokos.vault.installation_data_keys", "G", "{key}", nil, "pandokos_vault_installation_data_keys"},
	// Sprint 13.2: what stays legacy in identity by level.
	// Sprint 13.3: the delivery of the events of an organization.
	{"M82", "pandokos.organization.events", "C", "{event}", []string{"outcome"}, "pandokos_organization_events_total"},
	// Sprint 13.4: the organization keys not in the configured form.
	{"M83", "pandokos.vault.organization_keys_pending", "G", "{key}", nil, "pandokos_vault_organization_keys_pending"},
	// Sprint 15.2: the brokered call.
	{"M84", "pandokos.broker.call.duration", "H", "s", []string{"http.request.method", "pandokos.broker.outcome", "pandokos.broker.status_class"}, "pandokos_broker_call_duration_seconds"},
	{"M85", "pandokos.broker.errors", "C", "{call}", []string{"pandokos.error.code"}, "pandokos_broker_errors_total"},
	{"M86", "pandokos.broker.calls.active", "UD", "{call}", nil, "pandokos_broker_calls_active"},
	{"M87", "pandokos.broker.echo_removed", "C", "{header}", nil, "pandokos_broker_echo_removed_total"},
	{"M88", "pandokos.broker.token.duration", "H", "s", []string{"pandokos.broker.grant", "pandokos.broker.token.outcome"}, "pandokos_broker_token_duration_seconds"},
	{"M89", "pandokos.broker.consents", "C", "{consent}", []string{"pandokos.broker.consent.outcome"}, "pandokos_broker_consents_total"},
	// Sprint 16.1 (T-1885): the recognizer. The unit of M90 is not part of the design.
	{"M90", "pandokos.recognizer.up", "G", "{recognizer}", nil, "pandokos_recognizer_up"},
	{"M91", "pandokos.recognizer.requests", "C", "{request}", []string{"pandokos.recognizer.outcome"}, "pandokos_recognizer_requests_total"},
	{"M92", "pandokos.recognizer.duration", "H", "s", []string{"pandokos.recognizer.outcome"}, "pandokos_recognizer_duration_seconds"},
	// Sprint 16.2 (T-1960): the direct API of pseudonymization and the retention of its vault.
	{"M93", "pandokos.pseudonymization.requests", "C", "{request}", []string{"pandokos.pseudonymization.operation", "pandokos.pseudonymization.outcome"}, "pandokos_pseudonymization_requests_total"},
	{"M94", "pandokos.pseudonymization.duration", "H", "s", []string{"pandokos.pseudonymization.operation", "pandokos.pseudonymization.outcome"}, "pandokos_pseudonymization_duration_seconds"},
	{"M95", "pandokos.pseudonymization.values", "C", "{value}", []string{"pandokos.pseudonymization.kind", "pandokos.pseudonymization.value"}, "pandokos_pseudonymization_values_total"},
	{"M96", "pandokos.pseudonymization.tokens", "C", "{token}", []string{"pandokos.pseudonymization.token"}, "pandokos_pseudonymization_tokens_total"},
	{"M97", "pandokos.pseudonymization.lock.wait", "H", "s", nil, "pandokos_pseudonymization_lock_wait_seconds"},
	{"M98", "pandokos.pseudonymization.retention.entries", "C", "{entry}", nil, "pandokos_pseudonymization_retention_entries_total"},
	// Sprint 16.3 (T-2010): what the stages of protect find.
	{"M99", "pandokos.pseudonymization.findings", "C", "{finding}", []string{"pandokos.pseudonymization.stage"}, "pandokos_pseudonymization_findings_total"},
	// Sprint 16.4: the protected calls of the gateway.
	{"M100", "pandokos.pseudonymization.gateway.calls", "C", "{request}", []string{"pandokos.pseudonymization.gateway.state"}, "pandokos_pseudonymization_gateway_calls_total"},
	{"M101", "pandokos.pseudonymization.gateway.refusals", "C", "{request}", []string{"pandokos.pseudonymization.gateway.code", "pandokos.pseudonymization.gateway.reason"}, "pandokos_pseudonymization_gateway_refusals_total"},
	{"M102", "pandokos.pseudonymization.gateway.protect.duration", "H", "s", nil, "pandokos_pseudonymization_gateway_protect_duration_seconds"},
	{"M103", "pandokos.pseudonymization.gateway.values", "C", "{token}", nil, "pandokos_pseudonymization_gateway_values_total"},
	{"M104", "pandokos.pseudonymization.gateway.tokens", "C", "{token}", []string{"pandokos.pseudonymization.token"}, "pandokos_pseudonymization_gateway_tokens_total"},
	{"M105", "pandokos.pseudonymization.gateway.restoration_records", "C", "{row}", []string{"pandokos.result"}, "pandokos_pseudonymization_gateway_restoration_records_total"},
	{"M106", "pandokos.pseudonymization.gateway.recognizer_cache", "C", "{text}", []string{"pandokos.result"}, "pandokos_pseudonymization_gateway_recognizer_cache_total"},
	{"M107", "pandokos.pseudonymization.gateway.held", "H", "By", nil, "pandokos_pseudonymization_gateway_held_bytes"},
	{"M108", "pandokos.pseudonymization.gateway.stream_errors", "C", "{stream}", nil, "pandokos_pseudonymization_gateway_stream_errors_total"},
	{"M109", "pandokos.pseudonymization.export.calls", "C", "{request}", nil, "pandokos_pseudonymization_export_calls_total"},
	{"M110", "pandokos.pseudonymization.export.dropped", "C", "{request}", []string{"pandokos.pseudonymization.export.reason"}, "pandokos_pseudonymization_export_dropped_total"},
	{"M111", "pandokos.gateway.first_reads.refused", "OC", "{request}", nil, "pandokos_gateway_first_reads_refused_total"},
	{"M112", "pandokos.listener.certificate.expiry", "G", "s", []string{"pandokos.listener"}, "pandokos_listener_certificate_expiry_seconds"},
	{"M113", "pandokos.listener.certificate.reloads", "OC", "{reload}", []string{"pandokos.listener", "pandokos.result"}, "pandokos_listener_certificate_reloads_total"},
	{"M114", "pandokos.issuers.authorities", "G", "{issuer}", []string{"pandokos.issuer.scope", "pandokos.authority.state"}, "pandokos_issuers_authorities"},
	{"M115", "pandokos.pseudonymization.verdicts", "C", "{verdict}", []string{"pandokos.pseudonymization.mark", "pandokos.pseudonymization.verdict"}, "pandokos_pseudonymization_verdicts_total"},
}

// wantByName indexes wantCatalogue.
func wantByName() map[string]want {
	m := make(map[string]want, len(wantCatalogue))
	for _, w := range wantCatalogue {
		m[w.Name] = w
	}
	return m
}

// dataKind is the shape a collected instrument of the kind letter must have.
func dataKind(kind string) (shape string, monotonic bool) {
	switch kind {
	case "H":
		return "histogram", false
	case "G":
		return "gauge", false
	case "UD": // an up-down counter
		return "sum", false
	default:
		return "sum", true
	}
}

// The closed values of section 5.3.1 that the tests of this package know without importing the
// product package that owns them.
var (
	outcomes    = []string{"ok", "pandokos_error", "client_error", "client_cancelled", "shutdown_aborted", "timeout", "upstream_aborted"}
	limitStates = []string{"not_evaluated", "unlimited", "limited", "unverified"}
	families    = []string{"openai", "anthropic"}
	operations  = []string{"chat", "embeddings", "messages.count_tokens"}
	callErrors  = []string{"timeout", "upstream_unreachable", "upstream_aborted", "cancelled", "_OTHER"}
	tokenTypes  = []string{"input", "output"}
	costReasons = []string{"no_price", "category_unpriced", "inconsistent_usage"}
	limitCodes  = []string{"rate_limited", "quota_exceeded", "no_price"}
	limitLevels = []string{"platform", "organization", "tenant"}
	limitKinds  = []string{"tenant", "service_account", "key"}
	limitScopes = []string{"all", "provider", "model"}
	quantities  = []string{"tokens", "cost"}
)

// ledgerSource and the other fixtures return the snapshots the Sources functions give in the tests
// that read the observable instruments. Every number is distinct so that a swapped field is seen.
var fixtureNow = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

func fullSources() telemetry.Sources {
	return telemetry.Sources{
		Ledger: func() telemetry.LedgerStats {
			return telemetry.LedgerStats{Written: 105, Rejected: 7, Unwritten: 3, Refused: 11, InUse: 13, Queued: 5}
		},
		LedgerLimit: 256,
		Recognizer:  func() telemetry.RecognizerStats { return telemetry.RecognizerStats{Up: true} },
		Egress: func() telemetry.EgressStats {
			return telemetry.EgressStats{Blocked: map[string]int64{"private_address": 4, "scheme": 2}}
		},
		Authn: map[string]func() telemetry.AuthnStats{
			"inference": func() telemetry.AuthnStats {
				return telemetry.AuthnStats{Attempts: map[telemetry.AuthnKey]int64{
					{Kind: "key", Result: "ok"}:                        20,
					{Kind: "key", Result: "failed", Reason: "revoked"}: 3,
					{Kind: "token", Result: "unavailable"}:             1,
				}}
			},
			"admin": func() telemetry.AuthnStats {
				return telemetry.AuthnStats{Attempts: map[telemetry.AuthnKey]int64{
					{Kind: "key", Result: "ok"}:                              6,
					{Kind: "unknown", Result: "failed", Reason: "malformed"}: 2,
				}}
			},
		},
		JWKS: func() telemetry.JWKSStats {
			return telemetry.JWKSStats{
				Fetches: map[telemetry.JWKSFetchKey]int64{
					{Document: "keys", Result: "ok"}:      9,
					{Document: "keys", Result: "timeout"}: 2,
					{Document: "metadata", Result: "ok"}:  4,
				},
				Sources:     map[string]int64{"fresh": 2, "stale": 1, "missing": 1},
				OldestStale: fixtureNow.Add(-90 * time.Second),
			}
		},
		SignIn: func() telemetry.SignInStats {
			return telemetry.SignInStats{
				Attempts: map[telemetry.SignInKey]int64{
					{Method: "password", Result: "ok"}:     30,
					{Method: "password", Result: "failed"}: 5,
					{Method: "oidc", Result: "refused"}:    2,
				},
				Locks: 3,
			}
		},
		Sessions:    func() (int64, bool) { return 17, true },
		Hashes:      func() telemetry.HashStats { return telemetry.HashStats{Active: 2, Waiting: 6} },
		Idempotency: func() int64 { return 8 },
		FirstReads:  func() int64 { return 6 },
		ListenerCertificates: func() map[string]telemetry.ListenerCertificateStats {
			return map[string]telemetry.ListenerCertificateStats{
				"inference": {NotAfter: fixtureNow.Add(time.Hour), Reloaded: 3, Failed: 2},
				"admin":     {NotAfter: fixtureNow.Add(-time.Minute), Reloaded: 1},
			}
		},
		IssuerAuthorities: func() map[telemetry.IssuerAuthorityKey]int64 {
			return map[telemetry.IssuerAuthorityKey]int64{
				{Scope: "platform", State: "expiring"}: 1, {Scope: "platform", State: "expired"}: 0,
				{Scope: "organization", State: "expiring"}: 4, {Scope: "organization", State: "expired"}: 2,
			}
		},
		Admin: func() telemetry.AdminStats {
			return telemetry.AdminStats{GrantsRefused: 4, SupportOpened: 6, SupportEnded: map[string]int64{"closed": 3, "ended": 2}}
		},
		Limits: func() telemetry.LimitsStats {
			return telemetry.LimitsStats{
				Reservations: 12, Counters: 34, ReservationsExpired: 0,
				Reconciliations:   map[string]int64{"ok": 21, "failed": 1},
				ReconcileDuration: 1500 * time.Millisecond,
				LastCut:           fixtureNow.Add(-45 * time.Second),
				Events:            map[string]int64{"recorded": 50, "dropped": 2, "failed": 1},
				RuleLoads:         map[string]int64{"ok": 14, "failed": 1},
			}
		},
		Resolver: func() telemetry.ResolverStats {
			return telemetry.ResolverStats{AdmittedUnpriced: 9, Unlimited: map[string]int64{"written": 40, "skipped": 3, "failed": 1}}
		},
		Reports: func() telemetry.ReportsStats {
			return telemetry.ReportsStats{
				Rollups:   map[string]int64{"ok": 61, "failed": 2},
				RollupLag: 125 * time.Second,
				RetentionRemoved: map[string]int64{"usage_partition": 3, "usage_record": 41, "usage_rollup": 17, "audit_event": 23, "platform_audit_event": 5,
					"deleted_tenant_usage_record": 6, "deleted_tenant_audit_event": 8, "outbox_event": 12, "limit_event": 3},
				RetentionRuns: map[string]int64{"ok": 7, "failed": 1},
				Exports: map[telemetry.ExportKey]int64{
					{Kind: "usage", Result: "complete"}:                11,
					{Kind: "usage", Result: "aborted"}:                 1,
					{Kind: "audit", Result: "complete"}:                4,
					{Kind: "platform_audit", Result: "complete"}:       2,
					{Kind: "deleted_tenant_audit", Result: "complete"}: 3,
					{Kind: "event", Result: "complete"}:                5,
					{Kind: "platform_event", Result: "complete"}:       1,
				},
			}
		},
		Lifecycle: func() telemetry.LifecycleStats {
			return telemetry.LifecycleStats{
				Steps: map[[2]string]int64{{"begin", "ok"}: 4, {"access", "ok"}: 4, {"secrets", "ok"}: 4, {"configuration", "ok"}: 3, {"usage", "ok"}: 9,
					{"usage", "failed"}: 1, {"audit", "ok"}: 3, {"complete", "ok"}: 2, {"complete", "failed"}: 1},
				Open:            map[string]int64{"scheduled": 2, "running": 1},
				Rewraps:         map[string]int64{"ok": 40, "failed": 2},
				KEKVersions:     map[string]int64{"active": 1, "retiring": 1, "retired": 3},
				ErasuresPending: 5,
			}
		},
		Events: func() telemetry.EventsStats {
			return telemetry.EventsStats{
				Deliveries:   map[string]int64{"delivered": 120, "status": 7, "redirect": 1, "timeout": 3, "connection": 2, "tls": 1, "blocked": 1},
				DeadLetters:  4,
				Expired:      9,
				Destinations: map[string]int64{"enabled": 6, "failing": 2, "disabled": 3},
				Lag:          90 * time.Second,
				Passes:       map[string]int64{"ok": 300, "failed": 2},
			}
		},
		KeyProvider: func() telemetry.KeyProviderStats {
			return telemetry.KeyProviderStats{
				Requests: map[[2]string]int64{{"wrap", "ok"}: 100, {"wrap", "unavailable"}: 5, {"wrap", "refused"}: 7, {"unwrap", "ok"}: 50,
					{"unwrap", "rejected"}: 2, {"describe", "ok"}: 1, {"identify", "ok"}: 1, {"lookup", "ok"}: 1, {"renew", "ok"}: 3, {"login", "denied"}: 1},
				Up: true, TokenExpires: true, TokenTTL: 90 * time.Second,
			}
		},
		Store: func() telemetry.StoreStats {
			return telemetry.StoreStats{Degraded: true, Members: 3, ClockSkew: 1500 * time.Millisecond, SettingsMismatch: 2, Workers: 1}
		},
		Schema: func() telemetry.SchemaStats { return telemetry.SchemaStats{Ahead: map[string]int64{"gateway": 0}} },
		Cell:   func() (int64, bool) { return 2, true },
	}
}

// chatRequest is a forwarded, successful non-stream chat request on one model.
func chatRequest(model string) telemetry.Request {
	return telemetry.Request{
		Method: "POST", Scheme: "https", Route: "/{provider}/v1/chat/completions", Status: 200,
		Outcome: "ok", LimitState: "limited", Provider: "acme", Family: "openai", Operation: "chat", Model: model,
		Duration: 120 * time.Millisecond, Forwarded: true, Call: 100 * time.Millisecond, UpstreamStatus: 200,
		InputTokens: 100, OutputTokens: 20, InputSource: "provider", OutputSource: "provider",
		CostKnown: true, CostAmount: 0.25, CostCurrency: "EUR",
	}
}

// streamRequest is a forwarded stream request with a first chunk.
func streamRequest(model string) telemetry.Request {
	r := chatRequest(model)
	r.Stream, r.FirstChunk = true, 40*time.Millisecond
	return r
}

// withFullSources sets every source and the fixed clock.
func withFullSources(o *telemetry.MetricsOptions) {
	o.Sources = fullSources()
	o.Now = func() time.Time { return fixtureNow }
}
