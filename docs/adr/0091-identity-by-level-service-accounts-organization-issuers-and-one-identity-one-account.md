# 0091. Identity by level: service accounts, organization issuers and one identity, one account

- Status: accepted
- Date: 2026-12-14

Records decisions D-3 to D-9, D-12 to D-14, D-16 and D-23 of [sprint 13.2](../../planning/epics/13-organizations/13.2-identity/sprint.md)
and the maintainer's answers O-1 to O-10 of that sprint, with M-7 and M-10 to M-14 of the accepted
[organizations design](../../planning/proposals/organizations-high-level-design.md) (§6); requirements ORG-09 to ORG-16
and ORG-28 (identity). Applies [ADR 0089](0089-organizations-the-third-scope-of-isolation-and-authorization.md) to
programs and people, and amends [ADR 0045](0045-trusted-token-issuers.md), [ADR 0056](0056-users-memberships-and-sessions-as-principals.md),
[ADR 0061](0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md),
[ADR 0082](0082-rolling-minor-upgrades-the-mechanism.md), [ADR 0087](0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)
and [ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md) (see their histories).

## Context

After sprint 13.1 an organization exists, but the identity model is the one of v0.4: a tenant registers its own token
issuers and a platform issuer lists the tenants it may act for, naming one by a claim of the token; platform keys and
the interim organization keys hold roles directly; a person is a platform user or a user of one tenant, and a
platform-managed user may be a member of tenants of several organizations. Three things do not fit an organization:

- a claim that **names the tenant** is a statement of the identity provider about a tenant of a customer, and one issuer
  serving tenants of several organizations lets one organization's provider speak for another's;
- a program that administers (a platform automation, an organization's pipeline) has a key and no token path, so the
  organization and the platform cannot use their own identity provider for it;
- a person who administers an organization has no home: a platform user is a member of no organization's tenants by
  design, and a tenant-managed user belongs to one tenant.

The release must also roll (ADR 0082): v0.4 instances keep authenticating with the tables they know while v0.5
instances are started, and nothing may be deleted or tightened under them.

## Decision

1. **Every credential belongs to a service account, every person to one level (D-3, D-4, D-5).** The platform has
   `platform_service_account` (roles are platform roles) and the organization has `organization_service_account` (roles
   are the three organization roles); a tenant's `service_account` is unchanged. A key and a token mapped to the same
   account do exactly the same things: the principal carries the account (`ServiceAccountID`, name, roles) and the two
   differ only in how they were presented (`KeyID`, `IssuerID`, `Subject`, certificate binding). A platform key reaches
   its account through the link table `platform_key_account`, because `platform_key` is a table of v0.4 and gains
   nothing; a trigger keeps `platform_key.role` equal to what a v0.4 instance reads (`platform-admin` when the account
   holds it, else the account's first role). `organization_key` gains `service_account_id` and loses `roles`: it was
   created by 13.1 and no release holds it (ADR 0082, amended). Each existing platform key gets an account of its own,
   `key-<key id>`, with the key's role (O-4): audit actors and revocation stay separate, and the operator merges by
   issuing new keys. No account is ever deleted, only disabled (D-23).
2. **Issuers belong to the organization; a tenant registers none (D-6, D-11).** `organization_issuer` has the columns of
   a tenant issuer of v0.4, certificate binding included, and is organization-scoped. The pair (issuer, audience) stays
   unique in the installation through `issuer_directory`, which gains the scope `organization`. A tenant reads the
   issuers of its organization (`getTokenIssuer`, `listTokenIssuers`) and maps identities of them onto its own accounts;
   `createTokenIssuer`, `updateTokenIssuer`, `deleteTokenIssuer` and the permissions `token_issuer:write` and
   `token_issuer:delete` are removed at once, as 13.1 removed `createTenant` (O-10). The platform issuer stays for the
   platform's own programs.
3. **One identity, one account, and no tenant claim (D-6, D-7).** `identity_mapping` holds every mapping of an
   organization issuer, with `UNIQUE (issuer_id, subject)`: a tenant account (`tenant_id` and `service_account_id`
   together, checked by trigger) or an organization account. A second mapping of the same identity anywhere in the
   organization is refused by the constraint, so it holds against concurrent writers of different tenants; the answer
   (`409 identity_already_mapped`) says no more than that. A token needs no claim to name its tenant, and none is read on
   an organization issuer: the mapping names it. A tenant sees the rows of its own accounts only; the organization sees
   the rows of its own accounts only and never a tenant's mapping; the gateway reads the one mapping of the token it
   serves, in the tenant's session. Platform programs map through `platform_subject_mapping`, a global table.
4. **Accounts of the platform and of the organization never call a model (D-7, O-9).** A token whose identity is such an
   account on the inference listener is `401 unauthenticated`, reason `account_not_for_inference` (as an organization key
   on the gateway always was); `Decide` gives an organization principal no tenant permission, and in a tenant it acts
   only through a support action. A tenant principal from a token is what it was; tokens of platform and organization
   accounts on the administration listener stay behind `tokens.admin_listener`.
5. **Users of an organization (D-12, D-13).** A user of an organization is an `app_user` row (`tenant_id` null) that
   `organization_user` places in one organization with its organization roles; its local account is in
   `organization_local_account`, unique by `(organization_id, username)`. Memberships, sessions, password rules,
   throttling and the audit actor are the existing ones. The organization writes users through definer functions and
   reads them through functions that return metadata and never a hash (no policy of `app_user` names the organization
   scope, L-26). `signIn` takes an optional `organization`: with it the account is looked up there, and an unknown
   organization answers exactly as an unknown user, the throttle key including the organization; without it the
   installation's accounts are checked as before, platform administrators and tenant-managed users, whose usernames stay
   installation-wide (O-7). The organization sets the memberships of its users in the organization's tenants and the
   roles there (O-6: `organization_user:write` covers it; the organization administrator acts in a tenant as its owner
   would, as it already creates tenants and their owners). A tenant administrator reads these members and may remove
   one, and adds only users the tenant manages. An organization user is marked `managed_by: organization`.
6. **Platform users belong to the platform (D-14).** A platform user is a member of no tenant. A platform-managed local
   user with memberships is split at completion into one organization user per organization, same username, same
   password hash (copied inside the database, never leaving it), its memberships and roles there; the original loses its
   memberships and is disabled unless it holds a platform role, in the pass that removed the last one, with the audit
   row `identity.split_disable`. Federated platform users keep their memberships through the platform provider,
   counted and warned about, until the sign-in provider of an organization exists (ORG-17, sprint 13.4). A username that
   the organization already holds is not split there and is listed (`username_taken`).
7. **An organization in its tenants (D-16, D-17).** `openOrganizationSupportAction` writes a `support_action` row that
   names the organization (ADR 0061 applied to it); the permissions are the same closed list, the same reason and
   lifetime. The organization principal uses it only by naming the action in the header `X-Pandokos-Support-Action`; the
   route then runs in the organization's transaction and binds the tenant (`BindOrganizationTenant`), never as an
   ambient right of the organization; the action is re-read in that transaction, and what it does is audited in the
   tenant's log, with the action's ID, and in the organization's. The tenant sees and ends it with its own permissions;
   the organization closes it (`closed_by` `organization`). Credential oversight (list, read, disable, revoke with a
   reason) belongs to the `llm-gateway` module, with its two permissions, through a kernel helper that binds the tenant.
8. **The administration listener may ask for a certificate (D-18).** See [ADR 0087](0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md).
9. **The conversion, in three moments (D-8, D-9, D-20, D-22).** One idempotent function, `identity_convert()`, called by
   the migration, by every pass of the worker job `organizations`, by the administration process at start and by
   `pandokos upgrade complete`; the function `identity_legacy()` lists what it leaves.
   - *Before completion*: tenant issuers and their mappings are **mirrored** into the tenant's organization under the same
     identifiers, and platform keys are adopted. A change by a v0.4 instance (a new, changed or removed issuer or
     mapping; not a rename of an issuer) is followed within one pass; a mirrored registration follows v0.4 for its
     members. v0.5 refuses to change or delete a mirrored issuer or mapping and to disable a platform service account
     (`409 upgrade_pending`): a v0.4 instance would not follow. New issuers, mappings, accounts and users are created
     freely, and a v0.4 instance does not accept them (it fails closed) until it is replaced.
   - *At `upgrade complete` and in every pass after*: the mirrors become the organization's own rows and those of v0.4
     are deleted; each platform issuer that lists the tenants of one organization (and holds no platform mapping and no
     identity mapped in two tenants) becomes an issuer of that organization, mappings keeping their identifiers; platform
     users are split (item 6). A limit rule that names a mapping keeps its identifier and names the identity after the
     conversion.
   - *Until v1.0.0*: what could not be converted is served as in v0.4 and listed. A platform issuer that lists tenants of
     several organizations, or maps an identity in several tenants, or holds platform mappings
     (`has_platform_mappings`), is **legacy**: it is served by the v0.4 path, tenant claim included, on the inference
     listener (and, for one with platform mappings, on the administration listener), until the operator moves it or
     removes tenants from its list; no tenant can be added to its list (`putPlatformIssuerTenant` is removed) and no
     platform mapping can be created on it (`409 issuer_legacy`). The list is `pandokos upgrade status`,
     `GET /v1/identity/legacy`, the gauge M80 and the warning in the log; the counter M81 counts the tokens served by the
     path. Removal is part of the 1.0 release (ORG-28). The reasons are `several_organizations`,
     `identity_in_several_tenants`, `has_platform_mappings`, `tenant_without_organization`, `tenant_closing`,
     `mirror_conflict`, `username_taken` and `pending`.
10. **Deleting an organization issuer is refused while a tenant limit rule names one of its identities.** A limit rule
    names an identity of the tenant, and the foreign key that held it is replaced by constraint triggers of the same
    name in the gateway's own migration ([ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md),
    amended). The answer is `409 issuer_in_use`: no silent deletion of a tenant's rules by an organization. Deleting a
    tenant's own mapping still deletes its rules, as before.
11. **Owner policies, and the log the gateway reaches (D-23 and sprint 13.2, §6).** Migration 0022 adds policies for
    `pandokos_owner` on `platform_key`, `platform_issuer`, `app_user` (platform rows), `platform_role_assignment`,
    `user_session`, `signin_throttle`, `support_action` and `platform_audit_event` (the actions of the migration's
    functions and `auth.failure`): they serve its definer functions only and no runtime role gains anything. The gateway
    role gains `SELECT` on `identity_mapping` under the tenant policy and `EXECUTE` on four functions; it reaches
    `platform_audit_event` and `organization_audit_event` only through the definer function that records the failure of a
    token whose identity is no tenant's (`record_organization_token_failure`), as it reaches the tenant's log today
    through `record_token_auth_failure`.
12. **Erasure (D-23).** An erased organization loses its mappings, issuers, keys, accounts and local accounts; the
    `app_user` rows of its users stay, disabled and emptied, as audit actors.

## Boundaries that changed

- **Owner policies** (item 11): the owner role can now read and write platform rows it could not before; a test of the
  isolation suite asserts that no runtime role gained access.
- **Sign-in per organization**: a username is unique within an organization and a name is not a secret, but the answer
  of the sign-in, its timing class and its throttle must not reveal whether an organization or a username exists; an
  unknown organization is an unknown user. Tenant-managed users and platform administrators keep signing in without it.
- **Bearer tokens on platform and organization accounts**: a bearer token of an account that administers is more
  valuable than one of a tenant workload. The guide says so, recommends `require_certificate_binding` for these issuers
  and names Keycloak as the provider tested for it; the administration listener requests a client certificate for them
  (ADR 0087, amended). Revocation of one token before `exp` is still not possible: disable the account, delete the
  mapping, or let it expire.
- **The rolling window**: a revocation made through v0.5 is not followed by a v0.4 instance for what v0.4 cannot see.
  The cases that matter are refused (`upgrade_pending`); the rest is documented, with the order *roll out, complete,
  then manage*.

## Consequences

- A token authenticates as the same service account before and after conversion: identifiers are kept, `UNIQUE (issuer_id, subject)`
  holds, and the upgrade suite compares account by account with the real v0.4 binary.
- A tenant administrator cannot register an issuer: whoever relied on it asks the organization. Release notes name the
  removed operations and permissions and the CLI answers a removed command with the new one.
- An organization user and a platform user of the same person are two users with two usernames to remember; the split
  lists each, and only the organization is new at sign-in.
- Changing the `jwks_uri` of an organization issuer reaches the tenant accounts mapped on it; the organization's administrator
  already reaches them through memberships and support actions.
- The legacy path stays in `authn` until v1.0.0 and is counted (M81); the tables of v0.4 (`trusted_issuer`,
  `subject_mapping` rows of tenant issuers, `platform_issuer_tenant`, `platform_key.role`) are dropped by a later
  non-rolling migration.
- Tenant move carries mappings in the v0.4 form until sprint 13.4, and the destination's conversion places them.
- The sign-in provider of an organization (ORG-17) and the per-organization transit key (the rest of ORG-25) are not
  delivered here; they move to sprint 13.4 (maintainer, 2026-12-14).

## Alternatives considered

- **Two code paths until completion** (write the old and the new model from v0.5). It needs triggers on tables of v0.4,
  which ADR 0082 forbids, and a window in which the two disagree; refused (O-8). The mirror is read-only instead.
- **Writing both models** from every operation. Same objection, and every operation would carry two transactions' worth
  of failure cases.
- **A column on `app_user`** to say which organization a user belongs to. `app_user` is read by v0.4 and by every
  sign-in; a column that must be filled for existing rows and constrained is refused by ADR 0082, and an organization
  policy on it would break L-26. A placement table with definer functions keeps the table as it is.
- **One table per kind of mapping** (tenant account, organization account). Two tables cannot hold one uniqueness over
  the identity; a single `identity_mapping` with a check on which columns are set does.
- **A tenant claim on organization issuers** (as the platform issuer has). Rejected by M-11: the identity provider would
  speak for the tenant, and one claim mistake would cross a tenant.
- **Deleting an issuer together with the tenants' limit rules.** Rejected: an organization would silently delete another
  scope's records.

## Amendment (sprint 13.4)

A federated platform user is **adopted or legacy** ([ADR 0096](0096-the-sign-in-provider-of-an-organization.md)): one whose memberships are all in
tenants of one organization and who holds no platform role becomes a user of that organization when it registers a provider with the
platform provider's issuer; any other stays as it is until v1.0.0. The people of an organization may be federated, through that
organization's own provider, with identities per organization.

## History

- 2026-12-14: proposed with sprint 13.2.
- 2026-12-17: amended by sprint 13.4: federated platform users are adopted by their organization or stay legacy; the people of an organization may be federated ([ADR 0096](0096-the-sign-in-provider-of-an-organization.md)).
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
- 2026-12-25: amended by sprint 10.4 ([ADR 0108](0108-the-removal-of-what-v0-5-deprecated.md)): the legacy halves of identity by level are removed (the mirrors, the platform issuers that list tenants, `PlatformKey.role`, the conversions).
- 2026-12-26: the public answers about the sign-in of an organization (`getAuthMethods`, `startOidcSignIn`) do the same number of statements for a name that no organization has, for a suspended organization and for one without an enabled provider. The refused start of an unknown name leaves its row in the platform's log. *Refused:* writing the row after the answer, which needs a queue that a shutdown must empty.
