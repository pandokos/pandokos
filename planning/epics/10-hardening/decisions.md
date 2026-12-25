# Epic 10 — decisions taken during the work

Taken without the maintainer present, on the mandate of 2026-12-25 ("proceed autonomously, record the decisions, we
review them together"). Each can be reversed; the last column says at what cost. The maintainer's own decisions are
marked **M**. Decisions inside a sprint are in section 12 of its `sprint.md`; the ones worth a review are repeated here.

| # | Decision | Why | To reverse it |
|---|---|---|---|
| **M** | Work on `epic/hardening` and its sprint branches only; `main` is not touched while v0.7.0 is being released | | |
| **M** | 10.2 is done by a specialised automated reviewer; the limitation is declared and 1.0 is released anyway | Nobody is available for an independent assessment | |
| E-1 | Five sprints instead of three: the removal (10.4) and the known security gaps (10.5) become sprints of their own | The removal touches about a hundred files in authentication, authorization and limits, and has the first migration that drops tables: it is not a bullet of a documentation sprint. The known gaps are closed before the assessor reads the code | Planning only |
| E-2 | The order is 10.4, 10.1, 10.5, 10.2, 10.3; the numbers 10.1 to 10.3 keep their meaning | About forty places of the documents and of the frozen history name them | Planning only |
| E-3 | One pull request for each sprint, into `epic/hardening`, squash-merged when the CI is green. None into `main` | The CI runs on a pull request whatever its base; `main` is the maintainer's | — |
| E-4 | The upgrade test starts from v0.7.0 (from `v0.7.0-rc.1` until its image was published, the same commit) | 1.0 upgrades from v0.7 only | — |
| E-5 | After 1.0: Kubernetes authentication to the key service, Valkey Cluster, `certificate_bound` in events, a move in service, revocation lists, provider-initiated logout, a separate subkey for webhook secrets, an envelope for each role | Features or additions, not defects; none is made harder by the promises of 1.0 | A later minor |
| E-6 | The defaults of retention stay "keep everything" (issue #196) | A finite default would delete data of installations at an upgrade: the maintainer's call. **To decide before the tag**: after 1.0 the change is a breaking one | Two defaults and the notes |
| 10.4 D-3 | `pandokos migrate` of v1.0.0 refuses an installation with anything of v0.4 not converted, names each item, changes nothing, and has **no flag to accept a loss** | Every item can be resolved on v0.7, where the change is audited | A flag |
| 10.4 D-5 | The marks of the mirror window (columns, the API member `legacy`) go too, beyond the published list | After the removal each is a constant, and only a migration that does not roll can drop a column | They cannot come back; nothing used them |
| 10.4 D-9 | Tenant names stay unique in the whole installation | Relaxing it later is compatible, tightening it would not be. A `409` still reveals that a name exists | A later minor |
| 10.4 O-4 | The tenant export loses the file `platform_issuers.ndjson`, inside format v1 | It would document an object that no longer exists | Keep an empty file |
| 10.4 review | `createMember` loses the mode that adds an existing account (`account: existing`, `user_id`, the flags of the CLI) | A user of the platform is a member of no tenant and the organization sets the memberships of its users, so the mode could only fail. 1.0 must not promise it | Adding a value to an enumeration is compatible |
| 10.4 review | The member `tenant_count` of a platform issuer leaves the API | It would always be 0 | Adding a member is compatible |
| 10.4 review | A platform key without a service account is refused, instead of using the role written in its row; the first key of an installation gets an account of its own | A key has no role of its own any more; the check of the upgrade refuses an installation with such a key | — |
| 10.4 review | The import of an organization refuses a bundle in which a tenant has no link to the organization, or a membership names a user of another directory | The triggers of the database do not run during an import, so nothing refused it | — |
| 10.4 review | Five functions of the schema without a caller are dropped, beyond the design | The migration that does not roll is the moment to do it, and they run with the rights of the owner | A migration |
