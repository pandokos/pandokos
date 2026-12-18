# 0096. The sign-in provider of an organization

- Status: accepted
- Date: 2026-12-17

Records decisions D-15 to D-22 of [sprint 13.4](../../planning/epics/13-organizations/13.4-organizations-and-cells/sprint.md) and
the maintainer's answers O-5 and O-9 of that sprint, with §9 of the accepted
[organizations design](../../planning/proposals/organizations-high-level-design.md); requirements ORG-17 and IAM-09. Extends
[ADR 0058](0058-openid-connect-relying-party.md) (the relying party is built per provider),
[ADR 0091](0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md) (the people of an organization
may be federated) and [ADR 0090](0090-a-key-encryption-key-per-organization.md) (a second purpose of the organization's key).

## Context

Since sprint 13.2 an organization has users of its own, with local accounts, and the installation has one OpenID Connect provider
for its platform administrators and the people it manages itself (ADR 0058). A customer's people expect to sign in through the
customer's own provider, with the groups that provider keeps, and an installation with a hundred organizations cannot hold a
hundred providers in a configuration file. The provider is the customer's: its address, its client secret and its groups are data
that a customer writes, which makes the registration a surface for a request that the platform makes on a customer's behalf.

## Decision

1. **One provider per organization, as one row (D-15).** `organization_signin_provider` holds the issuer, the client ID, the
   client authentication (`basic` or `post`), the scopes, the accepted algorithms, the claims of name, e-mail and groups, the
   group rules, `auto_provision`, a display name and `enabled`. The **client secret is sealed under the organization's key**
   (`SealOrganizationSecret`, form `0x04`, purpose `signin-provider`, as the webhook's secret of ADR 0094) and is in no response,
   audit detail, log line, problem, metric, notification, export or declarative document. It is written only under the active
   version; the rewrap pass seals it again when the key rotates, a version that still seals it is not retired, and the erasure of
   the organization deletes the provider before the keys.
2. **One callback address, and the organization in the stored transaction (D-16).** The redirect address is the installation's
   (`<auth.public_origin>/v1/auth/oidc/callback`), the same as the platform provider's. The organization of a sign-in is stored
   with the transaction (`oidc_login.organization_id`) when it starts; the callback never reads it from the request, so a code of
   one provider cannot be redeemed as another organization's.
3. **Identities per organization, in a table of their own (D-17).** A federated user of an organization is identified by
   (organization, issuer, subject) in `organization_user_identity`; the same subject of the same issuer in two organizations is two
   users. `user_identity` stays the platform provider's, unique in the installation.
4. **Roles under rules (D-18, O-9).** Rules are `organization:<role>=<group>` for the three organization roles and
   `tenant:<name>:<role>=<group>`, at most 200; `platform:` is refused. With organization rules, a federated user's organization
   roles are exactly what the rules give at each sign-in, its memberships of source `idp` follow the tenant rules, and the
   administrator cannot change the roles of such a user by hand. Whoever writes a rule must hold every permission of its role
   (ADR 0060): only `organization-admin` writes the provider.
5. **What discovery discloses (D-19, O-5).** `getAuthMethods?organization=NAME` says that an organization has an enabled
   provider, with its display name. That tells an anonymous caller that an organization of that name has a provider and nothing
   about its local accounts. Any failure to start a sign-in (no organization, no provider, a disabled or suspended one, an
   unreachable provider) gives the one redirect of an outage, and the callback never says why.
6. **Permissions (D-20).** `organization_signin_provider:read` (`organization-admin`, `organization-auditor`) and `:write`
   (`organization-admin` only): choosing where people authenticate is not reading it.
7. **After the completion, switchable, and egress (D-21).** The provider is used only after `pandokos upgrade complete`
   (`409 upgrade_pending` before: the secret needs the organization's key, and a v0.4.1 instance would read a sign-in
   transaction of an organization as the platform's). `auth.organization_oidc.enabled` switches the feature off for the
   installation. An address that a customer supplies must resolve to public addresses unless its host is in
   `auth.organization_oidc.private_hosts`; the rule of ADR 0071. Registration does not contact the provider.
8. **Federated platform users are adopted or legacy (D-22).** A federated platform user whose memberships are all in tenants of one
   organization and who holds no platform role becomes a user of that organization when it registers a provider with the
   platform provider's issuer (the same account and memberships, the identity moved, sessions ended, `identity.federated_adopt` in
   both logs). Any other stays as it is until v1.0.0.

## Consequences

- A customer chooses where its people authenticate, and a customer's administrator can make the platform request an address of the
  customer's choice. The checks of ADR 0071 and the absence of a request at registration bound it; the threat model records it.
- A compromised provider of one organization signs people into that organization only, with roles that its rules allow.
- The platform's provider stays for platform administrators and the people the platform manages.
- A provider's issuer may equal an organization issuer's (a token issuer, ORG-17) without either knowing: they are different objects.
- When the re-wrap job reseals a client secret under a new version of the organization's key, the row of the organization's log
  (`organization_signin_provider.reseal`) is written in the same transaction as the reseal, and the row of the platform's log is
  written in a separate transaction after it: a crash between the two commits leaves the reseal without its platform-log row. The
  organization's row is the complete record; the platform's log can miss that one row.
- A put without `client_secret` keeps the stored one only while the issuer stays: a new issuer needs the secret again, so that a
  kept secret is never posted to a token endpoint that the writer chose.

## Alternatives considered

- **Providers in configuration.** One deploy for each customer, and the secret in a file the operator holds for the customer.
- **A callback address per organization.** An address to register at every provider and an edge rule for each organization; the
  stored transaction does the same work for one address.
- **Reusing `user_identity`.** It is unique in the installation, which an organization's people must not be.
- **Several providers per organization.** Not asked for; a second row would need a choice at sign-in.

## History

- 2026-12-17: proposed with sprint 13.4.
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
