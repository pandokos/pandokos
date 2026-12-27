# Building on connections: a guide for integrators

For whoever writes a back office that sets connections up, or a program that calls external APIs through them. It goes
in the order of the work. The full rules of each step are in the [connections guide](connections.md); the operations are
in the [administration API reference](../reference/admin-api.md#connections).

The examples use these variables. `PANDOKOS_ADMIN` is the address of the administration listener, `PANDOKOS_DATA` of
the inference listener, where calls go; `KEY_ADMIN` is a key of a service account that administers the tenant
(`tenant-admin` or `owner`), `KEY_ORG` one of the organization's administrator, `TENANT_ID` and `ORG_ID` are their IDs.

```sh
export PANDOKOS_ADMIN=https://pandokos.example.com:8081
export PANDOKOS_DATA=https://pandokos.example.com
```

A request with a body sends `Content-Type: application/json`. Keep keys and secrets out of command lines, shell
histories and logs in real use: the examples read them from variables to stay short.

**Ask the operator first whether calls are on.** They are off by default, in the Compose reference too: a call then gets
`404 endpoint_not_supported` ([turning it on](connections.md#turning-it-on)). A consent also needs
`credential-broker.oauth.public_origin`; without it, starting one gets `409 invalid_state`.

## 1. What Pandokos holds, and what you still hold

A **connection** is a tenant's definition of one external API. Pandokos keeps the API's credential, sealed, and puts it
in each call; your program never sees it. What you still hold:

- **A Pandokos key or token** of a service account of the tenant. It is a credential like any other: whoever has it can
  call every connection that admits the account.
- **For a consent, the binding of a browser to a person.** The address a consent is started with is a capability:
  whoever opens it binds *their* account at the provider to the connection. You give it to the person inside your own
  authenticated session and check at the return that the same browser came back
  ([the three steps](#consent-the-three-steps)).

## 2. Once per organization: the applications

Only for APIs where a person consents (the authorization-code grant). The organization registers its client at the
provider, then registers it in Pandokos as an **application**: one API, one set of scopes, for every tenant.

The redirect address to register at the provider is `<credential-broker.oauth.public_origin>/-/oauth/callback`: one
for the installation; ask the operator for it.

```sh
curl -sS -X PUT "$PANDOKOS_ADMIN/v1/organizations/$ORG_ID/oauth-applications/crm-app" \
  -H "Authorization: Bearer $KEY_ORG" -H 'Content-Type: application/json' -d '{
    "base_url": "https://api.example.com/v1",
    "authorization_url": "https://login.example.com/oauth2/authorize",
    "token_url": "https://login.example.com/oauth2/token",
    "revocation_url": "https://login.example.com/oauth2/revoke",
    "client_id": "my-client",
    "client_secret": "'"$CLIENT_SECRET"'",
    "scopes": ["contacts.read"]
  }'
```

`200` with the application, never the secret. A change of `base_url`, `authorization_url`, `token_url`,
`revocation_url`, `client_id` or `scopes` **ends every consent, in every tenant**, at once
([what a change ends](connections.md#what-a-change-ends)). Before such a change, list who is affected:
`GET /v1/organizations/{organization}/oauth-applications/crm-app/connections`.

## 3. Once per tenant: account, key, connection, credential

**The service account**, with the role that lets a program call, and its key:

```sh
curl -sS -X POST "$PANDOKOS_ADMIN/v1/tenants/$TENANT_ID/service-accounts" \
  -H "Authorization: Bearer $KEY_ADMIN" -H 'Content-Type: application/json' \
  -d '{"name": "crm-agent", "roles": ["connection-user"]}'

curl -sS -X POST "$PANDOKOS_ADMIN/v1/tenants/$TENANT_ID/virtual-keys" \
  -H "Authorization: Bearer $KEY_ADMIN" -H 'Content-Type: application/json' \
  -d '{"service_account_id": "'"$ACCOUNT_ID"'", "scopes": ["connection:use"]}'
```

`201` each. The first answers the account with its `id` (`ACCOUNT_ID`); the second answers `key` and, **once**,
`secret`: that is the key your program uses (`PANDOKOS_KEY` below). A token of a trusted issuer mapped onto the account
serves too ([tokens](tokens.md)).

**The connection**, admitting the account (the caller must hold `connection:use`, otherwise `403 escalation_refused`):

```sh
curl -sS -X POST "$PANDOKOS_ADMIN/v1/tenants/$TENANT_ID/connections" \
  -H "Authorization: Bearer $KEY_ADMIN" -H 'Content-Type: application/json' -d '{
    "name": "crm",
    "base_url": "https://crm.example.com/api",
    "scheme": {"type": "bearer"},
    "access": {"all": false, "service_accounts": ["crm-agent"]}
  }'
```

`201`. The schemes are `api_key_header`, `bearer`, `basic`, `oauth2_client_credentials` and
`oauth2_authorization_code` ([schemes](connections.md#2-schemes)). Then **the secret** of the API (a token, a
password, or the client secret of client credentials):

```sh
curl -sS -X PUT "$PANDOKOS_ADMIN/v1/tenants/$TENANT_ID/connections/crm/credential" \
  -H "Authorization: Bearer $KEY_ADMIN" -H 'Content-Type: application/json' \
  -d '{"secret": "'"$API_SECRET"'"}'
```

`200` with the connection; `status` is `ready`. No operation returns the secret. A later change of `base_url`,
`private` or the scheme discards it, and you write it again.

### Consent: the three steps

For a connection of an application (`"scheme": {"type": "oauth2_authorization_code", "application": "crm-app"}`, no
`base_url`) there is no secret to write; a person consents:

```sh
curl -sS -X POST "$PANDOKOS_ADMIN/v1/tenants/$TENANT_ID/connections/calendar/consent" \
  -H "Authorization: Bearer $KEY_ADMIN" -H 'Content-Type: application/json' \
  -d '{"return_url": "https://app.example.com/connected?session=abc123"}'
```

`200` with `authorization_url` and `expires_at`: valid **ten minutes**, for **one use**.

1. Send the person to `authorization_url` from inside their authenticated session in your product, never by mail or on
   a page others read.
2. They come back to your `return_url` with `consent=connected`, or `consent=failed&error=<outcome>`. **Check that the
   browser is the one you sent** (what you put in the query).
3. On a mismatch, revoke: `DELETE .../connections/calendar/consent`.

After a failure start again. The outcomes are in [the return](connections.md#the-return).

## 4. Calling

Send the request you would send to the API to `$PANDOKOS_DATA/-/connections/<name>/`, followed by the rest of the path
and the query:

```sh
curl -sS -i "$PANDOKOS_DATA/-/connections/crm/v1/contacts?limit=10" \
  -H "Authorization: Bearer $PANDOKOS_KEY"
```

- **One header carries your credential: `Authorization: Bearer`.** A client written for an API with a key header or a
  password must send this header instead.
- **Removed in both directions** ([the lists](connections.md#headers-removed-from-the-request)): your `Authorization`,
  cookies, forwarding and trace headers and `X-Pandokos-*` on the way out; `Set-Cookie`, `Alt-Svc` and headers that echo
  the credential on the way back. Bodies are streamed as they are and are not inspected.
- **Turn off automatic redirects.** A `3xx` comes back with the API's own `Location`, which is not a Pandokos address,
  and some clients send their `Authorization` header, here your Pandokos key, to the new host.
- **Timeouts.** By default the API has 60 s to send its headers (`credential-broker.call.timeout`) and a call 5 min in
  all (`max_duration`); set yours above them. A failure after the status was sent cuts the connection.
- **Pandokos retries nothing** and sends nothing twice.
- **A `401` of the API is returned as it is.** With a token Pandokos obtained at least 60 s earlier, the next call gets
  a new one, so you may send the request again, once, after a `401`.
- Keep `X-Pandokos-Request-Id`: every answer has it, and it finds the call again.

## 5. The errors

Read **`X-Pandokos-Error`** first. Absent: the answer is the external API's, whatever its status. Present: Pandokos
made it, the header holds the code, and the body is `application/problem+json` with `type`, `title`, `status`, `code`
and `request_id` (no body for `HEAD`):

```sh
curl -sS -i "$PANDOKOS_DATA/-/connections/nowhere/v1" -H "Authorization: Bearer $PANDOKOS_KEY"
# HTTP/1.1 404 Not Found
# X-Pandokos-Error: connection_not_found
# {"code":"connection_not_found","request_id":"…","status":404,"title":"No such connection","type":"urn:pandokos:problem:connection_not_found"}
```

"Nothing sent" means that the external API did not get the request.

| Code | Status | Try again? | Who repairs it |
|---|---|---|---|
| `unauthenticated` | 401 | No; nothing sent | The program: the key or token, in `Authorization: Bearer` |
| `invalid_request` | 400, 405 | No; nothing sent | The program: the path, the query or the method (`Allow` lists the methods) |
| `not_found` | 404 | No; nothing sent | The program: the path under `/-/` |
| `tenant_suspended` | 403 | Only after the tenant is active; nothing sent | Whoever suspended it (platform or organization) |
| `forbidden` | 403 | No; nothing sent | The tenant's administrator: `connection:use` of the account and the key's scopes |
| `connection_not_found` | 404 | No; nothing sent | The program (the name, the tenant of the key) or the tenant's administrator (the access list) |
| `connection_disabled` | 409 | Only after it is enabled; nothing sent | The tenant's administrator; read `stopped` to see whether the platform or the organization did it and why |
| `no_credential` | 409 | Only after a credential is written; nothing sent | The tenant's administrator, or the organization when its application is disabled |
| `consent_required` | 409 | Only after a consent; nothing sent | The tenant: start a consent ([section 3](#consent-the-three-steps)) |
| `request_too_large` | 413 | No; the API may have received part of the body | The program (smaller body) or the operator (`max_request_body_bytes`) |
| `destination_not_allowed` | 403 | No; nothing sent | The tenant's administrator (the address, also one that leads back to Pandokos) or the operator (the networks) |
| `renewal_failed` | 502 | Yes, after `Retry-After`; nothing sent | The tenant's administrator or the organization: see the connection's `status` and `grant.failure` |
| `upstream_unreachable` | 502 | Only a request that is safe to repeat | The operator (network, certificate authorities) or whoever runs the API |
| `upstream_timeout` | 504 | Only a request that is safe to repeat: the API may have done it | Whoever runs the API, or the operator (`timeout`) |
| `unavailable` | 503 | Yes, after `Retry-After`; nothing sent | The program, when it has too many calls in flight (32 for the whole tenant in one instance, by default); otherwise the operator |
| `internal` | 500 | Once; do not assume nothing was sent | The operator, with the request ID |

## 6. Watching the state

- `status` of a connection: `ready`, `disabled`, `no_credential`, `renewal_failing`, `consent_required`; treat an
  unknown value as not usable. `GET .../connections?status=consent_required` filters.
- The event `io.pandokos.connection.renewal_failed.v1` in the tenant's log, with `consent_required`, when a token can
  no longer be obtained; receive it with an [event destination](events.md).
- `stopped` (`by`, `reason`, `at`) on a connection the platform or the organization stopped. **No event announces a
  stop**: read the connection (or the audit log) after a `connection_disabled`.
- For an organization, `client_refused_at` on an application: the provider refuses the client.

The tenant can read which calls began, with `GET /v1/tenants/{tenant}/connection-calls` (permission
`connection_call:read`): the account, the connection, the key, the method and the time, never a path or an outcome.
They are kept for 90 days unless the operator says otherwise.

## 7. Ending

- **Revoke before you delete.** `DELETE .../consent` tells the provider where the application says how (not
  guaranteed); deleting a tenant tells the provider nothing.
- **Export** first if you need the history: the [tenant export](tenant-export.md) holds the connections and the records
  of calls, without any secret.
- **Deleting a tenant** removes its connections, credentials and records.
- **A move of the organization** to another cell changes the redirect address: register the destination's at each
  provider before the next consent, and check the [checklist](connections.md#what-does-not-travel-with-a-move). Your
  program's address changes too if the cells have different ones.

## 8. What the broker does not do

Before you choose it:

- No transformation of requests or answers, no retry, no limits or counters per connection, no WebSocket or other
  protocol upgrade.
- No cookies: APIs that work by session are not served.
- It does not look into bodies: an API that echoes the credential or issues one in a body gives it to the caller.
- No credential in a query string or in a body; no client authentication by assertion or certificate; no device,
  password or token-exchange grant; no extra parameters of the token request; no application on a private network.
- It does not learn who consented, and it does not ask a provider whether a consent still stands until it renews.
- The records of calls hold no outcome, path or query.
- Calls need a Pandokos key or token of a service account of the tenant: accounts of an organization or of the
  platform administer and make no call.
- It is off unless the operator turns it on (`credential-broker.call.enabled`).

The complete list is in the [connections guide](connections.md#11-what-it-does-not-do).
