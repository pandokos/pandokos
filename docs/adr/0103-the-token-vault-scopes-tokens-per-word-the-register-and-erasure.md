# 0103. The token vault: scopes, tokens per word, the register and erasure

- Status: accepted
- Date: 2026-12-23

Records decisions S-4, S-5, S-6, S-10 and S-12 of the accepted
[pseudonymization proposal](../../planning/proposals/pseudonymization-high-level-design.md) as built, and the decisions
of the [design of sprint 16.2](../../planning/epics/16-pseudonymization/16.2-the-vault-and-the-direct-api/sprint.md);
requirements PSN-01, PSN-04, PSN-05, PSN-08, PSN-09, PSN-14 and PSN-16. Refines
[ADR 0033](0033-vault-formats-and-key-identifiers.md),
[ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md) and
[ADR 0102](0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md). The guide is the
[pseudonymization guide](../operations/pseudonymization.md).

It amends **K-12** and **P-9** of the
[kernel and modules proposal](../../planning/proposals/kernel-and-modules-high-level-design.md): the vault is no longer
one token for each value in the whole tenant, but one set of tokens for each scope the caller names.

## Context

A program must be able to give a model, or another service, texts without personal values, and to get the values back
later. The values must stay linked to tokens between calls, one person must be erasable, and no output of the product may
hold a value. A vault with one token for each value in the whole tenant is a store of every name of every customer that
nobody can erase by person.

## Decision

### The vault

1. **A vault for each scope** (S-4). A scope is a name the caller chooses. It is in the body of a request, never in a
   path or a query. Inside a scope a value keeps its token; the same value has unrelated tokens elsewhere.
2. **One token for each word of a name, one for any other value** (S-5): `<NAME_1> <SURNAME_2>`, `<PHONE_1>`. The label
   (`NAME` or `SURNAME`) is stored when the word is first seen and is a help for the model; the number is the identity.
   People, first names and surnames share one counter. Numbers are never used twice, which the database enforces with a
   trigger on the counters.
3. **Six tables** of the module, under forced row-level security: settings, scope, counter, entry, person and the link
   of a person to entries. No foreign key cascades: the code deletes in a fixed order, the same at an erasure, at the
   retention and at the deletion of a tenant.
4. **One key domain**, (`pseudonymization`, `token-vault`). Values are sealed under the tenant's data key and found by a
   keyed fingerprint that holds the scope, the kind and the normalized value, so rows of two scopes show nothing in
   common. The token is sealed with the value and compared when opened. The kernel gains `SealMany`, which seals many
   values with one unwrap of the data key, and nothing else.
5. **`restore` is `normalized` (default) or `exact`.** Kinds are fixed words and labels are computed; the labels of
   English and Italian are reserved now.
6. **Similar words**, off by default, only with `normalized`: a new word one slip from a declared or listed name of the
   scope takes its token, never the reverse, reported and recorded. Built after a measurement on foreign names: another
   person's word took a registered token in 0.030% of the cases, slips recovered 82.9%, 56.6% for Chinese names
   ([experiments](../../experiments/pseudonymization/README.md)).

### The register

7. **A caller may declare people** (S-12): `register` and `remove`. A declared name is written
   `<PERSON_3:NAME_1 SURNAME_2>`; declared values are found without the recognizer (S-6). Names are objects, `{text}` or
   `{given, family}`. An unknown member is refused with the path of the object that holds it, never its name.

### The direct API

8. **Thirteen operations of the administration API** (S-10), with four direct permissions; the fourth,
   `pseudonymization:export`, reads every value for the tenant's export and is held by `owner` and `tenant-admin` only
   (History). Only protecting has a built-in role of
   its own, `pseudonymization-user`. The consequence, stated plainly: **the process with the administration role opens
   personal values**. The gateway role has no privilege on these tables until sprint 16.4.
9. **A recognizer that does not answer refuses the call** with `detect: all`: there is no fall back.
10. **A scope is written under a lock on its row**, read again if its version changed. A read takes no lock and checks
    the version twice. The recognizer never runs inside a transaction.
11. **No idempotency key**, because the kernel would store a hash of the texts and the answer. No free `reason` in a body:
    a sentence an operator types can hold a name.

### Retired scopes and erasure

12. **Under a retired name nothing new is issued** (S-4): protect, register, remove and configure answer
    `scope_retired` with the successor; restore and check read the retired scope's own entries. A number is so never read
    as another scope's.
13. **Erasure works over the group** of a scope and the scopes retired into it, and reports what matched nothing.
14. **A scope erased whole keeps only a keyed fingerprint of its name**, and its counters; an erased person leaves no
    identifier. A scope and the tenant's data key are created only by a call that writes.
15. **Unused entries** are deleted by the worker after the period the tenant sets; none by default.
16. **Restoring is audited**, with tokens and never values, in the tenant's audit log, in rows of at most 200 tokens;
    registering, removing, erasing, retiring and configuring are audited too; protecting is counted. The load was measured: the rows stay in the audit log. A tenant that sustains 100
    restorations a second is served in about 10 ms (95th percentile, on a machine with free CPU); the most for one tenant
    is about 300 to 500 a second, and less on a busy server. A table of the module for these rows remains the way out if
    a tenant needs more.

### What erasure does not do

Erasing deletes rows. It is immediate in the database and is **not** cryptographic erasure: the tenant's data key still
exists, so backups and archived logs can be opened by who holds them and the key-encryption key, until they expire
([ADR 0068](0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md)). There is no data key per person: a
backup holds the wrapped key too. A process with the administration role alone has no listener for key changes, so it may
hold the derived keys of a deleted tenant for the lifetime of its cache, 15 minutes at most. After a lost
key-encryption key the recovery deletes the scopes erased whole, whose names can no longer be found, with their counters:
a text that still holds their old tokens must not be restored under such a name again.

## Consequences

- A tenant has a store of personal data, bounded by scope and erasable by person. It is the part of the product where a
  mistake does most harm: tests plant values and search every output for them.
- A process that held no readable secret, the administration one, now reads the vault and the texts.
- The name of a scope and the identifier of a person are in clear while in use: the caller must keep personal data out of
  them.
- A caller that merges contacts must change the name it sends.
- Scope rows are kept after an erasure, and count towards the limit of scopes of the tenant.
- Sprint 16.3 adds patterns, terms and policies ([ADR 0104](0104-detection-policies-and-refusal.md)); 16.4 puts the module inside the gateway, with its own grants; 16.5 the
  export and the proof of the move.

## Alternatives considered

- **One vault for the tenant.** No erasure by person, and every name of every customer in one set.
- **A token for each written form of a name.** A person is split, and the model cannot tell the forms belong together.
- **Deciding who is who.** Rules that join forms join two people and restore a wrong value (experiments). Only the caller
  declares people.
- **Answering under a retired name with the successor's tokens.** A number can then be read as another scope's.
- **A data key for each person.** No better in backups than deleting rows, and much more machinery.
- **A separate listener or role for the direct API.** A second API with its own contract, checks and errors.

## History

- 2027-01-01: amended by [ADR 0115](0115-what-the-module-does-alone-and-who-decides-on-a-known-word.md): the kinds of a stored value are those of the recognizer's contract, with `name`, `text` and `other`, nothing stored by 0.x is read, and the role of a name word comes from the recognizer; points 2, 5, 6 and 7: one comparison for every kind, a name given as one text is one word, and similar words are judged by the recognizer.
- 2026-12-24: decision 8 amended by sprint 16.5, decided by the maintainer: the export of a tenant holds the values of the vault only on request ([ADR 0069](0069-tenant-data-export.md)), through `exportVaultValues` and its own permission, `pseudonymization:export`. A row of audit with tokens and counts is committed before the values of each piece leave.
- 2026-12-24: accepted by the maintainer after review, for release v0.7.0.
