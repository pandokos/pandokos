# Tokens from trusted issuers

A workload that already holds a signed token from its identity provider can call a model through
Pandokos with that token as its "API key". This page says when to prefer that to a virtual key, how to
register an identity provider, how a token becomes a service account, what is checked and in which
order, how to choose the audience, what happens when the identity provider is down, how to read a
refusal, what the risk of a bearer token is on an account that administers (section 14) and how to leave the
model of v0.4 (section 15). It applies from sprint 4.1 ([ADR 0045](../adr/0045-trusted-token-issuers.md),
[ADR 0046](../adr/0046-issuer-key-retrieval-and-caching.md)); since sprint 13.2 an issuer is the **organization's**
or the platform's and a token names no tenant ([ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)).
Tokens are accepted on the inference listener; since sprint 4.2 they are accepted on the administration listener too, but only when
the operator sets `tokens.admin_listener` (section 8 and the [sign-in guide](sign-in.md), section 11).

A token can also be **bound to the client certificate** of the workload that holds it (RFC 8705): the identity provider
puts the certificate's thumbprint in the token, and Pandokos accepts the token only on a connection that proves
possession of that certificate. That makes the token sender-constrained: a stolen copy is worth nothing without the
private key. The certificate is never a credential on its own and never changes who the caller is; it is checked after
everything else, only for a token that is bound or whose registration requires binding. See
[certificate-bound tokens](certificate-bound-tokens.md). Virtual keys are never bound.

## 1. Tokens or keys

| | Virtual key | Token of a trusted issuer |
|---|---|---|
| Who holds the secret | Pandokos issues it; you store it | your identity provider issues short-lived ones; the workload fetches them |
| Rotation | create a second key, deploy, revoke the first | none for you: the provider rotates its signing keys |
| Revoking one credential | revoke the key | not possible for one token: delete the mapping, or wait for `exp` (section 9) |
| Needs | nothing | an identity provider whose key set Pandokos can reach |
| Limits per credential | a limit rule can name the key; the limits of its service account and tenant apply too | a limit rule can name the **identity** (`--subject key --key MAPPING_ID`, the ID of its subject mapping); the limits of the mapped service account and of the tenant apply to its tokens as to its keys |
| Scopes, model list, pin to a provider credential | per key | none: the principal is the service account with its roles |

Prefer a token when the workload already runs under an identity (a Kubernetes service account, a CI
system, a company-wide realm) and you do not want a long-lived secret in its configuration. Prefer a
key when there is no identity provider, or when you need a scope list, a model list or a pinned
credential per caller. Both can be used in one tenant, for the same service account.

A subject mapping can be the subject of a limit rule, so that one workload identity is limited apart
from the others that map to the same service account; the rule names the mapping ID, which is what a
token's principal carries as its key ID ([limits guide](limits.md)). Limits of the service account
apply to its tokens too. Deleting a mapping, or a legacy platform issuer, deletes
the limit rules of the mappings it removes, in the same transaction, and each deleted rule leaves a
`limit.delete` audit row in the tenant's log with `cause` `subject_mapping_deleted` or
`platform_issuer_deleted`; an organization issuer is not deleted while a tenant's rule names one of its identities
(`issuer_in_use`, section 13).

## 2. Who registers an issuer, and what a token is mapped onto

Since sprint 13.2 a **tenant registers no issuer**. An issuer belongs to a level:

| | Organization issuer | Platform issuer | Legacy platform issuer (v0.4) |
|---|---|---|---|
| Created by | an organization administrator (`organization_issuer:write`) | a platform administrator (`platform_issuer:write`) | v0.4; no new one can be made |
| Available to | every tenant of the organization | the platform's own programs only | the tenants of its list |
| A token is mapped onto | a service account of a **tenant** of the organization, or of the organization itself | a service account of the **platform** | a service account of a tenant, chosen by the claim named by `tenant_claim` |
| Where it works | tenant accounts: the inference listener (and the administration listener behind `tokens.admin_listener`); accounts of the organization: the administration listener only | the administration listener only, behind `tokens.admin_listener` | the inference listener, and the administration listener for one with platform mappings |

A token carries **no tenant claim**. The tenant is the one that holds the mapping of the token's identity, and an
**identity (an issuer and a subject) is mapped onto at most one service account in the whole organization**, so one
tenant of an organization cannot take the identity of another. A second mapping of the same identity anywhere in the
organization is refused with `409 identity_already_mapped`, which says no more than that. The claim, where the provider
has one, is ignored on an organization issuer; it is read only on a legacy platform issuer (section 15).

An account of the platform or of an organization **never calls a model**: its token on the inference listener is refused
(`account_not_for_inference`), as an organization key is. Such an account acts on the administration listener, with its
roles, and in a tenant only through a support action.

A registration has these members:

| Member | Rule | Default |
|---|---|---|
| `name` | lower case letters, digits and hyphens, at most 63; unique per organization (per installation for the platform's) | required |
| `issuer` | an `https` URL, no query, no fragment, no user information, at most 255 bytes; compared byte for byte with the `iss` claim | required |
| `audience` | 1 to 255 characters; compared byte for byte with the entries of `aud`. There is no way to skip the audience check | required |
| `jwks_uri` | an `https` URL; empty means OpenID Connect discovery under `issuer` | empty |
| `algorithms` | 1 to 10 of `RS256 RS384 RS512 PS256 PS384 PS512 ES256 ES384 ES512 EdDSA` | `RS256`, `ES256` |
| `subject_claim` | the string claim that identifies the caller | `sub` |
| `required_claims` | up to 16 claims, name to string: the token's claim must be that string, or an array of strings that contains it; the stored size is at most 4096 bytes | none |
| `enabled` | a disabled registration refuses every token | `true` |
| `description` | at most 200 characters | empty |
| `tenant_claim` | platform issuers only, optional and **deprecated**: the claim that designates the tenant on a legacy issuer | none |

A claim name is a top-level member of the token's payload, 1 to 64 characters of letters, digits and
`_ . : / -`, matched exactly. There is no path into a nested object. A name that Pandokos itself
checks (`iss`, `aud`, `exp`, `nbf`, `iat`) cannot be a subject, tenant or required claim.

A **subject mapping** says that one subject of one issuer acts as one service account: a tenant maps onto its own
accounts (`subject-mapping create`), an organization onto the accounts of the organization
(`organization-subject-mapping create`), the platform onto platform accounts (`platform-subject-mapping create`). The
subject is compared byte for byte; there are no patterns and no prefixes. A mapping cannot be changed: delete it and
create it again. A token whose subject has no mapping is refused (`subject_not_mapped`). The principal is the service
account, with its roles: authorization, the model check, the vault and the usage record work as for a virtual key; a
token and a key of one account do the same things.

Creating a mapping is a grant: the principal that creates it must hold every permission of the service
account the subject will act as, else `403 escalation_refused` ([roles guide](roles.md#4-the-rule-against-escalation)).
Changing what a registration trusts (issuer, audience, key set, algorithms, subject or required claims)
or enabling it again is a grant to every account mapped under it, guarded the same way; renaming,
describing and disabling it are not. There are no scopes per mapping; to give a token less than an account's administrator role, map it to a
dedicated service account that holds a custom role with only what the workload needs.

An organization registers an issuer once, for all its tenants, and tenants only map. Until `pandokos upgrade complete`
the issuers that tenants registered in v0.4 are **mirrored** into the organization and cannot be changed through v0.5
(`409 upgrade_pending`); see the [upgrade guide](upgrade.md#identity-in-the-upgrade-to-v05).

### Worked example: an organization issuer

The organization `acme-org` runs its own identity provider at `https://idp.acme.example/`, for the workloads of all its
tenants. An organization administrator registers it once:

```
pandokos organization-issuer create --organization acme-org --name acme-idp \
  --issuer https://idp.acme.example/ \
  --audience pandokos.example.com/acme-org

pandokos organization-issuer list --organization acme-org --name acme-idp   # the ID of the registration
```

The tenant `acme` (its administrator, with its own key or session) maps the identity of its workload onto its service
account:

```
pandokos subject-mapping create --tenant acme --issuer <issuer-id> \
  --subject batch --service-account batch-sa
```

The workload asks its provider for a token with the audience `pandokos.example.com/acme-org` and calls:

```
curl https://pandokos.example.com/openai/v1/chat/completions \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"model":"gpt-4o-mini","messages":[{"role":"user","content":"hello"}]}'
```

With the OpenAI SDK the token is the API key:

```python
from openai import OpenAI
client = OpenAI(base_url="https://pandokos.example.com/openai/v1", api_key=os.environ["TOKEN"])
```

With the Anthropic SDK either `api_key` (sent as `X-Api-Key`) or `auth_token` (sent as a bearer)
works, because a token is accepted wherever the API family reads a credential:

```python
from anthropic import Anthropic
client = Anthropic(base_url="https://pandokos.example.com/anthropic", auth_token=os.environ["TOKEN"])
```

A token has a short life. The workload must fetch a new one before `exp`; most SDKs take a fresh
value for each client, so build the client from the current token. If another tenant of the organization maps the same
`batch` subject, it is refused: the identity is `batch`'s only.

An organization's own pipeline maps the same way onto a service account of the organization
(`organization-service-account create --role organization-admin`, then `organization-subject-mapping create`), and
then administers with the token on the administration listener (section 14).

### Worked example: a platform issuer

The platform's own automation signs in with the realm of the operator. The platform administrator registers the issuer,
creates a platform service account and maps the identity onto it:

```
pandokos platform-issuer create --name ops-sso \
  --issuer https://sso.example.com/realms/ops \
  --audience pandokos.example.com/platform --tenant-claim unused

pandokos platform-service-account create --name ops-automation --role platform-admin
pandokos platform-subject-mapping create --issuer <issuer-id> --subject ops-client \
  --service-account ops-automation
```

(`platform-issuer create` still asks for `--tenant-claim`; the API makes it optional and the value is not read on an
issuer that lists no tenant.) The token is used on the administration listener, with `tokens.admin_listener: true`;
it is refused on the inference listener. Use a dedicated audience for the platform issuer and bind its tokens to a
client certificate (section 14). A platform issuer that **lists tenants** is a legacy registration of v0.4
(section 15) and takes no platform mapping.

### Worked example: Authentik

In Authentik a workload is a service account with an app password, and the token comes from the
client-credentials grant of an OAuth2/OpenID provider whose "allowed grant types" include
`client_credentials` (empty by default: every request is then `invalid_grant`). The issuer is per
provider (`https://auth.example.com/application/o/<slug>/`, with the slash), and `aud` is the
provider's client ID, so that is the audience to register:

```
pandokos organization-issuer create --organization acme-org --name authentik \
  --issuer https://auth.example.com/application/o/pandokos/ --audience <client-id>

pandokos subject-mapping create --tenant acme --issuer <issuer-id> \
  --subject batch --service-account batch-sa
```

The workload asks for a token with `client_id`, the service account's `username` and its app password
as `password` (and the `client_secret` of a confidential provider):

```
curl https://auth.example.com/application/o/token/ \
  -d grant_type=client_credentials -d client_id=<client-id> \
  -d username=batch -d password=$APP_PASSWORD -d scope=pandokos
```

With the provider's subject mode set to the user name, `sub` is `batch`. A token needs no claim to name its tenant:
the mapping does. (A legacy platform issuer of v0.4 reads one; section 15.) The setup that is tested
is in `test/idp/authentik-blueprint.yaml`.

## 3. Finding the subject of a workload

The subject is whatever the registration's `subject_claim` holds in a token of the workload. Decode a
token of your own provider on your own machine and read the claim; do not paste a token into a web
page.

```
printf '%s' "$TOKEN" | cut -d. -f2 | tr '_-' '/+' | base64 -d 2>/dev/null; echo
```

Many providers use an opaque `sub` (Keycloak uses a generated UUID per service-account user); the
client ID is then in another claim, and `subject_claim` names it.

| Provider | Suggested `subject_claim` | Notes | Tested |
|---|---|---|---|
| Keycloak 26.8 | `azp` | `sub` is a generated UUID; `azp` and `client_id` carry the client ID; the audience comes from an audience mapper; an organisation can be added by a claim mapper | yes |
| Ory Hydra v26.2 | `sub` (the default) | `sub` equals the client ID; the caller asks for the audience with the `audience` parameter, and a token without one has an empty `aud`, which Pandokos refuses | yes |
| Authentik 2026.8 | `sub` (the default is a hash of the user ID; set the provider's subject mode to the user name to read it) | a workload is a service account; the audience is the provider's client ID and cannot be chosen; the tenant can be added by a scope mapping, which applies only when the caller requests that scope | yes |
| Kubernetes service account tokens | `sub` (`system:serviceaccount:<namespace>:<name>`) | the issuer is the cluster's, the audience is chosen when the token is requested | not tested |
| GitHub Actions | `sub` (repository and ref) or a claim such as `repository` | one issuer is shared by every user of GitHub: see section 5 | not tested |
| Microsoft Entra ID | `azp` or `appid` | version 1 and version 2 tokens differ in issuer and claim names | not tested |
| SPIFFE JWT-SVID | `sub` (the SPIFFE ID) | to Pandokos a JWT-SVID is a token of a registered issuer | not tested |

"Not tested" means that Pandokos has no test against that provider; the rules of section 4 apply to
every provider alike.

## 4. What is checked, in order

The first failure ends the request. The caller always receives the same `401 unauthenticated` in the
shape of the API family, byte for byte the answer to an unknown key; the reason is in the log and, when
the identity or the issuer is known, in the audit log of the tenant, the organization or the platform (section 10).

| # | Check | Reason on failure |
|---|---|---|
| 1 | At most `tokens.max_token_bytes`; three segments of unpadded base64url; header and payload are JSON objects without duplicate member names; the signature segment is in canonical base64url | `malformed` |
| 2 | The header's `alg` is on the product's list of ten asymmetric algorithms (`none` and every `HS*` are refused); no `crit` member. `jwk`, `jku`, `x5c` and `x5u` are never read | `algorithm_not_allowed` |
| 3 | The unverified `iss` and `aud` select exactly one registration. A token whose audiences match two registrations is refused | `unknown_issuer`, `ambiguous_audience` |
| 4 | The registration is enabled and its `algorithms` include `alg` | `issuer_disabled`, `algorithm_not_allowed` |
| 5 | A verification key of the issuer: the key whose `kid` equals the header's (without a header `kid`, the only usable key for the algorithm). Keys are public, `use` absent or `sig`, `alg` absent or equal, and fit the algorithm: RSA of 2048 to 8192 bits for `RS*` and `PS*`, P-256, P-384 and P-521 for `ES256`, `ES384` and `ES512`, Ed25519 for `EdDSA` | `unknown_signing_key`; keys not obtainable: 503 (section 7) |
| 6 | The signature, with exactly the algorithm of the header | `bad_signature` |
| 7 | `iss` equals the registration's issuer; `aud` contains its audience | `issuer_mismatch`, `wrong_audience` |
| 8 | `exp` is a number and now is before `exp` plus `tokens.clock_skew`; `nbf`, when present, is not after now plus the skew; `iat`, when present, is not after now plus the skew | `expired`, `not_yet_valid` |
| 9 | The lifetime, `exp` minus `iat` (without `iat`: `exp` minus now), is at most `tokens.max_lifetime` | `lifetime_too_long` |
| 10 | Every member of `required_claims` | `required_claim_missing` |
| 11 | The subject claim is a string of 1 to 255 characters without control characters | `subject_missing` |
| 12 | **Legacy platform issuer only** (section 15): the tenant claim is a non-empty string of at most 255 characters without control characters, and designates a listed tenant. An organization issuer reads no tenant claim | `tenant_claim_missing`, `tenant_not_listed` |
| 13 | The identity (issuer and subject) is mapped onto an account: of a tenant of the organization, of the organization (administration listener), of the platform (platform issuer, administration listener) or, for a legacy issuer, of the listed tenant. An account of the platform or of an organization on the inference listener is refused here | `unknown_issuer`, `tenant_not_listed`, `subject_not_mapped`, `account_not_for_inference` |
| 14 | The service account is active and within its validity dates (an account of the platform or of an organization: enabled) | `service_account_disabled`, `service_account_not_valid` |
| 15 | Certificate binding, last, so that every failure names the tenant and the subject. The `cnf` claim: absent, or an object without `x5t#S256`, is an unbound token, accepted unless the registration requires binding; an object whose `x5t#S256` is not 43 characters of unpadded base64url that decode to 32 bytes, or a `cnf` that is not an object, is refused. A bound token needs a client certificate on the connection, whose SHA-256 thumbprint equals `x5t#S256`, which is valid now, and which chains to one of the registration's certificate authorities for client authentication | `certificate_binding_required`, `certificate_missing`, `certificate_mismatch`, `certificate_expired`, `certificate_untrusted`; `malformed` for a `cnf` that cannot be read |

The signature is checked on every request; no token, and no digest of one, is stored. Nothing read from
a token is logged, audited or cached before the signature has been verified, except that `iss` and
`aud` select the registration whose keys then verify the token. Numeric claims must be JSON numbers; a
number given as a string fails its check. A suspended tenant is not an authentication failure: the
call is refused with `tenant_suspended`, as for a key.

## 5. Choosing the audience

The pair (`issuer`, `audience`) is unique in the whole installation, over every kind of registration
(organization and platform). A second registration with a taken pair is refused with `409 conflict`, and the answer
does not say who holds it. This is what lets several organizations trust one issuer: a token selects the registration
whose audience it carries, so the audience is what tells their tokens apart. Within one organization the
tenants share its registrations, and the identity (not the audience) tells their tokens apart: one identity is mapped
onto one account in the organization.

**Requirement.** Whenever an issuer is shared, that is, whenever more than one organization may register it
(a company-wide realm, a cloud provider's workload identity, GitHub Actions), the audience must name
the installation and the organization, for example `pandokos.example.com/acme-org`, and the workloads must
request exactly that audience. Never register a generic audience such as `api` or the name of the
issuer's own client. A platform issuer uses an audience that names the installation and the platform
(`pandokos.example.com/platform`).

**The residual case.** An organization that registers an audience is protected from other organizations only
because nobody else can register the same pair. If the workloads of organization A present tokens whose
audience A has not registered, or no longer registers, and organization B registers that pair (and maps the
subject to one of its own service accounts), those calls run as B's service account, with B's provider
credential and B's budget. Pandokos cannot prevent this: the token is valid for that pair. Two habits
close it. Request an audience that names the organization, so B has no reason to guess it. And stop the
workloads, or change their audience, before deleting or changing a registration, so that no token is
in flight for a pair that becomes free.

**Timing.** A refusal before the signature check is faster than one after it. A caller can learn from
the time of a refusal that an (`issuer`, `audience`) pair is registered somewhere. An organization
administrator can learn the same from a `409`. Timing is not equalised.

## 6. Where the keys come from

The gateway, and only the gateway, fetches an issuer's documents; the administration API never does,
so registering an issuer checks nothing about it. A wrong URL shows at the first token.

- With an explicit `jwks_uri`, that URL. Otherwise `<issuer>/.well-known/openid-configuration` (one
  trailing `/` of the issuer removed), whose `issuer` member must equal the registered issuer byte for
  byte and whose `jwks_uri` must be an `https` URL without user information.
- Through the egress guard ([gateway guide](gateway.md), section 6): `https` only, certificates
  verified against the system roots and `upstream.tls.ca_file`, no redirect followed, the proxy of
  `upstream.proxy.url` for public addresses, the same forbidden addresses as for providers.
- Limits: 5 s for one exchange (`tokens.jwks.fetch_timeout`), 64 KiB for a discovery document, 256 KiB
  for a key set, status 200 only, at most 32 usable keys kept. A key set member that cannot be parsed
  is skipped, not an error; an encryption key (`use: enc`) is dropped.

### Private hosts and the proxy

An issuer whose host resolves to a private address (an identity provider inside your network) is
refused as `blocked`, like a private provider endpoint without the `private` declaration. The
operator, not a tenant, allows it: list the host name in `tokens.private_hosts` (lower-case DNS names,
no address literals, no wildcards, at most 32). The private transport is used for each URL (discovery
document, key set) whose host is listed, so list the host of both. The transport stays `https`-only and addresses that are forbidden stay unreachable. Because the
list widens what tenant administrators can make the gateway fetch, `serve` warns at start naming the
hosts. Public issuers use the proxy of `upstream.proxy.url` when it is set; listed private hosts
always connect directly.

## 7. When the identity provider is down

Keys are fetched when the first token of a source arrives, then refreshed in the background every
`tokens.jwks.refresh_interval` (15 minutes), the next use after that being served from the keys in
memory. A token with an unknown `kid` causes one fetch, at most one per source every
`tokens.jwks.min_refetch_interval` (10 seconds), so a provider that rotates its keys is followed within
that time and a flow of forged tokens cannot flood it. Cache headers of the issuer are not read.

If the provider stops answering, calls keep verifying with the keys in memory for up to
`tokens.jwks.max_stale` (6 hours) after the last successful fetch. After that, and for a source whose
keys were never obtained, a call is answered `503 unavailable` with `Retry-After: 5`, never `401`:
the credential could not be verified, which says nothing about it, and nothing is forwarded. A
database that cannot answer produces the same 503. The log line is `issuer keys not fetched` with the
issuer (an address literal appears as `(address)`) and one class: `blocked`, `timeout`, `status`,
`too_large`, `invalid_document`, `issuer_mismatch`, `no_usable_key` or `network`.

A key the provider withdraws stops being trusted within `refresh_interval`, or `max_stale` while the
provider cannot be reached. Raise `max_stale` only if you accept that.

## 8. Configuration

| Key | Default | Meaning |
|---|---|---|
| `tokens.enabled` | `true` | `false`: every credential that is not a virtual key is `malformed` and no issuer is ever contacted |
| `tokens.max_token_bytes` | `8192` | largest token; at most half of `listeners.inference.max_header_bytes` |
| `tokens.clock_skew` | `60s` | tolerance on `exp`, `nbf` and `iat` |
| `tokens.max_lifetime` | `24h` | longest `exp` minus `iat` accepted |
| `tokens.private_hosts` | none | hosts allowed to resolve to private addresses |
| `tokens.jwks.fetch_timeout` | `5s` | one exchange with an issuer |
| `tokens.jwks.refresh_interval` | `15m` | background refresh of a key set |
| `tokens.jwks.min_refetch_interval` | `10s` | shortest time between fetches caused by an unknown `kid` |
| `tokens.jwks.max_stale` | `6h` | use of a key set after its last successful fetch |
| `tokens.admin_listener` | `false` | accept tokens on the administration listener too, as service accounts only (of a tenant, of an organization or of the platform); needs `tokens.enabled` |

The keys that let certificate-bound tokens be accepted are `listeners.inference.tls.request_client_certificate` and, since
sprint 13.2, `listeners.admin.tls.request_client_certificate` (both default `false`): the listener then asks callers
for a client certificate and requires none. Each needs the listener's own certificate and key; the administration one
also needs `tokens.admin_listener`. See [certificate-bound tokens](certificate-bound-tokens.md).

Bounds and the warnings are in the [configuration reference](configuration.md). Without a
registration nothing is accepted and nothing is fetched, so the default `true` costs nothing.

## 9. How fast a change takes effect

See also the [revocation table](keys.md#how-fast-a-revocation-takes-effect).

| Change | Inference listener |
|---|---|
| A mapping is deleted; a registration is disabled, changed or deleted; a tenant leaves the list of a legacy platform issuer; a service account (of a tenant, of an organization or of the platform) is disabled or loses a role | at once where notifications arrive, at most `cache.principal_ttl` otherwise |
| A token expires | at `exp` plus `tokens.clock_skew` |
| The provider withdraws a signing key | at most `tokens.jwks.refresh_interval`; at most `tokens.jwks.max_stale` while it cannot be reached |
| One token is to be revoked before `exp` | not possible: there is no revocation list. Delete the mapping, or wait |

A token is a bearer credential: whoever holds it can use it until `exp` (SEC-02). Serve the listener
with TLS, ask the provider for short lifetimes, and use `tokens.max_lifetime` to refuse long ones. A token bound to a
client certificate is the sender-constrained alternative ([certificate-bound tokens](certificate-bound-tokens.md)); DPoP
is not built.

## 10. Logs, audit and usage

- A failure is logged as `authentication failed` (warn) with `listener`, `request_id`, `reason` and,
  when known, `issuer_id`, `issuer_scope` (`organization`, `platform`), `tenant_id`, `audited`; `subject` only after check 11.
  Never the token, a segment of it, its header, a claim that was not verified, or the body of an
  issuer's document. Key retrieval logs name the issuer, not the registration ID.
- A failure is written where the identity belongs, as `auth.failure` with `resource_type` `token_issuer`, `resource_id`
  the registration's ID and `detail` `reason`, `listener`, `issuer_scope` (`tenant`-bound rows keep the scope of the
  issuer: `organization` or `platform`), and `subject` after check 11: in the **tenant's** audit log when the mapping
  names a tenant, in the **organization's** log when the issuer is an organization's and the identity is no tenant's (an
  unmapped subject, an account of the organization, an account refused on the inference listener), and in the
  **platform's** log for a platform issuer on the administration listener. It is bounded: at most one row per
  registration, reason and subject in ten minutes, 60 a minute per instance. Failures at checks 1 to 3
  name no registration and are logged only. A platform issuer is audited only for a verified subject, and a failure of
  a legacy issuer before its tenant is known (check 12) is logged with `issuer_id` and not audited.
- Changes are audited: `organization_issuer.create|update|delete` and `organization_subject_mapping.create|delete` in
  the organization's log, `subject_mapping.create|delete` in the tenant's, `platform_issuer.create|update|delete|tenant_remove|convert`
  and `platform_subject_mapping.create|delete` in the platform log. The deletion of a mapping, or of a legacy platform
  issuer, also writes one `limit.delete` row per limit rule that named the mapping (section 13).
- A successful call is recorded with `principal_kind` `token`, `principal_id` the service account and
  `key_id` the ID of the mapping ([usage guide](usage.md)), and `certificate_bound` (`true` or `false`); the `request`
  log line carries `issuer_id`.
- A failure of step 15 is audited like the others, with the registration and the subject; no thumbprint, name or
  authority of a certificate is in the log, the audit row, a metric or a trace. The metric
  `pandokos.authn.attempts` carries `pandokos.authn.binding` (`certificate` or `none`) on accepted tokens, so that the
  share of unbound tokens can be seen before a registration is made to require binding.

## 11. What is not there

A subject mapping can be the subject of a limit rule, named by its ID, like a virtual key ([limits guide](limits.md)); limits of the service account apply to tokens too.

- Introspection, revocation of one token, replay tracking by `jti`, opaque tokens, encrypted tokens.
- Patterns, prefixes or expressions for subjects: a mapping is an exact match.
- Scopes, model lists or pins per mapping: a token principal has every permission of the service
  account's roles and the tenant's default credential of the provider.
- A token that acts as a user: on the administration listener (`tokens.admin_listener`, off by default) a token
  maps to a service account (of a tenant, of an organization or of the platform) with its roles and never to a user;
  people sign in with a session ([sign-in guide](sign-in.md)).
- A tenant that registers an issuer: only the organization does (section 2).
- A check of a registration or a token from the API.
- Sender-constrained tokens other than certificate-bound ones (DPoP), and the binding of virtual keys
  ([certificate-bound tokens](certificate-bound-tokens.md), section 9).

## 12. Troubleshooting

Find the `reason` in the log line `authentication failed` (or in the audit log of the tenant, the organization or the platform, when it is known).

| Reason | What it means and what to do |
|---|---|
| `malformed` | not a token (three base64url segments), larger than `tokens.max_token_bytes`, tokens disabled, or a non-canonical encoding. Check that the whole token is sent, with no quotes or line breaks |
| `algorithm_not_allowed` | the token's `alg` is not on the registration's list (default `RS256`, `ES256`). Add it with `--algorithm` if the provider signs with it |
| `unknown_issuer` | no registration has this `iss` and one of the token's audiences. Compare both byte for byte (a trailing slash counts), and check that the registration still exists |
| `ambiguous_audience` | the token carries audiences that select two registrations. Request one audience |
| `issuer_disabled` | the registration has `enabled: false` |
| `unknown_signing_key` | the key set has no usable key for the token's `kid` and algorithm, or the provider rotated and `min_refetch_interval` has not passed. Retry after ten seconds; check the key set's algorithms and sizes |
| `bad_signature` | the signature does not verify with the issuer's key |
| `issuer_mismatch`, `wrong_audience` | `iss` or `aud` differs from the registration after the signature verified |
| `expired`, `not_yet_valid` | check the workload's clock and `tokens.clock_skew` |
| `lifetime_too_long` | the provider issues tokens that live longer than `tokens.max_lifetime`: shorten them there |
| `required_claim_missing` | a claim of `required_claims` is absent or different |
| `subject_missing` | the subject claim is absent, not a string, empty, longer than 255 characters or holds control characters. Check `subject_claim` |
| `tenant_claim_missing` | a legacy platform issuer (section 15): the tenant claim is absent, not a string, empty or holds control characters |
| `tenant_not_listed` | the claim value designates no tenant of the list. Use the listed `claim_value`, not the tenant name |
| `subject_not_mapped` | the identity (issuer and subject) is mapped nowhere. A tenant maps it onto its own account (`subject-mapping create`); another tenant of the organization may hold it already: an identity is mapped once per organization |
| `account_not_for_inference` | the identity is an account of the platform or of an organization, which never calls a model; use a virtual key or a token mapped onto a service account of a tenant |
| `tenant_not_pinned` | the cell is pinned to one organization (see the cells guide) and the token is of a tenant of another: send it to the cell of its organization |
| `service_account_disabled`, `service_account_not_valid` | the mapped service account is disabled or outside its validity dates |
| `certificate_binding_required`, `certificate_missing`, `certificate_mismatch`, `certificate_expired`, `certificate_untrusted` | the binding of the token to a client certificate failed; see the [guide](certificate-bound-tokens.md#8-troubleshooting) |
| 503 `unavailable` | the issuer's keys cannot be obtained, or the database cannot answer; see the log line `issuer keys not fetched` and its `class` (`blocked` for a private host that is not in `tokens.private_hosts`) |

## 13. Deleting a registration

Stop the workloads that use it first, or switch them to another audience (section 5, residual case).
Deleting a registration deletes its subject mappings: an **organization issuer** deletes those of the organization and of
every one of its tenants (the audit row, in the organization's log, records in `mappings_deleted` how many, counted
by a database function that returns only the number). `enabled: false` is the reversible switch and keeps the mappings.

**An organization issuer is not deleted while a tenant holds limit rules on identities of it.** The answer is
`409 issuer_in_use` ("tenants hold limit rules on identities of this issuer") and nothing is deleted: an organization does
not silently delete another scope's rules. Ask the tenants to delete those rules (`pandokos limit list --tenant T
--subject key`), or delete the mapping in the tenant, then retry.

**Limit rules go with a tenant's own mapping.** A limit rule that names a mapping cannot outlive it. Deleting a
mapping (`DELETE .../subject-mappings/{id}`) or a legacy platform issuer deletes the
rules of every mapping it removes, in the same transaction and under the tenant's rule lock, so no rule
can be created for a mapping that is going away. Each rule leaves one `limit.delete` row in the audit
log of its tenant, with the actor that deleted the mapping, the
request ID, the `reason` when one was given, every field of the rule, and in `detail` the `cause`
(`subject_mapping_deleted` or `platform_issuer_deleted`) and the `cause_id` (the
mapping or the registration). The audit row of the deletion itself gains `limit_rules_deleted`, the
number of rules. The responses do not change. Disabling a registration or a service account deletes no
rule: the rules wait. To keep a rule, do not delete the mapping; list the rules first with
`pandokos limit list --tenant T --subject key` and read `subject_id`.

## 14. Bearer tokens on platform and organization accounts

A token of a service account that **administers** (the platform's, an organization's) is more valuable than a token of a
tenant's workload: whoever holds one can act with the roles of the account until `exp`, and no token can be revoked
before it. An account of the platform holds the administrator role of the installation. Weigh this before you map an
identity onto one.

- Use the shortest lifetimes the provider offers and set `tokens.max_lifetime` low.
- **Bind the tokens to a client certificate** ([certificate-bound tokens](certificate-bound-tokens.md)) and set
  `require_certificate_binding` on every issuer that maps platform or organization accounts: a stolen copy is then worth
  nothing without the private key. The provider that is tested for it is Keycloak 26.8 (`test/idp`).
- For a bound token to be accepted on the administration listener, set
  `listeners.admin.tls.request_client_certificate: true` (it needs TLS on the listener and `tokens.admin_listener`). The
  listener then **requests** a certificate and requires none; it proves possession for a bound token only and is
  never a credential on its own. Without the key a bound token is refused there (`certificate_missing`), and an issuer
  that requires binding is refused too.
- Use a dedicated issuer or audience, a dedicated service account with only the roles the automation needs (give the roles the account needs and no more), and keep the mapping count small.
- Keep the administration listener on a private network. To remove one identity at once, **delete its mapping or
  disable the account**: a key of the account stops with it. Before `pandokos upgrade complete`, v0.5 refuses to
  disable a platform service account (`upgrade_pending`): revoke its keys and delete its mappings instead.

## 15. The model of v0.4, and how to leave it

In v0.4 a **platform** issuer served several tenants and named the tenant by a claim of the token. Since sprint 13.2 that
is a *legacy* registration: it still works as it did, on the path of v0.4, until you convert it, and it is **refused from
v1.0.0**. `pandokos upgrade complete` converts the platform issuers that list the tenants of one organization; a
legacy issuer that remains lists tenants of several organizations, maps one identity in several tenants, or holds
platform mappings (the reasons are in the [upgrade guide](upgrade.md#identity-in-the-upgrade-to-v05)).

- **See what remains**: `pandokos upgrade status`, `pandokos platform-issuer legacy` (`GET /v1/identity/legacy`), the gauge
  M80 `pandokos_identity_legacy{kind}`, and the log line `legacy identity remains`. The counter M81
  `pandokos_authn_legacy_tokens_total` counts the tokens a legacy path served, so you know whether anything still uses it.
- **Leave it**: for each legacy issuer, remove tenants from its list (`pandokos platform-issuer remove-tenant ISSUER
  TENANT`) until one organization's remain, then `pandokos platform-issuer convert ISSUER`; or have each organization register an
  issuer with its own audience and map its identities (`organization-issuer create`, `subject-mapping create`), then delete the
  platform issuer. No tenant can be added to a platform issuer's list, and a platform mapping cannot be created on an issuer
  that still lists tenants (`409 issuer_legacy`).
- The tenant claim of a platform issuer (`tenant_claim`) is optional and deprecated; it is not read on any other issuer.
- `GET /v1/tenants/{tenant}/platform-issuers` (`token-issuer platform`) is deprecated with the legacy model and is removed in v1.0.0.
