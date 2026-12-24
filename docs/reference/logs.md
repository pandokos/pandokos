# Log reference

Every message Pandokos writes to standard output, with its level and its fields.

The log is JSON, one object per line, with the fields `time`, `level` and `msg` and then the fields of the message. Every logger of the product is built on one handler ([ADR 0063](../adr/0063-the-log-redaction-and-the-log-reference.md)) that replaces the value of a sensitive key (a password, a token, a key, a secret, an authorization header) with `[REDACTED]` and, in the message and in every value, anything that has the shape of a Pandokos secret: a virtual or platform key, a session token, a bearer value, a compact JWS. Each redaction by shape is counted by the metric `pandokos.log.redactions`; a value above zero means a secret reached a logger by mistake, and is a bug to report.

What a line may say about a tenant is decided by [ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md): no tenant, caller, key, model, credential, size, usage, cost or limit rule. The only identifiers that appear are `request_id` and `trace_id`, which name a request and not its owner, and the identities of platform principals in the two lines marked below: `key_id` in `bootstrap key active` and `principal_id` and `key_id` in `admin request`. The `model` of `recognizer available` and `recognizer model changed` names the recognizer's model of the installation, not a model that a caller or a tenant uses.

This page is a contract checked by tests: a message or a field that is not listed here fails them, and so does a tenant identifier in the output of a process of the end-to-end suite. Adding a log line means adding a row here in the same change. Each row below gives the level (or levels) of the message, its fields, and when it is written and what to do about it. The rows are grouped by the component that writes them.

## Fields

| Field | Type | Meaning |
|---|---|---|
| `Attributes` | object | The attributes of an OpenTelemetry meter scope. |
| `grants` | integer | Grants converted by a pass of the conversion of governance (an organization's grants of models to its tenants). |
| `limits` | integer | Ceilings converted by a pass of the conversion of governance (the platform's ceilings on tenants, now on their organizations). |
| `Name` | string | The name of an OpenTelemetry meter scope. |
| `organization_id` | string | The organization an event of its log or its webhook concerns: the identifier of the organization, which names no tenant ([ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)). |
| `Readers` | array | The readers of an OpenTelemetry meter provider, as the SDK reports them. |
| `Resource` | array | The resource of an OpenTelemetry meter provider: the attributes of the process, no value of a secret. |
| `SchemaURL` | string | The schema URL of an OpenTelemetry meter scope. |
| `protection` | string | How the personal data of the call were treated: protected, exempt_account, exempt_model or refused. Only for a call of an account with a policy. |
| `protection_reason` | string | Why protection refused the call: a word of a closed list, never text of the caller. |
| `revocations` | integer | Queued revocations that a pass of the hygiene of consents deleted. |
| `seq` | integer | The sequence number of an event in the log of an organization. |
| `time_zones` | integer | Time zones of organizations set by a pass of the conversion of governance (the zone of the organization's first tenant). |
| `tokens_not_restored` | integer | Distinct tokens of the answer of a protected call that were left in it. |
| `tokens_restored` | integer | Distinct tokens of the answer of a protected call whose values were put back. |
| `type` | string | The CloudEvents type of an event, for example `io.pandokos.organization.tenant_created.v1`; it holds no data of the event. |
| `Version` | string | The version of an OpenTelemetry meter scope. |
| `Views` | array | The views of an OpenTelemetry meter provider, as the SDK reports them. |
| `address` | string | The address a listener is bound to, or an address the egress guard refused. |
| `attributes` | object | The attributes of an OpenTelemetry scope. |
| `attempt` | integer | The number of consecutive failed attempts to deliver the event at the head of an organization's queue. |
| `audit_events` | integer | Audit events of the tenants removed by a retention run, in total over the installation. |
| `audit_months` | integer | The configured retention of the audit logs, in months; 0 keeps them. |
| `audited` | boolean | Whether the failure was recorded in the audit log. |
| `auth_method` | string | How Pandokos authenticates to the key service: `token` or `approle`. |
| `batch_size` | integer | Events read for one destination in one round. |
| `binary_schema_version` | integer | The schema version this binary was built for: the number of its migrations. |
| `cache` | string | The cache that was flushed. |
| `cell` | string | The name of the cell (`tenancy.cell_name`); empty when the cell has none. |
| `cause` | string | The class of a failure of the vault (`kek_unavailable`, a key-encryption key version the configuration does not provide; `kek_provider_unavailable`, a key service that cannot answer now; `data_key_unwrap`; `kek_replaced`), why a sealed value of the token vault is unreadable (`authentication`, `binding`), or the step of the event relay that failed. |
| `check` | string | The name of a readiness check. |
| `class` | string | The class of a failed fetch. |
| `commit` | string | The build commit. |
| `compatible_from` | integer | The lowest schema version a binary may have been built for and still run on a schema that includes the migration; the migration's own version when it allows only the binaries that embed it. |
| `complete` | boolean | Whether the upgrade to identity by level was declared complete. |
| `config` | object | The configuration of an OpenTelemetry provider, as the SDK reports it; no value of a secret. |
| `code` | string | The problem code of a refused operation of the token vault. |
| `constraint` | string | The name of the database constraint a record broke. |
| `contract` | string | The version of the interface the recognizer declares, major.minor. |
| `count` | integer | The number of occurrences since the last line. |
| `created` | integer | Rows created. |
| `data_key_version` | integer | The version of a data key. |
| `deferred` | integer | Settles and releases that waited for the counter store and are being sent. |
| `detail` | string | A short detail of the failure. |
| `digest` | string | The digest of the price dataset. |
| `direct` | boolean | Whether the listener connects around the pooler. |
| `drain_timeout_ms` | integer | The time given to open requests to finish, in milliseconds. |
| `duration` | string | How long a fetch took. |
| `duration_ms` | integer | Milliseconds from the start of the work to its end. |
| `echo_removed` | integer | The number of headers of the answer of an external API removed because they held the credential. |
| `egress_reason` | string | The reason the egress guard refused the call. |
| `endpoint` | string | The name of the endpoint of the provider the request was sent to. |
| `entries` | integer | Entries of the vault of pseudonymization that a pass of their retention removed. |
| `error` | string | The text of an error that holds nothing of a tenant or a secret. |
| `error_class` | string | The class of a failure: a short word, never the error text. |
| `error_code` | string | The Pandokos error code of the answer. |
| `events` | integer | Events removed by a pass of the event janitor, in total over the installation; for `organization event retention applied`, the events of the organizations' logs removed. |
| `expired` | integer | Events removed before an enabled destination passed them, in total over the installation. |
| `expires_at` | string | A time in RFC 3339. |
| `expires_in_seconds` | integer | The seconds left of the lifetime of the key service token. |
| `failures` | integer | Failures counted since the last line. |
| `federated_users` | integer | Federated users that are members of tenants and stay with the platform provider (users, not tenants). |
| `forced` | boolean | Whether the shutdown had to cut open requests short. |
| `go_version` | string | The Go version of the build. |
| `grant` | string | The grant of a token request: `client_credentials`, `authorization_code`, `refresh_token`, or `revocation` for the request that tells a service that a token is revoked. |
| `guard` | string | The place of the pin of a silo cell that refused a tenant: `store`, `authn`, `admin` or `create`. |
| `grace_period` | string | The configured time between the request of a tenant deletion and its start, as a duration. |
| `hint` | string | What to do. |
| `identities` | integer | Identities mapped in several tenants that no organization holds. |
| `import_id` | string | The ID of a price import. |
| `in_use` | integer | Slots of the ledger buffer in use. |
| `interval` | string | The configured time between two ticks of a job, as a duration. |
| `invalid_reason` | string | Why the request was invalid, as a closed word. |
| `issuer` | string | The issuer URL of a token issuer, in the lines of the key fetch. |
| `kek_activation` | string | What the start did to the key-encryption key versions: `activated` or `unchanged` with the admin role; `not-attempted` or `pending` (the version is not known to the database yet) without it. |
| `kek_provider` | string | The key provider of the vault. |
| `kek_unwrap_provider` | string | The key provider that only unwraps, `local` or `transit`; empty when there is none. |
| `kek_unwrap_versions` | integer | The number of replaced key versions this process can still unwrap. |
| `kek_version` | string | The version of a key-encryption key. |
| `key` | string | The name of a configuration key. |
| `key_id` | string | The ID of a platform key. Only on the lines marked as platform identities. |
| `keys` | integer | The number of keys fetched; on `installation settings differ`, the names (never the values) of the installation settings that differ. |
| `kind` | string | The kind of a limit event. |
| `ledger` | string | full when the usage ledger had no room. |
| `level` | string | DEBUG, INFO, WARN or ERROR. |
| `limit_events` | integer | Limit events removed by a pass of the event janitor, in total over the installation. |
| `limit_state` | string | How the limits treated the request: not_evaluated, unlimited, limited or unverified. |
| `limits_unverified` | boolean | True when a matching limit could not be evaluated. |
| `listener` | string | The listener: inference, admin or health. |
| `max_concurrent` | integer | Brokered calls that one instance serves at the same time. |
| `max_concurrent_per_tenant` | integer | Brokered calls of one tenant that one instance serves at the same time. |
| `migration` | string | The migration a line is about, as its file name without extension (`0019_next_probe`). |
| `max_attempts` | integer | Attempts to deliver an event before it is parked as a dead letter. |
| `members` | integer | The live instances that share the counter store, or, on `installation settings differ`, the instances whose installation settings differ from this one. |
| `method` | string | The HTTP method, or OTHER outside the usual set. |
| `missing` | integer | The number of records missing at the end of the ledger. |
| `model` | string | The name of the model the recognizer answers with. |
| `model_digest` | string | The digest of that model: `sha256:` and 64 hexadecimal digits. |
| `msg` | string | The message. |
| `name` | string | The name of an OpenTelemetry scope. |
| `newest_version` | integer | The latest version of the transit key. |
| `oldest_version` | integer | The oldest version of the transit key that still decrypts. |
| `on_store_failure` | string | The setting limits.on_store_failure. |
| `on_unknown_price` | string | The setting limits.on_unknown_price. |
| `operation` | string | The operation of the administration API, or of the gateway route. |
| `organization` | string | The ID of an organization. |
| `other_tenants` | integer | How many tenants and organizations the database holds outside the pin of the cell, in any state. |
| `outage_ms` | integer | How long the counter store was unreachable, in milliseconds. |
| `outage_seconds` | integer | The seconds the key service did not answer. |
| `outcome` | string | How the request ended: ok, pandokos_error, client_error, client_cancelled, shutdown_aborted, timeout or upstream_aborted. A caller that goes away after the answer was written completely does not make a request client_cancelled. In `token request` it is ok or the class of the failure. In the lines of the recognizer it is the value of `pandokos.recognizer.outcome` ([metrics](metrics.md)). |
| `overridden` | integer | Rows overridden. |
| `panic_type` | string | The Go type of a recovered panic, never its value. |
| `partitions` | integer | Usage partitions dropped by a retention run, in total over the installation. |
| `phase` | string | `start` while the process waits for the key service before it listens, `run` once it serves. |
| `platform_audit_events` | integer | Rows of the platform audit log removed by a retention run. |
| `platform_issuers` | integer | Platform issuers: left listing tenants, or converted by a pass. |
| `policy` | string | The eviction policy (`maxmemory-policy`) of the counter store. |
| `principal_id` | string | The ID of a platform principal. Only on the lines marked as platform identities. |
| `principal_type` | string | The kind of platform principal: platform or user. |
| `private_networks` | integer | The number of private networks that connections marked private may reach. |
| `problem` | string | What is wrong with the value of a configuration key; never the value. |
| `provider` | string | The provider named by the route. |
| `queued` | integer | Records waiting in the ledger buffer. |
| `reason` | string | A closed word that says why. |
| `records` | integer | Records of brokered calls that a pass of their retention removed. |
| `refusal` | string | Why a brokered call was refused, where the answer does not say it: `unknown` (no connection of that name), `not_admitted` (the caller may not use it), `tenant_share` (the tenant has its share of the calls in flight) or `loop` (the call was already forwarded by a Pandokos). |
| `recognizer_outcome` | string | How the call to the recognizer of a refused operation of the token vault ended, a value of `pandokos.recognizer.outcome` ([metrics](metrics.md)); empty when none was made. |
| `request_id` | string | The request ID of the request the line is about (also the X-Pandokos-Request-Id header). |
| `retention` | string | How long events are kept, as a duration. |
| `rewrapped` | integer | Data keys this process re-wrapped under the active key version before it retired the replaced one. |
| `role` | string | The database role of the pool. |
| `roles` | string | The roles of this process, `gateway,admin,worker` or a subset, in that order. |
| `route` | string | The route of the request, as a template; "unmatched" when no route matched. |
| `rotated` | boolean | In `token request` of a refresh: whether the answer replaced the refresh token. |
| `rule` | string | The text of a group rule that was skipped. |
| `schemaURL` | string | The schema URL of an OpenTelemetry scope. |
| `schema_version` | integer | The number of migrations applied in the database. |
| `scopes` | integer | Scopes of pseudonymization that a pass of the retention removed entries of. |
| `setting` | string | A weak setting of the transit key: `exportable`, `plaintext_backup`, `deletion_allowed`, `auto_rotate` or `root_token`. |
| `settled` | boolean | Whether the database took the result of a token request; false when it was not stored or recorded. |
| `shape` | string | The shape of a claim. |
| `skew_ms` | integer | This instance's clock minus the counter store's at the last heartbeat, in milliseconds (error within half its round trip). |
| `skipped` | integer | Entries skipped. |
| `source` | string | The source of a price import: embedded or remote. |
| `sqlstate` | string | The five-character SQLSTATE of a database error. |
| `stack` | string | The stack of a recovered panic. |
| `status` | integer | The HTTP status written, or the one the token endpoint answered in `token request`; 0 when none was. In `recognizer request failed` it is the status of the answer of the recognizer. |
| `step` | string | The step of a tenant deletion, as a closed word, or `unknown` after a restart. |
| `steps` | integer | Steps of a job that failed since the last line. |
| `store` | string | Where the limit counters live: `memory` or `valkey`. |
| `stream` | boolean | Whether the request asked for a stream. |
| `support` | boolean | True when the request ran under a support action. |
| `target` | string | What a purge round was purging. |
| `tenant_issuers` | integer | Issuers of tenants: mirrored or converted by a pass, or left in the model of v0.4. |
| `tenants` | integer | Tenants whose conversion of identity raised and was rolled back in a pass; for `pseudonymization retention applied`, tenants a pass removed entries of. |
| `tier` | string | The tier of the cell: `silo` when it is pinned to one organization (or, through `tenancy.pinned_tenant`, to the organization of one tenant), `pool` otherwise. |
| `time` | string | The time of the line, UTC, RFC 3339. |
| `time_zone` | string | The time zone of the limits. |
| `tls` | boolean | Whether the listener serves TLS, or the connection to the counter store uses it. |
| `topology` | string | How the counter store is reached: `standalone` or `sentinel`. |
| `trace_id` | string | The trace ID of the request, when it has one. |
| `ttfb_ms` | integer | Milliseconds from the call to the first byte of the answer. |
| `unchanged` | integer | Rows left as they were. |
| `unmatched` | integer | Entries that match no model. |
| `unwritten` | integer | The number of records or events that were not written. |
| `upstream_error` | string | The class of a failure of the call to the provider, or to the external API of a brokered call. |
| `upstream_status` | integer | The status the provider, or the external API of a brokered call, answered with. |
| `usage_injected` | boolean | Whether Pandokos asked the provider for usage in the stream. |
| `usage_months` | integer | The configured retention of the usage records, in months; 0 keeps them. |
| `usage_reader` | string | failed when the reader of the answer gave up. |
| `usage_records` | integer | Usage records removed by a retention run, in total over the installation. |
| `users` | integer | Users: split by organization by a pass, or left because their username is taken. |
| `values_protected` | integer | Tokens written into the request of a protected call. |
| `version` | string | The build version; for `organization webhook secret resealed` and `organization signin secret resealed`, the number of the key version that now seals the secret. |
| `voided_grants` | integer | Grants that a pass of the hygiene of consents deleted because their application had changed. |
| `waited_seconds` | integer | How long a gateway has waited for its first worker, in seconds. |
| `warning` | string | The text of a configuration warning; never a value. |
| `weakened` | array of strings | In what a change of a policy of pseudonymization protects less: `removed`, `kinds`, `patterns`, `terms`, `allow`, `ordinary_words`, `unreadable`, `exempt_models`, `analyse`, `scope_required` or `content_unknown`. |
| `workers` | integer | Destinations the event relay delivers to at once (event relay), or the live workers a gateway sees (the lines about workers). |

## Telemetry

### `Tracer created`

Level: debug
Fields: `name`, `version`, `schemaURL`, `attributes`

The OpenTelemetry SDK created the tracer of the process, once at start-up when trace export is on; it is a diagnostic of the SDK and needs no action.

### `TracerProvider created`

Level: debug
Fields: `config`

The SDK built the trace provider with the configuration shown, which holds no secret; once at start-up when trace export is on.

### `Meter created`

Level: debug
Fields: `Name`, `Version`, `SchemaURL`, `Attributes`

The SDK created a meter of the metrics provider; once at start-up when metrics are on. Needs no action.

### `MeterProvider created`

Level: debug
Fields: `Resource`, `Readers`, `Views`

The SDK built the meter provider with the resource, the readers and the views shown; once at start-up when metrics are on. Needs no action.

### `metric export failing`

Level: warn
Fields: `count`, `error_class`

An export of metrics to the collector failed; written at most once a minute with the number of failures since the last line and their class (`timeout`, `status`, `connection` or `other`). Check that the collector is up and that `telemetry.otlp.endpoint` is right; requests are not affected.

### `telemetry error`

Level: warn
Fields: `count`, `error_class`

The OpenTelemetry SDK reported an error that belongs to no single signal, at most once a minute with a count and a class; the error text is never logged. Check the collector and the telemetry settings.

### `trace export failing`

Level: warn
Fields: `count`, `error_class`

An export of spans to the collector failed; written at most once a minute with the number of failures and their class. Check that the collector is up; spans are dropped meanwhile and requests are not delayed.

## Admin

### `admin request`

Level: info, debug
Fields: `request_id`, `method`, `operation`, `status`, `duration_ms`, `error_code`, `principal_type`, `support`, `principal_id`, `key_id`
Platform identities: `key_id`, `principal_id`

One line for each request of the administration listener: at info for the API, at debug for the health and metrics paths. The platform identities are those of the caller, which is a platform principal; a tenant principal never appears.

### `authentication failed`

Level: warn
Fields: `listener`, `request_id`, `reason`, `audited`

A request to the administration or the inference listener presented a credential that did not authenticate: a key or a token (for a token bound to a client certificate, the binding is part of the check). `reason` is a closed word and never names the credential, the tenant, the subject or anything of a certificate: no thumbprint, name, serial number or authority is ever written. Many in a row mean a client with a wrong or expired credential, or a guessing attempt.

### `authentication failure not recorded`

Level: debug
Fields: `request_id`

The failure of an authentication could not be written to the audit log; the request was refused as usual. At debug.

### `credential cannot be sealed`

Level: error
Fields: `request_id`, `operation`, `cause`, `data_key_version`, `kek_version`

The vault could not encrypt a provider credential that an administrator submitted, so the credential was not stored; `cause` says whether the key provider or the key was the problem (`kek_provider_unavailable`: the key service could not be asked). Check the vault and the key-encryption key.

### `credential validation`

Level: info
Fields: `request_id`, `provider`, `outcome`, `upstream_status`, `duration_ms`

A provider credential was checked against its provider when it was created or changed; `outcome` says whether the provider accepted it, rejected it or could not be reached.

### `grant refused`

Level: warn
Fields: `request_id`, `operation`

The authorization refused a request to give a role or permission that the caller does not hold itself; one line per refused request.

### `group rule skipped`

Level: warn
Fields: `rule`

A group-to-role rule of a token issuer or of the identity provider did not apply and was skipped; `rule` is its position in the list. Fix the rule in the configuration of the issuer.

### `idempotency response not stored`

Level: warn
Fields: `request_id`, `operation`, `status`

The response of an idempotent request could not be stored, so a retry with the same key will run the operation again instead of replaying it.

### `internal error`

Level: error
Fields: `request_id`, `operation`, `sqlstate`, `error`

A request failed with an error Pandokos did not expect and was answered `internal_error`; the line has the request ID, the operation, the SQLSTATE of a database error and the error text. Report it if it repeats.

### `panic recovered`

Level: error
Fields: `request_id`, `panic_type`, `stack`

A handler panicked and the request was answered with an error; the line holds the type of the panic value and the stack, never the value. This is a bug: report it.

### `price import failed`

Level: warn
Fields: `source`, `error_class`, `duration_ms`

A scheduled or manual import of prices failed; `error_class` is a short word and no error text is written. The prices in the catalogue are unchanged.

### `price import failure not recorded`

Level: warn
Fields: `source`

A price import failed and the failure could not be recorded in the import history either, usually because the database was away.

### `prices imported`

Level: info
Fields: `source`, `import_id`, `digest`, `created`, `unchanged`, `overridden`, `unmatched`, `skipped`, `duration_ms`

A price import finished; the line counts the rows created, unchanged and overridden and holds the digest of the dataset.

### `session use not recorded`

Level: debug
Fields: `request_id`, `error`

The time of last use of a sign-in session could not be written; the session is still valid and the request went on.

### `sign-in through the identity provider unavailable`

Level: warn
Fields: `request_id`

A sign-in through the OpenID Connect provider could not finish because the identity provider or the database was away; the user can try again later.

### `transaction ended by a deadlock`

Level: error
Fields: `request_id`, `operation`, `sqlstate`

PostgreSQL ended the transaction of a request to resolve a deadlock (`40P01`) and the request was answered `503 unavailable`: nothing was written and the caller can repeat it. Report it if it repeats: two operations lock the same rows in different orders.

### `throttle row not removed after a password reset`

Level: warn
Fields: `request_id`

A password was reset but the record of failed sign-ins of that user could not be removed; any lock ends by itself.

### `export aborted`

Level: warn
Fields: `request_id`, `error_class`, `duration_ms`

A usage or audit export failed after its first byte: the connection was closed so that the client sees an incomplete file, and the metric `pandokos.exports` counts it as aborted. A failure before the first byte is an ordinary error answer and writes no such line.

## Serve

### `administrator check failed`

Level: debug
Fields: `error`

At start-up the check for a user with a platform role could not run; nothing is changed by it.

### `bootstrap key active`

Level: warn
Fields: `key_id`, `expires_at`
Platform identities: `key_id`

A bootstrap key still exists and has not expired; written at start-up and then every hour, with the ID and the expiry of the key. Replace it with a platform key and let it expire or revoke it.

### `bootstrap key check failed`

Level: debug
Fields: `error`

The check for active bootstrap keys could not run; it is tried again an hour later.

### `configuration error`

Level: error
Fields: `key`, `problem`

A configuration key has a value that the server refuses; the line names the key and what is wrong with it, never the value. The server does not start.

### `configuration warning`

Level: warn
Fields: `key`, `warning`

A configuration is accepted but probably not what was meant; the line names the key and the warning, never a value. Read the warning and decide.

### `database ready`

Level: info
Fields: `role`, `schema_version`

The server connected to the database with the role named and found the schema version shown.

### `cell pin check failed`

Level: debug
Fields: `error`

One run of the job `cell-pin-check` could not count the tenants of the database (the database did not answer). The last verdict stays: a cell that was ready stays ready, one that was not ready stays not ready. The next run tries again.

### `cell tier`

Level: info
Fields: `tier`, `cell`, `organization`

Written once at start by every process, after the schema check: `silo` when `tenancy.pinned_organization` or `tenancy.pinned_tenant` is set, `pool` when neither is; `cell` is `tenancy.cell_name`, empty when none is set; `organization` is the organization the cell is pinned to, and is absent for a pool cell and for a tenant that has no organization. Needs no action; it lets an operator see which tier a process thinks it is.

### `client certificates requested`

Level: info
Fields: `listener`

Written once at start by a process with the gateway role when `listeners.inference.tls.request_client_certificate` is true: the inference listener asks callers for a client certificate and requires none, so that tokens bound to one can be accepted ([certificate-bound tokens guide](../operations/certificate-bound-tokens.md)). Needs no action; it lets an operator see that the listener asks. The setting is read at start: a change needs a restart.

### `pinned cell holds other tenants`

Level: error
Fields: `other_tenants`

A cell pinned to one organization, or to one tenant, found in its database tenants or organizations outside the pin, in any state (the kept records of a deleted tenant included): `other_tenants` is how many. At start the process exits with code 1 before it listens; while it runs the line is written at each run of the job `cell-pin-check` (every 60 seconds) and `/readyz` answers 503 until the count is zero again. The tenant is refused anyway by the pin; the line says that the cell is not a silo any more. Find out how another tenant reached this database (a restored backup of a pool, an import into the wrong cell) and remove it or unpin the cell; the line never names the tenant.

### `pinned tenant has no organization in this database`

Level: warn

Written once at start, after the line about `tenancy.pinned_tenant`, when the tenant the cell is pinned to belongs to no organization in the database. The pin stays the pin of v0.4: that tenant and no other. Put the tenant in an organization and pin the cell to the organization with `tenancy.pinned_organization`.

### `tenancy.pinned_tenant is deprecated: set tenancy.pinned_organization`

Level: warn
Fields: `organization`

Written once at start by every process of a cell configured with `tenancy.pinned_tenant`; `config check` prints the same line. `organization` is the organization the tenant belongs to, which is the one the cell now serves; it is absent when the tenant has none. Set `tenancy.pinned_organization` to it and remove `tenancy.pinned_tenant`; setting both is refused.

### `tenant refused by the cell pin`

Level: warn
Fields: `guard`

The pin of a silo cell refused a request or a step of a job that concerned another tenant. `guard` says where: `store` (a transaction for another tenant was not opened: a job, or any code path), `authn` (a credential of another tenant), `admin` (a route of another tenant on the administration listener), `create` (a tenant was to be created). At most one line a minute for each guard; the metric `pandokos.cell.refusals` counts every refusal. A steady stream of `store` means another tenant is in the database (see `pinned cell holds other tenants`); `authn` and `admin` mean a caller is sent to the wrong cell: check the edge that routes by host name.

### `ledger flushed`

Level: info
Fields: `unwritten`

At shutdown the usage ledger wrote what it could; `unwritten` is the number of records that could not be written in time.

### `limit events not recorded`

Level: warn
Fields: `unwritten`

At shutdown some limit events had not been written to the database and are lost; the count is in `unwritten`.

### `limits ready`

Level: info
Fields: `time_zone`, `on_unknown_price`, `on_store_failure`, `store`

The limits subsystem started with the time zone shown, the settings of its failure policies and where its counters live (`memory`, or `valkey` for the counter store the instances share).

### `counter store ready`

Level: info
Fields: `topology`, `tls`, `members`

The first contact with the counter store: how it is reached, whether the connection uses TLS, and how many live instances share it.

### `counter store unreachable`

Level: error
Fields: `error_class`, `on_store_failure`

The breaker towards the counter store opened: no request waits for it any more. With `on_store_failure: refuse` a request that has limits is refused with 503 and this instance is not ready; with `allow` it counts on its own counters and its admissions are `unverified`. Check the counter store and the network to it.

### `counter store reachable`

Level: info
Fields: `outage_ms`, `deferred`

The breaker closed: the counter store answers again. `outage_ms` is how long it was open; `deferred` the settles and releases that waited for it and are being sent.

### `counter store restarted`

Level: warn

The counter store lost its data (it restarted empty, or its generation was deleted). The counters of the period limits are loaded again from the ledger; the windows and the slots of concurrency start empty and are right again after the longest window and one reservation lifetime.

### `counter store may evict keys`

Level: warn
Fields: `policy`

At the first contact (or at the next heartbeat, when the store did not answer the read within `connect_timeout`) the eviction policy of the counter store is not `noeviction`: under memory pressure it may delete counters, which are then lost. Set `maxmemory-policy noeviction` and size the memory.

### `counter store heartbeat failed`

Level: warn
Fields: `error_class`

The heartbeat to the counter store failed (once for each run of failures). The breaker opens at once; see `counter store unreachable`.

### `counter store heartbeat succeeded again`

Level: info

The heartbeat to the counter store succeeded after one that failed.

### `clock differs from the counter store`

Level: warn
Fields: `skew_ms`

`skew_ms` is the last heartbeat's estimate of this instance's clock minus the counter store's; its error is within half the heartbeat's round trip. The warning turns on when the estimate's whole interval is beyond 2 seconds and off when it is within 2 seconds; a heartbeat whose interval straddles 2 seconds keeps the previous state, and the line (at most one a minute) is written while the warning is on, so `skew_ms` can be below 2000. With a store whose heartbeats persistently take more than 4 seconds the warning cannot clear: it logs once a minute with a small `skew_ms` until a quick heartbeat clears it. An estimate above 2 seconds that straddles on first contact does not log. See [replicas.md](../operations/replicas.md) section 7. At 60 seconds or more the instance is not ready, because it would put requests in the wrong minute. Set the clock (NTP).

### `limit reservations expired`

Level: warn
Fields: `count`

A sweep released reservations that nobody settled: the instance that took them crashed, or lost its connection to the counter store. They are given back; `count` is how many.

### `limit reservations could not be swept`

Level: warn
Fields: `error_class`

The sweep of expired reservations in the counter store failed; it runs again at the next heartbeat.

### `limit settles dropped`

Level: warn
Fields: `count`

Settles or releases that waited for the counter store during an outage were dropped (the queue was full, or their reservation had expired); the reservations expire by themselves. At most one line for each recovery.

### `limit settle could not be sent`

Level: warn
Fields: `error_class`

A settle or release that waited for the counter store was refused when it was sent; it is dropped and the reservation expires by itself.

### `limit reconciliation could not refresh the members`

Level: warn
Fields: `error_class`

The reconciliation pass could not read the safe points of the other instances from the counter store; it used the ones of the last heartbeat, which are older, so the cut does not pass them.

### `installation settings differ`

Level: warn
Fields: `keys`, `members`

Another live instance of the same counter store has other values for installation settings, which are the same for every instance. `keys` names the settings (never their values) and `members` is how many instances differ. During a rolling change of a setting this is expected for a few minutes; otherwise make the settings equal. The instance does not refuse to serve.

Only the keys both members publish are compared: an instance of another minor version publishes a different set, and a rolling upgrade does not raise this line for a setting one side does not know.

### `counter load request dropped`

Level: warn
Fields: `reason`

A worker took a request to load period counters from the queue of the counter store and did not serve it: `expired` (its deadline, on the store's clock, had passed: the gateway gave up and answered the request already) or `malformed` (it is not a request this version writes). At most one line a minute for each reason. A few of the first are normal after a restart; a steady stream of `malformed` means something other than a gateway writes to the queue.

### `no worker is running`

Level: warn
Fields: `workers`

On a gateway: the last heartbeat found no live worker (a member with the worker role that beat within 15 seconds). Requests whose counters are in the store are served as before; a request that needs its period counters loaded is refused with 503 (`refuse`) or admitted `unverified` (`allow`) until a worker returns. Written once; `worker seen` follows the return. Start a worker.

### `waiting for a worker`

Level: warn
Fields: `waited_seconds`

A gateway with `limits.on_store_failure: refuse` and without the worker role is not ready until it has seen a worker: this is the wait, written every 30 seconds. Once a worker was seen the gate does not close again if the worker stops.

### `worker seen`

Level: info
Fields: `workers`

On a gateway: a live worker is there again after `no worker is running`; `workers` is how many.

### `schema ahead of this binary`

Level: info
Fields: `role`, `schema_version`, `binary_schema_version`

A process found the database schema newer than the binary's, at start or while it runs (it looks at the ledger every few seconds and at each readiness probe), and accepted it, because every migration beyond the binary's declares (`compatible-from`) that a binary of this schema version may run on it. This is what a rolling upgrade looks like from an old pod: the new version's migration ran while this one still serves. `/readyz` stays 200, and the gauge `pandokos.database.schema.versions_ahead` shows how many versions the schema is ahead. A schema whose migration does not allow this binary is refused instead (`the database schema is newer than this binary`). Needs no action; replace the instance with the new version.

### `migration refused`

Level: error
Fields: `migration`, `compatible_from`, `schema_version`, `error`

`pandokos migrate --rolling-only` applied nothing and exited with status 3: the first pending migration, `migration`, declares that it needs a binary built for `compatible_from` or a later schema, and the database is at `schema_version`. Binaries of the current schema cannot run beside it, so the upgrade cannot roll: stop the instances, run `pandokos migrate` without the flag, start the new version.

### `no user with a platform role exists`

Level: warn
Fields: `hint`

No user can administer the platform; the hint says how to create the first administrator.

### `purge failed`

Level: warn
Fields: `target`, `sqlstate`

A purge round of expired data (`target`) failed; it runs again at the next round. The SQLSTATE is shown when the database gave one.

### `session count failed`

Level: warn
Fields: `sqlstate`

The count of open sessions, read for the metric `pandokos.sessions.open`, failed; the metric keeps its last value.

### `starting`

Level: info
Fields: `version`, `commit`, `go_version`, `roles`

The server began to start, with its version, commit and Go version, and the roles of this process: `gateway,admin,worker` or a subset, in that order (`serve --role`).

### `startup failed`

Level: error
Fields: `error`

The server could not start; the text of the error holds nothing of a secret. The process exits with a failure.

### `vault ready`

Level: info
Fields: `kek_provider`, `kek_version`, `kek_activation`, `kek_unwrap_versions`, `kek_unwrap_provider`

The vault is ready with the key provider and the active version of the key-encryption key shown; `kek_activation` says whether the start activated that version or found it already active (`activated`, `unchanged`), or, in a process without the admin role, that activation is not its own (`not-attempted`) or has not happened yet (`pending`), `kek_unwrap_versions` how many replaced versions this process can still unwrap and `kek_unwrap_provider` the provider that only unwraps, empty when there is none.

## Key provider

### `key provider ready`

Level: info
Fields: `kek_provider`, `kek_version`, `auth_method`, `oldest_version`, `newest_version`

The transit key provider authenticated, described its key and identified the latest version, which is the one that wraps.

### `key provider configuration weak`

Level: warn
Fields: `kek_provider`, `setting`

A setting of the transit key weakens what the key protects, once per setting at start. Change it in the key service; the setting is named and nothing else.

### `key provider unavailable`

Level: warn
Fields: `kek_provider`, `phase`, `operation`, `error_class`, `failures`

The key service does not answer. At start the process waits and listens on no port, and the line is written at most every 30 s; running, it is written when requests begin to be refused and every 30 s while that lasts. `error_class` is `timeout`, `connection`, `tls`, `status` or `response`.

### `key provider recovered`

Level: info
Fields: `kek_provider`, `phase`, `outage_seconds`

The key service answered again after the line `key provider unavailable`.

### `key provider token expiring`

Level: warn
Fields: `kek_provider`, `auth_method`, `expires_in_seconds`

The token of the key service is near the end of its lifetime and could not be renewed or obtained again, or the renewal granted no more than the token had left (a token at its
maximum lifetime).

### `key provider authentication failing`

Level: error
Fields: `kek_provider`, `auth_method`, `error_class`, `failures`

A login, a renewal or the token in use was refused by the key service; written every 30 s at most. Check the token or the AppRole files and the policy.

### `key provider no longer needed`

Level: info
Fields: `kek_provider`

A provider configured for unwrapping only owns no active or retiring key version, so its settings may be removed.

## Store

### `cache invalidation unavailable`

Level: warn
Fields: `role`, `detail`

The database cannot deliver change notifications (a pooler in transaction mode without a direct connection, for example), so caches rely on their expiry; written once. See the database guide.

### `cache listener connected`

Level: info
Fields: `role`, `direct`

The connection that receives change notifications from the database is up; `direct` says whether it goes around the pooler.

### `cache listener disconnected`

Level: warn
Fields: `role`, `error`

The connection that receives change notifications was lost or could not be made; it is retried, and caches expire by time meanwhile.

## Catalog

### `catalog cache flushed`

Level: debug
Fields: `reason`

The catalogue cache was emptied, because of a change notification or because it was full; at debug.

### `price import skipped`

Level: info
Fields: `source`, `reason`

A price import did not run because the data was recent or unchanged; `reason` says which.

## Vault

### `credential cannot be opened`

Level: error
Fields: `request_id`, `data_key_version`, `kek_version`, `cause`

A stored provider credential could not be decrypted for a request, so the request failed; `cause` and the versions say whether the key provider or the key is at fault. With `cause` `kek_provider_unavailable` the key service did not answer in time or is being refused for a few seconds: the caller got `503` with `Retry-After: 5` and nothing was forwarded; see [the key service](failure-behaviour.md#2a-the-key-service). Check the vault.

### `organization job failing`

Level: warn
Fields: `error_class`, `steps`, `failures`

A step of the worker's job for organizations failed: the adoption of tenants that have no organization and of platform keys that have no account, the conversion of identity, the count of what stays legacy, the retention of the audit log of an organization, or the completion of the deletion of an organization. Written at most once a minute with the number of steps that failed since the last line; the next pass tries again. Check the database and the logs of the worker.

### `tenant adoption failed`

Level: warn
Fields: `error_class`

The administration process could not link the tenants that have no organization to one when it started. The worker's job for organizations does the same on its next pass; the line only says that the start did not.

### `platform key adoption failed`

Level: warn
Fields: `error_class`

The administration process could not give an account of the platform to each platform key that has none when it started. The worker's job for organizations does the same on its next pass, within a minute; until then such a key authenticates with its role, as in v0.4.

### `identity conversion failed`

Level: warn
Fields: `error_class`

The administration process could not run the conversion of identity (the mirror of the issuers of tenants before the upgrade is complete, the conversion after) when it started. The worker's job for organizations does the same on its next pass, within a minute.

### `identity conversion skipped tenants`

Level: warn
Fields: `tenants`

The conversion of identity raised for some tenants in a pass. Each tenant is converted in its own subtransaction: the ones that raised were rolled back, the others went on. An issuer of such a tenant that is not mirrored yet is listed as `mirror_conflict` (`pandokos upgrade status`, `GET /v1/identity/legacy`); the cause is in the database log. Written at most once a minute.

### `identity converted`

Level: info
Fields: `complete`, `tenant_issuers`, `platform_issuers`, `users`

A pass of the worker's job for organizations converted something of the model of v0.4: issuers of tenants mirrored as issuers of their organization, platform issuers moved to the organization, users split by organization. Passes that find nothing to convert write nothing.

### `legacy identity remains`

Level: warn
Fields: `platform_issuers`, `tenant_issuers`, `identities`, `users`, `federated_users`

Written by the first pass of the worker's job for organizations after it starts, and by each later pass whose counts differ from the last line's, when something stays in the model of v0.4 (a pass that finds the same counts writes nothing). The fields, one per kind of the gauge: `platform_issuers` counts platform issuers that still list tenants; `tenant_issuers` counts issuers of tenants that stay (the tenant is being deleted, a mirror conflict, or, once the upgrade is complete, not yet converted); `identities` counts all entries of kind `identity`, whatever the reason (mapped in several tenants, or a mapping that could not be mirrored); `users` counts users that the split did not take (their username is taken); `federated_users` counts federated users that are members of tenants (a number of users, not of entries). `pandokos upgrade status` and the administration API (`GET /v1/identity/legacy`) list them with the reason; the gauge `pandokos_identity_legacy` counts them by kind.

### `key rewrap failing`

Level: warn
Fields: `cause`, `error_class`, `failures`

A tenant's data key was not re-wrapped under the active key version; written at most once a minute with the number of failures since the last line. The replaced version stays `retiring` and the next pass tries again; check the key provider and the database, then `kek-version list`.

### `key rotation complete`

Level: info
Fields: `kek_version`, `rewrapped`

A replaced key-encryption key version wraps no data key any more and was retired; `rewrapped` counts the keys this process re-wrapped for it. Its key file may now be removed from `vault.kek.local.unwrap_key_files` once no backup that holds credentials sealed under it is to be restored.

### `organization transit key not destroyed`

Level: warn
Fields: `error_class`

The worker could not destroy the transit key of an organization that was erased (the key service is away, or the token lacks the right); the key and its record stay, and the next pass of the job for organizations tries again ([key service guide](../operations/external-key.md#13-a-transit-key-for-each-organization)). The line names neither the organization nor the key.

### `vault cache flushed`

Level: debug
Fields: `reason`

The cache of opened credentials was emptied, on a change or because it was full; at debug.

### `organization webhook secret resealed`

Level: info
Fields: `organization_id`, `version`

The re-wrap pass sealed the secret of an organization's webhook again under the active version of the organization's key (`version`), so that the older version can be retired ([key guide](../operations/vault.md#6b-organization-keys)).

### `organization signin secret resealed`

Level: info
Fields: `organization_id`, `version`

The re-wrap pass sealed the client secret of an organization's sign-in provider again under the active version of the organization's key (`version`), so that the older version can be retired; both logs record it as `organization_signin_provider.reseal`.

### `organization secrets resealed`

Level: info
Fields: `organization_id`, `count`

The re-wrap pass sealed the secrets that modules keep for an organization again under the active version of the organization's key (`count` of them), so that the older version can be retired; the organization's log records each as `organization_secret.reseal`.

## Credential broker

### `brokered call`

Level: info
Fields: `request_id`, `trace_id`, `method`, `status`, `outcome`, `error_code`, `refusal`, `duration_ms`, `upstream_status`, `ttfb_ms`, `upstream_error`, `egress_reason`, `echo_removed`

One line for each call of the credential broker (`/-/connections/<name>/...` on the inference listener), after it ended. It names no tenant, caller, connection, host, path or query: the record of the call, in the tenant's own data, does. `method` is `_OTHER` for a method that is not forwarded. The fields about the external API are present only when it answered or the call to it failed.

### `token request`

Level: info, warn
Fields: `request_id`, `trace_id`, `grant`, `outcome`, `status`, `duration_ms`, `settled`, `rotated`

One line for each token request of a connection whose credential is renewed, written once its result was stored or recorded, at `warn` when `outcome` is not `ok`. `request_id` and `trace_id` are those of the call that asked for the token, or of the return of the consent; a `revocation` request has an ID of its own and no trace; `grant` is `client_credentials`, `authorization_code`, `refresh_token` or `revocation`; `outcome` is `ok` or the class of the failure (`invalid_client`, `refused`, `status`, `unreachable`, `answer`, `egress`, `invalid_grant`); `status` is the token endpoint's, 0 without an answer; `settled` says whether the database took the result: false when the connection or its client secret changed or another instance had taken over meanwhile, or when the database did not answer. A `refresh_token` line also has `rotated`. It names no tenant, connection, host or client. A renewal that fails: read the class of the connection's `grant.failure` ([connections guide](../operations/connections.md#2a-client-credentials-a-token-that-expires)).

### `a refused access token cannot be marked`

Level: warn
Fields: `request_id`, `error`

The external API answered a brokered call `401` and the access token could not be marked for renewal, because the database did not take the statement. The answer was passed to the caller as it is; the next `401` tries again.

### `a return of a consent cannot be read`

Level: warn
Fields: `request_id`, `error`

The database did not answer the statement that finds the started consent of a return. The browser got 503; the started consent was not spent, and the person can open the return again within its ten minutes.

### `a consent cannot be stored`

Level: warn
Fields: `request_id`

The tokens of a consent were obtained and could not be sealed or written. The line gives no cause, because the text of a key's failure can name an organization. They are lost, as the code is spent: start the consent again.

### `a consent cannot be recorded`

Level: warn
Fields: `request_id`, `error`

The audit row of a consent that stored nothing could not be written. The answer to the browser is not changed.

### `a refused client cannot be marked`

Level: warn
Fields: `request_id`, `error`

The provider refused the client of an application during a consent and the mark could not be written on the application. The next token request that is refused writes it.

### `an expired access token cannot be recorded`

Level: warn
Fields: `request_id`, `error`

An access token without a refresh token ended and it could not be recorded. The call got `consent_required`; the next call records it.

### `the queued revocations cannot be read`

Level: warn
Fields: `error`

A pass of the sender of revocations could not take a row. The next pass, fifteen seconds later, tries again.

### `a queued revocation cannot be read`

Level: warn
Fields: `request_id`, `error`

A revocation that was taken could not be read. It is taken again when its lease ends.

### `a queued revocation cannot be recorded`

Level: warn
Fields: `request_id`, `error`

What became of a revocation could not be written. It is taken again when its lease ends, so the service may be told twice.

### `connection hygiene`

Level: info
Fields: `revocations`, `voided_grants`

Written by the worker when a pass of its hygiene deleted something: queued revocations that no sender took within fifteen minutes (the service was not told), and grants whose application had changed.

### `connection hygiene failed`

Level: warn
Fields: `error`

A pass of the hygiene of consents failed. The next pass, five minutes later, tries again.

### `connection call retention applied`

Level: info
Fields: `records`

Connection call retention, written by the worker when a pass removed records of brokered calls older than `credential-broker.call.record_retention`; `records` is how many.

### `connection call retention failing`

Level: warn
Fields: `error_class`, `sqlstate`, `failures`

A pass of the retention failed; it is tried again. Written at most once in a while, with the number of passes that failed in a row.

### `pseudonymization retention applied`

Level: info
Fields: `entries`, `scopes`, `tenants`

Written by the worker when a pass removed entries of the vault of pseudonymization that no call used for longer than their tenant keeps them: how many entries, of how many scopes, of how many tenants.

### `pseudonymization retention failing`

Level: warn
Fields: `error_class`, `sqlstate`, `failures`

A pass of that removal failed for a tenant or a scope; it is tried again an hour later. `failures` counts the passes that failed in a row.

### `brokered calls enabled`

Level: info
Fields: `max_concurrent`, `max_concurrent_per_tenant`, `private_networks`

Written once by a process with the gateway role that serves brokered calls (`credential-broker.call.enabled`); `max_concurrent_per_tenant` is the share in force, never above `max_concurrent`; `private_networks` is the number of networks of `credential-broker.private_networks`, never the networks.

## Gateway

### `egress blocked`

Level: warn
Fields: `request_id`, `provider`, `endpoint`, `reason`, `address`, `kek_provider`

The egress guard refused a connection to the address of an endpoint, for the reason shown; the request was answered with an error. Check the endpoint of the provider. For a brokered call the line has `request_id`, `reason` and `address` only: check the base URL of the connection, and `credential-broker.private_networks` for a private one.

### `limit settle failed`

Level: error
Fields: `request_id`, `panic_type`, `error`

The limits could not settle the reservation of a finished request; the reservation expires by itself. Report it if it repeats.

### `metrics observation failed`

Level: error
Fields: `request_id`, `panic_type`

Recording the metrics of a request failed or panicked; the request was not affected. This is a bug: report it.

### `request`

Level: info, debug
Fields: `request_id`, `method`, `route`, `status`, `outcome`, `error_code`, `invalid_reason`, `duration_ms`, `provider`, `endpoint`, `stream`, `usage_injected`, `upstream_status`, `ttfb_ms`, `upstream_error`, `egress_reason`, `ledger`, `trace_id`, `usage_reader`, `limit_state`, `limits_unverified`, `protection`, `protection_reason`, `values_protected`, `tokens_restored`, `tokens_not_restored`

One line for each request of the inference listener, after it ended, with its outcome, status, route, durations and the provider and model when they were resolved; the identifiers are the request's own and never the tenant's. At debug on the health paths of the administration listener.

### `export of the text of calls failed`

Level: warn
Fields: `reason`, `status`

The text of protected calls of one tenant could not be exported and is lost (M110): `setting` (it could not be read), `address`, `encoding`, `blocked_<reason>` (the egress guard refused the address), `unreachable`, or `status` with the HTTP status of the destination. Nothing of the tenant, of the address or of the answer is written. After a failure, the 10 seconds of one try passed included, nothing is tried for that tenant for 30 seconds, so that it does not hold the others back.

### `export of the text of calls panicked`

Level: error
Fields: none

Exporting the text of protected calls panicked; the text is lost. This is a bug: report it.

### `export of a call failed`

Level: error
Fields: `request_id`

Copying the text of a protected call for the export panicked; the call was not affected and its text is not exported. This is a bug: report it.

### `restoration failed`

Level: error
Fields: `request_id`, `panic_type`

Putting the values back into the answer of a protected call panicked; the answer was not delivered, or its stream ended with an error event. This is a bug: report it.

### `restoration not audited`

Level: error
Fields: `request_id`

The record of the values restored by a protected call could not be written. A whole answer was not delivered; a stream had already been. If it repeats, check the database.

### `usage reader failed`

Level: error
Fields: `request_id`, `panic_type`

Reading the usage of a stream failed or panicked; the request was served and its usage is estimated or missing.

### `usage record failed`

Level: error
Fields: `request_id`, `panic_type`

Building the usage record of a request failed or panicked; the line has the request ID only. The record is lost: report it.

## Resolver

### `endpoint unusable`

Level: error
Fields: `provider`, `endpoint`

The URL of a provider endpoint in the catalogue cannot be used; correct it with `pandokos endpoint update`.

### `limit counters unavailable`

Level: warn
Fields: `error_class`

The limits could not read the counters of a tenant, so the policy of `limits.on_store_failure` applies; at most once a minute for each tenant, and the tenant is not named.

### `unlimited traffic not recorded`

Level: debug
Fields: `request_id`, `error_class`

A row of the audit of traffic without limits could not be written; at debug, and counted by the metric `pandokos.limits.unlimited_traffic`.

## Reports

### `usage rollup failing`

Level: warn
Fields: `error_class`, `sqlstate`, `failures`

The usage rollup of a tenant failed; reports and limits are still exact because they read the newest records from the ledger, but the rollup lags. At most once a minute, and the tenant is not named; `failures` counts the failed tenant passes since the last clean pass.

### `usage rollup recovered`

Level: info
Fields: `failures`

The first pass that succeeded after failures; `failures` is how many tenant passes failed before it.

### `retention ready`

Level: info
Fields: `usage_months`, `audit_months`

Written at start with the worker role: the configured retention. With both values 0 nothing is removed and the job ends.

### `retention applied`

Level: info
Fields: `partitions`, `usage_records`, `audit_events`, `platform_audit_events`

A retention run removed something; the numbers are totals over the installation, never of one tenant.

### `retention failing`

Level: warn
Fields: `error_class`, `sqlstate`, `failures`

A retention run failed in the whole or in part; the next run tries again. At most once an hour.

## Lifecycle

### `tenant deletion ready`

Level: info
Fields: `grace_period`, `interval`

Written at start with the worker role: the grace period read when a deletion is requested and the interval of the deletion job.

### `tenant deletion started`

Level: info
Fields: `request_id`

The first step of a tenant deletion ran; `request_id` is the request that asked for it, never the tenant.

### `tenant deletion completed`

Level: info
Fields: `request_id`, `duration_ms`

The last step of a tenant deletion answered done; `duration_ms` is the time since its start.

### `tenant deletion failing`

Level: warn
Fields: `step`, `error_class`, `sqlstate`, `failures`

A step of a tenant deletion failed; the next tick runs it again, from where the database left it. At most once a minute. `step` is the step the call ran: `begin`, `access`, `secrets`, `configuration`, `usage`, `audit` or `complete`, or `unknown` when the worker restarted after the deletion started and has had no answer of the step function since (the API reads the step from the database and never shows `unknown`). Check the database, then `tenant deletion list`.

### `tenant deletion recovered`

Level: info
Fields: `failures`

The first step that succeeded after failures; `failures` is how many steps failed before it.

## Events

### `event relay ready`

Level: info
Fields: `interval`, `workers`, `batch_size`, `max_attempts`, `retention`

Written at start with the worker role: the settings of the event relay and the time events are kept.

### `event relay failing`

Level: warn
Fields: `error_class`, `sqlstate`, `cause`, `failures`

A claim, a read or a settle of the relay failed, the secret of a destination could not be opened, or the refresh of the gauges failed (`cause` `claim`, `read`, `secret`, `settle` or `state`; `state` does not count as a failed pass, so it has no line `event relay recovered`). At most once a minute; no tenant, destination or URL is named.

### `event relay recovered`

Level: info
Fields: `failures`

The first pass of the relay that succeeded after failures; `failures` is how many passes failed before it.

### `event deliveries failing`

Level: warn
Fields: `outcome`, `count`

Delivery requests failed since the last line; `outcome` is the most frequent one and `count` the number of failures. At most once a minute; no destination, URL or tenant is named.

### `event retention applied`

Level: info
Fields: `events`, `expired`, `limit_events`

A pass of the janitor removed something; the numbers are totals over the installation, `expired` being the events removed before an enabled destination passed them.

### `event retention failing`

Level: warn
Fields: `error_class`, `sqlstate`, `failures`

A pass of the janitor failed in the whole or in part; the next pass tries again. At most once an hour.

### `organization event retention applied`

Level: info
Fields: `events`

A pass of the janitor removed events from the logs of organizations (`events.retention`); `events` is the total over the installation.

### `organization event relay failing`

Level: warn
Fields: `error_class`, `sqlstate`

A pass of the delivery of organizations' events failed in the database (the list of organizations that are due, a lease, a read or a settle). At most once a minute; no organization, address or event is named. The next pass tries again.

### `organization webhook delivery failed`

Level: warn
Fields: `organization_id`, `status`, `error`, `attempt`

A request to the webhook of an organization did not succeed; `status` is the HTTP status (0 when there was none), `error` the outcome (a fixed word such as `status`, `redirect`, `timeout`, `connection`, `tls` or `blocked`) and `attempt` the consecutive failures of the event at the head. The retries follow the back-off of the destinations of tenants. The address, the body and the secret are never written. See the [events guide](../operations/events.md#the-webhook-of-an-organization).

### `organization event skipped`

Level: warn
Fields: `organization_id`, `seq`, `type`, `outcome`

The event at the head of an organization's queue failed its last attempt (`events.delivery.max_attempts`) and was skipped: the cursor moved on, the webhook's `skipped_events` grew and M82 counted it as `skipped`. The organization recovers the event from the export (`exportOrganizationEvents`, `after=<seq - 1>`); nothing is replayed.

### `organization webhook secret cannot be opened`

Level: warn
Fields: `organization_id`

The worker could not open the sealed secret of an organization's webhook (the organization's key version is not available to this process, or the key service did not answer). The webhook backs off for a minute and the failure does not count towards a skip; nothing is sent unsigned. Check the key provider and the configured key versions ([keys guide](../operations/keys.md)).

## Governance

### `governance job failing`

Level: warn
Fields: `error_class`

A pass of the worker's job for governance failed (the conversion of grants and ceilings while the upgrade is pending, then the purge of the rows of deleted organizations). `error_class` is `timeout`, `unavailable`, `database` or `other`. The next pass tries again.

### `governance converted`

Level: info
Fields: `complete`, `grants`, `limits`, `time_zones`

A pass of the conversion of governance changed something, or completed it: `grants`, `limits` and `time_zones` are what the pass converted from the tables of v0.4; `complete` says that the upgrade is complete and the conversion final. Passes that find nothing to convert write nothing ([upgrade guide](../operations/upgrade.md#governance-in-the-upgrade-to-v05)).

## Oidc

### `groups claim has an unexpected shape: no group is read`

Level: warn
Fields: `shape`

The groups claim of an identity token is not a list of strings, so no role is given through it; `shape` names its JSON type.

### `token endpoint failed`

Level: warn
Fields: `status`

The token endpoint of the identity provider answered an error status; the user may try again.

### `token endpoint not reached`

Level: warn
Fields: none

The token endpoint of the identity provider could not be reached; check the network and the endpoint.

## Server

### `http: *`

Level: warn
Fields: none

A message of the Go HTTP server (a bad handshake or a malformed request, for example), written with the prefix `http:`; it holds nothing of a request.

### `listening`

Level: info
Fields: `listener`, `address`, `tls`

A listener is bound to its address, with or without TLS. A process logs one line for each listener its roles have: `inference`, `admin`, and `health` when `listeners.health.address` is set.

### `shutdown complete`

Level: info, warn
Fields: `forced`, `duration_ms`

The server stopped; `forced` is true, and the level warn, when open requests had to be cut after the drain time.

### `shutdown started`

Level: info
Fields: `drain_timeout_ms`

The server began its shutdown and drains open requests for the time shown.

## Jwks

### `issuer keys fetched`

Level: info
Fields: `issuer`, `keys`, `duration`

The signing keys of a token issuer were fetched, with their number and the time taken.

### `issuer keys not fetched`

Level: warn
Fields: `issuer`, `class`, `reason`

The signing keys of a token issuer could not be fetched; `class` and `reason` say why. Tokens of that issuer are verified with the keys already held while they are fresh.

### `issuer metadata not fetched`

Level: warn
Fields: `issuer`, `class`, `reason`

The discovery document of a token issuer could not be fetched; `class` and `reason` say why.

## Ledger

### `ledger closed`

Level: info
Fields: `unwritten`, `missing`

The usage ledger closed at shutdown with nothing lost.

### `ledger closed with records lost`

Level: error
Fields: `unwritten`, `missing`

The usage ledger closed with records that were not written (`unwritten`, `missing`); they are lost. Look at the lines before it for the cause.

### `ledger write failing`

Level: warn
Fields: `error`, `queued`, `in_use`, `failures`

The ledger cannot write to the database; the buffer fills meanwhile. Written at most once a minute. When the buffer is full, requests are refused (`ledger: full`).

### `ledger write recovered`

Level: info
Fields: `failures`

The ledger writes again after a failure; `failures` counts the attempts that failed.

### `usage partitions created`

Level: info
Fields: `count`

Partitions of the usage table were created ahead of time.

### `usage partitions not ensured`

Level: warn
Fields: `error_class`, `sqlstate`

The creation of the next partitions of the usage table failed; it is tried again. If it keeps failing, records go to the default partition.

### `usage record not written`

Level: error
Fields: none

A usage record reached the ledger after it had closed and is lost; the line holds nothing of the record.

### `usage record rejected`

Level: error
Fields: `request_id`, `error`, `sqlstate`, `constraint`

The database refused a usage record; the line has the request ID, the SQLSTATE and the constraint. The record is lost: report it.

### `usage record without admission`

Level: error
Fields: none

A usage record arrived that the ledger had not admitted. This is a bug: report it.

### `usage records in the default partition`

Level: warn
Fields: none

Usage records are in the default partition of the table, which means a partition was missing at the time; written once. Ensure the partitions and see the usage guide.

## Limits

### `limit event not recorded`

Level: error
Fields: `kind`, `sqlstate`, `error_class`

A limit event could not be written to the database; the line has its kind, the SQLSTATE and a class, nothing of the tenant.

### `limit reconciliation failed`

Level: warn
Fields: `error_class`

A round of reconciliation of the limit counters failed; it is tried again. A cut lag that grows (`pandokos.limits.cut_lag`) says it keeps failing.

### `limit reservation expired`

Level: error
Fields: `request_id`

A reservation of the limits expired without being settled; this should never happen and is a bug: report it with the request ID.

### `limit rule cache flushed`

Level: debug
Fields: `reason`

The cache of limit rules was emptied, on a change or because it was full; at debug.

### `limit rules of an unknown metric or subject skipped`

Level: debug
Fields: `skipped`

Rules that name a metric or a subject Pandokos does not know were left out of the evaluation; at debug.

### `limit rules unavailable`

Level: warn
Fields: none

The limit rules could not be loaded; the policy of `limits.on_store_failure` applies until they can.

## Authn

### `lookup cache flushed`

Level: debug
Fields: `cache`, `reason`

A cache of key or token lookups was emptied because it was full; at debug.

### `principal cache flushed`

Level: debug
Fields: `reason`

The cache of authenticated principals was emptied, on a change or because it was full; at debug.

## Health

### `readiness check failed`

Level: warn
Fields: `check`, `error`

A readiness check failed, so `/readyz` answers 503; `check` names it. Look at the cause in `error`.

## Recognizer

The lines of the client of the recognizer, written by a process with the role `gateway` or `admin` and `pseudonymization.recognizer.address`. None holds a text, a part of a request or of an answer, or the address.

### `recognizer available`

Level: info
Fields: `model`, `model_digest`, `contract`
Platform identities: `model`

A probe of the recognizer passed: the first one, or the first after a failure. `model` and `model_digest` name the model it answers with, `contract` the version of its interface. Needs no action.

### `recognizer unavailable`

Level: warn
Fields: `outcome`

A probe failed; written once for each change of `outcome`. The process keeps serving and stays ready. `unavailable` or `timeout`: the recognizer is not running or not reachable; `blocked`: the address is outside what `pseudonymization.recognizer.local_networks` or the rules of outbound connections allow; `contract_mismatch`: run the recognizer of this release; `model_mismatch`: the model is not the one of `pseudonymization.recognizer.model_digest`.

### `recognizer model changed`

Level: warn
Fields: `model`, `model_digest`
Platform identities: `model`

The recognizer answers with another model than before, and no digest is pinned. Check that the change is wanted.

### `recognizer request failed`

Level: warn
Fields: `request_id`, `outcome`, `status`

A request to analyze texts failed with `outcome`; `status` is the HTTP status of the answer, 0 without one.

## Pseudonymization

The lines of the token vault. None holds a scope, a token, an identifier or a value.

### `pseudonymization refused`

Level: warn
Fields: `request_id`, `operation`, `code`, `recognizer_outcome`

An operation of the token vault was refused: `code` is the problem code of the answer and `recognizer_outcome` how the call to the recognizer ended, empty when none was made. `operation` is `protect`, `restore`, `check`, `register`, `remove`, `erase`, `retire`, `configure`, `describe`, `list`, `get_settings`, `update_settings`, `export`, or one of the operations on the policies (`list_policies`, `get_policy`, `get_policy_content`, `put_policy`, `delete_policy`, `list_policy_bindings`, `get_account_policy`, `set_account_policy`, `clear_account_policy`). No field holds a text of the request.

### `pseudonymization export stopped`

Level: warn
Fields: `request_id`

The stream of the values of the vault to a tenant's export ended before its end: the reader went away, a piece could not be read or recorded, or the tenant stopped being active. No field holds a scope, a token or a value.

### `pseudonymization write repeated`

Level: warn
Fields: `request_id`, `constraint`

A unique constraint refused a write of the vault although the scope was locked, and the write was run once more; a second refusal answers `503` `scope_busy`. The writes of a scope are serialised, so report the line with the name of the constraint.

### `pseudonymization entry unreadable`

Level: error
Fields: `request_id`, `cause`

A stored value of the vault was not restored and the request failed. `authentication`: the sealed value does not open with the tenant's data key; `binding`: it opens, and is not the value of the row that holds it. Check the vault and the database for a partial restore of rows.

### `pseudonymization policy weakened`

Level: info
Fields: `request_id`, `operation`, `weakened`

A change of a policy or of a binding protects less than what it replaced, made by a caller that holds `pseudonymization_policy:weaken`. `weakened` says in what, as the audit row does.

### `pseudonymization policy unusable`

Level: error
Fields: `request_id`, `cause`

The policy that applies to a caller, or that was asked for, has a content that cannot be read, and the request was refused: nothing was protected. `authentication`: the sealed content does not open with the tenant's data key; `format`: it opens and is not the content of a policy; `lost`: its key is lost; `expression`: an expression of it does not compile. Write the policy again.
