---
id: EPIC-17
title: Recognition boundary
status: done
release: v1.0
depends_on: [EPIC-16, EPIC-10]
---

# Epic 17 — Recognition boundary

## Outcome

**The recognizer finds. Pandokos replaces.**

Version 0.7 finds personal data in two places: the binary of Pandokos has Italian lists, rules and formats, and the recognizer has a
model for Italian. After this epic there is one place. The recognizer finds every kind of data, in five languages and six countries, and
says what each value is. Pandokos replaces what the recognizer finds, and by itself replaces only the values a scope already knows.
Without a recognizer the module works, and a test of the repository fails if a list of words or a rule that finds data comes back
into the binary.

The design is the [recognition design](../../../planning/proposals/recognition-design.md), written in seven steps; "step" below refers to it. It
amends the [pseudonymization proposal](../../../planning/proposals/pseudonymization-high-level-design.md) and ADRs 0102, 0103, 0104 and 0112.

**It comes before the tag v1.0.0.** From 1.0 on, the names of the API, the members of a policy and the contract of the recognizer are
stable (ADR 0112), and this epic changes all three.

## How the sprints are ordered

The riskiest first. The new recognizer is built **beside** the one of v0.7 in sprint 17.1, and Pandokos goes on using the old one:
`main` works after each sprint. Sprint 17.2 makes the switch and deletes what is left behind.

| Sprint | What it delivers | What can stop it |
|---|---|---|
| 17.1 | The new recognizer: contract version 2, rules as data for six countries and five languages, lists of names | a measured kind under its bar; Italian more than one point below v0.7; time and memory |
| 17.2 | Pandokos uses it, and everything that finds data leaves the binary | |
| 17.3 | Pandokos alone: known and declared values, similar words, the tenant's terms | |
| 17.4 | Upgrade, proof, documents, and 1.0 again | |

## Sprints

### 17.1 The new recognizer

- The server of v0.7 with contract version 2 (step 6): the request names the kinds, the language, the country and the candidates; the
  answer has findings that do not overlap, with kind, canonical form and the parts of a person, and a verdict for each candidate; no
  scores; an unknown kind, language or country is an error that names it; `GET /v2/info` is the catalogue, with the level of each kind
  and one digest of everything the answers depend on. The trial contract and its 59 tests are the starting point
  ([trial](../../../experiments/pseudonymization/contract/README.md)), with the points decided in step 6.
- The engine without Presidio (step 7): the model `Horizon-Labs/pii-redactor-base` in 8 bits, pinned by digest, read by groups of
  labels with the measured thresholds; rules written as data, checked by `python-stdnum` and `phonenumbers`. The shapes taken from
  Presidio carry its licence notice.
- A module is a folder of data: one for each of the six countries (IT, FR, DE, ES, GB, US), one for each of the five languages (it,
  en, fr, de, es), one international (steps 2 to 4).
- The kinds and their levels (step 3), the address as one finding with its two thresholds and the street shapes of each country.
- Names: one part for each word, titles and particles from the language module, given and family roles where the language has lists
  (step 5). The lists of names and common words for the five languages, each with its source and licence in the image; Italian as in
  v0.7; English from the British source only.
- Verdicts on known and similar words, with the one bar of step 5.
- The expression for web addresses rewritten or bounded: the one tried is slow on hostile text. The limits of the request measured
  again with this model, and the contract says the new ones.
- The measures of the design as tests of the product, with floors, by kind, language and country. `place` in tables measured with the
  rule that does not join words across cells.

**Gate.** On the reference server: every measured kind replaced 90 times in 100 or more in each language and country it is declared
for, and 3 harmless words in 100 or fewer; on the Italian sets of v0.7, names and addresses within one point of v0.7; 100 ms for a
chat message at the 95th percentile; 1,000 MB. If it is missed, the maintainer decides before 17.2.

### 17.2 Pandokos uses it

- The client of contract version 2. Kinds, parts, canonical forms and verdicts come from the answer; Pandokos applies a verdict
  without exception (step 6, "who decides").
- Language and country: defaults of the tenant, members of the direct API, headers of model calls and attributes of a marker; the
  nearest to the text wins (step 4). What is remembered of the answers is kept by language, country and kinds.
- A policy always lists its kinds, with the new names; a kind the installation cannot find is refused when the policy is written, and
  so is a national kind for a tenant without a country. The catalogue comes from the recognizer. No policy means known values only.
- Known name words are sent as candidates, marked `known`.
- The names of tools and members of a model call are judged by the recognizer, as one more text of the same request.
  *Corrected on 2027-01-01, while building 17.2: they are not read, in v0.7 neither, and go to the provider as they are.
  The identifier that is read is the name of a participant.*
- Everything that finds data is deleted from the binary: the rules, the lists, the roles, and the patterns for e-mail, phone, card,
  bank account and national codes. The old recognizer goes with them. The test that keeps them out.
- The labels written in tokens, by kind and language (step 3).

### 17.3 Pandokos alone

- Known values without a recognizer: compared by canonical form where the recognizer gave one, as whole words otherwise; spaces and
  punctuation ignored only in values with digits (step 5).
- Declared values: a person given as one text, a person given with first name and surname, words that are not one person.
- Similar words: found by Pandokos, sent as candidates marked `similar`, offered only where the recognizer says the language has lists.
- The tenant's terms and rules.
- Without a recognizer every occurrence of a known word is replaced; with one, the verdict is the default.

### 17.4 Upgrade, proof and 1.0

*Rewritten on 2027-01-01: the maintainer decided that 1.0 is a breaking change with no backward compatibility with 0.x for
pseudonymization. Nothing of 0.x is translated, converted or read, and there is no command to run before the upgrade. The
design of the [sprint](17.4-upgrade-and-proof/sprint.md) says the rest.*

- The upgrade from v0.7: a migration stops on a database that holds a pseudonymization policy or a stored value, and changes
  no row. They are removed with v0.7 first; the upgrade guide has the steps and one query to run before the window. The
  columns and the kind names that only 0.x used leave the schema.
- The published figures measured again, by kind, language and country, on the final image: the value replaced, and the value with
  the right label. Time and load of protected calls repeated.
- A review of the changed module and of the recognizer by a reviewer that wrote none of it, as in sprint 10.2.
- What epic 10 proved of the parts that changed, proved again: the restore drill, what the assessment said of this module, and
  the load of ordinary calls.
- Requirements, guides, stability page, decision records, README and the page of v1.0.0 aligned. ADR 0112 names version 2.
- The checklist of the release, for the maintainer.

## Decisions it records

| Record | Sprint |
|---|---|
| The recognizer finds and Pandokos replaces; contract version 2; the engine without Presidio; modules as data; amends 0102 | 17.1 |
| Kinds and their levels; language and country: where they are said, and what they do | 17.1, 17.2 |
| What the module does alone, and who decides on a known word; amends 0103 and 0104 | 17.2, 17.3 |

## Requirements

PSN-02, PSN-03, PSN-04, PSN-11, PSN-12 and PSN-14 are amended: PSN-12 promises its figures by kind, language and country, and PSN-02 and
PSN-03 say that every kind is found by the recognizer. The sprint that builds a change amends the text.

## Out of scope

- Countries and languages beyond the six and the five. Adding one is a folder of data and its measure; it is later work.
- More than one recognizer in an installation, other models, and a recognizer of rules only. The contract allows them.
- Addresses brought to one written form; a smaller variant of the recognizer for little memory.
- Recognising the language of a text; deciding that two names are one person; correcting a typing error towards a name the scope
  does not know.

## Risks

| Risk | What is done |
|---|---|
| The new recognizer is too slow or too large on the reference server | Measured first, in 17.1 |
| Italian gets worse for who uses it today | A gate in 17.1, and the figures go to the maintainer |
| Who protects data without a recognizer loses that protection at the upgrade | The policies are removed by hand before it; the page of the release and the upgrade guide say that every kind needs the recognizer |
| The corpora are invented and written inside the project | Said beside every figure, as in v0.7; native speakers are asked for a review (issues 265 to 269) |
| The shapes copied from Presidio are ours to maintain | They are data with tests; the contract hides the engine, so the choice can be reversed |
| `python-stdnum` is LGPL | Used unmodified in the recognizer's image, with its notice; Pandokos does not include it |
| The model is young and little used | Its exact version is pinned by digest, and a copy is kept |
| `main` is complete for 1.0 and changes again | The upgrade test, the load figures and the review of the changed parts are repeated in 17.4 |
