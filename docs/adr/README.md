# Architecture decision records

Each record states one decision, its context, its consequences and the alternatives that were
rejected. A decision is changed by a new record that supersedes the old one.

A record is *proposed* until the maintainer accepts it, by merging its pull request or after a review recorded in its History section; it is then *accepted*.

| No. | Decision | Status |
|---|---|---|
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions | accepted |
| [0002](0002-implementation-language-go.md) | Implementation language: Go | accepted |
| [0003](0003-single-binary-with-roles.md) | One binary with three roles; separate planes | accepted |
| [0004](0004-postgresql-and-rls.md) | PostgreSQL as system of record, with forced row-level security | accepted |
| [0005](0005-data-plane-authentication.md) | Data-plane authentication: virtual keys and trusted token issuers | accepted |
| [0006](0006-human-authentication-external-oidc.md) | People sign in to the administration API only, through an external OIDC provider or a local account | accepted |
| [0007](0007-authorization-rbac.md) | Authorization: role-based, with a permission catalogue defined in code | accepted |
| [0008](0008-vault-envelope-encryption.md) | Vault: built-in envelope encryption with a pluggable key-encryption key | accepted |
| [0009](0009-native-passthrough-by-api-family.md) | Native passthrough organized by API family; no translation | accepted |
| [0010](0010-usage-extraction.md) | Usage extraction from responses and streams | accepted |
| [0011](0011-pricing-source.md) | Prices: versioned in the database, seeded from an open dataset | accepted |
| [0012](0012-limits-and-budget-reservation.md) | Limits: reserve and settle, with in-process or Valkey counters | accepted |
| [0013](0013-ledger-and-audit.md) | Usage ledger and audit log: append-only tables in PostgreSQL | accepted |
| [0014](0014-events-outbox.md) | Events for external systems: transactional outbox and CloudEvents webhooks | accepted |
| [0015](0015-observability.md) | Observability: OpenTelemetry, pinned GenAI conventions, no content | accepted |
| [0016](0016-cells-pool-silo-bridge.md) | Pool, silo and bridge as deployments of cells | accepted |
| [0017](0017-admin-api-spec-first.md) | Administration API: specification first, with a CLI | accepted |
| [0018](0018-supply-chain.md) | Supply chain: few dependencies, minimal image, signed releases | accepted |
| [0019](0019-configuration.md) | Configuration: static settings in a file, dynamic state in the database | accepted |
| [0020](0020-error-contract.md) | Error contract: the shape of the API being called | accepted |
| [0022](0022-local-accounts-and-sessions.md) | Local accounts and sessions | accepted |
| [0023](0023-test-dependencies-in-nested-modules.md) | Test-only dependencies live in nested modules | accepted |
| [0024](0024-openai-stream-usage-option.md) | OpenAI chat streams: how usage is requested and what is removed | accepted |
| [0025](0025-go-toolchain.md) | Go toolchain: language floor and release toolchain | accepted |
| [0026](0026-schema-migrations.md) | Schema migrations: in-house, forward-only, exact match at start | accepted |
| [0027](0027-database-roles-and-session-context.md) | Database roles, session context and pooler safety | accepted |
| [0028](0028-admin-api-generator.md) | Administration API: in-repository generator and conventions | accepted |
| [0029](0029-static-sql-sqlc.md) | Static SQL: `sqlc`, text-mode rules, and a test against built SQL | accepted |
| [0030](0030-keys-format-storage-lookup.md) | Keys: format, storage, lookup, platform keys, revocation bound | accepted |
| [0031](0031-authorization-core-and-provisioning.md) | Authorization core and tenant provisioning | accepted |
| [0032](0032-audit-log-first-version.md) | Audit log, first version | accepted |
| [0033](0033-vault-formats-and-key-identifiers.md) | Vault: formats, derived keys, key identifiers, caches | accepted |
| [0034](0034-credential-model-and-platform-oversight.md) | Credential model and platform oversight | accepted |
| [0035](0035-catalogue-and-model-access.md) | Catalogue and model access | accepted |
| [0036](0036-prices-costs-and-importer.md) | Prices, costs and the price importer | accepted |
| [0037](0037-request-pipeline-and-resolution.md) | Request pipeline and resolution | accepted |
| [0038](0038-egress-guard-upstream-tls-and-proxy.md) | Egress guard, upstream TLS and proxy | accepted |
| [0039](0039-usage-record-admission-and-ledger-writer.md) | Usage record, admission and the ledger writer | accepted |
| [0040](0040-traces.md) | Traces: SDK, span model, sampling and propagation | accepted |
| [0041](0041-anthropic-api-family.md) | The anthropic API family | accepted |
| [0042](0042-openai-compatible-providers-and-stream-usage-option.md) | OpenAI-compatible providers and the per-provider stream usage option | accepted |
| [0043](0043-tenant-capability-check-and-usage-list.md) | The tenant capability check and the minimal usage list | accepted |
| [0044](0044-sdk-compatibility-suite-python-typescript.md) | The SDK compatibility suite in Python and TypeScript | accepted |
| [0045](0045-trusted-token-issuers.md) | Trusted token issuers: registration, selection and validation | accepted |
| [0046](0046-issuer-key-retrieval-and-caching.md) | Retrieval and caching of issuer keys | accepted |
| [0047](0047-identity-providers-in-the-test-suite.md) | Identity providers in the test suite | accepted |
| [0048](0048-reserve-and-settle.md) | Reserve and settle in the pipeline: estimate, counters, guarantees and the 429 contract | accepted |
| [0049](0049-limit-rules.md) | Limit rules: levels, subjects and resolution | accepted |
| [0050](0050-quotas-and-budgets-periods-attribution-currencies.md) | Quotas and budgets: periods, attribution, currencies and unknown prices | accepted |
| [0051](0051-period-counters-and-the-ledger.md) | Period counters and the ledger: load, cut, reconciliation, the failing store | accepted |
| [0052](0052-administration-of-limits.md) | Administration of limits: scopes, thresholds, events, API and permissions | accepted |
| [0053](0053-tenant-price-lists-and-active-currency.md) | Tenant price lists and the active currency | accepted |
| [0054](0054-usage-data-is-the-tenants.md) | Usage data is the tenant's: what the platform does not see | accepted |
| [0055](0055-operational-telemetry-holds-no-tenant-data.md) | Operational telemetry holds no tenant data | accepted |
| [0056](0056-users-memberships-and-sessions-as-principals.md) | Users, memberships, and how a session becomes a principal | accepted |
| [0057](0057-local-accounts-and-sessions-formats-and-numbers.md) | Local accounts and sessions: formats and numbers | accepted |
| [0058](0058-openid-connect-relying-party.md) | The OpenID Connect relying party | accepted |
| [0059](0059-idempotency-keys.md) | Idempotency keys | accepted |
| [0060](0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md) | Built-in roles, custom roles and the rule against escalation | accepted |
| [0061](0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md) | Support actions and reasons: how the platform acts inside a tenant | accepted |
| [0062](0062-metrics-instruments-attributes-cardinality-and-scrape.md) | Metrics: instruments, attributes, cardinality and the scrape endpoint | accepted |
| [0063](0063-the-log-redaction-and-the-log-reference.md) | The log: redaction by key and by shape, and the log reference | accepted |
| [0064](0064-usage-rollup-reports-and-exports.md) | Usage rollup, reports and exports | accepted |
| [0065](0065-the-audit-hash-chain-reading-and-retention.md) | The audit hash chain, reading and retention | accepted |
| [0066](0066-declarative-export-and-apply.md) | Declarative export and apply | accepted |
| [0067](0067-tenant-deletion-stages-closed-tenants-and-kept-records.md) | Tenant deletion: stages, closed tenants and the records that are kept | accepted |
| [0068](0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md) | Key-encryption key versions: activation, re-wrap, retirement, and erasure in backups | accepted |
| [0069](0069-tenant-data-export.md) | The tenant data export and its schema | accepted |
| [0070](0070-the-outbox-as-a-log-relay-by-destination-and-retention.md) | The outbox as a log: relay by destination, and retention | accepted |
| [0071](0071-webhook-destinations-signature-secrets-and-egress.md) | Webhook destinations: the signature, the signing secrets and egress | accepted |
| [0072](0072-event-types-the-envelope-the-external-reference-and-platform-events.md) | Event types, the envelope, the external reference and the platform's events | accepted |
| [0073](0073-the-transit-key-provider.md) | The transit key provider: associated data, version identifiers, authentication, several providers and behaviour on failure | accepted |
| [0074](0074-threat-model-review-and-continuous-fuzzing.md) | Threat model review and continuous fuzzing | accepted |
| [0075](0075-upgrade-policy-and-the-tested-upgrade.md) | Upgrade policy and the tested upgrade | accepted |
| [0076](0076-the-restore-drill-its-record-and-recovery-after-a-lost-key.md) | The restore drill, its record, and recovery after a lost key | accepted |
| [0077](0077-an-instance-defined-by-configuration-alone.md) | An instance defined by configuration alone | accepted |
| [0078](0078-the-shared-counter-store.md) | The shared counter store | accepted |
| [0079](0079-replicas-behind-a-load-balancer.md) | Replicas behind a load balancer | accepted |
| [0080](0080-supported-majors-of-postgresql-and-valkey.md) | Supported majors of PostgreSQL and Valkey | accepted |
| [0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md) | Separate roles: what each process opens, the role of every job, the worker loads the counters | accepted |
| [0082](0082-rolling-minor-upgrades-the-mechanism.md) | Rolling minor upgrades: the mechanism | accepted |
| [0083](0083-the-helm-chart-and-the-supported-kubernetes-versions.md) | The Helm chart and the supported Kubernetes versions | accepted |
| [0084](0084-the-pin-of-a-silo-cell-and-the-bridge.md) | The pin of a silo cell, and the bridge | accepted |
| [0085](0085-moving-a-tenant-between-cells.md) | Moving a tenant between cells | accepted |
| [0086](0086-mutual-tls-authorities-and-identity-mapping.md) | Mutual TLS: authorities, certificate scopes and mappings | superseded by 0087 |
| [0087](0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md) | Certificate-bound tokens and certificate authorities per issuer | accepted |
| [0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md) | Kernel, modules and runtime shell; the import rule and the ownership map | accepted |
| [0089](0089-organizations-the-third-scope-of-isolation-and-authorization.md) | Organizations: the third scope of isolation and authorization | accepted |
| [0090](0090-a-key-encryption-key-per-organization.md) | A key-encryption key per organization | accepted |
| [0091](0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md) | Identity by level: service accounts, organization issuers and one identity, one account | accepted |
| [0092](0092-ceilings-by-level-and-the-counters-of-an-organization.md) | Ceilings by level and the counters of an organization | accepted |
| [0093](0093-usage-totals-by-level.md) | Usage totals by level | accepted |
| [0094](0094-the-event-log-and-the-webhook-of-an-organization.md) | The event log and the webhook of an organization | accepted |
| [0095](0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md) | Cells belong to organizations: the pin and the move of an organization | accepted |
| [0096](0096-the-sign-in-provider-of-an-organization.md) | The sign-in provider of an organization | accepted |
| [0097](0097-a-transit-key-per-organization.md) | A transit key per organization | accepted |
| [0098](0098-connections-of-the-credential-broker.md) | Connections of the credential broker: schemes, a credential bound to its destination, access and the private mark | accepted |
| [0099](0099-the-brokered-call.md) | The brokered call: the entry, what is removed and what is returned, the error contract and the record of a call | accepted |
| [0100](0100-credentials-that-renew-themselves.md) | Credentials that renew themselves: the two OAuth 2.0 grants, renewal on demand and what a tenant sees | accepted |
| [0101](0101-records-export-and-oversight-of-connections.md) | Records, export and oversight of connections | accepted |
| [0102](0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md) | The recognizer: a second container, its contract, the model and how it was chosen | accepted |
| [0103](0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md) | The token vault: scopes, tokens per word, the register and erasure | accepted |
| [0104](0104-detection-policies-and-refusal.md) | Detection policies, the checked patterns and refusal | accepted |
| [0105](0105-protection-inside-the-gateway-and-the-restoring-of-answers.md) | Protection inside the gateway and the restoring of answers | accepted |
| [0106](0106-the-text-of-protected-calls-over-otlp.md) | The text of protected calls over OTLP | accepted |
| [0107](0107-the-canary-of-personal-values-and-the-vault-in-the-export.md) | The canary of personal values, and the vault in the export | accepted |
| [0108](0108-the-removal-of-what-v0-5-deprecated.md) | The removal of what v0.5 deprecated: the first migration that does not roll and its check | accepted |
| [0109](0109-load-targets-and-what-was-changed-for-them.md) | Load targets, how they are judged, and what was changed for them | accepted |
| [0110](0110-a-turn-for-the-calls-that-read-what-is-not-cached.md) | A turn for the calls that read what is not cached: places, the bounded wait and the refusal at once | accepted |
| [0111](0111-a-provider-credential-belongs-to-an-address.md) | A provider credential belongs to the address it was entered for: the comparison before sending, and the address written by the database | accepted |
| [0112](0112-what-1-0-keeps-stable.md) | What 1.0 keeps stable, how something is removed, and how long a version is supported | accepted |
| [0113](0113-the-recognizer-finds-and-pandokos-replaces.md) | The recognizer finds and Pandokos replaces: contract version 2, an engine without Presidio, modules as data | proposed |
| [0114](0114-kinds-their-levels-language-and-country.md) | Kinds and their levels; what language and country choose | proposed |
| [0115](0115-what-the-module-does-alone-and-who-decides-on-a-known-word.md) | What the module does alone, and who decides on a known word | accepted |

## Questions from SOW 0.1 and where they were decided

| Open question in SOW 0.1 (§23) | Decided in |
|---|---|
| 1. Language and framework | 0002 |
| 2. Database and row-level security strategy | 0004 |
| 3. Redis or another system for counters | 0012 |
| 4. Vault architecture and key management | 0008, 0073, 0090 |
| 5. Separation of control and data plane | 0003 |
| 6, 7. Service-account authentication, mTLS, JWT, SPIFFE, DPoP | 0005, 0087 (0086 superseded), 0091 |
| 8. Federated identity, tenants and roles | 0006, 0022, 0056, 0057, 0058, 0089, 0091, 0096 |
| 9. RBAC model and granularity | 0007, 0060, 0061 |
| 10. What the platform admin can do with credentials | 0007, 0008 |
| 11, 12. Provider APIs and degree of transparency | 0009 |
| 13. Token extraction, streaming | 0010 |
| 14. Price list source and versioning | 0011 |
| 15. Budget reservation under concurrency | 0012, 0078, 0092 |
| 16. Audit retention and immutability | 0013 |
| 17, 18. Events for external systems | 0014, 0070, 0071, 0072, 0094 |
| 19. Kubernetes topologies and silos | 0016, 0084, 0085, 0095, 0079 (replicas behind a load balancer), 0081, 0082, 0083 (separate roles, the rolling upgrade, the Helm chart) |
| 20. Service-level objectives | Targets in requirement GW-17; 0109, 0110 and the [performance guide](../operations/performance.md) |
| 21. Backup, recovery, cryptographic erasure | 0008, 0073, 0075, 0076, 0097, data model; the restore is drilled ([record](../operations/restore-drill-2026-12d.md)) |
| 22. Trust boundaries and threats | [Security model](../architecture/security-model.md), [review record](../architecture/threat-model-review-2026-11.md), 0074 |
