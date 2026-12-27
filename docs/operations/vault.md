# The vault: provider credentials and the key-encryption key

The vault stores the provider credentials (API keys) of tenants encrypted, and opens them for the
inference listener. This guide is for the operator: how the key is made, kept, backed up and
replaced, and what its loss means. Decisions: [ADR 0008](../adr/0008-vault-envelope-encryption.md),
[ADR 0033](../adr/0033-vault-formats-and-key-identifiers.md),
[ADR 0034](../adr/0034-credential-model-and-platform-oversight.md),
[ADR 0068](../adr/0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md) (versions, rotation
and erasure in backups). With a key service (OpenBao or HashiCorp Vault) in place of the key file, read the
[external key guide](external-key.md) together with this one.

## 1. What is stored where

| Layer | What it is | Where it lives |
|---|---|---|
| Key-encryption key | 32 random bytes; wraps data keys | With the provider `local` (the default): **a file** outside the database, read by `serve` at start (`vault.kek.local.key_file`); after a rotation also the files of the versions still being replaced (`vault.kek.local.unwrap_key_files`). With the provider `transit`: **a key in the transit engine of OpenBao or HashiCorp Vault**, which never leaves the service; Pandokos holds a token or an AppRole in files, never the key ([external key guide](external-key.md)) |
| Organization key | 32 random bytes per organization and version, made by Pandokos, from the moment the upgrade is complete | Wrapped by the key-encryption key above, in the table `organization_kek`; plaintext in memory only |
| Data key | one per tenant, created when the tenant registers its first credential | Wrapped, in the table `tenant_data_key`: by the organization key of its tenant (organization form) or, before the upgrade is complete, directly by the key-encryption key (v0.4 form); the version it names is the key-encryption key's, always the active one |
| Secret | the provider API key | Sealed under the tenant's data key, in `provider_credential.secret` |

The values of [pseudonymization](pseudonymization.md) are sealed under the tenant's data key too, and are opened by the
administration role.

Beside the secret, in clear, is the address it is for: the base URL of the provider's endpoint when the secret was
entered, and whether it is private. The gateway sends the secret to that address and to no other
([ADR 0111](../adr/0111-a-provider-credential-belongs-to-an-address.md)).

The database therefore never holds anything it can open by itself. A fingerprint and a four
character hint of each secret are kept in clear to tell credentials apart; the secret is never
returned by any API operation, logged or audited.

## 2. Creating the key

```
pandokos kek generate --out ./secrets/pandokos_kek
```

The command creates the file exclusively with mode 0600, writes a new random key and prints
`key-encryption key written to FILE; version local-…`. It refuses an existing file and cannot print
the key. Point the configuration at it with `vault.kek.local.key_file`
(`PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE`); `vault.kek.provider` (`PANDOKOS_VAULT_KEK_PROVIDER`) is `local`, the only provider.

At start `serve` reads the file, checks it against the database, **activates** it and logs
`vault ready` with `kek_provider`, `kek_version`, `kek_activation` and `kek_unwrap_versions`. The version
is derived from the key, so a wrong file is never taken for the right one.

**Versions have a state**: exactly one is `active` (it wraps new data keys), a version that was replaced
is `retiring` while a data key is still wrapped by it, and `retired` when none is. `serve` registers the
version of `key_file` as active when the database does not know it, and the previous active version
becomes `retiring` (the platform's log gets `kek.activate`, actor `host`). `kek_activation` is
`activated` when the start did that and `unchanged` when the version was already active, which is every
start but the first one after a rotation, and the first start after the upgrade to this release, which
finds the version registered last already active. When the database holds a data key wrapped by a version
that is `active` or `retiring` and the configuration does not provide it (as `key_file` or among the
`unwrap_key_files`), `serve` refuses to start and names the version. A `retired` version is not needed.
A version that was replaced never comes back: starting with its key as `key_file` is refused, with
the key of the active version among the unwrap keys or without it ("the configured key-encryption key version X was replaced by Y; set vault.kek.local.key_file to the key
of Y"). `pandokos kek-version list` (permission `kek:read`) shows the versions, their state and times,
and `erasures_pending`, the number of completed tenant deletions whose backups still hold credentials
that this version can open.

`vault.kek.local.unwrap_key_files` (`PANDOKOS_VAULT_KEK_LOCAL_UNWRAP_KEY_FILES`, up to 8 paths, commas in
the environment) lists keys the instance can also unwrap with. Each file is made and protected as
`key_file`; the same key in two files, even under two paths, is refused at start.

## 3. Protecting it

- It is not in the image, not in the configuration file, not in the database and not in its backups.
- Mode 0400 or 0440. `serve` logs a `configuration warning` for `vault.kek.local.key_file` when the
  file grants any permission to other users; it starts anyway.
- Kubernetes: a `Secret` mounted as a file with `defaultMode: 0440` and `fsGroup` set to the group
  of the service user. Compose: a file-based secret. Docker: a read-only bind mount
  ([container](container.md)).
- Give the key files to the process that runs `serve` only. `migrate` and `init` do not read them. The permission warning applies to every file of `unwrap_key_files` too.

## 4. Backing it up

A database backup holds only sealed secrets and wrapped data keys: it cannot open anything. The key
file is backed up **separately**, when it is generated and again at every rotation, to a store that the
database administrators cannot read. **Back up the file of every version that is `active` or
`retiring`** (`pandokos kek-version list`): a backup of the database can only be used with the key of the
version that wrapped each of its data keys. Test the copy: restore a database backup, start a spare
instance with the copy of the key and read `vault ready` in its log. The whole procedure, with the
database and the heads of the audit chains, is in the [backup and restore guide](backup-and-restore.md).

**Erasure and old backups.** Destroying a tenant's data key makes its credentials unreadable only when the
key that wrapped it is also gone. A backup taken before the deletion still holds the wrapped data key and
the sealed secrets, so it stays readable as long as someone holds both that backup and a key file of that
version. Deleting a tenant does not change this; only two things do: the backup expires, or the key
version is **retired and every copy of its file destroyed**. See "Rotating the key" and the
[deletion guide](tenant-deletion.md).

## 5. What its loss means

If the key file is lost and no copy exists, the sealed secrets can never be opened again, so
every tenant must re-enter its provider credentials and those of its connections, loses the values of its pseudonymization
vault, and rotate the signing secret of each
event destination, and every organization must write the client secrets of its applications again. Nothing else is lost. The recovery is run by the drill of the [backup guide](backup-and-restore.md)
([record](restore-drill-2026-12d.md)).

| Lost | Comes back | Cannot be recovered | The owner (tenant) must | The operator must |
|---|---|---|---|---|
| Nothing but time: backup and its key | everything as of the backup | usage, audit rows, events and administration after the backup | redo administration done after the backup | request again the deletions completed after the backup; revoke again what was revoked after it; reset pull cursors |
| The key of an old backup's version | everything else | the provider credentials, the signing secrets, and the credentials, tokens and consents of connections sealed under that version; the client secrets of applications under an organization key it wrapped | enter each provider credential again; rotate each destination's signing secret and enable it; write the credential of each connection again, and have a person consent again where an application is used. The organization sets its applications again with their secrets | run the recovery script for the version; activate a new key |
| The key entirely | tenants, identities, keys, roles, limits, prices, usage, audit, credential metadata, the configuration of destinations, connections and applications, the records of calls | every provider credential, every signing secret, every credential, token and consent of a connection, every client secret of an application | the same, every tenant | the same, for every version |
| One tenant's data key row | everything else | that tenant's credentials and signing secrets, those of its connections included | the same, that tenant | nothing |
| The key service's unseal shares, with a snapshot | as the key entirely | as the key entirely | as the key entirely | as the key entirely |
| The database with no backup | nothing | everything | everything | install again |
| The audit heads kept outside | the chains still verify internally | the proof that the restored chain is the one that existed | nothing | anchor the heads again from now |

**The pseudonymization vault.** The values sealed under a lost data key cannot be opened again, and nobody can enter
them again: their tokens in texts you kept are never restored. The recovery script removes them, with what holds them in
the declarations of people. It also **deletes the scopes that were erased whole**, with their counters, because a
fingerprint made with a lost key can never be matched again, and prints how many it deleted. If such a name is used
again its numbers start from 1: **a text that still holds old tokens of that name must not be restored under it**, since
an old number can now mean a new value.

**The policies of pseudonymization.** The patterns, the terms and the allowed values of a policy are sealed in the same
way. The script marks the policies whose content is lost, and prints how many. **Every model call under such a policy is
refused** with `503 protection_unavailable`, since what it had to protect is not known, until the tenant writes the policy
again with its whole content (`pandokos pseudonymization policy apply --file`, which needs `weaken`: the old content
cannot be compared). Bindings and exemptions stay. Keep the documents of the policies outside Pandokos.

**The export of the text of protected calls.** The headers of a tenant's collector are sealed in the same way. Where
they are lost the script removes them and **turns the export off**: no text is sent without them. The address stays;
the tenant gives the headers again and turns the export on. The destination that an organization gives its tenants is
**removed**, with its headers, where its organization key is lost; an administrator of the organization sets it again
(`pandokos organization pseudonymization-export set`), and its tenants export nothing until then. The script prints
both numbers.

Inference keys, platform keys, passwords and sessions are stored as hashes and need no key: they come back with
the database and are never entered again. Secrets that are files of the configuration (database passwords, the
OIDC client secret, the key service's token) are the operator's and are in no backup of Pandokos.

Procedure after the loss of the key file:

1. Read the lost version from an earlier `vault ready` log line, or from the refusal of `serve`.
2. As a database superuser, in the Pandokos database:
   `psql -v kek_version=local-0123456789abcdef -f deploy/postgres/recover-lost-kek.sql`.
   [The script](../../deploy/postgres/recover-lost-kek.sql) revokes the credentials sealed under that
   version (state reason `key-encryption key lost`), **disables the event destinations whose signing secret
   was sealed under it** (their URL, types and cursor stay) and drops an affected previous secret, retires the
   organization keys that the version wraps (the data keys they wrap are lost like those of the version; the
   worker makes a new key for the organization; a data key is judged by the organization key it names, so one
   whose organization key was already wrapped again by another version is kept and takes that version's label), removes the data keys and the version, and prints how many
   credentials it revoked, destinations it disabled, previous secrets it dropped, organization keys it
   destroyed and data keys it relabelled. An organization key that is wrapped by the organization's own key in the key
   service ([external key guide](external-key.md#13-a-transit-key-for-each-organization)) is **kept**, with what is under
   it: it does not depend on the lost version. The script prints how many it kept; when those keys are lost too, it needs to be
   told ([how](external-key.md#lost-organization-keys)). It stops at the first error, changes nothing then and exits with a
   status that is not zero. Of the connections it **removes** the credentials, tokens, started consents and
   queued revocations sealed under it (the connections stay), and it **disables the OAuth applications** whose client
   secret is lost; it prints each number. It writes no audit row: it is an act of the database administrator outside the
   product, so record it in your own log. Run for every lost version; run again it changes nothing. For the vault of
   pseudonymization see above.
3. `pandokos kek generate --out ...` a new key, mount it and start `serve`.
4. Tell the tenants: they write their policies of pseudonymization again (see above), register their credentials again and make each new one the default of its provider
   (`pandokos credential set-default ID`): the revoked credential stays the default, and until another is chosen
   every call to that provider is answered with `409 no_credential`. The owner of each destination runs
   `pandokos event-destination rotate-secret`, gives the receiver the new secret and enables the destination;
   the events the log still holds are then delivered ([events guide](events.md)). An administrator of each organization
   sets its applications again with their client secrets, then the tenants write the credentials of their connections
   (`pandokos connection set-credential`) and people consent again (`pandokos connection consent`): the commands are in
   the [backup guide](backup-and-restore.md#step-6-3), and nothing has to be revoked first.

### Log lines when the key material fails

A use of a credential that cannot be opened logs `credential cannot be opened`; a write (create or
replace secret) that cannot be sealed logs `credential cannot be sealed` and answers 503
`unavailable`. Both carry `request_id`, `tenant_id`, `data_key_version`, `kek_version` and `cause`;
the line of a write carries `credential_id` and `operation` too, and leaves out what is not known
yet (the key versions when the data key cannot even be created). `cause` is one of:

| `cause` | Meaning |
|---|---|
| `kek_unavailable` | the key-encryption key version is unknown to the provider (for example a missing key file), or the provider cannot answer |
| `data_key_unwrap` | the stored data key does not unwrap: damaged, or copied from another tenant |
| `data_key_missing`, `authentication` | read only: no data key row, or the secret does not authenticate |

The error text of the provider is never logged: it can carry paths.

## 6. What its compromise means

The key alone opens nothing. With a copy of the database, or of a backup, it opens every credential
that was sealed under data keys it wrapped: tenants must replace their keys at the provider. The
procedure is: **rotate the key** (next section), wait for `key rotation complete`, and destroy the
compromised file and its copies; the credentials are still sealed by data keys that only a new key
wraps now, but a credential the attacker already read is exposed whatever the key, so tenants replace
their keys at the provider in any case. A backup made before the rotation stays readable with the
compromised key until it is destroyed.

## 6a. Rotating the key

A rotation is configuration and a restart, not an operation of the API ([ADR 0068](../adr/0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md)).
Tenants do nothing and credentials are not touched: the worker re-wraps each tenant's data key under the
new version, and a credential's sealed secret names the data key, not the key-encryption key, so every
secret opens as before.

**One instance** (the only supported deployment until epic 8):

1. `pandokos kek generate --out ./secrets/pandokos_kek_2`, and back the new file up as in section 4.
2. Set `vault.kek.local.key_file` to the new file and add the old one to
   `vault.kek.local.unwrap_key_files`. Restart `serve`.
3. `vault ready` shows the new `kek_version`, `kek_activation: activated` and `kek_unwrap_versions: 1`.
   The old version is `retiring`; the worker re-wraps every data key within a few minutes (it runs at start
   and every minute) and retires the version when none is left wrapped by it.
4. Wait for the log line `key rotation complete` with the old `kek_version`, and check
   `pandokos kek-version list`: the old version is `retired`.
5. Take a new backup of the database (an older one needs the old key).
6. Remove the old file from `unwrap_key_files`, restart, and **destroy the old key file and every copy of
   it** when you promise that deleted tenants' credentials are gone from backups, or when the old key
   leaked. Keep it if you want to restore backups older than the rotation with their credentials; that
   choice also keeps the credentials of tenants deleted before the rotation recoverable from those
   backups ([backup and restore guide](backup-and-restore.md), "The four cases of the key").

**Separate processes.** With `serve --role` the steps are the same and the same configuration reaches every process,
but each role does its part of the start ([ADR 0081](../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md)):
every role checks that its provider holds every active or retiring version; **activation** of the configured version
is the administration role's (it holds the grant); **retirement** of a version that wraps no data key, at the start, and
the re-wrapping are the worker's. A process without the administration role that is started with a version the
database does not know yet is accepted (`vault ready` shows `kek_activation: pending`) because the activation may not
have happened; with the version known it shows `not-attempted`. A replaced version is still a refusal to start in every
role, so step 0 below is not optional. The re-wrapper stops while its provider's version is not the active one, so a
worker started before the administration process has activated does no harm. Every role holds the key-encryption key:
separating processes does not make "the administration plane cannot decrypt" true, because sealing a credential unwraps
the tenant's data key.

**Several instances.** Every instance must hold the new key before any instance wraps with it:

1. Generate the new key and give it to every instance as an unwrap key (`unwrap_key_files`); restart them
   all. Nothing else changes.
2. Make the new key `key_file` and the old one an unwrap key on every instance, and restart them. The
   first instance to start activates the new version. An instance that has not been restarted yet keeps
   opening credentials but cannot create a data key (a credential write answers `503 unavailable`, the line
   `credential cannot be sealed` has `cause: kek_replaced`) and refuses to start again with the old key
   as `key_file`; restart it with the new configuration.
3. Continue with steps 3 to 6 above.

Step 0 (every instance holds the new key as an unwrap key before any wraps with it) is run on three instances behind
a load balancer, restarted one by one under traffic, by the replicas suite (`TestKeyRotationStepZero`, T-1192): at no
moment does a credential fail to open. While the instances differ, the settings check of the counter store warns
`installation settings differ` naming the `vault.kek.*` keys; it is expected and ends when the last instance has
restarted ([replicas guide](replicas.md#3-configuration)).

**What to watch.** `key rotation complete` (info, once per retired version); `key rewrap failing` (warn,
at most once a minute, with the `cause`: a tenant whose data key does not unwrap keeps the old version
`retiring` and the others go on); `pandokos kek-version list` for the states and `erasures_pending`;
the instruments `pandokos.vault.rewraps` (M49, by result), `pandokos.vault.kek.versions` (M50, by state)
and `pandokos.vault.erasures.pending` (M51) ([metrics reference](../reference/metrics.md)). While a
version is `retiring`, `serve` needs its key: starting without it is refused, naming the version. A
`retiring` version that wraps no data key is retired at the next start, so an unused old version never
blocks one.

**When to destroy the old file.** After `key rotation complete` and a new backup. The product cannot see
the file: "retired" is a fact of the database, "destroyed" is yours.

**Old backups.** A backup taken before the rotation holds data keys wrapped by the old version. With the
old key it restores and opens credentials; without it, every credential is unreadable and tenants enter
theirs again (`deploy/postgres/recover-lost-kek.sql`, section 5). Erasure in backups (the rule that follows
a tenant deletion) is the same act: rotate, wait, back up, destroy.

**Rotation does not happen by itself**, after a deletion or on a schedule: a new key file is an operator's
act. A key service makes automation possible (its scheduler can rotate the key and trim old versions with a
token of its own) and Pandokos does not do it: a token able to destroy key versions would turn a bug or a
theft into the loss of every credential. With a key service the rotation is a new version in the service and a
restart, and erasure in backups is raising `min_decryption_version` and trimming ([external key
guide](external-key.md#7-rotating), [section 8](external-key.md#8-erasure-in-backups)).

## 6b. Organization keys

Since v0.5 the hierarchy has a level between the key-encryption key and the data keys: each organization has a key of
its own ([ADR 0090](../adr/0090-a-key-encryption-key-per-organization.md)). No key opens the data keys of two
organizations, and deleting an organization destroys its key. Organizations hold nothing of their key: only the platform
rotates it.

- **When it starts.** v0.5 writes the organization form of a data key, and creates organization keys, only after
  `pandokos upgrade complete` ([upgrade guide](upgrade.md#the-upgrade-to-v05-organizations)): a v0.4 instance cannot open
  it. A new installation is complete from `pandokos migrate`. After completion the worker creates the missing keys and
  wraps every data key under its organization's key; `pandokos_vault_installation_data_keys` (M79) falls to 0 when done.
- **Rotating the key-encryption key** needs nothing new: the worker wraps each organization key again under the active
  version, relabels the data keys, then retires the old version as in section 6a.
- **Rotating an organization's key.** `pandokos kek rotate --organization ORG` (permission `kek:rotate`; `409
  upgrade_pending` before completion) adds a version; the worker wraps the organization's data keys again and retires the
  previous version. `pandokos kek list --organization ORG` shows the versions. Credentials are not touched.
- **Secrets that a module keeps for an organization** (table `organization_secret`: today the client secrets of the
  [OAuth applications](connections.md#2b-oauth-applications-of-an-organization)) are sealed directly under the
  organization's key, each bound to its record. The worker seals them again when the organization's key rotates, and a
  version is not retired while one is under it. A lost key loses them: the recovery script disables the
  applications, and the organization writes each secret again (section 5).
- **Erasure.** A deleted tenant loses its data key first; the deletion of the organization then retires every version
  of its key. A backup that holds the wrapped key still needs the key-encryption key to open anything.
- **Backups** hold the wrapped organization keys in the database dump: no new file to keep, and the rules of section 4
  and of [backup and restore](backup-and-restore.md) stand.

## 7. How fast a change takes effect

The administration API reads the database and sees a change at the next request. The inference
listener caches opened credentials and unwrapped data keys.

| Setting | Default | Bound |
|---|---|---|
| `cache.credential_ttl` (`PANDOKOS_CACHE_CREDENTIAL_TTL`) | 30 s | 1 s to 60 s |
| `cache.data_key_ttl` (`PANDOKOS_CACHE_DATA_KEY_TTL`) | 5 m | 1 s to 15 m |

| Event | Inference listener |
|---|---|
| A credential is disabled, revoked, deleted or replaced; the default moves | at most `cache.credential_ttl` (30 s by default, never above 60 s) after the commit; normally under a second |
| A data key is removed or re-wrapped | at most `cache.data_key_ttl` plus `cache.credential_ttl` (5 m + 30 s by default, never above 15 m + 60 s) |

The database sends a notification (`vault:<tenant>`) that empties the cache of that tenant at once.
Without the listener (behind a pooler in transaction mode without `database.direct_address`, see
[keys](keys.md)) nothing else changes: the lifetime is the guarantee. A call that already holds the
secret completes. Both caches hold at most 10 000 entries and are emptied when full.

With a key service, the event relay of the worker opens signing secrets through its own cache of unwrapped
data keys: one request to the service per destination and `cache.data_key_ttl`, not one per round and
secret. It holds at most 10 000 entries, is emptied when full, and an entry is never used past its
lifetime, the service away or not. An installation with a key file does not build it.

## 7a. Providers come from the catalogue

The providers a credential may name are the providers of the catalogue ([catalogue guide](catalogue.md)),
not a list in the program: `credential create --provider NAME` checks the provider in the catalogue
and refuses an unknown one with `invalid_request` on `provider`. A provider that is disabled still
accepts credentials, so a tenant can prepare one before the provider is enabled. A provider cannot be
deleted while a credential references it.

## 8. Validation

When a tenant asks (`validate`), a credential is checked once against the provider before it is
stored. The secret is presented to the default enabled endpoint of the credential's provider, in the way
of the provider's API family: `GET <base URL>/v1/models` with a bearer token for `openai`, and the
equivalent request with `x-api-key` for `anthropic`. The request goes through the egress guard: the
endpoint's class (public or private) decides the allowed scheme and addresses, redirects are not followed,
certificates are verified, and the request goes through `upstream.proxy.url` when it is configured
([gateway guide](gateway.md)). The limit is 10 s. A provider whose family has no validator, or a
provider with no enabled default endpoint, is refused with `invalid_request` on `validate`.

A 2xx answer stores the credential as validated; 401 or 403 returns 422 `credential_rejected`; anything
else, including a timeout, a refusal by the guard or a redirect, returns 502 `validation_unavailable`.
In both failures nothing is stored. The provider's answer is never logged. The log line `credential
validation` carries only the outcome and the status. Self-hosted servers that accept any key answer 2xx
to every secret: for them `validate` proves that the endpoint is reachable, not that the key is right.

## 9. Limits

- Memory: a running gateway holds up to 10 000 opened credentials and 10 000 data keys; a secret
  stays in its memory for the cache lifetime.
- One process (R-5): in v0.1 `serve` runs the administration and the inference plane together, so both
  database users share one memory space. That the admin plane cannot decrypt credentials is enforced by database
  grants today (it does open the values of [pseudonymization](pseudonymization.md)) and becomes a property of the deployment when the roles run apart.
- Erasure and old backups: see section 4 and "Rotating the key". A deletion is complete in the
  database at once and in backups when the versions it recorded are retired and their files destroyed.
- Rotation is manual (a new file and two restarts, or a new version in the key service and a restart); there
  is no automatic rotation, and a data key is never rotated by itself (nothing requires it).
- A key service is a dependency of the data plane and of the start: an outage longer than the data key
  lifetime stops the calls that need an unwrap, and a restart waits for it ([external key
  guide](external-key.md#9-when-the-service-is-slow-or-away)). One key on one service at a time; no
  Kubernetes authentication yet.
- A lost key is not rotation: see section 5.
- The pin rule holds in the request path: a key pinned to a credential of the provider being called
  uses that credential; otherwise the tenant's default for that provider is used; nothing else is tried
  ([gateway guide](gateway.md)).
