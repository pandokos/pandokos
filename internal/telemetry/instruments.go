package telemetry

import (
	"errors"

	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/semconv/v1.41.0/genaiconv"
	"go.opentelemetry.io/otel/semconv/v1.41.0/httpconv"
)

// Bucket boundaries (section 5.4). The duration ones are the advice of the pinned GenAI
// conventions, used for the HTTP server duration too: an inference call often lasts longer than the
// 10 s the HTTP advice stops at.
var (
	durationBounds = []float64{0.01, 0.02, 0.04, 0.08, 0.16, 0.32, 0.64, 1.28, 2.56, 5.12, 10.24, 20.48, 40.96, 81.92}
	tokenBounds    = []float64{1, 4, 16, 64, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864}
	ratioBounds    = []float64{0.1, 0.25, 0.5, 0.75, 0.9, 1, 1.1, 1.25, 1.5, 2, 4}
)

// The names of the pushed instruments.
const (
	nameHTTPDuration  = "http.server.request.duration"
	nameRequests      = "pandokos.gateway.requests"
	nameOpDuration    = "gen_ai.client.operation.duration"
	nameFirstChunk    = "gen_ai.client.operation.time_to_first_chunk"
	nameTokenUsage    = "gen_ai.client.token.usage" //nolint:gosec // an instrument name, not a credential
	nameEstimated     = "pandokos.gen_ai.client.estimated_tokens"
	nameCost          = "pandokos.gen_ai.client.cost"
	nameCostUnknown   = "pandokos.gen_ai.client.cost_unknown"
	nameRateLimited   = "pandokos.provider.rate_limited"
	nameRefusals      = "pandokos.limits.refusals"
	nameEstimate      = "pandokos.limits.estimate_ratio"
	nameEventDuration = "pandokos.events.delivery.duration"
	nameKeyDuration   = "pandokos.vault.provider.request.duration"

	nameStoreCalls      = "pandokos.limits.store.calls"
	nameStoreDuration   = "pandokos.limits.store.duration"
	nameStoreModes      = "pandokos.limits.store.mode_changes"
	nameStoreGeneration = "pandokos.limits.store.generation_changes"
	nameStoreDeferred   = "pandokos.limits.store.deferred"
	nameLoadDuration    = "pandokos.limits.load.duration"
	nameLoadServed      = "pandokos.limits.load.served"
	nameCellRefusals    = "pandokos.cell.refusals"
	nameUpgradePending  = "pandokos.upgrade.pending"
	nameInstallationDEK = "pandokos.vault.installation_data_keys"
	nameOrgEvents       = "pandokos.organization.events"
	nameOrgKeysPending  = "pandokos.vault.organization_keys_pending"
	nameBrokerDuration  = "pandokos.broker.call.duration"
	nameBrokerErrors    = "pandokos.broker.errors"
	nameBrokerActive    = "pandokos.broker.calls.active"
	nameBrokerEchoes    = "pandokos.broker.echo_removed"
	nameBrokerToken     = "pandokos.broker.token.duration" //nolint:gosec // the name of an instrument, not a credential
	nameBrokerConsents  = "pandokos.broker.consents"

	nameRecognizerUp       = "pandokos.recognizer.up"
	nameRecognizerRequests = "pandokos.recognizer.requests"
	nameRecognizerDuration = "pandokos.recognizer.duration"

	namePseudonymizationRequests = "pandokos.pseudonymization.requests"
	namePseudonymizationDuration = "pandokos.pseudonymization.duration"
	namePseudonymizationValues   = "pandokos.pseudonymization.values"
	namePseudonymizationTokens   = "pandokos.pseudonymization.tokens" //nolint:gosec // the name of an instrument
	namePseudonymizationLockWait = "pandokos.pseudonymization.lock.wait"
	namePseudonymizationRetained = "pandokos.pseudonymization.retention.entries"
	namePseudonymizationFindings = "pandokos.pseudonymization.findings"

	nameGatewayCalls        = "pandokos.pseudonymization.gateway.calls"
	nameGatewayRefusals     = "pandokos.pseudonymization.gateway.refusals"
	nameGatewayBegin        = "pandokos.pseudonymization.gateway.protect.duration"
	nameGatewayValues       = "pandokos.pseudonymization.gateway.values"
	nameGatewayTokens       = "pandokos.pseudonymization.gateway.tokens" //nolint:gosec // the name of an instrument
	nameGatewayRecords      = "pandokos.pseudonymization.gateway.restoration_records"
	nameGatewayCache        = "pandokos.pseudonymization.gateway.recognizer_cache"
	nameGatewayHeld         = "pandokos.pseudonymization.gateway.held"
	nameGatewayStreamErrors = "pandokos.pseudonymization.gateway.stream_errors"
	nameExportCalls         = "pandokos.pseudonymization.export.calls"
	nameExportDropped       = "pandokos.pseudonymization.export.dropped"
	nameVerdicts            = "pandokos.pseudonymization.verdicts"
)

// Attribute lists shared by several instruments.
var (
	genaiAttrs  = []string{"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.request.model"}
	genaiTokens = []string{"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.token.type", "gen_ai.request.model"}
	resultAttr  = []string{"pandokos.result"}
)

func spec(name, kind, unit, desc string, attrs ...string) InstrumentSpec {
	s := InstrumentSpec{Name: name, Kind: kind, Unit: unit, Description: desc, Attributes: attrs}
	s.PrometheusName = promName(s)
	return s
}

// catalogue is the table of section 5.3, in order. The descriptions of the instruments of the
// pinned conventions are the pinned package's.
var catalogue = []InstrumentSpec{
	spec(nameHTTPDuration, "H", httpconv.ServerRequestDuration{}.Unit(), httpconv.ServerRequestDuration{}.Description(),
		"http.request.method", "url.scheme", "http.response.status_code", "http.route", "error.type"),
	spec(nameRequests, "C", "{request}", "Requests of the inference listener, by outcome, error code and limit state.",
		"pandokos.outcome", "pandokos.error_code", "pandokos.limit_state", "gen_ai.provider.name", "pandokos.api_family", "gen_ai.operation.name", "gen_ai.request.model"),
	spec(nameOpDuration, "H", genaiconv.ClientOperationDuration{}.Unit(), genaiconv.ClientOperationDuration{}.Description(),
		"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.request.model", "error.type"),
	spec(nameFirstChunk, "H", genaiconv.ClientOperationTimeToFirstChunk{}.Unit(), genaiconv.ClientOperationTimeToFirstChunk{}.Description(), genaiAttrs...),
	spec(nameTokenUsage, "H", genaiconv.ClientTokenUsage{}.Unit(), genaiconv.ClientTokenUsage{}.Description(), genaiTokens...),
	spec(nameEstimated, "C", "{token}", "Tokens counted by Pandokos when the provider gave no usage, by token type.", genaiTokens...),
	spec(nameCost, "C", "{cost}", "Cost of the requests that have a known price, by currency.",
		"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.request.model", "pandokos.currency"),
	spec(nameCostUnknown, "C", "{request}", "Requests with usage whose cost could not be computed, by reason.",
		"gen_ai.operation.name", "gen_ai.provider.name", "gen_ai.request.model", "pandokos.cost.reason"),
	spec(nameRateLimited, "C", "{response}", "Responses of a provider that said 429, by provider and credential.",
		"gen_ai.provider.name", "pandokos.credential.id"),
	spec(nameRefusals, "C", "{request}", "Requests refused by a limit, by code, metric, level, subject kind and scope.",
		"pandokos.limit.code", "pandokos.limit.metric", "pandokos.limit.level", "pandokos.limit.subject", "pandokos.limit.scope"),
	spec(nameEstimate, "H", "1", "Settled over reserved quantity of a request, per quantity.", "pandokos.limit.quantity"),

	spec("pandokos.ledger.records", "OC", "{record}", "Usage records by result: written, rejected by the database, lost at shutdown.", resultAttr...),
	spec("pandokos.ledger.admission_refused", "OC", "{request}", "Requests the ledger refused to admit."),
	spec("pandokos.ledger.buffer.usage", "G", "{record}", "Slots of the ledger buffer by state: in use, queued.", "pandokos.ledger.state"),
	spec("pandokos.ledger.buffer.limit", "G", "{record}", "Size of the ledger buffer."),
	spec("pandokos.egress.blocked", "OC", "{connection}", "Connections and URLs the egress guard refused, by reason.", "pandokos.egress.reason"),
	spec("pandokos.authn.attempts", "OC", "{attempt}", "Authentication attempts, by listener, kind, result and failure reason.",
		"pandokos.listener", "pandokos.authn.kind", "pandokos.authn.result", "pandokos.authn.reason"),
	spec("pandokos.jwks.fetches", "OC", "{fetch}", "Fetches of token-issuer documents, by document and result.", "pandokos.jwks.document", "pandokos.result"),
	spec("pandokos.jwks.sources", "G", "{source}", "Token-issuer key sources by state.", "pandokos.jwks.state"),
	spec("pandokos.jwks.staleness", "G", "s", "Age of the oldest last success among the stale key sources; 0 when none is stale."),
	spec("pandokos.signin.attempts", "OC", "{attempt}", "Sign-in attempts, by method and result.", "pandokos.signin.method", "pandokos.result"),
	spec("pandokos.account.locks", "OC", "{lock}", "Accounts locked after failed sign-ins."),
	spec("pandokos.sessions.open", "G", "{session}", "Open sessions, as counted by the last purge."),
	spec("pandokos.password.hashes", "G", "{hash}", "Password hash computations by state: running, waiting for a slot.", "pandokos.password.state"),
	spec("pandokos.idempotency.replays", "OC", "{request}", "Requests answered from a stored idempotent response."),
	spec("pandokos.authz.grants_refused", "OC", "{request}", "Grants the authorization refused."),
	spec("pandokos.support_actions.opened", "OC", "{action}", "Support actions opened."),
	spec("pandokos.support_actions.ended", "OC", "{action}", "Support actions ended, by cause.", "pandokos.support.cause"),
	spec("pandokos.limits.reservations", "G", "{reservation}", "Reservations outstanding in memory."),
	spec("pandokos.limits.counters", "G", "{counter}", "Counters held in memory."),
	spec("pandokos.limits.reservations_expired", "OC", "{reservation}", "Reservations expired by the sweep; it must stay at zero."),
	spec("pandokos.limits.reconciliations", "OC", "{run}", "Reconciliation runs per tenant, by result.", resultAttr...),
	spec("pandokos.limits.reconciliation.last_duration", "G", "s", "Duration of the last reconciliation tick."),
	spec("pandokos.limits.cut_lag", "G", "s", "Time since the last cut of the reconciler; a value that grows is an alert."),
	spec("pandokos.limits.events", "OC", "{event}", "Limit events by result: recorded, dropped, failed.", resultAttr...),
	spec("pandokos.limits.rule_loads", "OC", "{load}", "Loads of the limit rules, by result.", resultAttr...),
	spec("pandokos.limits.admitted_unpriced", "OC", "{request}", "Requests admitted with an unknown estimated cost under limits.on_unknown_price: allow."),
	spec("pandokos.limits.unlimited_traffic", "OC", "{row}", "Rows of unlimited traffic by result: written, skipped, failed.", resultAttr...),
	spec("pandokos.telemetry.spans", "OC", "{span}", "Spans of the trace provider by state: ended, exported, failed. ended minus exported minus failed is what the queue dropped.", "pandokos.telemetry.state"),
	spec("pandokos.telemetry.export_failures", "OC", "{export}", "Exports of telemetry that failed, by signal and class.", "pandokos.telemetry.signal", "error.type"),
	spec("pandokos.log.redactions", "OC", "{value}", "Log values rewritten because they had the shape of a secret; any non-zero value is a bug to report."),
	spec("pandokos.reports.rollups", "OC", "{run}", "Passes of the usage rollup, one per tenant, by result.", resultAttr...),
	spec("pandokos.reports.rollup.lag", "G", "s", "The largest time since the watermark among the tenants of the last rollup pass; 0 before the first."),
	spec("pandokos.retention.removed", "OC", "{item}", "Items removed by retention, by kind.", AttrRetentionKind),
	spec("pandokos.retention.runs", "OC", "{run}", "Runs of the retention job, by result.", resultAttr...),
	spec("pandokos.exports", "OC", "{export}", "Usage and audit exports, by kind and result.", AttrExportKind, "pandokos.result"),

	spec("pandokos.tenant_deletion.steps", "OC", "{step}", "Steps of tenant deletions that ran, by step and result.", AttrDeletionStep, "pandokos.result"),
	spec("pandokos.tenant_deletion.open", "G", "{deletion}", "Tenant deletions not completed, by state: scheduled, running.", AttrDeletionState),
	spec("pandokos.vault.rewraps", "OC", "{key}", "Data keys re-wrapped under the active key-encryption key version, by result.", resultAttr...),
	spec("pandokos.vault.kek.versions", "G", "{version}", "Key-encryption key versions by state.", AttrKEKState),
	spec("pandokos.vault.erasures.pending", "G", "{deletion}", "Completed tenant deletions whose backups stay readable until a key version is retired."),

	spec("pandokos.events.deliveries", "OC", "{delivery}", "Event delivery requests sent, by outcome; replays and test requests included.", AttrDeliveryOutcome),
	spec(nameEventDuration, "H", "s", "The time of one event delivery request, by result: ok for a 2xx answer, failed for anything else.", "pandokos.result"),
	spec("pandokos.events.dead_letters", "OC", "{event}", "Events parked as dead letters after too many attempts."),
	spec("pandokos.events.expired", "OC", "{event}", "Events removed by retention before an enabled destination passed them."),
	spec("pandokos.events.destinations", "G", "{destination}", "Event destinations by state: enabled, failing (a subset of enabled), disabled.", AttrDestinationState),
	spec("pandokos.events.lag", "G", "s", "The age of the oldest event that an enabled destination has not settled; 0 when none."),
	spec("pandokos.events.relay.passes", "OC", "{pass}", "Passes of the event relay, by result.", resultAttr...),

	spec("pandokos.vault.provider.requests", "OC", "{request}", "Requests to the key service, by operation and outcome; refused ones were not sent.", AttrKEKOperation, AttrKEKOutcome),
	spec(nameKeyDuration, "H", "s", "The time of one request that was sent to the key service, by operation.", AttrKEKOperation),
	spec("pandokos.vault.provider.up", "G", "{provider}", "1 while requests are sent to the key service, 0 while the refusal is in force."),
	spec("pandokos.vault.provider.token.ttl", "G", "s", "What is left of the lifetime of the key service token; absent for a token without a lifetime."),

	spec(nameStoreCalls, "C", "{call}", "Calls to the counter store, by operation and result.", AttrStoreOperation, "pandokos.result"),
	spec(nameStoreDuration, "H", "s", "The time of one call to the counter store, the answer included, by operation.", AttrStoreOperation),
	spec("pandokos.limits.store.degraded", "G", "1", "1 while the breaker towards the counter store is open: no request waits for it."),
	spec(nameStoreModes, "C", "{change}", "Changes of the mode towards the counter store, by the mode entered.", AttrStoreMode),
	spec(nameStoreGeneration, "C", "{change}", "Times the counter store was found to have lost its data."),
	spec("pandokos.limits.store.members", "G", "{instance}", "Live instances seen at the last heartbeat."),
	spec("pandokos.limits.store.clock_skew", "G", "s", "This instance's clock minus the counter store's, as the last heartbeat estimated it, within half its round trip."),
	spec(nameStoreDeferred, "C", "{settle}", "Settles and releases deferred during an outage, by result: sent at recovery, dropped.", "pandokos.result"),
	spec("pandokos.installation.settings_mismatch", "G", "{setting}", "Installation settings that differ from another live instance."),

	spec(nameLoadDuration, "H", "s", "The wait of a gateway without the worker role for a worker to load period counters, by result.", AttrLoadResult),
	spec(nameLoadServed, "C", "{request}", "Load requests a worker took from the queue, by result.", AttrLoadResult),
	spec("pandokos.limits.workers", "G", "{worker}", "Live workers seen at the last heartbeat."),
	spec("pandokos.database.schema.versions_ahead", "G", "{version}", "Schema versions the database has beyond the binary's, by the role of the connection.", AttrDatabaseRole),

	spec(nameCellRefusals, "C", "{refusal}", "Tenants refused by the pin of a silo cell, by the place of the pin that refused them.", AttrCellGuard),
	spec("pandokos.cell.other_tenants", "G", "{tenant}", "Tenants and organizations the database holds outside what this cell is pinned to, at the last run of the check."),

	spec(nameUpgradePending, "G", "{upgrade}", "1 while the schema is newer than the upgrade the operator declared complete, 0 after."),
	spec(nameInstallationDEK, "G", "{key}", "Data keys not yet wrapped by an organization key, at the last pass of the re-wrap job."),

	spec(nameOrgEvents, "C", "{event}", "Events of an organization settled by its webhook, by outcome.", AttrOrganizationEventOutcome),

	spec(nameOrgKeysPending, "G", "{key}", "Live organization keys not in the form the configuration asks for (a transit key of their own, or the installation key), at the last pass of the re-wrap job."),

	spec(nameBrokerDuration, "H", "s", "The time of one brokered call, by method, outcome and the class of the status of the external API.", "http.request.method", AttrBrokerOutcome, AttrBrokerStatusClass),
	spec(nameBrokerErrors, "C", "{call}", "Brokered calls answered with an error of Pandokos, by code.", AttrBrokerErrorCode),
	spec(nameBrokerActive, "UD", "{call}", "Brokered calls in flight."),
	spec(nameBrokerEchoes, "C", "{header}", "Headers of the answers of external APIs removed because they held the credential."),
	spec(nameBrokerToken, "H", "s", "The time of one token request of a connection, by grant and by outcome: ok or the class of the failure.", AttrBrokerGrant, AttrBrokerTokenOutcome),
	spec(nameBrokerConsents, "C", "{consent}", "Returns of consents, by how they ended.", AttrBrokerConsentOutcome),

	spec(nameRecognizerUp, "G", "{recognizer}", "1 when the last probe of the recognizer passed."),
	spec(nameRecognizerRequests, "C", "{request}", "Requests to the recognizer, by how they ended.", AttrRecognizerOutcome),
	spec(nameRecognizerDuration, "H", "s", "The time of one request to the recognizer, by how it ended.", AttrRecognizerOutcome),

	spec(namePseudonymizationRequests, "C", "{request}", "Operations of the direct API of pseudonymization, by operation and outcome.", AttrPseudonymizationOperation, AttrPseudonymizationOutcome),
	spec(namePseudonymizationDuration, "H", "s", "The time of one operation of the direct API of pseudonymization, by operation and outcome.", AttrPseudonymizationOperation, AttrPseudonymizationOutcome),
	spec(namePseudonymizationValues, "C", "{value}", "Distinct values that the answers of protect hold, by kind: known to the scope or new.", AttrPseudonymizationKind, AttrPseudonymizationValue),
	spec(namePseudonymizationTokens, "C", "{token}", "Tokens of the texts given to restore, by what was found of them.", AttrPseudonymizationToken),
	spec(namePseudonymizationLockWait, "H", "s", "The wait of a transaction for the lock of a scope of pseudonymization."),
	spec(namePseudonymizationRetained, "C", "{entry}", "Entries of the vault of pseudonymization removed because no call used them."),
	spec(namePseudonymizationFindings, "C", "{finding}", "What the stages of protect found in the calls that succeeded, what an allow list left and the ordinary words left, by stage.", AttrPseudonymizationStage),

	spec(nameGatewayCalls, "C", "{request}", "Calls of the gateway that reached protection, by how they were treated.", AttrPseudonymizationState),
	spec(nameGatewayRefusals, "C", "{request}", "Calls that protection refused, by code and reason.", AttrPseudonymizationCode, AttrPseudonymizationReason),
	spec(nameGatewayBegin, "H", "s", "The time to decide how a call is treated and to protect its request."),
	spec(nameGatewayValues, "C", "{token}", "Tokens written into the requests of protected calls."),
	spec(nameGatewayTokens, "C", "{token}", "Distinct tokens of the answers of protected calls: put back or left.", AttrPseudonymizationToken),
	spec(nameGatewayRecords, "C", "{row}", "Audit rows of restorations by result: written, failed.", resultAttr...),
	spec(nameGatewayCache, "C", "{text}", "Texts of protected calls for the recognizer, by result: its answer was remembered (hit) or it was asked (miss).", resultAttr...),
	spec(nameGatewayHeld, "H", "By", "The most bytes of documents that a protected stream held at once."),
	spec(nameGatewayStreamErrors, "C", "{stream}", "Protected streams ended by an error event after they had begun."),
	spec(nameExportCalls, "C", "{request}", "Protected calls whose text the destination of their tenant took."),
	spec(nameExportDropped, "C", "{request}", "Protected calls whose text was not exported and is lost, by reason.", AttrPseudonymizationExportReason),
	spec("pandokos.gateway.first_reads.refused", "OC", "{request}", "Requests refused before they read what was not cached: more of them than the database serves."),
	spec("pandokos.listener.certificate.expiry", "G", "s", "Seconds until the certificate a listener serves expires; negative after its end.", "pandokos.listener"),
	spec("pandokos.listener.certificate.reloads", "OC", "{reload}", "Readings of the changed certificate files of a listener by result: ok, failed.", "pandokos.listener", "pandokos.result"),
	spec("pandokos.issuers.authorities", "G", "{issuer}", "Enabled issuers with a certificate authority that expires within 30 days or has expired.", "pandokos.issuer.scope", "pandokos.authority.state"),
	spec(nameVerdicts, "C", "{verdict}", "Words the recognizer was asked about, by mark and verdict.", AttrPseudonymizationMark, AttrPseudonymizationVerdict),
}

// Catalogue returns the instrument catalogue: the table of the metrics reference.
func Catalogue() []InstrumentSpec {
	out := make([]InstrumentSpec, len(catalogue))
	for i, s := range catalogue {
		s.Attributes = append([]string(nil), s.Attributes...)
		out[i] = s
	}
	return out
}

// specOf returns the catalogue entry of an instrument.
func specOf(name string) InstrumentSpec {
	for _, s := range catalogue {
		if s.Name == name {
			return s
		}
	}
	panic("telemetry: " + name + " is not in the catalogue")
}

// maker creates the instruments that no convention package creates, with the unit and the
// description of the catalogue; the first error is kept.
type maker struct {
	meter metric.Meter
	err   error
}

func (k *maker) fail(err error) { k.err = errors.Join(k.err, err) }

func (k *maker) int64Counter(name string) metric.Int64Counter {
	s := specOf(name)
	c, err := k.meter.Int64Counter(name, metric.WithUnit(s.Unit), metric.WithDescription(s.Description))
	k.fail(err)
	return c
}

func (k *maker) int64UpDownCounter(name string) metric.Int64UpDownCounter {
	s := specOf(name)
	c, err := k.meter.Int64UpDownCounter(name, metric.WithUnit(s.Unit), metric.WithDescription(s.Description))
	k.fail(err)
	return c
}

func (k *maker) int64Gauge(name string) metric.Int64Gauge {
	s := specOf(name)
	c, err := k.meter.Int64Gauge(name, metric.WithUnit(s.Unit), metric.WithDescription(s.Description))
	k.fail(err)
	return c
}

func (k *maker) float64Counter(name string) metric.Float64Counter {
	s := specOf(name)
	c, err := k.meter.Float64Counter(name, metric.WithUnit(s.Unit), metric.WithDescription(s.Description))
	k.fail(err)
	return c
}

func (k *maker) float64Histogram(name string) metric.Float64Histogram {
	s := specOf(name)
	c, err := k.meter.Float64Histogram(name, metric.WithUnit(s.Unit), metric.WithDescription(s.Description))
	k.fail(err)
	return c
}

func (k *maker) int64ObservableCounter(name string) metric.Int64ObservableCounter {
	s := specOf(name)
	c, err := k.meter.Int64ObservableCounter(name, metric.WithUnit(s.Unit), metric.WithDescription(s.Description))
	k.fail(err)
	return c
}

func (k *maker) int64ObservableGauge(name string) metric.Int64ObservableGauge {
	s := specOf(name)
	c, err := k.meter.Int64ObservableGauge(name, metric.WithUnit(s.Unit), metric.WithDescription(s.Description))
	k.fail(err)
	return c
}

func (k *maker) float64ObservableGauge(name string) metric.Float64ObservableGauge {
	s := specOf(name)
	c, err := k.meter.Float64ObservableGauge(name, metric.WithUnit(s.Unit), metric.WithDescription(s.Description))
	k.fail(err)
	return c
}

// views are the explicit bucket boundaries of the histograms.
func views() []sdkmetric.View {
	hist := func(name string, bounds []float64) sdkmetric.View {
		return sdkmetric.NewView(sdkmetric.Instrument{Name: name},
			sdkmetric.Stream{Aggregation: sdkmetric.AggregationExplicitBucketHistogram{Boundaries: bounds}})
	}
	return []sdkmetric.View{
		hist(nameHTTPDuration, durationBounds),
		hist(nameOpDuration, durationBounds),
		hist(nameFirstChunk, durationBounds),
		hist(nameTokenUsage, tokenBounds),
		hist(nameEstimate, ratioBounds),
		hist(nameEventDuration, durationBounds),
		hist(nameKeyDuration, durationBounds),
		hist(nameStoreDuration, storeBounds),
		hist(nameLoadDuration, loadBounds),
		hist(nameBrokerDuration, durationBounds),
		hist(nameBrokerToken, durationBounds),
		hist(nameRecognizerDuration, durationBounds),
		hist(namePseudonymizationDuration, durationBounds),
		hist(namePseudonymizationLockWait, storeBounds),
		hist(nameGatewayBegin, durationBounds),
		hist(nameGatewayHeld, tokenBounds),
	}
}
