# 0080. Supported majors of PostgreSQL and Valkey

- Status: proposed
- Date: 2026-12-01

**Amends** [ADR 0075](0075-upgrade-policy-and-the-tested-upgrade.md) (point 8: "PostgreSQL 16 or later" now says
which later majors are tested and when) and [ADR 0078](0078-the-shared-counter-store.md) (point 15: the same for
Valkey). Requirement OPS-13.

## Context

The product says "PostgreSQL 16 or later" and "Valkey 8.0 or later", but what was tested was a list of jobs that
grew one at a time: the suite on PostgreSQL 16 and 18, on Valkey 9 and 8. PostgreSQL 17 was never run, nothing
said when a new major enters the tests, and Dependabot did not know which pin was a floor: it proposed to move
the Valkey floor to 9 (pull request #108) and the reference deployments to PostgreSQL 19 (#109, #111), which
would make an existing data directory unusable on the next `docker compose pull`. Dependabot's ignore rules apply
to a directory and a dependency, so one file cannot hold a floor that must not move and a latest that must.

## Decision

1. **Every major from the declared floor to the latest stable is supported**: PostgreSQL 16 to 19 and Valkey 8 to
   9 today. "Or later" means up to the latest stable major that the tests run, not any future one.
2. **The floor and the latest run on every change; the majors in between every night.** The job `test` of
   `ci.yml` runs the whole suite on the floors (legs `floor` and `release`), on the latest PostgreSQL (leg
   `pg-latest`) and on the floor of Valkey (leg `valkey-floor`); the legs that do not name Valkey run its latest.
   The job `suite` of `scheduled.yml` runs the same steps every night on every pair of a supported PostgreSQL major
   and a supported Valkey major.
3. **A nightly failure on an intermediate major blocks the next release** until it is fixed or that major is
   excluded by a decision recorded in this ADR's history and in the release notes.
4. **The floor rises only by a decision**, typically when the community ends its support of that major, announced
   in the release notes of the release that raises it.
5. **A new major enters as "latest" within weeks of its release**, through the Dependabot pull request on the
   latest file; the major it replaces becomes an intermediate with a file of its own.
6. **One file per major, one Dependabot rule per file.** The test servers are a base file and one overlay per
   major, each in a directory of its own: `test/db/compose.yaml` (the floor), `test/db/pgN/compose.yaml` (each
   intermediate), `test/db/latest/compose.yaml`; `test/valkey/compose.yaml` (the latest) and
   `test/valkey/floor/compose.yaml`. The floor's and the intermediates' directories ignore new majors (patch and
   digest updates still come); the latest's has no ignore rule. `PANDOKOS_TEST_PG` and `PANDOKOS_TEST_VALKEY`
   (`floor`, `latest` or the number of an intermediate) pick the overlay in `up.sh`. A repository test
   (`TestSupportedMajors`) holds the files, `up.sh`, the CI legs, the nightly matrix and Dependabot to this record.
7. **The reference Compose deployments change major by a decision**: Dependabot ignores the new majors of
   PostgreSQL and Valkey there, and a reference adopts the latest tested major at the next minor release, with a
   guide to move the data of an existing installation.
8. **The restore drill restores from the floor into the latest**: its source and target run the floor, and its
   later major extends the service of `test/db/latest/compose.yaml`, so that it moves with the latest without a pin
   of its own.

## Consequences

- PostgreSQL 19 is tested on every change from now; 17, never run before, runs every night.
- The reference deployments stay on PostgreSQL 18 and Valkey 9 for now; by point 7 their move to PostgreSQL 19 is
  for the next minor release (v0.4.0), with a guide, like the move from 16 to 18 in v0.3.0.
- The pull request that brings a new major to the latest file also adds the directory of the major it replaces,
  its Dependabot entry and its value in the nightly matrix; the repository test fails until it does.
- The nightly suite costs eight runs of the suite a night (four PostgreSQL majors by two Valkey majors).

## Alternatives considered

- **Testing every major on every change:** four times the cost of the job `test` for majors that almost never
  differ; the floor and the latest are where differences show first, and a nightly run finds the rest before a
  release.
- **Only the floor and the latest:** the majors in between would be supported without ever being run; PostgreSQL 17
  was in that state.
- **One file per product with grouped Dependabot rules:** an ignore rule cannot tell two pins of one image apart
  in one directory.
- **Letting Dependabot move the reference deployments:** a new major of PostgreSQL does not open the data
  directory of the previous one; that is a migration with a guide, not an update.

## History

- 2026-12-01: proposed.
