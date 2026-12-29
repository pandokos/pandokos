---
id: EPIC-17
title: Recognition boundary
status: todo
release: v1.0
depends_on: [EPIC-16, EPIC-10]
---

# Epic 17 — Recognition boundary

## Outcome

Pandokos protects personal data in any language, and the recognizer is really optional.

Version 0.7 holds knowledge of Italian in two places: the recognizer has a model for Italian, and the binary of Pandokos has
Italian lists, rules and formats. After this epic the boundary is one: **what depends on a language or a country is in the recognizer; what is
certain and international is in Pandokos.** Without the recognizer the module works, and a test of the repository fails if a word
list or a rule of a language comes back. With it, names and addresses are found in five measured languages with no configuration,
and better in Italian where a tenant or a request says so.

The design is the [recognition boundary proposal](../../proposals/recognition-boundary-high-level-design.md); section numbers below refer
to it. It amends the [pseudonymization proposal](../../proposals/pseudonymization-high-level-design.md) and ADRs 0102, 0103, 0104 and 0112.

**It comes before the tag v1.0.0.** From 1.0 on, the names of the API, the members of a policy and the contract of the recognizer are
stable (ADR 0112), and this epic changes all three.

## How the sprints are ordered

The riskiest first. The new recognizer is built **beside** the one of v0.7, in sprints 17.1 and 17.2, and Pandokos goes on using the
old one: `main` works after each sprint. Sprint 17.3 makes the switch and deletes what is left behind.

| Sprint | What it delivers | What can stop it |
|---|---|---|
| 17.1 | The recognizer with the common model, five languages, contract version 2 | time and memory of the new model |
| 17.2 | The Italian module inside it | Italian quality more than one point below v0.7 |
| 17.3 | Pandokos uses it, and the Italian knowledge leaves the binary | |
| 17.4 | The module alone: declared values, phones and countries, policies | false phones found with a country |
| 17.5 | Upgrade, proof, documents, and 1.0 again | |

## Sprints

### 17.1 The common model

- The model `Horizon-Labs/pii-redactor-base` in 8 bits, whole vocabulary, pinned by digest, its notices in the image (12.6).
- The engine that knows no language, and the places where a language module and a country module are plugged in (11.3, 14.1).
- Contract version 2: final findings with kind and parts, no scores; the words that Pandokos marks as known or similar, and the verdict on
  each; the language, the country and the wanted kinds in the request; the description with the languages and their levels, the kinds, and one digest of
  everything the answers depend on (10, 11.6, 14.4).
- Titles, given and family names divided by the library for names in its international form, after it is measured against the rule of v0.7
  and its licence is checked (10.4).
- What the model marks beyond names and addresses, replaced as a generic kind where no rule recognises it (13.5); first the count of the
  harmless words taken for codes, in the five languages.
- The five-language corpus as a test of the product, with floors.

**Gate.** On the reference server: names at 91% or more on average over the five languages and no language under 88%; addresses at 85% or more
on average; 100 ms for a chat message at the 95th percentile; 1,000 MB. If it is missed, the maintainer decides before 17.2.

### 17.2 The Italian module

- The rules return to their Python originals, with the four lists as they are (11.2). First step, checked word by word: on the recorded
  answers of the old model they give what the Go rules give.
- Then they are adapted to the new model, on the half of the corpus made for writing rules: an address of the model is never taken away
  (13.3), and a town is an address and not a name (12.4).
- Which word is a first name and which a surname, in Italian.
- The module of Italy: the tax code and the VAT number, after `python-stdnum` is evaluated, with the two protective behaviours of v0.7
  (11.4, 13.2). It reads the codes that say their country, and the national writing when the country of the request is Italy.
- The Italian module on texts of the other four languages, measured again.

**Gate.** On the Italian sets, names and addresses within one point of v0.7; on the other languages, addresses within two points of the model
alone; still 100 ms. If it is missed, the maintainer decides before 17.3.

### 17.3 Pandokos uses it

- The client of contract version 2. Labels, titles and national codes come from the answer.
- Language and country: defaults of the tenant, members of the direct API, headers of model calls and attributes of a marker; the nearest to
  the text wins (13.1, 13.4). What is remembered of the answers is kept by language.
- Known and similar words are marked in the request, and the recognizer decides on them (10.5).
- The names of tools and members are judged by the recognizer (11.6).
- `rules`, `names`, `role` and the Italian codes are deleted from the binary, and the old recognizer with them. The test that keeps them out.
- A policy with `address` no longer needs `name`, if the kinds of the new recognizer hold in the measure.

### 17.4 The module alone

- Declared values: a person given as one text, a person given with first name and surname, words that are not one person (4.2). Names
  compared without accents.
- Phones: the international form with the data of `libphonenumber`; phones without prefix
  found only where the policy lists `phone` (4.4, 13.2). The country is the one of 17.3. First the count of the numbers that are not phones and are taken.
- An ordinary word that is a declared name, and typing errors, with and without the recognizer (4.3, 4.5). First the measure of the typing errors
  without lists.
- A policy always lists its kinds; a kind that cannot be found here is refused; the operation and the command that list the kinds and the
  languages of the installation; no policy means known values only (6).

### 17.5 Upgrade, proof and 1.0

- The upgrade from v0.7: language and country written for the tenants that use pseudonymization (13.6); the check, to run before it, of the
  policies that list a kind the installation will not find (9); tokens and values of v0.7 restored and found again (8).
- The published figures measured again, by language, on the final image. Time and load of protected calls repeated.
- A review of the changed module and of the recognizer by a reviewer that wrote none of it, as in sprint 10.2.
- Requirements, guides, contract, stability page, decision records, README and the page of v1.0.0 aligned. ADR 0112 names version 2.
- The checklist of the release, for the maintainer.

## Decisions it records

| Record | Sprint |
|---|---|
| The common model, contract version 2, a module for each language; amends 0102 | 17.1, 17.2 |
| The boundary: what the module does alone; amends 0103 and 0104 | 17.3, 17.4 |
| Language and country: where they are said, and what they do | 17.3, 17.4 |

## Requirements

PSN-02, PSN-03, PSN-04, PSN-11, PSN-12 and PSN-14 are amended: PSN-12 promises its figures by language, and PSN-02 and PSN-03 separate the kinds
of the module from those of the recognizer. The sprint that builds a change amends the text.

## Out of scope

- Modules for languages other than Italian and countries other than Italy. The place for them exists; writing one is later work.
- More than one recognizer in an installation, and other models. The contract allows them (14); the list and the choice are built when a
  second recognizer exists.
- Addresses brought to one written form (`libpostal`); a smaller variant of the recognizer for little memory.
- Recognising the language of a text; deciding that two names are one person.
- Dates of birth, which stay in clear as in v0.7.

## Risks

| Risk | What is done |
|---|---|
| The new model is too slow on the reference server | Measured first, in 17.1. It has the size and architecture of the old one, which passes |
| Italian gets worse for who uses it today | A gate in 17.2, and the figures go to the maintainer |
| The corpora are invented and written inside the project | Said beside every figure, as in v0.7 |
| The model is young and little used | Its exact version is pinned by digest, and a copy is kept |
| `main` is complete for 1.0 and changes again | The upgrade test, the load figures and the review of the changed parts are repeated in 17.5 |
