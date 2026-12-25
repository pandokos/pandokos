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
| E-4 | Until v0.7.0 is tagged, the upgrade test starts from the commit of `v0.7.0-rc.1` | The final tag goes on the same commit; 1.0 upgrades from v0.7 only | Move the pin to the final tag after the merge of `main` |
| E-5 | After 1.0: Kubernetes authentication to the key service, Valkey Cluster, `certificate_bound` in events, a move in service, revocation lists, provider-initiated logout, a separate subkey for webhook secrets, an envelope for each role | Features or additions, not defects; none is made harder by the promises of 1.0 | A later minor |
| E-6 | The defaults of retention stay "keep everything" (issue #196) | A finite default would delete data of installations at an upgrade: the maintainer's call. **To decide before the tag**: after 1.0 the change is a breaking one | Two defaults and the notes |
