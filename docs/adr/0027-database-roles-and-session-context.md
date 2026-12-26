# 0027. Database roles, session context and pooler safety

- Status: accepted
- Date: 2026-11-12

Refines [ADR 0004](0004-postgresql-and-rls.md); does not supersede it.

## Context

ADR 0004 fixes forced row-level security keyed on `app.tenant_id`, one database role per process
role and compatibility with transaction-mode poolers. Building it showed four things the ADR
leaves open: how role names relate to login users; that a transaction-local setting reads as an
empty string, not as absent, on a reused connection; that the tenant list itself needs
protection although it is global; and what "works behind a pooler" requires of the driver.

## Decision

1. Four privilege roles with fixed names and no login, created by an operator script. Database
   users are members of exactly one of them. `serve` verifies each of its users at start and
   refuses a superuser, `BYPASSRLS`, the owner role, a user of two roles or an owner of objects.
2. All objects live in schema `pandokos`, are owned by `pandokos_owner`, and every statement
   qualifies names; `search_path` is not used.
3. Policies read the tenant through `pandokos.current_tenant_id()`, which maps an empty setting
   to NULL and fails on a malformed one; every tenant-scoped table has exactly one policy of one
   canonical form.
4. A second transaction-local setting, `app.scope = 'platform'`, read through
   `pandokos.platform_scope()`, marks platform sessions; global tables that describe tenants
   have policies in terms of it, granted per role. A transaction without tenant and without scope
   sees no protected row.
5. Pandokos keeps no session state on database connections: transaction-local settings, no
   prepared statements (`QueryExecModeExec`), transaction-level locks, one start-up parameter.
   The behaviour is the same with and without a pooler; there is no switch.
   A transaction of one statement is one round trip: the settings and the statement are sent
   together, up to one `Sync`, without `BEGIN`. The isolation then stands on two documented rules
   of the protocol: after an error the server skips what follows up to the `Sync`, and the implicit
   transaction, with its settings, ends at the `Sync`. Tests hold both rules, directly and through
   PgBouncer. A transaction still has one tenant.
6. Functions in the schema are not executable by `PUBLIC`; `SECURITY DEFINER` functions and views
   are allow-listed in the schema lint.

## Consequences

Users and passwords rotate without migrations. Statements are parsed on every execution; a
statement cache for direct connections can be added later. Parameters travel in text form: SQL
should cast explicitly (`$1::uuid`). The application, not the database, names the tenant: the
model defends against missing filters, not against arbitrary SQL on a runtime connection. Role
names are cluster-wide: one cluster per installation, or care with `CONNECT`. `LISTEN` needs a
direct connection.

## Alternatives considered

- Configurable role names: migrations become templates.
- Roles created by a migration: the owner needs `CREATEROLE`, and concurrent databases race.
- The raw `current_setting(...)::uuid` in each policy: errors on reused connections.
- A tenant list without policies: any role in any session could list tenants.
- A configuration switch for pooler mode: two behaviours to test, one more way to misconfigure.
- Session-level `SET` with a reset query: unsafe behind transaction pooling.

## History

- 2026-11: sprint 1.3 adds the transaction with neither setting (Unscoped), the provisioning transaction with both (ADR 0031), and one LISTEN connection per gateway (ADR 0030).
- 2026-11: sprint 2.1 adds lint rule L-19 (views run with the caller's rights) and the first view.
- 2026-11: sprint 2.2 adds restricted global catalogue tables read in any session, and insert grants for the worker on prices and the platform audit log ([ADR 0035](0035-catalogue-and-model-access.md)).
- 2026-11: sprint 3.1 adds the definer function record_auth_failure, executable by the gateway role only; the role still holds no privilege on the audit tables.
- 2026-11: sprint 3.2 adds the definer function ensure_usage_partitions, executable by the worker role only, and lint rule L-20 for partitions.
- 2026-11-18: recorded as accepted by the maintainer.
- 2026-11-18: sprint 5.3: two definer functions, `delete_platform_issuer_limit_rules` (admin role) and `record_unlimited_traffic` (gateway role); a tenant's session may update the time zone of its own tenant row ([ADR 0052](0052-administration-of-limits.md)).
- 2026-11-22: sprint 4.3 generalises the transaction that holds both settings, from provisioning to `store.ActInTenant`: the platform's scope and one tenant's, for what the platform does inside a tenant ([ADR 0061](0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)).
- 2026-11-22: sprint 4.3 adds `store.InTenant`, the same pair of settings on a platform transaction that is already open, for reads of a tenant that must stay on the connection and under the locks the transaction holds (the guard of `resetUserPassword`); the tenant setting it had is restored afterwards.
- 2026-11-23: sprint 6.3 adds the guard of closed tenants (the trigger `tenant_open`, the table `tenant_closed`), policies for the owner under `pandokos.erasure` on global tables, and five definer functions executable by the worker or admin role only ([ADR 0067](0067-tenant-deletion-stages-closed-tenants-and-kept-records.md), [ADR 0068](0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md)).
- 2026-12-02: a process holds the database user of its roles only: with `serve --role` a gateway holds the gateway user, an administration process the administration user and a worker the worker user, and none holds the owner's ([ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md), sprint 8.2).
- 2026-12-25: sprint 10.1 adds the transaction of one statement in one round trip (`store.TenantStatement` and its twins for the other scopes), used by the single reads of the request path and by the writer of the ledger. What needs two statements, or must undo a write after it, keeps `WithTenant`.
