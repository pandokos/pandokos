# Connections of the credential broker

A **connection** is a tenant's definition of an external API: where it is, how a credential is presented to it and which
service accounts may use it. The `credential-broker` module keeps the credential of each connection sealed, so that a
program can reach the API without holding it. The reasons for the rules of this page are in
[ADR 0098](../adr/0098-connections-of-the-credential-broker.md) and, for the call,
[ADR 0099](../adr/0099-the-brokered-call.md), for a credential that expires,
[ADR 0100](../adr/0100-credentials-that-renew-themselves.md), and for the records, the export and the oversight,
[ADR 0101](../adr/0101-records-export-and-oversight-of-connections.md). If you are writing the program that calls
through connections, or the back office that sets them up, start from the
[guide for integrators](connections-integration.md).

A program calls the external API through Pandokos ([section 10](#10-calling-through-a-connection)). Brokered calls are
**off by default**: with `credential-broker.call.enabled` false, connections and their credentials are managed as
described here, and every call answers 404.

## 1. A connection

| Member | Meaning |
|---|---|
| `name` | Unique in the tenant, never changes: 1 to 63 lower-case letters, digits and hyphens, no hyphen at either end. The connection is addressed by it |
| `description` | Up to 500 characters |
| `base_url` | The base address of the API, `https://host[:port][/path]`; of a connection of an application, read only: the application's |
| `private` | The address is in a private network (section 6); `false` by default |
| `scheme` | How the credential is obtained and presented (sections 2 to 2c) |
| `enabled` | `true` by default |
| `access` | The service accounts the connection admits (section 5); nobody by default |
| `credential` | Read only, absent while none is stored: `fingerprint`, `hint`, `key_version`, `written_at` |
| `grant` | Read only, of a connection whose token Pandokos obtains, once it has one (sections 2a and 2c) |
| `status` | Read only (section 3) |
| `stopped` | Read only, present while the platform or the organization has stopped the connection: `by`, `reason`, `at` ([section 5b](#5b-oversight-by-the-platform-and-by-an-organization)) |

The base address is stored in one canonical form: scheme and host in lower case, no trailing slash, at most 2048
printable ASCII characters (an internationalized name in its ASCII form). User information, a query, a fragment, a
space, a backslash, percent-encoding and the path segments `.` and `..` are refused. `http` is accepted only for a
private connection. The host is an address literal or a name whose labels are neither empty nor start or end with a
hyphen (no trailing dot), and whose last label is not a number: spellings such as `127.1`, `0x7f.1` or `2130706433`,
which resolvers read as addresses, are refused. No name is resolved when the connection is written, and no error quotes
the address.

```sh
pandokos connection create crm --tenant acme --base-url https://crm.example.com/api --scheme bearer
pandokos connection set-credential crm --tenant acme --secret-file crm.secret
pandokos connection get crm --tenant acme
```

The commands are `pandokos connection list|get|create|update|delete|set-credential|revoke-credential`; the operations are
in the [administration API reference](../reference/admin-api.md#connections). The credential is read from a file, never
from an argument.

## 2. Schemes

There are five. Three present a static secret as it is; the other two present a token that expires, obtained with the
tenant's own client ([section 2a](#2a-client-credentials-a-token-that-expires)) or with the consent of a person
through an application of the tenant's organization ([sections 2b](#2b-oauth-applications-of-an-organization) and
[2c](#2c-a-persons-consent)). None puts a credential in the query string or in the body
of a call to the API.

| `scheme.type` | Other member | The secret is | Presented as |
|---|---|---|---|
| `api_key_header` | `header_name` | the whole value of the header | `<header_name>: <secret>` |
| `bearer` | none | the token | `Authorization: Bearer <secret>` |
| `basic` | `username` (not a secret) | the password | `Authorization: Basic` with `base64(username:secret)` |
| `oauth2_client_credentials` | `token_url`, `client_id`, `client_auth`, `scopes` | the client secret | `Authorization: Bearer <access token>`, obtained by Pandokos |
| `oauth2_authorization_code` | `application` (and no `base_url`, no `private: true`) | none of the connection: the application's | `Authorization: Bearer <access token>`, obtained with a person's consent |

A member that does not belong to the scheme is refused.

```sh
pandokos connection create search --tenant acme --base-url https://search.example.com \
  --scheme api_key_header --header-name x-api-key
pandokos connection create crm --tenant acme --base-url https://crm.example.com/api --scheme bearer
pandokos connection create billing --tenant acme --base-url https://billing.example.com \
  --scheme basic --username <user-name>
```

- **`header_name`** is stored in lower case: 1 to 64 letters, digits and hyphens, not starting with a hyphen. Refused:
  `host`, `content-length`, `content-type`, `content-encoding`, `transfer-encoding`, `connection`, `keep-alive`, `te`,
  `trailer`, `upgrade`, `expect`, `cookie`, `set-cookie`, `forwarded`, `via` and every name that starts with `proxy-`,
  `sec-`, `x-forwarded-` or `x-pandokos-`. `authorization` is allowed, for an API that wants another word than `Bearer`:
  the secret is then the whole value.
- **`username`**: 1 to 255 characters, no colon, no control character.
- **`secret`**: 1 to 8192 bytes. For `api_key_header` and `bearer`, printable ASCII with no space at either end; for
  `basic`, UTF-8 without control characters. An error names the rule, never the value.

## 2a. Client credentials: a token that expires

For an API that accepts an access token of the OAuth 2.0 client-credentials grant. The client is **the tenant's own**:
its identifier and secret are the whole credential. Pandokos asks the token endpoint, keeps the token sealed, presents
it and renews it; the program that calls sees none of this.

| Member of `scheme` | Meaning |
|---|---|
| `token_url` | The token endpoint, `https://host[:port][/path]`; `http` only for a private connection. As `base_url`, but a trailing slash is kept |
| `client_id` | 1 to 512 printable ASCII characters. Not a secret: it is shown and audited |
| `client_auth` | `basic` (default: the identifier and secret, form-encoded, in `Authorization: Basic`) or `post` (both in the body). Never both |
| `scopes` | Up to 64 values of 1 to 255 printable ASCII characters without space, quote or backslash, none repeated. Their order says nothing. Empty: no `scope` is sent |

The secret, 1 to 8192 printable ASCII characters with no space at either end, is written as any credential
([section 4](#4-the-credential)).

```sh
pandokos connection create erp --tenant acme --base-url https://erp.example.com/api \
  --scheme oauth2_client_credentials --token-url https://login.example.com/oauth2/token \
  --client-id <client-id> --client-auth basic --scope invoices:read --scope invoices:write
pandokos connection set-credential erp --tenant acme --secret-file erp.secret
pandokos connection update erp --tenant acme --service-account erp-agent
```

On the command line an `update` that changes any member of the scheme gives the whole scheme again, `--scheme` included.

The token address is reached as the base address is: public addresses, through `upstream.proxy.url` when set, or the
listed networks for a private connection ([section 6](#6-private-addresses)). No redirect is followed. The answer must be
one JSON object of at most 64 KiB with an `access_token` and, when it has a `token_type`, `bearer`.

### When a token is asked for

Only when a call needs it: a connection that nobody calls is not renewed, and a connection just given its secret asks
for its first token at the first call. A token is renewed when 60 seconds of its life are left, or half its life when it
is shorter than two minutes. One renewal runs at a time for a connection, in one instance and across instances: while
the stored token is still valid the other calls use it, and with none valid they wait for the renewal. One request
takes at most `credential-broker.oauth.token_timeout` (10 s by default; [configuration](configuration.md)).

A token without a usable `expires_in` is used until the API refuses it.

**A `401` of the API** is returned to the caller as it is; Pandokos sends nothing twice. When the token was obtained at
least 60 seconds earlier, it is marked and a following call renews it first. So **a program may send its call again,
once, after a `401`**. A younger token is not marked, so an API that answers `401`
for another reason does not cause a token request at every call. Another instance may still present the old token until
its cache ends (`cache.credential_ttl`) or until it gets a `401` for it in turn.

### The grant

`connection get` shows, once a token was asked for:

| Member of `grant` | Meaning |
|---|---|
| `renewable` | Pandokos can obtain another token |
| `scopes` | What the provider said it granted; those asked for when it said nothing |
| `renewed_at` | When the stored token was obtained |
| `access_token_expires_at` | When it ends, or ended; absent when the provider gave no lifetime |
| `failure` | `class`, `at`, `retry_at`: the last request failed; absent after a success |

### When a renewal fails

The status is `renewal_failing` until a request succeeds. A stored token that is still valid keeps serving; with none,
a call is answered `502` with `renewal_failed` and `Retry-After`. After a failure no instance asks again for 5 s,
doubled at each further failure, at most 5 minutes. **Writing the client secret again clears the failure**, so the next
call asks at once; a request still in flight with the old secret records and stores nothing.

A key service that does not open the client secret is not a failed renewal: the call is answered `503 unavailable`,
as any call during such an outage, and neither the status nor `grant.failure` changes.

| `grant.failure.class` | What happened | What to do |
|---|---|---|
| `invalid_client` | The provider does not accept the client (`401`, `invalid_client` or `unauthorized_client`) | Check `client_id`, `client_auth` and the secret at the provider; write the secret again |
| `refused` | Another `4xx`, or a `200` with an error | Check the scopes and what the provider allows the client |
| `status` | `429`, `5xx`, a redirect or another status | Wait; check `token_url` if it persists |
| `unreachable` | No connection, a TLS failure or no answer in time | Check the address and the network; the operator's log has the request ID |
| `answer` | The answer is not a usable token | Check that `token_url` is the token endpoint |
| `egress` | The address resolves to one the connection may not reach | [Section 6](#6-private-addresses); the operator's line `egress blocked` |

### The event

When the failure becomes `invalid_client`, `refused`, `invalid_grant` or `expired` (the last two ask for a new
consent, section 2c), the event `io.pandokos.connection.renewal_failed.v1` is written
in the tenant's log: each time the recorded class changes to one of these, so not at each retry, and again after a
success and a new refusal ([event reference](../reference/events.md)). Its data says the `grant`, the `application` when
there is one, and `consent_required`. The other classes usually
pass by themselves and write none. A destination that names no type receives it with the others; to receive it alone:

```sh
pandokos event-destination create renewals --tenant acme --url https://ops.example.com/events \
  --event-type io.pandokos.connection.renewal_failed.v1
```

## 2b. OAuth applications of an organization

For an API where **a person** of the tenant consents once and Pandokos keeps the refresh token (the authorization-code
grant with PKCE). The client is registered at the external service by the tenant's **organization**, which registers it
in Pandokos as an **application**. An application holds everything that is the same for every tenant; a tenant
chooses one and sets nothing of it.

**One application is one API, with one set of scopes, for every tenant of the organization.** Register one for each
service, endpoint or set of scopes. **Every tenant of the organization sees its name and may use it**; there is no
application for some tenants only. A customer with its own registration at the provider is an organization of its own.

| Member | Meaning |
|---|---|
| `name` | In the path; the form of a connection's name; never changes |
| `description` | Up to 500 characters |
| `base_url` | The base address of the API, `https`, public. One for each application |
| `authorization_url` | Where the person's browser is sent. Pandokos never dials it |
| `token_url` | The token endpoint, `https`, public |
| `revocation_url` | Optional: the revocation endpoint (RFC 7009), `https`, public |
| `client_id` | 1 to 512 printable ASCII characters |
| `client_secret` | Write only, 1 to 8192 printable ASCII characters with no space at either end; never returned (the view has `secret_set_at`) |
| `client_auth` | `basic` (default) or `post`, as in section 2a |
| `scopes` | As in section 2a: a set |
| `authorization_params` | Up to 16 extra parameters of the authorization address (`access_type`, `prompt`, …). Names `^[a-z][a-z0-9_.]{0,63}$`, values 1 to 255 printable ASCII. Refused, in any letter case: `response_type`, `client_id`, `redirect_uri`, `scope`, `state`, `code_challenge`, `code_challenge_method`, `response_mode`, `request`, `request_uri`, `nonce`, `client_secret`, `code`, `code_verifier`, `grant_type`, `refresh_token` |
| `enabled` | `true` by default |
| `client_refused_at` | Read only: when the provider last refused the client (below) |

```sh
pandokos organization oauth-application set acme-org crm-app \
  --base-url https://api.example.com/v1 \
  --authorization-url https://login.example.com/oauth2/authorize \
  --token-url https://login.example.com/oauth2/token \
  --revocation-url https://login.example.com/oauth2/revoke \
  --client-id <client-id> --client-secret-file app.secret \
  --scope contacts.read --param prompt=consent
pandokos organization oauth-application list acme-org
```

The commands are `pandokos organization oauth-application list|get|set|delete`; the operations are in the
[administration API reference](../reference/admin-api.md#connections). They need
`organization_oauth_application:read` (the organization's administrator and auditor) or
`organization_oauth_application:write` (the administrator); no platform or tenant account reaches them. A `set`
replaces the whole application: a member left out takes its default, but the secret is kept. Until
`pandokos upgrade complete` was run, `set` answers `409 upgrade_pending`.

**The redirect address to register at the provider** is `<credential-broker.oauth.public_origin>/-/oauth/callback`
([configuration](configuration.md)): one address for the installation, registered once for each application. Ask the
operator for it.

**Parameters for a refresh token.** Some providers give a refresh token only when asked for it, or only at the first
consent unless the consent is asked again. Put in `authorization_params` (or in `scopes`) what makes your provider
give one **at every consent**: without it a connection works until its first access token ends and then needs a new
consent.

### What a change ends

**A change of `base_url`, `authorization_url`, `token_url`, `revocation_url`, `client_id` or `scopes` ends every
consent given through the application, in every tenant**, at once and without asking: each connection becomes
`consent_required` and a person has to consent again. The answer and the audit record say `consents_voided: true`.
Make such a change knowing that. The same scopes in another order change nothing.

A change of `token_url`, `revocation_url` or `client_id` also needs `client_secret` again, so that whoever can write an
application cannot send a stored secret to an address of their choosing.

Changing `client_secret`, `client_auth`, `authorization_params`, `description` or `enabled` keeps the consents. To
**rotate the secret**, set the application again with `--client-secret-file` (with every other member as it is): the
next token request uses the new one. A refusal of a request that was in flight with the old one records nothing.

### Disabling, deleting, a refused client

- **`--disabled` is the stop.** No consent starts, no token is asked for and no call passes, within seconds
  (`cache.credential_ttl` at most); the connections read `no_credential`. The consents are kept: enabling restores
  them.
- **Deleting is refused** (`409 invalid_state`) while a connection of any tenant names the application; the answer names
  no tenant. Disable it instead.
- **`client_refused_at`** is set when the provider answers that it does not accept the client (`invalid_client`) to a
  renewal, an exchange or a revocation, and cleared by the next renewal or consent that succeeds. It is the
  organization's to repair: check `client_id`, `client_auth` and the secret.
- **The revocation address** decides whether revoking a consent in Pandokos is told to the provider
  ([section 2c](#revoking-a-consent)). Some providers end, with one revocation, **every** consent that the same person
  gave to the application, in this tenant and in others. Leave `revocation_url` out if that is not acceptable.
- **What a tenant can do with the application**: ask anybody to consent under the organization's name to its scopes,
  and, by revoking, end at such a provider the person's other consents. Every consent is in the tenant's audit log;
  `enabled` is the stop. A tenant cannot receive a token: the destination of the calls is the application's.
- **The operator** publishes to browsers `/-/oauth/callback` of the inference listener, and nothing else under `/-/`:
  `/-/connections/…` is for programs ([section 10](#10-calling-through-a-connection)). After a move of the organization to
  another cell the redirect address is the destination's: register it at the provider before the next consent
  ([move guide](organization-move.md)).

## 2c. A person's consent

A connection of type `oauth2_authorization_code` names an application and holds nothing else of where or how:

```sh
pandokos connection applications --tenant acme
pandokos connection create crm --tenant acme --scheme oauth2_authorization_code --application crm-app
pandokos connection update crm --tenant acme --service-account crm-agent
pandokos connection consent crm --tenant acme --return-url https://app.example.com/connected?session=<yours>
```

`connection applications` (`connection:read`) lists the name, description, base address, scopes and `enabled` of every
application of the organization: enough to choose one and to tell a person what will be asked. `.../credential` is
`409 invalid_state` on this type. Naming another application discards the consent and what was obtained.

`startConnectionConsent` (`connection:rotate`) answers `{"authorization_url": "…", "expires_at": "…"}`. It is refused
with `409 invalid_state` for another scheme, a connection stopped by the platform or the organization
([section 5b](#5b-oversight-by-the-platform-and-by-an-organization)), a disabled application, or an installation
without `credential-broker.oauth.public_origin`. No `Idempotency-Key` is accepted.

### The three steps of the caller

**The address is a capability**: whoever opens it and consents binds **their** account at the provider to the
connection. Pandokos cannot know who that is and sets no cookie. So the program that starts the consent:

1. **gives the address to the person inside its own authenticated session**, never in a mail or a page that others
   read;
2. **at the return, checks that the browser that comes back is the one it sent**: put in `return_url` what ties the
   return to that session, and compare;
3. **revokes the consent on a mismatch** (`pandokos connection revoke-consent`).

The address is valid **ten minutes** and for **one use**; a later start voids it. A return that failed needs a new
start. `return_url` is optional: `https` (or `http` with a loopback host), at most 2048 characters, no user
information and no fragment.

### The return

The browser comes back to `GET /-/oauth/callback` on the inference listener (it exists where brokered calls are on).
With a `return_url` it is sent there (`303`) with `consent=connected`, or `consent=failed&error=<outcome>` added to
its query, your own parameters kept as you gave them (parameters named `consent` or `error` are replaced); without
one the answer is `{"status": "connected"}`, or `{"status": "failed", "error": "<outcome>", "detail": "…"}` with `400`
(`503` for `unavailable`). A return cannot be sent twice: after any failure, start the consent again. A started consent
that nobody ends within its ten minutes is deleted by a job of the worker, which runs every five. The `state`
that the provider sees begins with an internal identifier of the tenant, which opens nothing.

| Outcome | What happened |
|---|---|
| `connected` | The tokens are stored |
| `denied` | The person refused at the provider |
| `provider_error` | The provider sent another error, or no code |
| `connection_changed` | The connection, its application or what it holds changed meanwhile: a settings change, a disabled application, a revocation, another consent, a stop by the platform or the organization |
| `exchange_failed` | The token endpoint refused the code, or was not reached or understood |
| `unavailable` | The database or the key service is away: start again |

**The return has places.** An organization, with all its tenants, has at most **four** consents whose code is being
exchanged in one gateway instance, so that a slow provider of one leaves places to the others. One more return of the same
organization is answered at once `503` with the code `unavailable` and `Retry-After: 1`, also when there is a
`return_url`. It has spent nothing: the browser can load the same address again while the ten minutes last. The numbers
are not settings: an instance exchanges at most 64 codes at once and reads at most 16 returns at once, and answers
one more in the same way.

A state that is unknown (used, replaced, revoked, invented, more than ten minutes old, or of a tenant that is suspended or gone) is
`400 invalid_request`, never a redirect. A consent
that fails leaves what the connection already had as it is. **A revocation made while the first consent of a
connection is being exchanged finds nothing** (`409 invalid_state`) and the consent then completes: revoke again once
the connection is `ready`.

### The grant and the states

A connection of this type shows `grant` with `consented_at` and `renewable` (Pandokos holds a refresh token) besides the
members of section 2a. A provider that gave no refresh token is still `connected`: the connection works until the
access token ends, then it is `consent_required`. A second consent that brings none replaces the first all the same.

| `status` | Whose to repair |
|---|---|
| `consent_required` | The tenant: start a consent. None was ever given, it was revoked, the provider ended it (`invalid_grant`), the access token ended without a refresh token (`expired`), or the organization changed its application |
| `no_credential` | The organization: its application is disabled |
| `renewal_failing` with `invalid_client` | The organization: the provider refuses the application's client |
| `renewal_failing` with `refused` | The provider's console: what it allows the client |

A call with no usable token and no refresh token is `409 consent_required`. Refresh tokens can end at the provider (a
provider may end them after days for an application under test, after months without use, or beyond a number for each
account): the next renewal then says `invalid_grant` and a person consents again.

### Revoking a consent

`revokeConnectionConsent` (`connection:delete`; `pandokos connection revoke-consent <name>`) destroys what was
obtained and a started consent: the connection stops being usable at that moment. It answers `409 invalid_state` when
there is neither. The answer says `service_revocation`:

| Value | Meaning |
|---|---|
| `queued` | The provider is told afterwards |
| `not_configured` | The application has no `revocation_url`: the copy in Pandokos is destroyed, the provider is not told |
| `nothing_to_revoke` | No token to tell of |

A revocation that arrives while a refresh is replacing the refresh token sends the token stored at that moment, which
the provider may already have replaced; whether that ends the authorization is the provider's.

Pandokos sends the token to `revocation_url` (RFC 7009) from the gateway, without the caller waiting: three attempts,
the second no sooner than one minute and the third no sooner than four minutes after the revocation, and then the
outcome is `revoked`, `refused` (another answer than `429` or `5xx`) or `gave_up`, in the tenant's audit log. **It is
not guaranteed.** A revocation is also dropped, unsent and with no audit record of its own, when a consent through the
same application starts or completes in the tenant (so that it does not end the new one), when no gateway sent it
within fifteen minutes, when the application is deleted, or with the tenant. One already on its way when a new consent
completes may end that consent at the provider.

**A service that does not answer delays its own organization only.** A gateway sends up to eight revocations at the same
time, and an organization, with all its tenants, has two on their way at once over all the gateways. The others of
the organization wait for one of these to end, at most `credential-broker.oauth.token_timeout` for each request; those
of another organization do not. With many revocations and a silent service, the fifteen minutes can end before the last
is sent.

**Deleting a connection** revokes in the same way. These tell the provider **nothing**: a new consent that replaces a
working one, a change of settings that discards the consent, a change or a disabling of the application, and deleting a
tenant. **Revoke before** deleting a tenant, or before naming another application, when the old consent must end at the
service.

## 3. Status

| `status` | Meaning |
|---|---|
| `disabled` | `enabled` is `false`; `stopped`, when present, says that the platform or the organization did it |
| `no_credential` | Enabled, and no credential is stored; for a connection of an application, the application is disabled |
| `consent_required` | A connection of an application with no refresh token and no valid access token (section 2c) |
| `renewal_failing` | The last token request failed (sections 2a and 2c) |
| `ready` | Enabled, with a credential. With client credentials, also before the first call asked for a token |

The first that applies wins. Later releases may add values: treat an unknown one as not usable.
`connection list --status` filters on it.

## 4. The credential

`writeConnectionCredential` (`PUT .../credential`, permission `connection:rotate`) writes or replaces it;
`revokeConnectionCredential` (`DELETE .../credential`, `connection:delete`) removes it, and answers `409 invalid_state`
when none is stored. **No operation returns it.** It is sealed with the tenant's data key in the module's key domain,
bound to the tenant, its record and the key version, and the administration database role cannot read it. What the API
shows is the fingerprint (equal for equal secrets of one tenant), the hint (the last four characters of a secret of
sixteen or more) and when it was written. When the key-encryption key cannot be used, the write is refused with
`503 unavailable` and nothing is stored.

**A change of destination discards the credential.** An update that changes `base_url`, `private` or any member of
`scheme` (its type, `header_name` or `username`) removes the stored credential in the same transaction: the answer shows
none, and the audit record says `credential_discarded`. Whoever redirects a connection has to supply the credential, so
nobody sends a stored one to an address of their choosing. The same value in another spelling (the case of a host or of a
header name) changes nothing. Changing the description, `enabled` or `access` leaves the credential.

With client credentials, `token_url`, `client_id` and `client_auth` are members of `scheme` too, so the rule covers them,
and the access token is discarded with the secret. **A change of the scopes** discards the access token and keeps the
secret; the same scopes in another order change nothing. Revoking the secret discards the token. Writing a new secret keeps a token already obtained, which serves until
it is renewed, and clears a failure.

Check the address shown in the answer before you enter a secret again: the rule cannot stop a person who does not.

## 5. Who may use a connection

| Permission | Allows | Built-in roles, besides `owner`, `tenant-admin` and, for reads, `read-only` |
|---|---|---|
| `connection:read` | Reading and listing connections | `credential-manager`, `auditor`, `developer` |
| `connection:write` | Creating and changing a connection; enabling and disabling it | `credential-manager` |
| `connection:rotate` | Writing and replacing the credential; starting a consent | `credential-manager` |
| `connection:delete` | Revoking the credential or a consent; deleting a connection | `credential-manager` |
| `connection:use` | Calling an external API through a connection that admits the account | `connection-user` |
| `connection_call:read` | Reading the records of the calls made through the tenant's connections ([section 10](#the-record-of-every-call)) | `credential-manager`, `auditor` |

`developer` and `connection-user` do not read the records.

The OAuth applications have two permissions of the organization scope, `organization_oauth_application:read` and
`organization_oauth_application:write` (section 2b).

Using a connection takes **both**:

1. the account holds `connection:use`, from the role `connection-user` (for programs: a person cannot hold it) or a
   custom role; `inference` does not hold it;
2. the connection admits the account: `access.all` is `true`, or the account is in `access.service_accounts`. The list
   names service accounts only. A new connection admits nobody.

```sh
pandokos service-account update --tenant acme crm-agent --role connection-user
pandokos connection update crm --tenant acme --service-account crm-agent
pandokos connection update crm --tenant acme --no-service-accounts
```

`--service-account` replaces the list; `--all-service-accounts` admits every account that holds the permission.

**Admitting an account is a grant.** A request that makes a connection admit somebody needs the caller to hold
`connection:use`, otherwise it is refused with `403 escalation_refused` and nothing is written. A `credential-manager`
keeps the credentials and does not decide who uses them; an `owner` or a `tenant-admin` does. Service accounts of an
organization or of the platform hold no permission of a tenant and reach no connection.

## 5b. Oversight by the platform and by an organization

The platform administrator, and the organization of a tenant, can **see** the tenant's connections, **stop** one and
**revoke** what it holds. They cannot create or change a connection, enable it, write a credential, start a consent,
or read a secret: there is no operation for any of these. It is the model of the oversight of provider credentials.

| Permission | Who holds it | Allows |
|---|---|---|
| `tenant_connection:read` | `platform-admin`, `platform-auditor` | Listing and reading the connections of a tenant |
| `tenant_connection:revoke` | `platform-admin` | Disabling one, or revoking what it holds, with a reason |
| `organization_connection:read` | `organization-admin`, `organization-auditor` | The same reads for the tenants of the organization, and the connections that use an application |
| `organization_connection:revoke` | `organization-admin` | The same two actions for the tenants of the organization |

```sh
pandokos tenant-connection list --tenant acme
pandokos tenant-connection disable crm --tenant acme --reason "abuse report 4711, contact support"
pandokos organization-connection get crm --organization acme-org --tenant acme
pandokos organization-connection revoke crm --organization acme-org --tenant acme --reason "key leaked"
```

The operations are under `/v1/tenant-connections/{tenant}` and
`/v1/organizations/{organization}/tenants/{tenant}/connections`
([administration API reference](../reference/admin-api.md#connections)). They answer the same representation the
tenant reads: the definition, the access list, the metadata of the credential and of the grant, the status.

- **Disable** sets `enabled: false` and writes the stop on the connection: who (`platform` or `organization`), the
  reason and the time, in `stopped`, **where the tenant reads them**. A connection the tenant had disabled itself
  gains the stop. A connection already stopped from outside is answered as it is, with no write and no audit row, so
  the first stop keeps its author and reason.
- **Revoke** disables and, in the same transaction, destroys what the connection holds: the stored credential with its
  access token (static schemes and client credentials), or the tokens and a started consent (an application). With
  nothing to destroy the connection is still stopped, and there is no `409`. A connection of an application answers
  `service_revocation`, what becomes of the authorization at the service: `queued`, `not_configured`,
  `nothing_to_revoke` (as in [section 2c](#revoking-a-consent)) or `not_sent`. The other schemes have no such member.
- Use **disable** when stopping is enough: a revocation of a consent needs a person to consent again.

**A stop is not a lock.** The tenant can enable the connection again (`pandokos connection update crm --tenant acme --disabled=false`,
`connection:write`); the audit record of that update says `stop_cleared` with who had stopped it, and the stop is
removed from the connection. After a revocation the tenant must also write the credential or consent again. What a
tenant cannot undo is its own suspension. A declarative `apply` never enables a connection stopped from outside: it is
a `conflict` line that says who stopped it ([section 8](#8-configuration-as-a-document)).

**Calls** meet a stop as they meet a disabled connection (`409 connection_disabled`), in every instance at the commit
and within `cache.credential_ttl` at most. A call already forwarded ends with the credential it was given. No consent
starts on a stopped connection, and one already at the provider ends with `connection_changed` while the stop stands.

**The tenant's state.**

- **Suspended**: the oversight works (that is when it is most wanted). Nothing is queued for a suspended tenant, so
  revoking a connection of an application that holds a token destroys it and answers **`not_sent`**: **the service was
  not told; end the consent at the provider.**
- **Being deleted**: reads work; disable and revoke answer `409 invalid_state` (field `tenant`) before anything is
  written. **Deleted**: `404`.

**A residual.** Starting or completing a consent drops the queued revocations of that application for the tenant, so
that a late one does not end the new consent. A consent started again within a few minutes of a revocation therefore
cancels the telling of the old token. **The provider's own page is where a consent is ended for certain.**

**A second residual.** A consent whose return is already being exchanged when a revocation from outside commits stores
nothing only while the stop stands: if the tenant enables the connection within the seconds the exchange takes, the
consent completes and the connection holds tokens again. Revoke once more if that happens.

Each change is a row of the **tenant's** audit log (`connection.disable`, `connection.revoke`, with the reason and the
platform or organization principal as actor; [section 7](#7-audit)).

### Which connections use an application

An organization reads it before it disables an application, changes a member that ends every consent, or looks for why
a deletion was refused (that `409` names no tenant):

```sh
pandokos organization oauth-application connections acme-org crm-app
```

`listOrganizationOAuthApplicationConnections` (`organization_connection:read`) lists, across the organization's tenants,
`tenant_id`, `connection`, `enabled` and `consented` (a consent given through the current version of the application
is stored and usable). With the tenant's ID the operations above go on from there.

## 6. Private addresses

**The key below is deprecated from its first release: leave it empty.** One list of the installation opens a private
network to the connections of every tenant, also of those that never asked for it. The need belongs to one organization
or tenant, and the direction to evaluate instead is a request that goes up from the tenant, through its organization, to
the authorization of the platform; whether private connections are needed at all is open. No removal date is promised.

A tenant writes its own connections, so the mark `private` alone would let a tenant administrator reach the operator's
network. The operator says which networks a private connection may reach, with `credential-broker.private_networks`
(`PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS`), a list of CIDR prefixes, **empty by default** (a
[warning](configuration.md#warnings) at start when it is not):

- an address that no connection may reach (a metadata service, multicast, the unspecified address) is always refused;
- a private address written as a literal needs `private: true`;
- `private: true` is refused while the list is empty, and for a literal outside every listed network;
- a host name is accepted: the address it resolves to is checked when a call dials it, against the list as it is
  then (behind a proxy, see [section 11](#11-what-it-does-not-do) for a connection that is not private).

## 7. Audit

One row of the tenant's [audit log](audit.md) for each change, with resource type `connection`; a request that changes
nothing writes none.

| Action | Detail |
|---|---|
| `connection.create` | name, `base_url`, `private`, `enabled`, scheme, access |
| `connection.update` | name, each changed member as old and new, `credential_discarded` and `grant_discarded` when true, `stop_cleared` (`platform` or `organization`) when it enables a stopped connection |
| `connection.delete` | name, `base_url`, whether a credential was stored, `grant_discarded` when a grant was held, `service_revocation` when a consent was revoked with it |
| `connection.disable` | name, `by` (`platform` or `organization`); the reason is the row's |
| `connection.revoke` | name, `by`, `credential_discarded` (always present; `false` when no stored credential was destroyed), `grant_discarded` when true, `service_revocation` for a connection of an application; the reason is the row's |
| `connection_credential.write` | name, fingerprint, hint, key version, `replaced` |
| `connection_credential.revoke` | name, fingerprint, `grant_discarded` when true |
| `connection_consent.start` | name, application, `expires_at`, `return_host` (the host only) |
| `connection_consent.complete` | name, `outcome`, and on success `renewable` and the granted scopes; actor `anonymous`, outcome `success` or `failure` |
| `connection_consent.revoke` | name, `consented_at`, `service_revocation` |
| `connection_consent.revoke_service` | name, `outcome`, `attempts`; actor `host` |
| `organization_oauth_application.create`, `organization_oauth_application.update`, `organization_oauth_application.delete` | in the **organization's** log: name and members (none is a secret), `secret_changed` and `consents_voided` for the first two |

A renewal of a token is not audited, and neither is a queued revocation that is dropped unsent (section 2c). The first secret sealed for a tenant also creates its data key, which writes its own row.

## 8. Configuration as a document

A tenant [document](declarative.md) has the member `connections`; an entry has the members of a creation and **no
secret**. `export` writes every connection, by name, and lists `connection <name>: credential` as left out for each that
has one. `apply` creates what is missing and updates what differs; a member left out leaves what the connection has
(`description: ""` clears the description); an entry whose `base_url` is `http` states `private: true`; a
connection that is not in the document is reported and never deleted; an update that would discard a stored credential is a
`conflict` and is not made (revoke the credential first). A change of the scopes keeps the client secret, so it is an
ordinary update: the next call obtains a token again. An entry of the authorization-code type names its `application`
and has no `base_url`; `export` lists `connection <name>: consent` as left out, and an update that would discard a
consent (naming another application) is a `conflict` (revoke the consent first). `export` never holds a client secret
or a token. An entry that would enable a connection that the platform or the
organization stopped (`enabled: true`, or no `enabled`) is a `conflict` that says who stopped it, and no call is made for
it. A plan decides on
what it read: a credential written after the plan was read is discarded by the update, and the audit record says so.

Reading a tenant for `export` or `apply` reads its connections, so **the caller needs `connection:read`**, whatever the
document holds. Setting `access` needs `connection:use`.

### The applications of an organization

An organization [document](declarative.md) has the member `oauth_applications`: the members of an application but the
client secret, which no document can hold (a member it does not know is refused).

```yaml
oauth_applications:
  - name: crm-app
    description: The CRM of the group
    base_url: https://api.example.com/v1
    authorization_url: https://login.example.com/oauth2/authorize
    token_url: https://login.example.com/oauth2/token
    revocation_url: https://login.example.com/oauth2/revoke
    client_id: <client-id>
    client_auth: basic
    scopes: [contacts.read]
    authorization_params: {prompt: consent}
    enabled: true
```

`export` writes every application, sorted by name, and lists `oauth_application <name>: client secret` as left out.
On a plan:

| The document and the cell | Plan |
|---|---|
| An application the cell does not have | **conflict**: register it with its secret first (`organization oauth-application set`) |
| A difference in `base_url`, `authorization_url`, `token_url`, `revocation_url`, `client_id` or the set of `scopes` | **conflict**: the change ends every consent given through the application (and, for a changed `token_url`, `revocation_url` or `client_id`, needs the secret again); make it with `organization oauth-application set` |
| A difference in `description`, `client_auth`, `authorization_params` or `enabled` only | **update**, which keeps the secret and the consents |
| An application of the cell that the document does not name | `not in document`, never deleted |

`client_auth` left out means `basic`, `enabled` left out means `true`, `description` and `revocation_url` left out mean
empty. An apply is often run by a pipeline, so it never ends the consents of every tenant. Reading an organization for
`export` or `apply` reads its applications, so **the caller needs `organization_oauth_application:read`** (the
organization's administrator and auditor do).

## 9. After an upgrade, deletion and moves

- **After an upgrade** from a release without connections, `createConnection` answers `409 upgrade_pending` until the
  operator ran `pandokos upgrade complete` ([upgrade guide](upgrade.md#the-upgrade-to-v06-connections)): a worker of the
  previous release would not erase connections with a tenant. A new installation has no such wait.
- **A suspended tenant**, like a tenant being deleted, is refused on every operation of the tenant, reads included.
- **The export of a tenant** ([export guide](tenant-export.md)) has `connections.ndjson`, every connection as the
  tenant reads it, and `connection_calls.ndjson`, every record of a call that the retention kept. No secret and no
  ciphertext is in either. It needs `connection:read` and `connection_call:read` besides the other read permissions.
- **Deleting a tenant** removes its connections, credentials, consents, access lists and records of calls, and its data
  key goes with the tenant, so a copy of a sealed value does not open afterwards. Queued revocations are deleted
  unsent; the applications are the organization's and stay.
- **Deleting an organization** removes its applications and their secrets.
- **Moving an organization** carries connections, applications, grants and records of calls; the credentials and
  tokens cross sealed, with the data keys. The `rewrap` step of a move opens, in memory, every data key, every
  application secret and **every credential and token of the connections**, and refuses a bundle in which one does not
  open or a credential does not match its fingerprint ([move guide](organization-move.md#8-the-keys-and-the-bundle)).
  The addresses of the connections are plain text in the bundle: the digest given to `rewrap` and to `import` is what
  refuses one that was changed on the way.
  A connection stopped from outside stays stopped.

### After a restore, and after a lost key

After a **restore** a connection holds what the backup held: a credential replaced since is the old one, and a refresh
token that the provider replaced since is refused, so the connection becomes `consent_required` once its access token
expires ([backup guide](backup-and-restore.md#step-5-g)).

After the **loss of the key-encryption key** nothing that was sealed can be opened. The operator's recovery script
removes the credentials, the tokens, the started consents and the queued revocations of the connections, and disables
the applications whose client secret is lost. Connections, access lists and records of calls stay. Calls answer
`409 no_credential` until, in this order:

1. an administrator of the organization sets each application again with its client secret
   (`organization oauth-application set`), which also enables it;
2. the tenant writes the credential of each connection of its own (`connection set-credential`);
3. a person consents again to each connection of an application (`connection consent`), which shows `consent_required`.

Writing the credential is enough: nothing has to be revoked first. A lost consent stays valid at the provider until it
is ended there ([backup guide](backup-and-restore.md#step-6-3)).

### What does not travel with a move

The command says none of this, so check it **before the export**:

| Before the export | At the destination |
|---|---|
| A consent that was started and not completed stays behind | Start it again |
| A revocation queued and not yet told to its service will not be told | End that consent at the provider |
| A private connection reaches only the networks of `credential-broker.private_networks` | List its network in the destination's configuration |
| The redirect address is the cell's: `<public_origin>/-/oauth/callback` | Register it at the provider of each application before the next consent there |

The consents already given stay valid.

## 10. Calling through a connection

A program sends the request it would send to the external API to the **inference listener** of Pandokos, under
`/-/connections/<connection>`, followed by the rest of the path and the query:

```sh
curl https://pandokos.example.com/-/connections/crm/v1/contacts?limit=10 \
  -H "Authorization: Bearer $PANDOKOS_KEY"
```

Pandokos checks the caller, writes the record of the call, puts the connection's credential in the request, sends it to
the connection's `base_url` followed by `/v1/contacts?limit=10`, and returns the answer. Method, path, query, body,
status, body of the answer and headers pass as they are, but for the headers listed below. Bodies are streamed in both
directions.

### Turning it on

Set `credential-broker.call.enabled: true` (`PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED=true`) on the processes with the
gateway role and restart them. There is no new port or listener: whoever reaches inference reaches the path, unless a
proxy or an ingress in front filters `/-/`. When it is off, `/-/...` answers the gateway's `404 endpoint_not_supported`;
connections and credentials are managed as before, and the return of a consent (`/-/oauth/callback`,
[section 2c](#the-return)) is off with it. After an upgrade, turn it on when no instance of the previous release
runs ([upgrade guide](upgrade.md#the-upgrade-to-v06-connections)). The addresses a connection points at must be
reachable from the gateway processes (firewall, Kubernetes network policy).

**With `upstream.proxy.url` set, the proxy must refuse internal destinations.** For a connection that is not private,
the address Pandokos can check is the proxy's; the name of the destination, which a tenant chose, is resolved by the
proxy. `serve` warns at start when calls are on and a proxy is set.

### What a program needs

A service account of the tenant that holds `connection:use` (the role `connection-user`, or a custom role), a key of it
(or a token of a trusted issuer) whose scopes, when it has any, include `connection:use`, and a connection that admits
the account ([section 5](#5-who-may-use-a-connection)):

```sh
pandokos service-account create --tenant acme --role connection-user crm-agent
pandokos key create --tenant acme --service-account crm-agent --key-out ./crm-agent.key
pandokos connection update crm --tenant acme --service-account crm-agent
```

The key or token goes in **`Authorization: Bearer`** and nowhere else: a key in another header or as a password is
`401`. Pandokos consumes this header and never forwards it. Service accounts of an organization or of the platform make
no call. A client written for an API that uses a bearer token changes its base address and its token; one written for an
API with a key header or a password must send this header instead.

### The path

The path of the request line cannot leave the base path of the connection. The rest of it is kept byte for byte and is refused with
`400 invalid_request` when it has a byte that is not a path character (encode it), an empty segment (`//`), a dot
segment under any spelling (`..`, `%2e%2e`, `%252e%252e`, `..;x`, `a%2F..%2Fb`) or an encoded control byte. A trailing
slash, `group%2Fproject` and `items;v=2` pass. `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`,
`PROPFIND` and `REPORT` are forwarded; other methods are `405`. There is no WebSocket or other protocol upgrade.
The base path and the list of methods hold for the request line: an API that takes the path or the method from a header
is a case of its own ([section 11](#11-what-it-does-not-do)).

**Reading a CalDAV calendar.** `PROPFIND` lists the calendars and `REPORT` finds the events of an interval. The XML body
and `Depth` pass as you send them, and the `207 Multi-Status` comes back as the server wrote it: Pandokos reads neither
and does not rewrite the `href` of the answer. An `href` is a path or an address **of the calendar server**, not of
Pandokos: ask for it through the connection, without the connection's base path. One on another host, or outside the base
path, needs a connection of its own, with that address. The other methods of WebDAV and CalDAV (`PROPPATCH`,
`MKCALENDAR`, `MKCOL`, `COPY`, `MOVE`, `LOCK`, `UNLOCK`) are `405`.

### Headers removed from the request

Everything else is forwarded unchanged. Names are compared without case, and `_` is read as `-` (so `X_Api_Key` is
removed where `X-Api-Key` is).

| Group | Headers |
|---|---|
| Credentials of the caller | `Authorization`, `Cookie`, every name starting with `Proxy-`, and the connection's `header_name` |
| Of one hop | `Connection` and every header it names, `Keep-Alive`, `Te`, `Trailer`, `Transfer-Encoding`, `Upgrade`, `Expect`; request trailers |
| Who the caller is on the network | `Forwarded`, `Via`, `X-Real-Ip`, every name starting with `X-Forwarded-` |
| Reserved | every name starting with `X-Pandokos-` |
| Trace context | `Traceparent`, `Tracestate`, `Baggage`; with `telemetry.traces.propagate` on, Pandokos writes a `Traceparent` of its own span, with the caller's trace ID when the caller began the trace |
| Set by Pandokos | `Host` (the base address's), `Content-Length` (computed again) |

Then the connection's scheme writes the credential ([section 2](#2-schemes)), and Pandokos adds its own mark,
`X-Pandokos-Hop: 1`, which the external API receives and can ignore. It adds no forwarding header and no `User-Agent`.

**A call that comes back is refused.** A request to `/-/connections/…` that carries `X-Pandokos-Hop`, with any value, is
answered `403 destination_not_allowed`: it was already forwarded by a Pandokos, through a connection whose address leads
back here, and would take one more place at every turn. So a connection cannot call the connections of another Pandokos
installation either, and a program must not send this header itself.

### Headers removed from the answer

Everything else is returned unchanged: `ETag`, `Retry-After`, `Location`, `Link`, `WWW-Authenticate`,
`Content-Encoding`, the API's request ID and rate limits.

| Group | Headers |
|---|---|
| Of one hop | `Connection` and every header it names, `Keep-Alive`, `Te`, `Trailer`, `Transfer-Encoding`, `Upgrade`, every name starting with `Proxy-`; every trailer |
| State and credentials the API gives its client | `Set-Cookie`, `Set-Cookie2`, `Authentication-Info` |
| About the connection to the API | `Alt-Svc` |
| Reserved | every name starting with `X-Pandokos-` |
| An echo of the credential | every header that holds the secret or the injected value, plain or percent-encoded by any encoder; for a value shorter than 8 bytes, only a header that is nothing else ([section 11](#11-what-it-does-not-do)) |

Every answer, from either side, carries `X-Pandokos-Request-Id`: keep it, it is how a call is found again.

### Who answered: Pandokos or the external API

Look at the header **`X-Pandokos-Error`**. Present: Pandokos made the answer, its value is the code, and the body is a
problem document (`application/problem+json` with `type`, `title`, `status`, `code`, `request_id`; no body for `HEAD`).
Absent: the answer is the external API's, whatever its status, `401`, `404` or `500` included.

| Code | Status | What happened and what to check |
|---|---|---|
| `unauthenticated` | 401 | The key or token is missing, not in `Authorization: Bearer`, or not accepted |
| `invalid_request` | 400, 405 | The path or the query is refused (above), or the method is not forwarded (`Allow` lists those that are) |
| `not_found` | 404 | A path under `/-/` that is not `/-/connections/<name>` or the return of a consent |
| `tenant_suspended` | 403 | The tenant is not active |
| `forbidden` | 403 | The account, or the scopes of its key, do not have `connection:use` |
| `connection_not_found` | 404 | See below |
| `connection_disabled` | 409 | The connection is disabled |
| `no_credential` | 409 | No credential is stored: write one (also after a change of destination, [section 4](#4-the-credential)); or the connection's application is disabled |
| `consent_required` | 409 | A connection of an application needs a person's consent ([section 2c](#2c-a-persons-consent)) |
| `request_too_large` | 413 | The body is over `credential-broker.call.max_request_body_bytes` |
| `destination_not_allowed` | 403 | The address resolves to one the connection may not reach ([section 6](#6-private-addresses)), or the call was already forwarded by a Pandokos (`X-Pandokos-Hop`, above) |
| `renewal_failed` | 502 | No token is valid and none could be obtained; `Retry-After` says when the next attempt is (1 to 300 s). See [section 2a](#when-a-renewal-fails) |
| `upstream_unreachable` | 502 | No connection to the API, a TLS failure (its authority in `upstream.tls.ca_file`), a broken answer |
| `upstream_timeout` | 504 | No answer headers in time |
| `unavailable` | 503 | Too many calls in flight, of the instance or of the tenant, or the database or the key service is out of reach; `Retry-After` says when |
| `internal` | 500 | Unexpected failure: give the request ID to the operator |

**On `connection_not_found`** check, in order:

1. the **name**, and that the key belongs to the tenant that has the connection;
2. the **access list** of the connection: `access.all`, or the account in `access.service_accounts`
   (`pandokos connection get`);
3. `connection:use` of the **account**. It is checked before the connection is looked up, so an account that lacks it
   gets `403 forbidden`: a `404` after a change of roles means the key is not the account you think it is.
   A name that no connection can have (an upper-case letter, a forbidden character) is answered `404` before this check.

A connection that does not exist and one that does not admit the account answer alike on purpose. The operator's log
line of the request ID says which (`refusal`: `unknown` or `not_admitted`). The same field says why a call got no place
(`tenant_share`: the tenant has its share in flight; absent when the instance is full) or was refused as one that came
back (`loop`).

A failure after the status of the API's answer was sent (the API stalls or breaks, the maximum duration passes) cuts the
connection: the answer is incomplete, and no second status follows.

### Redirects

A `3xx` of the API is returned with its `Location` as the API sent it; Pandokos follows none. **Turn off automatic
redirects in your client.** The `Location` is an address of the external API: a resource under the connection's base has
to be asked through the connection again, where the credential is added, and some clients send their `Authorization`
header, here your Pandokos key, to the new host.

### Limits and timeouts

| Key (`credential-broker.call.…`) | Default | Effect |
|---|---|---|
| `timeout` | `60s` | From the forward to the headers of the answer, the sending of your body included; then `504` |
| `max_duration` | `5m` | The whole call, streaming included |
| `max_request_body_bytes` | 10 MiB | Larger bodies get `413` |
| `max_concurrent` | `128` | Calls in flight in one instance; one more gets `503` with `Retry-After: 1` at once, nothing is queued |
| `max_concurrent_per_tenant` | `32` | The same for the calls of one tenant in one instance, so that a tenant with many slow calls leaves places to the others. A value above `max_concurrent` counts as `max_concurrent`, which is no share |

The share is of a tenant, not of a program, a connection or an organization, and each instance counts its own calls: with
three gateways a tenant has at most three times the share. With the defaults four tenants at their share fill an
instance: raise `max_concurrent` with the number of tenants that call at the same time. A tenant that needs more calls at
once than its share gets `503` where it did not before the share existed: raise the key for the installation.

`upstream.connect_timeout` bounds the connection and the TLS handshake. There is no idle timeout inside a body. Your own
connection to Pandokos gets the same bound: a few seconds after `max_duration` it is no longer read or written, so send
your body and read the answer within it. These bounds are tested over HTTP/1.1. The answer has no size limit. Pandokos
retries nothing. The limits of the gateway (requests, tokens, budgets) do not apply to these calls.

### Revoking

A change of a connection, of its credential or of its access takes effect at its commit in every instance, and within
`cache.credential_ttl` (30 s by default, at most 60 s) even when notifications are not delivered. Disabling a key or
taking a role away works as for inference. A call already forwarded ends with the credential it was given. Revoking a client secret in Pandokos does not
revoke a token or the client at the provider; revoking a consent tells the provider when the application says how
([section 2c](#revoking-a-consent)).

### The record of every call

Before the credential is used, Pandokos writes one row in the tenant's table `connection_call`: the time, the request
ID, the connection (ID and name), the service account (ID and name), the key or subject mapping, and the method. It
holds no path, no query, no body and no outcome: how the call ended is in your answer and, by the request ID, in the
operator's line `brokered call`. A call that was refused before (401 to 409, a call that came back, 503 for no free place) has no row; one that
failed afterwards (413, `destination_not_allowed`, 502, 504) has one. When the row cannot be written, the call is
refused with `503` and nothing is sent.

**Reading them.** `listConnectionCalls` (`GET /v1/tenants/{tenant}/connection-calls`, permission
`connection_call:read`) lists them newest first, 50 in a page by default and at most 200. The filters are optional and
combine: `from` and `to` (RFC 3339, the calls begun in `[from, to)`), `connection` (the name: a record outlives its
connection), `service_account` (an ID) and `request_id`. A cursor holds only with the filters it was issued for. Only
the tenant reads them: neither the platform nor the organization has an operation for it.

```sh
pandokos connection calls --tenant acme --connection crm --from 2026-01-01T00:00:00Z
pandokos connection calls --tenant acme --request-id <32 hex digits>
```

**How long they are kept.** `credential-broker.call.record_retention`
(`PANDOKOS_CREDENTIAL_BROKER_CALL_RECORD_RETENTION`) is **90 days** by default, between 24 hours and ten years, in
whole hours; there is no setting that keeps them for ever. The worker removes older records, at start and then every
hour, for active and suspended tenants, so a record can outlive the time by up to one pass. A tenant that needs them
longer exports them in time ([export guide](tenant-export.md)). The records are also deleted with the tenant.

The operator's log, traces and metrics name no tenant, account, key, connection, host, path or query
([log reference](../reference/logs.md#credential-broker), [metrics reference](../reference/metrics.md)). The log of a load
balancer in front is a separate one: keep the query out of it too
([requirement 10](load-balancer.md#1-the-ten-requirements)).

## 11. What it does not do

- **It does not read bodies.** An API that writes the credential it received into the body of an answer (an echo or
  debug endpoint), or that answers with a credential of its own (a token endpoint), gives it to the caller. Do not point
  a connection at such an endpoint, and use the base path to narrow what can be called.
- **It recognises an echo in a header only** as the secret or the injected value, plain or percent-encoded, whichever
  bytes are escaped; another encoding passes. **A value shorter than 8 bytes is not looked for inside a header**, because
  ordinary text can hold it by chance: the header is removed when its whole value is that value, alone or after `Bearer`
  or `Basic`, and `key=` followed by such a secret is returned. Use a credential of 8 bytes or more. When an answer says `Connection: close`, the other headers its `Connection` names are returned,
  because the HTTP library drops that header before Pandokos sees it.
- **It does not take a header for a credential by its meaning.** A header of another name that the API reads as one
  passes, to the connection's address.
- **No cookies:** `Cookie` is not forwarded and `Set-Cookie` is not returned, so APIs that work by session are not served.
- **No protocol upgrade, no retry, no transformation, no limits per connection.**
- **It gives no share of the places to an organization**: each tenant has its own, so an organization with several tenants
  can take as many places as their shares add up to, and tenants together can fill an instance.
- **It does not revoke at the provider** an access token it discards: the token ends when the provider says. Only a
  revoked consent, and a deleted connection that had one, are told to it, without a guarantee.
- **It does not learn who consented** (no ID token is read), and it does not ask the provider whether a consent still
  stands until it renews.
- **It does not serve an application on a private network**, extra parameters of the token request, public clients,
  client authentication by assertion or certificate, or the device, password or token-exchange grants.
- **The records of calls have no outcome, path or query**, and the platform and an organization do not read them.
- **A stop from outside is not a lock**: the tenant enables the connection again.
- **It does not retry or replay** anything on the program's behalf. After a `401` of the API with a token that the API
  stopped accepting early, the answer is returned as it is and the token is renewed for the calls that follow.
- **A process that stops between the provider's answer and the commit can lose a replaced refresh token** (a provider
  that replaces them on use then refuses the old one, and a person consents again).
- **The tenant is told of an ended consent by an event of its own log**; an organization is told only by
  `client_refused_at` on its application, which is about its client and not about a tenant's consent.
- **The two grants are proved against a real authorization server (Keycloak) and against a fake of the test suite**;
  other providers have their own ways (refresh tokens that end, parameters for offline access), which the guide above
  tells you to set and which are not tested against them.
- **It does not check names behind a proxy:** the proxy must refuse internal destinations (section 10).
- A connection with a private address is reached without the proxy, and only inside the listed networks.
- An API that reads a path in a way Pandokos does not foresee (another character as a separator, say) could be led out
  of the base path inside its own host; the credential still goes to that host only.
- **It does not know the headers that some services read as an override.** The base path and the list of methods hold
  for the request line. An API, or a proxy in front of it, that takes the path, the host or the method from a header
  (`X-Original-URL`, `X-Rewrite-URL`, `X-HTTP-Method-Override` and the like) can be led by any admitted caller to
  another path or method of its own. Such an API needs its own rule that ignores them, or a credential that can do no
  more than its callers may.

