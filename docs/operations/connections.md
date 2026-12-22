# Connections of the credential broker

A **connection** is a tenant's definition of an external API: where it is, how a credential is presented to it and which
service accounts may use it. The `credential-broker` module keeps the credential of each connection sealed, so that a
program can reach the API without holding it. The reasons for the rules of this page are in
[ADR 0098](../adr/0098-connections-of-the-credential-broker.md).

In this release a tenant defines connections and stores their credentials. **Calls through a connection arrive with a
later release of the module**: nothing is sent to an external API yet.

## 1. A connection

| Member | Meaning |
|---|---|
| `name` | Unique in the tenant, never changes: 1 to 63 lower-case letters, digits and hyphens, no hyphen at either end. The connection is addressed by it |
| `description` | Up to 500 characters |
| `base_url` | The base address of the API, `https://host[:port][/path]` |
| `private` | The address is in a private network (section 6); `false` by default |
| `scheme` | How the credential is presented (section 2) |
| `enabled` | `true` by default |
| `access` | The service accounts the connection admits (section 5); nobody by default |
| `credential` | Read only, absent while none is stored: `fingerprint`, `hint`, `key_version`, `written_at` |
| `status` | Read only (section 3) |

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

There are three, and none puts a credential in the query string or in the body.

| `scheme.type` | Other member | The secret is | Presented as |
|---|---|---|---|
| `api_key_header` | `header_name` | the whole value of the header | `<header_name>: <secret>` |
| `bearer` | none | the token | `Authorization: Bearer <secret>` |
| `basic` | `username` (not a secret) | the password | `Authorization: Basic` with `base64(username:secret)` |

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

## 3. Status

| `status` | Meaning |
|---|---|
| `disabled` | `enabled` is `false` |
| `no_credential` | Enabled, and no credential is stored |
| `ready` | Enabled, with a credential |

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

Check the address shown in the answer before you enter a secret again: the rule cannot stop a person who does not.

## 5. Who may use a connection

| Permission | Allows | Built-in roles, besides `owner`, `tenant-admin` and, for reads, `read-only` |
|---|---|---|
| `connection:read` | Reading and listing connections | `credential-manager`, `auditor`, `developer` |
| `connection:write` | Creating and changing a connection; enabling and disabling it | `credential-manager` |
| `connection:rotate` | Writing and replacing the credential | `credential-manager` |
| `connection:delete` | Revoking the credential; deleting a connection | `credential-manager` |
| `connection:use` | Calling an external API through a connection that admits the account | `connection-user` |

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
- a host name is accepted: the address it resolves to is checked when it is dialled, by the calls of a later release,
  against the list as it is then.

## 7. Audit

One row of the tenant's [audit log](audit.md) for each change, with resource type `connection`; a request that changes
nothing writes none.

| Action | Detail |
|---|---|
| `connection.create` | name, `base_url`, `private`, `enabled`, scheme, access |
| `connection.update` | name, each changed member as old and new, `credential_discarded` when true |
| `connection.delete` | name, `base_url`, whether a credential was stored |
| `connection_credential.write` | name, fingerprint, hint, key version, `replaced` |
| `connection_credential.revoke` | name, fingerprint |

The first secret sealed for a tenant also creates its data key, which writes its own row.

## 8. Configuration as a document

A tenant [document](declarative.md) has the member `connections`; an entry has the members of a creation and **no
secret**. `export` writes every connection, by name, and lists `connection <name>: credential` as left out for each that
has one. `apply` creates what is missing and updates what differs; a member left out leaves what the connection has
(`description: ""` clears the description); an entry whose `base_url` is `http` states `private: true`; a
connection that is not in the document is reported and never deleted; an update that would discard a stored credential is
a `conflict` and is not made (revoke the credential first). A plan decides on what it read: a credential written after
the plan was read is discarded by the update, and the audit record says so.

Reading a tenant for `export` or `apply` reads its connections, so **the caller needs `connection:read`**, whatever the
document holds. Setting `access` needs `connection:use`.

## 9. After an upgrade, deletion and moves

- **After an upgrade** from a release without connections, `createConnection` answers `409 upgrade_pending` until the
  operator ran `pandokos upgrade complete` ([upgrade guide](upgrade.md#the-upgrade-to-v06-connections)): a worker of the
  previous release would not erase connections with a tenant. A new installation has no such wait.
- **A suspended tenant**, like a tenant being deleted, is refused on every operation, reads included.
- **Deleting a tenant** removes its connections, credentials and access lists, and its data key goes with the tenant.
- **Moving an organization** carries them; the credentials cross sealed, with the data keys. The `rewrap` step of a move
  does not open them as a check yet ([move guide](organization-move.md#8-the-keys-and-the-bundle)).
