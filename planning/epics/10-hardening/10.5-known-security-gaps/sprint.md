---
id: SPRINT-10.5
title: Known security gaps
epic: EPIC-10
release: v1.0
status: in-progress
design: proposed 2026-12-25, frozen 2026-12-26
---

# Sprint 10.5 — Known security gaps

- Epic: [10 — Hardening](../epic.md), sprint 10.5 (the third of the five, after 10.4 and 10.1). Decisions of the epic:
  [decisions.md](../decisions.md).
- Implementation plan: [plan.md](plan.md). "§n" refers to this document.
- Base: `main` after sprint 10.1; the facts are in §16. The `file:line` of §6 were read on 2026-12-25 before 10.4 and 10.1
  were merged, so a line can have moved: the names of files and functions are what counts.
- Risk class: **high** for four parts (a rule in the grant path, §6.1; the address table of the egress guard, §6.4; the
  members that name another model, §6.12; the default that removes old rows, §6.14), **low** for the rest.
- Records: no new ADR. History lines in ADR 0020 and 0035 (the model of a call), 0022 (pending passwords, common
  passwords, HSTS), 0030 (the caches of the token path), 0038 and 0074 (link-local), 0060 (the role
  `platform-metrics`), 0062 (three instruments), 0065 (the default retention), 0085 (the receipt names the
  destination's key).
- **One pull request into `main`.** One additive migration, `0048` (§6.10).

Each item is marked **must**, **should** or **could**: what 1.0 cannot ship without, what it should have, what is
worth having only if it stays small. The parts of §6.1, §6.3, §6.4, §6.12 and §6.13 were built before this text was
frozen: for them it says what is built.

## 1. Outcome

After this sprint the assessor of 10.2 reads a tree in which every gap that an earlier review named is either
closed with a test, or stated as a limit with its reason. The one requirement that moves, IAM-17, moves after 1.0.

| # | Item | Class | Result |
|---|---|---|---|
| 1 | Pending password | must | a tenant's own account that gains a role or a permission loses its pending password; a test keeps the other two scopes honest |
| 2 | F-20, a role for metrics only | should | built-in role `platform-metrics`; no migration |
| 3 | F-33, destroying a shared transit key | must | `release` refuses when the receipt names the same key; adoption of an existing key is audited; the clone is a stated limit |
| 4 | Link-local addresses | must | forbidden for every class, no opt-out, with the platform address of Microsoft Azure |
| 5 | Secret files readable by others | should | `security.strict_secret_files`, off by default, on in the chart |
| 6 | HSTS | should | sent by the administration listener when it serves TLS itself |
| 7 | Fuzzing of the header filter | must | one target, three invariants; one more target for the OAuth state |
| 8 | IAM-17, freshness and strength | — | **not built**: after 1.0 (O-1) |
| 9 | Reload of listener certificates | should | the two listeners re-read their pair; authority files still need a restart |
| 10 | Expiry of an issuer's authority | could | one gauge, one log line |
| 11 | Common passwords | could | an embedded list of digests, if the source's licence is confirmed; else accepted |
| 12 | Privacy decisions of epic 6 | — | three documented limits, no code (O-6) |
| 13 | A request names another model than `model` | must | refused before the model check, by a closed list of members for each family; what a provider does besides is a stated limit |
| 14 | How long the CLI waits for an export | should | a streamed answer is bounded by its silence, not by its length; a cut export says that it is incomplete |
| 15 | Default retention ([#196](https://github.com/pandokos/pandokos/issues/196)) | must | 24 months for the audit logs and for usage; `0` keeps everything |
| 16 | The caches of the token path | must | no result of a read that an invalidation overtook is kept, as for keys |
| 17 | The test that reads the SQL functions | should | each function is read with its own body |
| 18 | The username of an organization's user in a member list | should | shown, and found by the filter |

## 2. Scope

### In scope

Sections 6.1 to 6.17 but 6.8, their tests, and the documents each section names. One additive kernel migration
(§6.10).

### Not in scope, and said so that nobody looks for it

- **Authentication freshness and strength** (IAM-17): after 1.0 (§6.8, O-1).
- **Authority files without a restart** (`upstream.tls.ca_file`, `database.tls.ca_file`, the key service's and
  Valkey's): D-12. **Client authority bundles on a listener: there are none**; the authorities of a
  certificate-bound token are rows of the issuer, read at each request (`internal/server/server.go`).
- A scope on platform keys. The role closes F-20.
- An API field that tells the caller a pending password was invalidated (O-4).
- A cell in the name of a transit key, and a refusal to adopt a key (O-2).
- Deleting or anonymising a user, rewriting a chain (O-6).
- A retention of its own for each tenant, and any change of `credential-broker.call.record_retention` (§6.14).
- A switch for the tools a provider runs, and the accounting of a call that several models serve (O-10, O-11).

### Dismissed residuals of the review records

| Residual | Where | Why it is not here |
|---|---|---|
| F-30, F-39: the manifest of a move bundle is not authenticated | 2026-12 and 2026-12b | closed in v0.6.0 (`rewrap` and `import` require the printed digest, ADR 0085 last amendment); the epic says so |
| TM-30, "the residual path of a platform administrator" | all four | not a gap: it is how a support action works (ADR 0061), each step is in the tenant's log, `support.enabled: false` removes it. The security model keeps it as an accepted exposure with no target date. Its second half, the pending password, is §6.1 |
| O-4 of 12.2, a fuzzing service that reports privately | 2026-11 | a service outside the repository; 10.2 restates it |
| F-42 to F-44 | 2026-12c | closed in v0.6.0 by the maintainer's decision of 2026-12-23 |
| "Deferred until 10.2" in 2026-12d | — | none: read, the record defers nothing |

The records themselves are not edited: they are dated. The security model and the guides are.

## 3. Requirements claimed

| ID | Meaning (quoted from `docs/requirements/README.md`) | Here |
|---|---|---|
| SEC-05 | the threat model reviewed against the code | every row the sprint changes: TB-2, TM-30, TM-39, TM-41, TM-50, TM-77, TM-89, TM-138, the residuals of people |
| GW-06 | "Outbound connections to private, loopback and link-local addresses are refused unless the endpoint is explicitly marked private, and the check is made on the address actually dialled" | **reworded** by §6.4: "Outbound connections to private and loopback addresses are refused unless the endpoint is explicitly marked private; link-local and the other forbidden addresses are refused for every endpoint. The check is made on the address actually dialled". BRK-05 the same |

IAM-17 was claimed by the first draft of this design and is not any more (O-1).

## 4. What 10.4 already closes

- **The pending password of a platform user in a tenant.** After 10.4 no platform user is a member of a tenant.
  What is left is §6.1.
- **`platform-key create --role platform-auditor`** in the scrape guide: the flag went with 10.4. §6.2 writes the
  paragraph again for a service account.
- Nothing else. The other items do not touch what 10.4 removed.

## 5. Repository layout

```
internal/kernel/account/pending.go                             InvalidatePending (§6.1)
internal/modules/credentialbroker/call/fuzz_headers_test.go    new (§6.7)
internal/modules/credentialbroker/oauth/fuzz_state_test.go     new (§6.7)
internal/config/secretfiles.go                                 new: the list and the strict check (§6.5)
internal/config/reports.go, load.go                            the defaults of retention, and what is not set (§6.14)
internal/server/certreload.go                                  new (§6.9)
internal/kernel/password/common.go, common.bin, common.source  new (§6.11)
internal/kernel/store/migrations/sql/0048_issuer_authority_bundles.sql   new (§6.10); the probe moves up
internal/kernel/authn/cache.go, tokens.go                      the epoch of the token path (§6.15)
test/repo/sql_functions_test.go                                new: the reader of SQL functions (§6.16)
```

## 6. The items

### 6.1 Pending passwords — must (built)

A generated password is *pending* while `local_account.must_change` is true and `password_expires_at` is in the future
(72 hours by default). Who issues one is checked, at that moment, against what the account holds.

**The rule: whoever issued a password that still works holds everything the account holds.** When an account that a
tenant manages gains a role, or a custom role it holds gains a permission or is activated, its pending password stops
working and its sessions end, in the transaction of the gain. The next reset is checked against the account as it is
then.

**The three scopes.**

| Scope | Who can issue a password | The rule |
|---|---|---|
| Tenant's own accounts (`app_user.tenant_id` set) | any holder of `member:write` | applies |
| Platform users | holders of `user:write`: `platform-admin` only, which holds every platform permission | not needed: one role alone issues, and holds every permission of the scope |
| Organization users | holders of `organization_user:write`: `organization-admin` only | not needed, for the same reason |

T-R240 fails the day the last two stop being true.

**Decision (D-1): invalidate, do not refuse.** A refusal ("the user must change its password first") blocks the
grantor until another person acts. Invalidation keeps the rule and uses the guard that exists.

**Contract.** Two queries, `LockTenantRoleHolders` (`roles.sql`) and `ExpirePendingPasswords` (`users.sql`), and
`account.Service.InvalidatePending(ctx, tx, userIDs...) ([]string, error)`: it expires the pending passwords, and deletes
the sessions of each user it changed. No grant, table or migration.

*Note of 2026-12-26.* `ExpirePendingPasswords` writes the time of the database, so the sign-in asks the database too, once
it holds the lock of the account (`LockLocalAccount` answers `password_expired`): a password has expired when the
clock of the database or the clock of the process says so. A process whose clock is behind refuses it as well.

| Path | When | Lock |
|---|---|---|
| `UpdateMember` | a role is added and the member is the tenant's own | the rows of the roles, then the user; the member is read again and the guard runs on that reading |
| `UpdateRole` | a permission is added and the role is active | the role, then its holders in the order of their identifiers |
| `ActivateRole` | the state changes | the same |

`CreateMember` adds no existing account since 10.4, so it has no such path. Each user changed gets one row
`user.password_invalidated` in the tenant's log, in the same transaction, with `detail.cause` (`member.update`,
`role.update`, `role.activate`). The answers of the operations do not change (O-4). A later sign-in answers as with any
expired password (`password_expired` in the log, the generic `401` outside). Removing a role, and a change that adds
nothing, invalidate nothing.

**At the same time.** Issuing a password and a gain lock the same user row, so one waits for the other and reads what it
committed. A sign-in reads the expiry again under that lock, and a change of password checks that its session still
exists. Role rows are locked before users everywhere, so there is no cycle.

**Limit.** The holders of one role are locked for one statement, and each invalidated password costs one deletion and one
audit row: 1,000 pending holders took 6.2 s in a test under the race detector.

**Tests.** T-2400 to T-2407, T-R240. **Documents.** `roles.md` ("A password is a grant"), `security-model.md` (the residuals
of people, TM-30), `sign-in.md` (a first password that stopped working: reset it).

### 6.2 A role that reads metrics only (F-20) — should

**Evidence.** `metrics:read` is held by `platform-auditor` and `platform-admin`
(`internal/kernel/authz/authz.go:158`), so a scraper on the administration listener holds more than it needs
(`docs/operations/telemetry.md`, TB-2). The health listener has had a token
for `/metrics` alone since 8.2 (`listeners.health.metrics_token_file`).

**Decision (D-2).** One built-in role of the kernel:

```go
RolePlatformMetrics = "platform-metrics"
RoleDecl{Name: RolePlatformMetrics, Scope: ScopePlatform, Members: false, Order: 105,
         Description: "Reads the installation's metrics on the scrape endpoint, and nothing else"}
Permission{Name: MetricsRead, …, Roles: []string{RolePlatformAuditor, RolePlatformMetrics}}
```

`Members: false`: a service account holds it, a person cannot (`checkPlatformRoles`, `users.go:85`, and the group
rules of the configuration accept only roles people can hold). It does not hold `identity:read`, as `inference`
does not.

**What the checklist of built-in roles asks, and why two of its steps are empty here.**
CONTRIBUTING, "Adding a module", step 8, asks for a migration that reserves the name and for a gate on
`pandokos upgrade complete`. Both exist because a *tenant's custom role* could already have the name.
`tenant_role_name_not_builtin` has refused every name that starts with `platform-` since migration 0014
(`0014_roles_support.sql:27`), so no custom role can be called `platform-metrics`, and no row of
`platform_service_account` holds a name the binary did not know. **No migration, no gate.** The golden file
`internal/kernel/authz/testdata/roles.golden` gains one line, and the upgrade from v0.7 does not roll (10.4), so no
older binary meets the role.

**Use.** `pandokos platform-service-account create --role platform-metrics`, then a key for it. The scrape guide,
the chart's `ServiceMonitor` notes and `permissions.md` (generated) say so.

**Tests.** T-2410, T-2411, T-R241.

### 6.3 The transit key that the destination of a move uses (F-33) — must (built)

**Decision (D-3): the receipt names the destination's key, and `release` refuses on a match.** The moment when both names
are in one place is the release.

`receipt.json`, member `destination`:

```json
"transit_key": {"organization_keys": true, "name": "org-01a2…"}
```

- `import` writes it from the destination's configuration, and `verify` writes it the same way when it writes a lost receipt
  again. `organization_keys` is the setting `vault.kek.transit.organization_keys`; `name` is what the destination
  calls the key, computed and not asked of the service, whether or not the key exists. A prefix that gives no name a
  key can have (possible only while the setting is off) leaves the member out.
- `release --destroy-transit-key` refuses, before anything changes, when
  - the receipt has no `transit_key`: `the receipt does not say which key the destination uses: release without
    --destroy-transit-key`;
  - `name` equals the name the source recorded, **whatever `organization_keys` says**: `the destination names the
    organization's key the same, so it may be using it; nothing was changed. Release without --destroy-transit-key, and
    delete the key in the source's key service by hand only after checking that the destination does not use it`.
- Only the names are compared. Two cells with the same prefix are refused also when their key services differ, or when the
  destination has `organization_keys` off. That is the safe side; there is no flag to override.
- A release without the flag is as before.

**Decision (D-4): an adopted key is said.** When the first key of an organization is wrapped and the service already has
its transit key, the audit row is `organization_kek.transit_adopt` in place of `…transit_create`, and one warning is
logged (`organization transit key adopted`, no name, no organization). A first wrap that made the key and then failed
leaves the same trace.

**The clone (D-5): a stated limit.** A restored copy or a staging clone holds the same records as its source, and nothing
in the database tells one from the other. The guide says to give a clone a prefix of its own, and a token with no
`delete` and no `config` on the production path.

**Residual, stated.** The receipt holds what was configured at `import`. The guide forbids a change of `organization_keys`
or of the prefix at the destination between `import` and `release`.

**Both cells on the same version.** A receipt of an earlier version does not name the key, and an earlier version does not
read a receipt that does. In the notes of 1.0.

**Tests.** T-2420 to T-2425. **Documents.** `organization-move.md` §4, `external-key.md` §13, ADR 0085, TM-77, TM-89.
Not run against a real key service, only against the double of the tests.

### 6.4 Link-local addresses — must (built)

Everything that the server dials for a provider, an issuer, a webhook, an export, a collector, the price catalogue, a
brokered call, the key service or the recognizer passes through one address table (`internal/kernel/egress/classify.go`),
and the check is made in the dialer on the **address that is dialled**. PostgreSQL and Valkey are not in it (addresses of
the operator's own configuration), nor is the name of a public target behind `upstream.proxy.url`, which the proxy
resolves (ADR 0038 point 6).

**Decision (D-6): forbidden for every class, with no opt-out.** Clouds serve credentials and platform services on these
addresses, new ones appear without notice, and nothing that Pandokos calls lives there: a model server, an identity
provider, a collector, a webhook and a key service are reached at a routable address or at loopback. An opt-out would be
one setting that turns the protection off for the whole installation.

**Contract.**

- `169.254.0.0/16` and `fe80::/10` are forbidden. So is `168.63.129.16`, the platform address of Microsoft Azure,
  confirmed on [the vendor's page](https://learn.microsoft.com/en-us/azure/virtual-network/what-is-ip-address-168-63-129-16)
  (O-3).
- IPv4-mapped, NAT64 (`64:ff9b::/96`) and 6to4 forms take the class of the address they hold, as before. An address of
  the NAT64 prefix for local use, `64:ff9b:1::/48`, is forbidden when the IPv4 address in its last 32 bits, or at the
  `/48` position of RFC 6052, is forbidden; else it is private. These two layouts are read, no other.
- Reason, metric and log do not change: `forbidden_address` in `pandokos.egress.blocked`.
- **What is refused when it is saved.** Four places check a literal address: a webhook, a connection, the destination of
  the text export, and the issuer of an organization's sign-in provider, where a host listed in `private_hosts` does not
  open a forbidden address. **A provider's endpoint is not checked when it is saved, only when it is dialled.**
- `upstream.proxy.url` with a forbidden literal is a problem at load: `the address is one the egress guard never dials`. An
  entry of `credential-broker.private_networks` or of `pseudonymization.recognizer.local_networks` inside a forbidden range
  is a warning: it reaches nothing.

**Breaking change, and what the operator sees.** An endpoint, connection, token address, webhook, export destination,
collector, key service or recognizer at such an address fails at its first call after the upgrade, as any blocked address
does. Nothing refuses to start, except the proxy literal. The notes of 1.0 give the addresses, the commands that list
what to look at before the upgrade, and the one remedy: a routable or loopback address. There is no way back in the
product (D-6).

**Tests.** T-2430 to T-2435, and an invariant of `FuzzClassify`. **Documents.** The address table of `gateway.md`, GW-06,
BRK-05, TM-39, ADR 0038 and 0074.

### 6.5 Secret files that others can read — should

**Evidence.** Two warnings and no refusal: `keyFileWarning` (`internal/config/validate.go:734-756`, the local key
file and the unwrap keys) and the three files of the key service's login (`internal/config/transit.go:199-210`).
The other secret files are not looked at: four database passwords, two Valkey passwords, two listener keys, the
metrics token, the OTLP headers.

**Decision (D-7).** One key, `security.strict_secret_files` (boolean, **default `false`**). When true, each file of
the list below that others can access (`mode & 0o007 != 0`, on the open file, links followed) is a **problem**:
the command does not start. Group access is allowed.

`vault.kek.local.key_file`, `vault.kek.local.unwrap_key_files`, `vault.kek.transit.auth.token_file`,
`…approle.role_id_file`, `…approle.secret_id_file`, `database.{gateway,admin,worker,owner}.password_file`,
`limits.store.valkey.password_file`, `limits.store.valkey.sentinel.password_file`,
`listeners.{inference,admin}.tls.key_file`, `listeners.health.metrics_token_file`,
`telemetry.otlp.headers_file`, `auth.oidc.client_secret_file`, the recognizer's client key. Certificates and
authority files are not secrets. The files that a command of the CLI is given (`--key-file`, `--secret-file`,
`--client-secret-file`, `--password-file`) are not settings of the server and are not checked.

- The mode is read with `Stat` **of the descriptor the content is read from**, not of the path, so the file that
  was checked is the file that was read.
- Message, per file: `<key>: the file can be accessed by other users and security.strict_secret_files is on
  (chmod 0640 or stricter; for a Kubernetes Secret, defaultMode 0440)`. Never the path's content.
- Off: the two warnings stay exactly as they are.
- *Note of 2026-12-26.* Two kinds of files are read again after the start, and each reading makes the same check on its own
  descriptor: the three files of the key service's login (the provider reads them, not the configuration) and the
  listener keys (§6.7). A file that others can access is not taken: what is in use stays while it is valid, and the log line
  has the class `open_to_others`. No other secret file is read again.

**Why off by default.** The project's own Compose installation writes its secrets `0444` in a directory `0700`,
because the containers run as other users (`deploy/compose/setup.sh:27-28`, `docs/operations/compose.md:176`),
and Docker Swarm mounts secrets `0444` unless told otherwise. A default of `true` stops both at the upgrade. The
chart mounts every Secret `0440` with `fsGroup` (`deploy/helm/pandokos/templates/_secrets.tpl:106,116`,
`_helpers.tpl:122`), which passes: **the chart sets the key to `true`**. Way back: the key, in a file the operator
owns. Not on Windows, as today.

**Tests.** T-2440 to T-2443.

### 6.6 HSTS — should

**Evidence.** `docs/operations/sign-in.md:262`: "HSTS is the proxy's duty… Pandokos does not send it". No code sends
the header (grep: none). The administration listener can serve TLS itself (`server.go:155-170`) and carries the
session cookie.

**Decision (D-8).** The administration listener, when it has a certificate of its own, adds
`Strict-Transport-Security: max-age=<seconds>` to every answer. No `includeSubDomains`, no `preload`: the listener
speaks for its own host. Key `listeners.admin.tls.hsts_max_age` (duration, default `8760h`, `0` to `17520h`).

- `0` sends `max-age=0`, which makes a browser forget the host: **the way back**.
- Not sent on a listener in clear text (RFC 6797 §7.2), nor when the request's `Host` is an address literal,
  `localhost` or a name under `.localhost`: a developer's browser would otherwise refuse every other plain HTTP
  service on that name for a year.
- Not on the inference listener: no browser calls it.
- The notes say what the header binds: every port of the host name, for the browsers that visited it.

**Tests.** T-2450, T-2451.

### 6.7 Fuzz targets — must

**Evidence.** `internal/modules/credentialbroker/call/headers.go` (201 lines) decides which headers of a caller
reach an external API and which headers of the answer reach the caller, reads `Connection` to find the names of
one hop (`:48-63`), and removes every header of the answer that echoes the credential in one of its encodings
(`:139-200`). It has tables of cases and no target (review 2026-12c, "Fuzzing"). `make fuzz` runs 53 targets.

**Contract.** `FuzzHeaderFilter(f)` over (header block as text, `Connection` value, scheme kind, secret):

1. after `outgoing`: no header of the fixed list, none named by any `Connection` header in any letter case or with
   `_` for `-`, no `Connection`; the credential appears exactly once, where the scheme puts it;
2. after `filterResponse`: no header value contains the secret or the injected value, in any of
   `encodedForms`; the function returns the number it removed;
3. neither panics, and neither grows the header count.

Seeds from the existing tables. Added to `make fuzz` and to the nightly list.

**Other parsers of untrusted input without a target.** One found: `oauth.ParseState`
(`credentialbroker/oauth/authorize.go`), which reads the `state` a browser brings back. `FuzzParseState`: never
panics; a state it accepts encodes again to the same bytes. The rest of the list of `Parse*`/`parse*` functions
was read against the 53 targets: the administration API's query and body, cursors, origins, tokens, keys, key
sets, discovery, ID tokens, provider answers, streams, manifests, PHC strings and the egress table have theirs;
what is left parses the operator's own configuration or the CLI's own flags. Part A records the command that
made the list, for 10.2.

**Tests.** T-2460, T-2461.

### 6.8 Authentication freshness and strength (IAM-17) — not built

**It moves after 1.0** (O-1, confirmed by the maintainer on 2026-12-26). It is a "could", it would be the largest change
of the authentication path just before the assessment, and nothing that 1.0 promises makes it harder later: it is
additive, off by default, and concerns sessions only.

What was thought through, for the sprint that takes it: the session records when and at what level (`acr`) the provider
says the person signed in; the freshness is the installation's setting and the accepted levels are the provider's; keys
and tokens are not concerned; the operations concerned are marked in the API document by a rule (they hand out a credential
or authority, or cannot be undone), and containment is never among them; and a list of levels cannot be set by a session
that does not meet it. D-13 to D-18 are withdrawn with it.

### 6.9 Reload of the listener certificates — should

**Evidence.** The pair is read once by `config.Load` and put in `TLSConfig.Certificates`
(`internal/server/server.go:155-162`). A renewed certificate needs a restart (8.2, D-27, O-7).

**Decision (D-11).** Each TLS listener serves through `GetCertificate`, from a holder that re-reads the two files.

- Every 60 s (not configurable) the holder stats both files, links followed. When size or modification time
  changed, it reads both, parses the pair, and replaces the certificate only when the pair matches and the leaf
  is not expired. A Kubernetes Secret is replaced by a link swap, which changes what the path resolves to: seen.
- A pair that does not parse (the two files written one after the other) keeps the old certificate and is tried
  again at the next tick; after three ticks in a row it is logged as a warning, once per change.
- With §6.5 on, the new key file passes the same check or is not loaded.
- Logs: `listener certificate reloaded` (`listener`, `not_after`), `listener certificate not reloaded`
  (`listener`, `error_class`). Metrics: gauge `pandokos.listener.certificate.expiry` (seconds until the leaf
  expires, attribute `pandokos.listener`), counter `pandokos.listener.certificate.reloads`
  (`pandokos.listener`, `result` = `ok` | `failed`).
- New connections get the new certificate; open ones keep theirs. No signal, no endpoint.

**D-12, authority files still need a restart.** `upstream.tls.ca_file` is inside the pools of five transports
(`egress/guard.go:102-117,214-236`), and the database's and Valkey's are their drivers'. An authority changes
every few years and a rolling restart drops nothing since 8.2; a leaf changes every few weeks. The guides say
which files are re-read and which are not.

**Tests.** T-2490 to T-2493.

### 6.10 Before an issuer's authority expires — could

**Evidence.** The API shows `not_after` of each authority (`admin/issuer_fields.go:183`); nothing warns (8.4, O-5).
An expired authority refuses every bound token of the issuer at once. 8.4 noted that a metric per issuer would
carry tenant data.

**Decision (D-19).** A count, not names.

- Function `pandokos.issuer_authority_bundles()` (`SECURITY DEFINER`, executable by `pandokos_worker` only):
  `(scope text, bundle text)` for each enabled issuer of the platform or of an organization with a bundle. No
  identifier leaves it. One migration of its own, `0048_issuer_authority_bundles.sql`: a function, nothing else; it rolls.
- The worker parses them once an hour (`authn.LoadAuthorities`) and keeps two numbers per scope.
- Gauge `pandokos.issuers.authorities` with `pandokos.issuer.scope` (`platform` | `organization`) and
  `pandokos.authority.state` (`expiring`: within 30 days; `expired`): the number of issuers with at least one such
  authority. One warning an hour while a number is not zero: `issuer authorities near expiry` with the four counts.
- Who it is: the platform reads its own issuers in the API; an organization reads its own. A notice inside the
  organization (an event) is not built (O-5).

**Tests.** T-2500, T-2501.

### 6.11 Common passwords — could

**Evidence.** `password.Check` tests length and the username (`internal/kernel/password/policy.go:17-29`). The
table of ASVS 4.0.3 in the design of 4.2 has one unmet row, V2.1.7 (4.2 §5.17, O-9). The minimum length is 12 by
default and can be lowered to 8 (`internal/config/auth.go:164,394`).

**Decision (D-20): build it small, on one condition.**

- **Source:** the list of the 100,000 most used passwords published by the UK NCSC, as carried by the SecLists
  repository at a pinned commit, whose licence file is MIT. Part L **reads the licence at that commit and the
  list's own notice before anything else**. If either is not what this section says, or the file cannot be
  fetched, the part stops, nothing is added, and the row stays unmet with that reason (O-7). No other list is
  substituted by the implementer.
- **What is embedded:** entries of 8 characters or more (the shortest a configuration can accept), lower-cased,
  deduplicated, each as the first 8 bytes of its SHA-256, sorted: at most 800 KB (100,000 entries of 8 bytes; fewer after the filter), no clear text in the
  repository (nothing for the secrets scan to read, nothing to grep). `common.bin` starts with a 16-byte header:
  a magic, the count, 4 bytes of a digest of the body.
- **Reproducible without a network at build:** `common.bin` is committed. `common.source` records the URL, the
  commit, the SHA-256 of the source file, the filter and the count. `make common-passwords SRC=<file>` rebuilds it
  from a local copy and fails when the source's digest differs. A test checks header against body and count
  against `common.source`. The build and the tests never fetch.
- **The check:** `password.Check` gains a last case, `must not be a commonly used password`, for a password whose
  lower-cased form is in the list. It applies where `Check` applies today: a person choosing a password. Generated
  passwords are not checked (they are random).
- A false match needs a 64-bit collision. The list is not updated by a schedule: it is a floor, and the guide says
  an identity provider is the place for a live check.

**Tests.** T-2510 to T-2512.

### 6.12 The model of a call — must (built)

**The model of `model` is the one that is checked, limited and priced, and a request that names another one is refused.**

**Decision (D-22): refuse, do not resolve.** To check, price and account several models in one call is a feature of its
own (O-11). A refusal is one rule, applied before anything is spent.

**Contract.**

1. *The lists.* One per family, beside `ReadMembers`:

   | Family | Operations | Member | Named in the refusal |
   |---|---|---|---|
   | `anthropic` | messages and token counting | top-level `fallbacks` | `fallbacks` |
   | `anthropic` | messages and token counting | a tool of `tools` with a member `model` | `tools[].model` |
   | `anthropic` | messages and token counting, when a value of `Anthropic-Beta` starts with `inline-tools-` | a tool with a `model` defined inside `messages` | `messages[].content[].tool.definition.model` |
   | `openai` | all three | top-level `models`, `fallbacks` | `models`, `fallbacks` |

   The rule for tools is by shape, not by type. A new member is one line in the list and one row in the test table.
2. *Matching.* A member matches when its value is not `null`. Every occurrence is checked, and letter case is ignored as
   for the members the gateway reads. Nothing else is looked at: a member `model` in the schema of a tool or in the input
   of a tool call is content.
3. *Where.* In `ParseOperation`: before the model check, the reservation, the credential and any call upstream. A refused
   request writes the record of an invalid request, without model or usage.
4. *The refusal.* `400 invalid_request` in the family's shape. The message names the member as the list writes it, never
   the caller's words; the message of `invalid_request` changes for every cause to end with `or let another model answer.`
   The operator's log has `invalid_reason: other_model`. A stream is refused the same way, before any byte.
5. *No configuration.* No setting turns the refusal off. To fall back, a caller sends another call that names the model.
   *Note of 2026-12-26.* Two rows of the table are wider. Inside the conversation, every block of `messages` and `system` is
   read, whatever its type and depth: a tool is what a member `tool` or `definition` holds, or an element of an array
   there. The arguments of a call, the schema and the examples of a tool and the tools that a tool server listed are
   content. The body is read once more, only with the beta. For the `openai` family the list also holds the members that the
   references of OpenRouter, LiteLLM and the Vercel AI Gateway give, read on that day; a dot goes into an object. The
   list, with the references, is in [gateway.md](../../../../docs/operations/gateway.md#3-what-pandokos-changes-in-a-request).
   *Second note of 2026-12-26.* The list of the routers and proxies holds for both families: their references give a
   Messages-compatible endpoint that reads the same members. The `anthropic` family refuses `models` by the rule of
   D-22, like the others. The list gains `plugins[].model` and `plugins[].analysis_models`. In the `openai` family a tool whose type is not
   `function` or `custom` is refused when it has a `model`, or a `model` or `analysis_models` in its `parameters`, in `tools`, in the
   `tools` of an item of the input and in the tools of such a tool. The type tells it from content in every documented form: the
   schema of a function is not looked at, and a definition without a type is content. The image tools stay forwarded with their
   model, which makes images and does not answer (D-24).
6. *Pseudonymization.* The marked rows of the text tables stay as the second line; T-R243 keeps them and the lists in step.
7. *Cost.* No measurable change for a request that does not need the messages to be read (T-2529).

**What is forwarded, said once** (D-24; section "What the provider does on the caller's word" of
[gateway.md](../../../../docs/operations/gateway.md#3b-what-the-provider-does-on-the-callers-word)): price variants of the
same model, tools that the provider runs, and state that the provider holds. The control for them is at the provider and in
who owns the credential.

**Tests.** T-2520 to T-2529, T-R243. **Documents.** `gateway.md`, `limits.md`, `usage.md`, `catalogue.md` §9,
`protected-calls.md`, `providers.md`, TM-41, TM-138, ADR 0020 and 0035, the notes of 1.0. All written.

### 6.13 How long the CLI waits for an answer — should (built)

**Decision (D-23): bound the silence of a stream, not its length; bound a plain call above the server.** The server lets a
streamed answer run for 15 minutes and gives a plain one 60 seconds.

**Contract.**

- `adminapi.Client` has two members, zero meaning no bound: `Timeout`, the whole of a call that is not streamed, and
  `StreamIdle`, the longest wait for bytes of a streamed one, the status line included. The time the caller takes to write
  what it read does not count.
- The CLI sets 70 s and 90 s, and 10 s each for the connection and the TLS handshake. No flag and no configuration key
  (O-12). The export of the values of a vault keeps its own limit of two minutes.
- A stream that breaks ends with exit code 1 and `the export is incomplete: CAUSE; …`, which says what was left behind: no
  file with `--out`, a part on standard output, `DIR.partial` without a manifest for `tenant-export`. So does an export of
  several requests when a later one fails.
- `audit verify` on a stream that breaks says that it is incomplete, exits 1 and never says "verified".

**Tests.** T-2540 to T-2547. **Documents.** `audit.md`, `usage.md`, `events.md`, `tenant-export.md`, `tenant-deletion.md`,
one sentence in the audit residuals of `security-model.md`, the notes of 1.0. All written.

### 6.14 Default retention — must

**What changes (D-25, the maintainer, 2026-12-26; issue
[#196](https://github.com/pandokos/pandokos/issues/196)).** `retention.audit_months` and `retention.usage_months` have the
default **24**, where they had `0`. `0` still keeps everything, and is now something an operator writes.

**What exists.** `internal/config/reports.go` has the two keys, their bounds (usage `0` or 2 to 120, audit `0` or 1 to
1200) and the warning below 12 months of audit: **none of them changes**. The values reach three jobs of the worker
(`cmd/pandokos/serve_worker.go`): the retention of usage and of the logs of tenants, of deleted tenants and of the
platform (`reports.Retention`), the log of an organization (`orgjob.Job`), and the limit events (`outbox.Janitor`). All
three follow the default with no change of their own. No SQL changes: the functions take the number.

**Nothing is lost at the upgrade.** The first public release is of 2026-11-17, so no installation holds a row older than 24
months before November 2028. The months kept are the current one and 24 full ones, so the first that goes is November
2026, on 1 December 2028. An upgrade to 1.0 removes nothing, and the default applies at once: no period of grace, no
switch.

**What the operator sees.** The worker writes one line at start, after `retention ready`, when at least one of the two
keys is not set:

```
level info, msg "retention default in force"
usage_months, audit_months   the values in force
hint                         "not set: retention.audit_months, retention.usage_months; older rows are removed for good; set a key to 0 to keep everything"
```

`hint` names only the keys that are not set. When both are set, to any value, there is no line. It is no `Warning` of the
configuration: `config check` and the other roles would repeat it, and a default is not a mistake.

**How a default is told from a value.** Today nothing does: `Load` starts from `Defaults()` and overwrites. A `24` that an
operator wrote must stay silent, so the value cannot tell. `Load` records presence:

- `Retention` gains `Unset []string`, with the tag `yaml:"-"`: the names of the keys that were not set, sorted. The
  tag keeps it out of the file and out of the fingerprint of the installation's settings (`flatten` skips it).
- A key is set when its variable is in the environment and not empty (an empty one counts as absent in `parseEnviron`), or when the
  file has it with a value. The file is decoded a second time into two pointers; the strict decoding of the
  whole file stays the one that reports problems. `usage_months:` with no value is not set, and keeps the default
  (checked: the decoder leaves the number as it is).
- `Defaults()`, `Keys()` and the reference say `24`.
- `reports.Retention` gains `Unset []string` and writes the line in `Run`.

A general way to know the origin of every key was weighed and dropped: one use, and a few lines do it.

**The hourly pass now runs by default.** With `0` and `0` the job ended after its first line; now it visits each tenant once an
hour, in one short transaction, in each worker. The functions remove nothing when nothing is old. Part U measures one pass
over 10,000 tenants with nothing to remove, and the figure goes in `performance.md` beside the other passes of the worker.

**Chart and Compose.** Neither sets the keys: a value written there would silence the line and take the default away from the
binary. `values.yaml` shows both under the commented `config:` example, and `compose.yaml` as commented variables, with the
default and the `0` that keeps everything, as they do for `credential-broker.call.record_retention`.

**Not changed.** `credential-broker.call.record_retention` keeps its 90 days, up to `87600h`. `events.retention` keeps its
168 hours. The tenant export reads up to 60 months of usage when no start is given; it now finds what retention left.

**The notes say it first.** The first entry of the breaking changes of 1.0, and the first point of "The upgrade to v1.0.0"
in the upgrade guide:

> Usage and audit rows older than 24 months are now removed by default. Nothing is removed at the upgrade: no installation
> has rows that old before November 2028. To keep everything, as before, set both keys before the first start of v1.0.0:
>
> ```yaml
> retention:
>   usage_months: 0
>   audit_months: 0
> ```
>
> or `PANDOKOS_RETENTION_USAGE_MONTHS=0` and `PANDOKOS_RETENTION_AUDIT_MONTHS=0`. An installation that sets them already
> changes nothing.

**The clock (note of 2026-12-26).** The functions cut by the clock of the database, and the first pass runs at the start of the
worker. Each of the three jobs now compares that clock with its own before it removes by months (`store.CheckClock`): more than a day
apart, in either direction, nothing is removed, and the retention job counts a failed run and writes `retention failing` with
`error_class` `clock`. The other work of the three jobs goes on. The other guard weighed, to keep the rows when the newest one
would go too, was dropped: it needs a query on each log, a tenant that stopped 24 months ago must lose its rows, and one row
written under the wrong clock turns it off. A wrong clock that the two share is not seen; the guides say to check it. No
migration.

**What holds it.** Tests that pin the old default change: `config.TestReportsRetentionKeys` (T-972: default `24`, both
fields), the defaults of `config_test.go` if they list the keys. The log line needs its entry in `docs/reference/logs.md`
(checked by `test/repo`); its fields exist there. The end-to-end tests check that every line of a process is in that
reference. A new guard, T-R244, holds the default in one text everywhere.

**Tests.** T-2550 to T-2555, T-R244. **Documents.** `configuration.md` (the two rows, the table of bounds), `audit.md` §6,
`usage.md`, `tenant-deletion.md`, `database.md`, `compose.md`, the chart's README, `data-model.md` ("both off by default"),
`logs.md`, TM-50, ADR 0065, the notes of 1.0, `upgrade.md`.

### 6.15 The caches of the token path — must

**The rule (D-26).** A cache of the authenticator keeps no result of a read that an invalidation overtook. The cache of the
virtual keys follows it since sprint 10.1, by an epoch; the two caches of the token path (`lookupCache` in
`internal/kernel/authn/cache.go`: the registration of an issuer, and the principal of a subject) follow it too, for what they
keep and for what they refuse.

**Contract.**

- `lookupCache` gains `epoch uint64`. `invalidate` and `flush` add one whenever they act: `issuers`, `platform`,
  `tenant:<id>`, a payload nobody knows, a reset. The payloads that the cache ignores do not.
- `selectRegistration` and `tokenPrincipal` read the epoch before their first read of the database, where they read the
  clock today, and pass it to `putAt` and `putNegativeAt`, which keep nothing when it changed. The comparison and the write
  are under one lock.
- The call that made the read is still answered with it, as on the key path: it began before the invalidation. The next
  call reads again.
- An epoch for the whole cache, not for each tenant: an invalidation costs the calls that were reading at that moment one
  read more, as for keys.
- Without a cache lifetime there is no cache and nothing changes. The bound stays `cache.principal_ttl` when no
  notification arrives.
- Calls that need the same entry at the same moment share one read, as for keys, unless an invalidation came between them.
  (Corrected on 2026-12-26: the frozen text said that these reads are not shared.)

**Tests.** T-2560 to T-2563. **Documents.** One sentence in `tokens.md` and in the table of caches of `overview.md`; a history
line in ADR 0030; the entry of the notes on the key path gains "and tokens".

### 6.16 The test that reads the SQL functions — should

**What exists.** `reFunction` in `test/repo/contract_test.go`, used there and in `governance_test.go`, finds a function by its
name and takes the text between the next two `$tag$`. A function whose body is an expression (`RETURN …;`) or
`BEGIN ATOMIC … END;` has none, so the match runs on into the next definition. Of the 294 definitions in the
47 migrations, 23 are of the first form and 2 of the second: these get the body of a neighbour, and the 24 definitions that
the match ran into are not seen.

**Decision (D-27).** One function of the test package, `sqlFunctions(sql) []sqlFunction{name, body, start, end}`, replaces the
expression wherever it is used. From the header it walks the statement, skipping comments and quoted text, and takes the
body in one of three forms: between `$tag$` and the same tag, from `RETURN` to the `;`, from `BEGIN ATOMIC` to its `END;`. A
definition that has none of the three fails the test with the file and the name, so that a new form is not passed over.
`TestMigrationsPerOwner`, which takes a function out of a file, cuts the text by `start` and `end`.

**What appears.** Measured on this tree with the same walk: **nothing**. The functions that name tables of two owners are the
same eight below 0021 and the same seven above, and no function of a module names a table of the kernel beyond the
lists that exist. If migration 0048 or another change makes one appear, it is a finding: the function is corrected or
the list gains it with its reason, never silently.

**Tests.** T-R245. No document.

### 6.17 The username of an organization's user in a member list — should

**Confirmed by reading.** `GetMember` and `ListMembers` (`queries/sql/users.sql`) take the username from `local_account`, which
holds the accounts of the platform and of tenants. The account of an organization's user is in
`organization_local_account`, which a tenant's session cannot read: no policy lets it. So the member is listed without a
username, and the filter `username` does not find it.

**Decision (D-28): read it where the mark of the organization is read.** The administration API already asks, in the platform
scope, which of the members belong to an organization (`organizationUsers`, `OrganizationUsersAmong`). The same query
returns the username too. No policy, no migration, and the tenant's session reads no more than before.

- `OrganizationUsersAmong` joins `organization_local_account` and returns `user_id` and `username` (empty for a user that
  signs in through the provider of the organization). `organizationUsers` returns them, and `memberOut` sets `username` for
  a member that the organization manages. `must_change_password` and `locked_until` stay for the members a tenant manages,
  as the API document says.
- The filter: the user of the **tenant's organization** with that username is looked up first, in the platform scope;
  `ListMembers` then takes `a.username = X OR m.user_id = <that user>`. The join on `membership` keeps the answer to members of
  the tenant: a username of the organization that is no member gives an empty list, as an unknown one.
- A username is unique among the accounts of tenants and platform, and within an organization, so the filter can now give
  **two** members. The API document says "the members with exactly this username" for this operation. `resolveMember` of the
  CLI refuses two: `several members are named "X": use the user ID`.
- What a tenant learns: the username of its own members, beside the display name and the e-mail address it sees already.

**Tests.** T-2570 to T-2573. **Documents.** The API reference, `sign-in.md` or `roles.md` where members are listed, the notes
of 1.0 ("Fixed").

## 7. Security and privacy

- No new table. One function (§6.10), the queries of §6.1 and §6.17. No new secret, no new egress.
- No tenant data in a metric or a log line: §6.9 has a listener name, §6.10 a scope and a state, §6.14 two numbers.
- §6.1 writes in the tenant's log about a tenant's own account; §6.3's row is in the platform's log, as `transit_create` is.
- §6.14 keeps less personal data by default. A removal is recorded in the log it concerns, as before.
- The canaries of secrets run unchanged; §6.5 and §6.9 print a key, a listener and a class, never content.

## 8. Failure modes

| What fails | Behaviour |
|---|---|
| §6.1: the lock of a holder waits on a long transaction | the role change waits up to the statement timeout and fails whole; nothing is half done |
| §6.3: the destination cannot reach its key service at `import` | the receipt still has the name: it is computed, not asked |
| §6.9: the new pair is bad | the old certificate keeps serving; the failure is counted and logged |
| §6.10: a bundle does not parse | counted as `expired`: it verifies nothing |
| §6.14: a retention pass fails | as today: counted, logged at most once a minute, tried again after an hour; nothing is lost by a pass that does not run |
| §6.15: invalidations arrive all the time | results are not kept, each call reads: slower, never wrong |

## 9. Upgrade

- One migration, `0048`: a function, additive; it rolls from schema 47. The upgrade from v0.7 does not roll anyway (10.4).
  The documents that say "schema 47" for 1.0 say 48.
- In the notes of 1.0, first §6.14; then, as breaking, §6.4 and §6.12. Then §6.6 (a header that binds a host name),
  §6.1 (a first password can stop working before its 72 hours) and §6.3 (both cells on one version for a move).
- The chart turns §6.5 on: a values file that mounts a Secret with another mode is refused at start, with the message of
  §6.5. In the notes.

## 10. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | A gain invalidates a pending password; it is not refused | a refusal blocks the grantor with no step it can take; the reset guard already says who may issue the next one |
| D-2 | `platform-metrics`, service accounts only, no migration and no gate | the prefix is reserved since 0014; the upgrade does not roll |
| D-3 | The receipt names the destination's key; `release` refuses on equal names, whatever `organization_keys` says, with no override | a false refusal costs a manual deletion, a false destruction costs the organization |
| D-4 | An adopted key has its own audit action | it is the only trace that two installations may share a key |
| D-5 | The clone is a stated limit | a clone and a restore are the same rows |
| D-6 | Link-local forbidden for every class, no opt-out | §6.4 |
| D-7 | `security.strict_secret_files`, default off, chart on | the default would stop the project's own Compose installation |
| D-8 | HSTS on the administration listener with TLS, one year, no subdomains, `0` clears | browsers are there; a way back exists |
| D-9 | One fuzz target for both directions of the filter, one for the OAuth state | the two inputs a stranger controls that had none |
| D-10 | The platform and the organization scopes get a test (T-R240), not the rule of §6.1 | one role alone can issue a password there, and it holds everything; the rule would end the first password of every organization user at its first membership, which is the ordinary way to set one up |
| D-11 | Certificates are re-read on a timer, by file change | no signal handler exists; a Secret's update is a file change |
| D-12 | Authority files are not re-read | five transports and two drivers for a file that changes every few years |
| D-13 to D-18 | Withdrawn with IAM-17 | §6.8, O-1 |
| D-19 | A gauge of counts and a log line | the smallest thing an alert can be built on, with no tenant data |
| D-20 | Digests of a public list, committed; or nothing | licence and provenance are checked before a byte is added |
| D-21 | One pull request, into `main` | the sprint is reviewed and merged as a whole; without IAM-17 nothing has to wait for the rest |
| D-22 | A member that names another model is refused with `invalid_request`, by a closed list for each family, with no switch | one rule, before anything is spent; to resolve it needs the accounting of several models in one call (O-11) |
| D-23 | The CLI bounds a stream by its silence (90 s) and a plain call by 70 s; a cut export says so | the server's bounds are 15 minutes and 60 s; a client below them ends work the server would finish |
| D-24 | Tools the provider runs, price variants and provider-held state are the stated scope of 1.0, in one section | a control for each is a feature |
| D-25 | 24 months of audit and of usage by default, `0` keeps everything; one line at start when a key is not set | an installation that nobody configured must not grow without end; while the project is this young nobody loses a row; after 1.0 the change would be a breaking one |
| D-26 | An epoch in the caches of the token path | the same rule and the same means as for keys |
| D-27 | A small reader of SQL functions in place of an expression | an expression cannot tell the three forms of a body |
| D-28 | The username of an organization's user is read in the platform scope, with the mark that exists | no new policy on a table of accounts |

## 11. Open points

| # | Point | Recommendation |
|---|---|---|
| O-1 | IAM-17 is a "could" of about 1,200 lines in the authentication path, just before the assessment | Move it after 1.0 |
| O-2 | A destination could refuse to use a key it did not create | Not now. A first wrap that fails after the key was created would leave a key nobody may use until a person deletes it; today that case heals itself. After 1.0, with an explicit `adopt` |
| O-3 | The platform address of Microsoft Azure, `168.63.129.16`, is not link-local | Forbid it if the vendor's page confirms it |
| O-4 | Nothing in the answer of `updateMember` or `updateRole` says a first password was invalidated | Leave it: the audit row and the guide |
| O-5 | An organization is not told that its issuer's authority is about to expire | After 1.0, as an event of the organization |
| O-6 | The privacy decisions of epic 6. **(a) A user the platform manages:** no deletion; the procedure is `disable`, then clear the display name and the e-mail address with `updateUser`; the username and the log rows leave with audit retention. **(b) The platform's chain:** never rewritten; retention is the control, 24 months by default (§6.14), and the guide tells an operator with a privacy duty to choose its value, above all before setting `0`. **(c) The name of a deleted tenant:** stays in the `tenant` row and in `tenant.deleted`; the guide says not to put a person's name in a tenant's name | All three as documented limits, no code, stated in the record of 10.2 and in `tenant-deletion.md` and `audit.md` |
| O-7 | The licence of the password list | Build only on the condition of D-20; else accept the unmet row |
| O-8 | Should §6.5 be on by default in 1.0? After 1.0 the change is a breaking one | Off. Compose would need `0440` and a shared group in three images first |
| O-9 | A provider adds members after the lists of §6.12 were read | The release checklist gains "read the request references of the two families again for a member that names a model" |
| O-10 | An operator cannot forbid the tools a provider runs | After 1.0: a switch on the provider or the tenant. In 1.0 the section of D-24 and the provider's own settings |
| O-11 | A call that several models serve, allowed and accounted | After 1.0, on demand. The list of D-22 becomes the place where such a member is read |
| O-12 | No flag for the two bounds of the CLI | None in 1.0 |

### Maintainer decisions on the open points (2026-12-26)

O-1 and the item of §6.14 were confirmed by the maintainer. The rest was decided during the work, under the mandate in
[decisions.md](../decisions.md); O-6 is put before the maintainer again.

| Point | Decision |
|---|---|
| O-1 | **Maintainer:** IAM-17 is not built and moves after 1.0. The plan has no parts for it |
| O-2 | No: a destination does not refuse to adopt a key. Recorded and stated as built |
| O-3 | As built: the vendor's page confirmed the address. Link-local addresses and the platform address of Azure are always refused |
| O-4 | No field |
| O-5 | After 1.0 |
| O-6 | The three limits are documented. Flagged to the maintainer |
| O-7 | Built. The list is `Passwords/Common-Credentials/100k-most-used-passwords-NCSC.txt` of SecLists at commit `fb76c72892199e11223550a5fd9b61905b007c79`; the licence is MIT, as SecLists declares it for its repository. The terms of the original list of the NCSC could not be read: its address answers 404. The provenance is in `internal/kernel/password/common.source` |
| O-8 | Off by default |
| O-9 | Accepted as recommended |
| O-10, O-11 | After 1.0 |
| O-12 | No flag |
| Retention (§6.14, #196) | **Maintainer:** 24 months for both keys, applied at once; `0` keeps everything |
| The pull request | One, into `main`, after sprint 10.1 |

### 11.1 Limits that stay, and what was weighed

| Point | Result |
|---|---|
| An issuer that signs in with a first password and changes it before the account is promoted keeps the account | Accepted and stated in the security model. The real person cannot sign in and reports it, so the guide says to promote only an account whose owner has confirmed a sign-in |
| A gain through a path nobody listed | T-R240 finds every writer of `membership_role` and of a role's permissions or state |
| The receipt is edited | the bundle directory is in the operator's custody between the commands, as the rest of the bundle; the manifest digest does not cover the receipt. Stated |
| A name that the proxy resolves | ADR 0038 point 6, unchanged: the proxy is the control |
| The certificate files are replaced by someone who can write them | that someone already holds the listener's key |
| HSTS pins a host name that also serves plain HTTP on another port | real: in the notes; `0` clears it for browsers that come back |
| An operator upgrades and never reads the notes | the line at each start of the worker says it, two years before anything goes |
| The clock of the database is wrong by years | while it and the worker's clock differ by more than a day nothing is removed by months (§6.14, note of 2026-12-26); when both are wrong, retention follows them; the months and the chain's anchor are in the audit row of each removal |

## 12. Tests

Negative tests are marked **(−)**. For the parts that are built, the name of the test follows.

| ID | What |
|---|---|
| T-2400 | (−) after a member gained a role, the pending first password answers `401` and the log has `password_expired`: `admin.TestFirstPasswordExpiresWhenTheMemberGainsARole` |
| T-2401 | `user.password_invalidated` is written once, in the same transaction, with the cause; a change that adds nothing writes none and leaves the password: the same and `admin.TestFirstPasswordStaysWhenNothingIsGained` |
| T-2402 | (−) a session opened with the pending password is gone after the gain: `admin.TestFirstPasswordSessionEndsWithTheGain` |
| T-2403 | (−) `UpdateRole` adding a permission, and `ActivateRole`, invalidate the pending passwords of the role's holders and of nobody else; 1,000 holders: `admin.TestFirstPasswordExpiresWhenARoleGainsPermissions`, `admin.TestRoleOfManyPendingPasswords` |
| T-2404 | removing a role, an organization user holding the role, a member whose password is not pending: untouched: `admin.TestFirstPasswordStaysWhenNothingIsGained` |
| T-2405 | (−) both orders of a reset and a gain, a sign-in and a change of password in flight, no deadlock: `admin.TestFirstPasswordResetRacingAGain`, `admin.TestFirstPasswordChangesOfAHolderAndOfItsRoleDoNotDeadlock`, `account.TestInvalidationRacesWithTheUseOfThePassword` |
| T-2406 | (−) a password issued under a support action: `admin.TestFirstPasswordGivenUnderASupportActionExpiresWithAPromotion` |
| T-2407 | after the invalidation a reset is checked against what the account holds now: `admin.TestFirstPasswordResetRacingAGain`, `account.TestInvalidatePending` |
| T-R240 | among built-in roles only `platform-admin` holds `user:write` and only `organization-admin` holds `organization_user:write`, and each holds every permission of its scope; the writers of `membership_role` and of a role's permissions are the known ones: `authz.TestOneRoleIssuesPasswordsOfPlatformAndOrganizationUsers`, `repo.TestWritersOfRolesAndRolePermissionsAreKnown` |
| T-2410 | a key of an account with `platform-metrics` reads `/metrics` (200): `server.TestScrapeByRole`, `admin.TestRoleMatrix` |
| T-2411 | (−) the same key: `403` on a sample of every other platform route (tenants, users, keys, issuers, support, audit, `/v1/me`); a person cannot be given the role (`400`); a tenant cannot name a custom role `platform-metrics`: `admin.TestAssignableRoles`, `admin.TestRoles` |
| T-R241 | the golden file of roles has the line; the permission reference is regenerated: `authz.TestBuiltinRolesGolden` |
| T-2420, T-2424 | `import` writes `destination.transit_key`, and `verify` in a receipt it writes again: `move.TestReceiptSaysWhatTheDestinationCallsTheTransitKey` |
| T-2421 to T-2423 | (−) `release --destroy-transit-key` with equal names, on or off at the destination, and with a receipt that says nothing: refused, nothing released, the key still in the service; with different names the key is destroyed: `move.TestReleaseAndTheDestinationsTransitKey` |
| T-2425 | a key that existed is recorded as `organization_kek.transit_adopt`, a new one as `transit_create`: `vault.TestOrganizationTransitKeyAdoption` |
| T-2430, T-2431 | (−) the table of addresses, the embedded forms included: `egress.TestLinkLocalIsForbidden` |
| T-2432, T-2433 | (−) each transport refuses the dial with `forbidden_address`, also of a name that resolves there: `egress.TestNoTransportDialsLinkLocal`, `egress.TestNameResolvingToLinkLocal` |
| T-2434 | (−) the four places that check a literal when it is saved refuse one: `outbox.TestValidateURLRefusesLinkLocal`, `destination.TestAllowedRefusesLinkLocal`, `admin.TestCheckSigninIssuerRefusesForbiddenAddresses`, the address test of `connection` |
| T-2435 | (−) a forbidden proxy literal is a problem at load; a forbidden network in a list is a warning: `config.TestProxyAtForbiddenAddress`, `config.TestForbiddenNetworkWarnings` |
| T-2440 | strict off: the two warnings as today, nothing else: `config.TestStrictSecretFilesOff` |
| T-2441 | (−) strict on: each file of the list at `0644` is a problem naming its key; `0640` and `0440` pass: `config.TestStrictSecretFiles` |
| T-2442 | a link to a file `0440` passes; the mode is the target's: `config.TestStrictSecretFilesFollowLinks` |
| T-2443 | chart: the rendered configuration has the key on and every Secret volume `0440`: `chart.TestStrictSecretFiles` |
| T-2444 | (−) the files of the key service's login, at the start and read again: one that others can access is not taken, nothing of it is sent, the token in use stays and the line has the class `open_to_others`: `vault.TestLoginFilesOpenToOthers`, `main.TestKeyProviderRefusesFilesOpenToOthers` |
| T-2450 | with a certificate: the header on a `200`, a `401` and a `404`; `max-age` follows the key; `0` sends `max-age=0`: `server.TestHSTSOnTheAdministrationListener` |
| T-2451 | (−) no header in clear text, for `Host: localhost`, for an address literal, on the inference listener: `server.TestHSTSIsNotSent` |
| T-2460 | `FuzzHeaderFilter`, seeds pass, 30 s locally: `call.FuzzHeaderFilter` |
| T-2461 | `FuzzParseState`: `oauth.FuzzParseState` |
| T-2490 | a new valid pair is served to a new connection within two ticks; an open connection keeps the old: `server.TestListenerCertificateReload` |
| T-2491 | (−) a key that does not match, an expired leaf, a truncated file: the old certificate is served, `failed` is counted: `server.TestListenerCertificateNotReloaded` |
| T-2492 | a link swap, as a Secret does it, is seen: `server.TestListenerCertificateLinkSwap` |
| T-2493 | the gauge of expiry follows the served leaf: `server.TestListenerCertificateReload`, `telemetry.TestSourceValues` |
| T-2500 | the function returns no identifier and is not executable by the gateway or the admin role (−): `isolation.TestIssuerAuthorityBundles` |
| T-2501 | the counts: an authority at 29 days, at 31, expired, a disabled issuer, a bundle that does not parse: `authn.TestAuthorityWatch` |
| T-2510 | (−) a listed password, in any letter case, is refused with the message; a random 12-character one is not: `password.TestCommonPasswords` |
| T-2511 | header, body digest, count and `common.source` agree; the build has no network step: `password.TestCommonPasswordData` |
| T-2512 | a generated password is never refused (10,000 draws): `password.TestGenerate` |
| T-2520 | (−) each member of the lists, in each family: `400 invalid_request`, the message names the member as the list writes it, the provider receives nothing, no reservation, no credential opened: `gateway.TestOtherModelMemberIsRefused` |
| T-2521 | a listed member whose value is `null` is forwarded unchanged: `gateway.TestOtherModelMemberUnsetIsForwarded` |
| T-2522, T-2523 | (−) every occurrence and every letter case, in both families: `anthropic.TestOtherModelMembers`, `openai.TestOtherModelMembers` |
| T-2524 | a member `model` that is content, or that names no answering model, is accepted: `TestOtherModelMembersAccepted` in both packages |
| T-2525 | (−) a tool defined inside the messages: `anthropic.TestToolDefinedInline` |
| T-2526, T-2527 | (−) every operation of the family; a stream is refused before any byte; the refusal comes before the protection of the call: `gateway.TestOtherModelMemberIsRefused`, `gateway.TestOtherModelRefusedBeforeProtection` |
| T-2528 | an accepted body has no listed member with a value, checked by a second reader in the fuzz targets of the two parsers: `anthropic.FuzzAnthropicParseRequest`, `openai.FuzzParseRequest` |
| T-2529 | `BenchmarkParseOperation` of the two families, against the base in the same run |
| T-R243 | the marked rows of the text tables, the lists and the guide name the same members: `repo.TestMembersThatNameAnotherModel` |
| T-2540, T-2545 | an export longer than the bound of a plain call, and one to a slow pipe, end whole: `cli.TestExportLongerThanTheRequestBound`, `cli.TestExportToASlowPipe`, `adminapi.TestStreamSlowReader` |
| T-2541 to T-2544 | (−) a stream that stalls, never answers or is cut: exit 1, the message, what is left behind: `cli.TestExportBroken`, `cli.TestExportWithoutAnAnswer`, `adminapi.TestStreamStalled`, `adminapi.TestStreamCut` |
| T-2546 | (−) `audit verify` and `tenant-export` on a broken stream, and a later request that fails: `cli.TestVerifyBroken`, `cli.TestTenantExportBroken`, `cli.TestTenantDeletionVerifyBroken`, `cli.TestUsageExportLaterWindow`, `cli.TestTenantExportLaterRead` |
| T-2547 | (−) the bounds of a plain call and of the handshake, and their values as shipped: `cli.TestPlainCallBound`, `cli.TestTLSHandshakeBound`, `cli.TestBoundsAsShipped`, `adminapi.TestClientTimeout`; the values of a vault keep theirs: `pseudonymization.TestValuesSilenceLimit` |
| T-2550 | nothing set: both values are 24 and both keys are in `Unset`; the bounds and the warning below 12 months are as before: `config.TestReportsRetentionKeys` |
| T-2551 | what counts as set, for each key alone and for both: a value in the file, `24` in the file, `0` in the file, the variable, the file and the variable; and what does not: a key with no value in the file, an empty variable, an empty file, a file without `retention`: `config.TestRetentionKeysThatAreNotSet` |
| T-2552 | the fingerprint of the settings is the same for a key that is not set and for `24`: `config.TestRetentionUnsetIsNotInTheFingerprint` |
| T-2553 | the line `retention default in force`: once at start, with the values and the keys that are not set; none when both are set, to `0` or to `24`: `reports.TestRetentionSaysThatTheDefaultIsInForce` |
| T-2554 | db: with the defaults, rows of the month 24 months back stay and rows of the month before it go, in the ledger, the rollup, the limit events and the four logs; the chains verify; (−) with `0` nothing goes: `reports.TestRetentionDefaultsAtTheBoundary` |
| T-2555 | end to end: a process with no retention key starts, writes the line once and removes nothing of a new installation; `config check` does not write it: `e2e.TestRetentionDefaultEndToEnd` |
| T-2556 | db: (−) with the clock of the database and the worker's more than a day apart nothing is removed by months, in either direction, and the line has the class `clock`; a day less, and it is removed: `reports.TestRetentionWithClocksThatDiffer`, `orgjob.TestJobWithClocksThatDiffer`, `outbox.TestJanitorWithClocksThatDiffer` |
| T-R244 | the default of the two keys is the same number in `Keys()`, in the configuration reference, in the comments of `values.yaml` and of `compose.yaml`; the notes of 1.0 and the upgrade guide show both keys with `0`; no living document says that retention is off by default: `repo.TestRetentionDefaultIsOneText` |
| T-2560 | (−) a mapping, an account, a role and an issuer change while the token path is reading: the call after the invalidation reads again and gets the new answer. One case for each payload (`issuers`, `platform`, `tenant:<id>`) and for a flush: `authn.TestChangeDuringAReadOfTheTokenPath` |
| T-2561 | (−) the same for a refusal: an identity mapped while its refusal was being read is accepted at the next call: the same |
| T-2562 | a payload that the cache ignores does not keep a result from being cached: **no test in the repository, §16.4** |
| T-2563 | without an invalidation the second call reads nothing; with the cache off nothing changes; `-race`: `authn.TestTokenCacheInvalidation`, `authn.TestReadsOfTheTokenPathAreShared` |
| T-R245 | the reader of SQL functions on a table of texts: the three forms, a comment and a quoted text that hold a tag, a `;` or `RETURN`, two functions of which the first has no tag, a default argument with parentheses; (−) a definition with no body fails; on the migrations it finds as many functions as there are headers: `repo.TestReaderOfSQLFunctions` |
| T-2570 | a member that the organization manages has its username in the list and by itself; one that signs in through the provider has none; `must_change_password` and `locked_until` stay absent: `admin.TestMemberUsernameOfAnOrganizationUser` |
| T-2571 | the filter finds the organization's user by its username; two members with one name are both listed: the same |
| T-2572 | (−) the username of a user of the organization that is no member of the tenant, and of a user of another organization: an empty list; a tenant's session still cannot read `organization_local_account`: `isolation.TestMembersUsernameOfOrganizationUsers` |
| T-2573 | (−) the CLI refuses a name that two members have, and changes nothing: `cli.TestMemberNameOfTwoMembers` |

**Changed tests of earlier sprints.** Built parts: the egress tables that expected `private` for a link-local address; the
receipts of the move (the destination of T-1607 has a prefix of its own); every test that pins the message of
`invalid_request`; the protection tests that send a member of the lists. To come: the scrape tests that use
`platform-auditor`; T-972 and the end-to-end tests that count the lines of a worker (§6.14); the count of the instruments
(109, then 112); the tests that use `reFunction`.

## 13. Definition of done

- Every "must" is merged with its tests; each "should" and "could" is merged, or moved with a line in
  [decisions.md](../decisions.md) and in §11.
- Every change of authentication or authorization (§6.1, §6.2, §6.15) has the negative tests above, and every
  behaviour that can lock an operator out (§6.4, §6.5, §6.6) or remove data (§6.14) has its way back written in the guide and in
  the notes of 1.0, or the argument for none (D-6).
- `security-model.md`, `roles.md`, `sign-in.md`, `telemetry.md`, `gateway.md` (the address table),
  `organization-move.md`, `external-key.md`, `audit.md`, `usage.md`, the configuration reference and the OpenAPI document
  say what the code does; no document says "to be closed in sprint 10.2".
- `make generate-check`, `make secrets`, the pinned linter, `go test ./...` with the databases, and
  `make fuzz FUZZTIME=30s` pass. The CI of the pull request is green.
- GW-06 and BRK-05 are reworded; IAM-17 is marked "after 1.0".

## 14. Consequences for later work

- **10.2 (assessment).** The assessor gets: the table of §1 as the list of what was closed and how; the limits of §11.1 and
  D-5 to challenge; the command that lists parsers against fuzz targets (§6.7); O-6 to state in the record. The four records
  before it keep their dated text; the new record closes F-20, F-33, the pending password and O-3 of 12.2 by pointing here.
- **10.3 (documentation and 1.0).** The notes of 1.0 begin with §6.14. The stability promise must say whether
  `security.strict_secret_files` may change its default in a minor (recommended: no), and that the default of retention
  does not get shorter in one. The release checklist gains the line of O-9. The upgrade test runs one more additive
  migration.
- **After 1.0:** IAM-17 (§6.8), O-2, O-5, O-10, O-11.

## 15. Risks

### Not verified

- §6.3 against a real key service.
- The licence and the size of the password list (D-20 makes it a condition).
- What a provider does with the members of §6.12: read in its documentation, never called.
- The cost of the hourly pass over many tenants (§6.14): part U measures it.
- That no deployment in the field has a service on a link-local address: nobody can know; the notes say it.

### Risks

- **§6.4 breaks an installation nobody tested.** No opt-out by decision. The mitigation is the notes and a metric that shows
  it at the first call.
- **§6.12 refuses callers that send these members on purpose.** By decision; `invalid_reason: other_model` in the log says
  how many.
- **The message of `invalid_request` changes** for every cause. The guide names the header `X-Pandokos-Error` as what
  identifies an error of Pandokos.
- **§6.14 is a deletion that nobody asked for in the configuration.** Its whole safety is the date of the first release, one
  line at each start and the first entry of the notes. A bundle or a restore does not make rows older than they are.
- **§6.15 reads more when invalidations are frequent.** Only the calls that were reading at that moment.

## 16. As built

### Base (2026-12-26)

- `main` after sprint 10.1. Schema **47** (`0047_relay_claim_in_turn.sql`); the next migration is `0048`, part K. 32
  kernel files and 15 of the modules.
- **313** operations in `api/openapi/admin.v1.yaml`; **109** instruments, the last M111 (M80 and M81 went with 10.4). The page
  `docs/reference/metrics.md` still says 107 in its introduction: part M corrects the number with the new ones.
- The last decision record is ADR **0110**.
- `createMember` adds no existing account, and no platform user is a member of a tenant (10.4).
- Built before this text was frozen: §6.1, §6.3, §6.4, §6.12, §6.13, with the documents of the last two. The documents of
  the first three are part H.

Verified on commit `6693eac`, by an agent that wrote none of the parts.

### 16.1 What was built

Every item of §6 except IAM-17. Three parts went further than the plan, and the text of §6 says so in its notes of
2026-12-26: the lists of §6.12 (every block of the conversation, the routers and proxies, both families), the check of the clock
before anything is removed by months (§6.14, T-2556), and the shared reads of §6.15. Two more are added by the build:

- **§6.5** also covers `auth.oidc.client_secret_file`, and what is read again while the process runs: the files of the key
  service's login (T-2444) and a renewed listener key. A file that others can access is then not taken, and what is in use stays.
- **§6.1** An invalidated password is refused whatever the clock of the process says (`account.TestInvalidatedPasswordAndAClockBehind`).

Choices the design left open, as built:

- §6.6: `hsts_max_age` is a whole number of seconds; a fraction is refused.
- §6.9: a certificate that is not valid yet is not taken, as at the start. Every failed look counts, so a renewal seen between
  its two files counts one: an alert asks for several. Files written again with the same content are no reload.
- §6.10: an issuer with one authority that ended and one near its end is counted in both states. Issuers of suspended
  organizations count. Each worker counts the whole installation, so an alert takes the maximum.
- §6.11: letter case is folded and nothing else: `password1234!` is accepted.

### 16.2 What moved

| What | Where |
|---|---|
| IAM-17 (§6.8) | after 1.0: E-7 of [decisions.md](../decisions.md) |
| O-2, O-5, O-10, O-11, O-12 | after 1.0, on demand: one line in [decisions.md](../decisions.md) |

**O-7: built.** The condition of D-20 was met: MIT, as SecLists declares it for its repository, at the commit of §11.2. The terms of
the original list of the NCSC were not read, because its address answers 404. `common.source` holds the address, the commit and
the digests; `common.bin` has 46,483 entries in 371,880 bytes.

### 16.3 Changed tests of earlier sprints

| Test | What changed |
|---|---|
| `egress.TestClassify`, `TestClassifyMetadata`, `FuzzClassify` | link-local addresses, `168.63.129.16` and the last address of `64:ff9b:1::/48` are forbidden; they were private |
| T-1607: `transit.TestReleaseDestroysTheTransitKey`, and the import helper of the move's tests | the destination has a prefix of its own; the import gets the configuration |
| `family.TestErrorCodes`, `openai/errors_test.go`, `gateway/pipeline_test.go` | the message of `invalid_request` ends with `or let another model answer.` |
| `gateway.TestWhatThePortIsTold`, `openai/text_rows_test.go`, `gateway/export_left_out_test.go` | a request with `fallbacks` or `models` does not reach the protection: the assertion that the port is told of it went, `gateway.TestOtherModelRefusedBeforeProtection` is in its place |
| `openai`, `anthropic` adapter tests, `test/wire/families` | `ParseRequest` takes the headers |
| Counts and lists of roles in `authz`, `admin`, `permdoc`, `gwadmin`, `test/e2e/roles_test.go` | sixteen, were fifteen; `platform-metrics` is a third holder of `metrics:read` and a role that no person holds |
| `test/e2e/metrics_test.go` | the scrape is also made with a key of `platform-metrics`; the keys of the two other roles still scrape |
| `config_test.go`, `reports_test.go` (T-972) | the defaults of the two months are 24, were 0; the two new keys |
| `server_test.go`, `request_client_cert_test.go` | the listener takes the pair from its holder; no assertion changed |
| `password.TestPolicy` | sample passwords that are on the list are replaced |
| `test/chart/autoscaling134_test.go` | the block `security.strict_secret_files` is taken out before the comparison with the chart of before, and must be there |
| `test/topology/binding_change_test.go` | one more case: resumed TLS sessions |
| `test/repo/contract_test.go`, `governance_test.go` | the reader of §6.16 in place of the expression |
| `test/repo/recognizer_test.go` | the product's image also carries the licence of the password list |
| `test/repo/telemetry_test.go`, `internal/telemetry` | 112 instruments, were 109 |
| `module`, `credentialbroker/migrations`, `move.TestOrganizationMoveAfterTheRemoval`, `test/e2e`, `test/container` | schema 48, probe `0049`; were 47 and `0048` |
| `store/queries` | 322 statements, were 318; `OrganizationUsersAmong` gives the username too |
| `test/isolation/platform_test.go`, `spec.go` | the function of `0048` |

No test was skipped or weakened.

### 16.4 Open findings

The sprint stays `in-progress` until the first is closed.

1. **A test of an earlier sprint fails**, every time: `perm.TestCatalogueOfV04` (T-1385, `internal/modules/llmgateway/perm/catalogue_v04_test.go`)
   compares the roles with those of v0.4 less a list of known differences, and `platform-metrics` is not on it. The product is
   right. *Correction expected:* the role joins the differences that the function `without131` takes out, with its line of comment; tried on a
   copy, where the package then passes. It is not made here, because part V corrects no code and no test.
2. **T-2562 has no test**: a payload that the cache ignores, arriving during a read of the token path. The behaviour was proved on a copy of the
   tree, in 24 cases: `catalog`, `limits:`, `vault:`, `pseudonymization:` and `probe:` leave the result of the read cached, `issuers` does not, and
   without a cache lifetime each call reads. *Correction expected:* the same cases in `internal/kernel/authn/token_read_db_test.go`.

### 16.5 The attempts of part V

- **§6.1.** A member that is disabled, gains a role and is enabled again; a role that gains permissions while it is inactive and is
  then activated; two roles changed for one; an account created while its role gains a permission, sixty times over both
  orders. The first password was refused each time that the account gained something after the password was issued. A built-in role
  that gets a permission with a new release ends no pending password: they live 72 hours. Stated here as a limit.
- **§6.4.** IPv4-compatible, IPv4-translated and 6to4 forms, zones, and decimal, hexadecimal, octal and short forms of a host: none is
  dialled on any of the four transports. Not decoded: an IPv4 address inside Teredo or ISATAP addresses.
- **§6.14.** `0` as an alias, in flow form, in hexadecimal, as `0.0`, `-0` and after a byte order mark keeps everything and counts as set;
  `null` is not set and gives 24. A quoted number, `off`, a section written twice and a blank variable are refused. A variable given twice
  whose second value is empty gives 24 and is named as not set.
- **By hand.** A running `pandokos serve` with both listeners in TLS and strict files on, one process for seven minutes. A link
  swap on the administration listener was served within a minute. On the inference listener a certificate without its key was not taken,
  with one warning after three looks (`invalid_pair`); nor was the pair while the key had mode `0644`; after `chmod 0640` it was
  served, and so was a third pair put in place by rename. HSTS came from the administration listener by name, and neither by address nor from
  the inference listener. The line `retention default in force` named both keys.

### 16.6 What was run, and what was not

Run on a machine of 4 CPUs that other work shared:

- build, format, `tidy`, vet with every build tag and in `test/sdk`, `generate-check`, `secrets`, `vuln`; the pinned linter: 0 issues (its first
  run met the time limit of 5 minutes under load, the second had 40);
- `go test -race -count=1` of every package, on PostgreSQL 16 for the kernel and `cmd`, on PostgreSQL 19 for the rest, `limits` by itself on 16:
  all pass but finding 1; nothing had to be run again for load. Without `-race`, `account`, `admin`, `authn`, `store`, `move`, `orgjob` and `outbox` on
  PostgreSQL 19 as well;
- the upgrade from v0.7.0 to schema 48 and the three synthetic releases above it; the failure suite; `make fuzz FUZZTIME=30s`: 55 targets, no finding;
- the chart with Helm 4 and Helm 3; the key service with OpenBao and with HashiCorp Vault; Sentinel; the identity providers (Keycloak, Hydra,
  Authentik); the browser; the restore drill; the smoke test of the load harness; the official SDKs in Go, Python and TypeScript.

Not run: `docker build`, which cannot reach the module proxy from this machine, and with it `test/container`, `test/compose`,
`test/recognizer` and the cluster suite; PostgreSQL 17 and 18; the load test. The workflows of `.github/workflows` run what
is not the load test, and none of them has run on this commit.

Of the list "Not verified" in §15: the release of a move (§6.3) was run against both key services; the licence is read (O-7); one pass
of retention over 10,000 tenants with nothing to remove took 19 to 42 seconds (part U). What a provider does with the members of
§6.12, and whether somebody has a service on a link-local address, stay unknown.

### 16.7 What 10.2 reads first

1. The table of §1 and §11.1, and D-5: the limits that were accepted and are to be challenged.
2. §6.12 and the lists of [gateway.md](../../../../docs/operations/gateway.md#3b-what-the-provider-does-on-the-callers-word). They were
   read in references and never tried against a provider.
3. The writers of roles that `repo.TestWritersOfRolesAndRolePermissionsAreKnown` lists, for §6.1.
4. Part C of the address table: what `64:ff9b:1::/48` does not decode, and the forms above.
5. O-6, to state in the record. F-20, F-33, the pending password and O-3 of 12.2 are closed by this sprint.

### 16.8 Expected values

| What | Value |
|---|---|
| Schema version; probe | 48 (`0048` kernel, rolls from 47); `test/probe/sql/0049_probe.sql` |
| Operations of the administration API | 313 |
| Instruments | 112 (M112 to M114 are new) |
| Built-in roles | 16 |
| Configuration keys added | `security.strict_secret_files`, `listeners.admin.tls.hsts_max_age` |
| Tests | to T-2573 and T-R245 |
| ADR | none new; the last is 0110 |
