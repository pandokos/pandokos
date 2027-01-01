# 0113. The recognizer finds and Pandokos replaces: contract version 2, an engine without Presidio, modules as data

- Status: accepted
- Date: 2026-12-31

Amends [ADR 0102](0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md). Requirement
PSN-12; sprint 17.1. Records the [recognition design](../../planning/proposals/recognition-design.md). The contract is
[version 2](../reference/recognizer-contract.md). **Pandokos does not use it yet**: the release that ships today, and
the binary, speak version 1.

## Context

Version 0.7 finds personal data in two places. The binary has lists, rules and formats for Italian; the recognizer has a
model for Italian. A second language or country means code in both.

The first answer was to use Presidio's analyzer as the recognizer, as a service. Measures showed six gaps in that
service: when the model fails it answers "no data found"; it ignores a kind it does not know; it publishes no catalogue
of what it finds; it drops the canonical form of a value from its answer; it has no place for the words that Pandokos
points out; and the country of the phone is fixed at start. The server of v0.7 has what that service lacks: a limit on
every dimension of a request, mutual TLS, a time declared by the caller, a bounded queue, errors with fixed text, and no
part of a request in the log.

Three engines were then built behind one server and one contract, and compared on 16,087 invented texts
([trial](../../experiments/pseudonymization/contract/README.md)): Presidio's analyzer as a library; the rules of v0.7
ported to Python; and the same shapes as Presidio's, run by the package `regex`. The third found the same values as the
first, to the decimal in every kind and pair of language and country (78 texts of 16,087 differ, without changing a
figure), with 23 packages installed instead of 60 and about 105 MB less of them. Presidio 2.2.366 also requires a `numpy`
older than the one the recognizer had, and brings spaCy, of which no model is used. Presidio's own recognizer for the
model also read it worse than reading it directly: on average over five languages, 86.7% of names instead of 93.0%, and
76.9% of addresses instead of 87.8%.

## Decision

1. **The recognizer finds every kind of personal data; Pandokos replaces.** No kind is searched for in two places. What
   Pandokos replaces by itself are values that somebody already gave it. The Go code that finds data leaves the binary
   when Pandokos starts to use this recognizer.
2. **Contract version 2.** The request names the kinds, and optionally the language, the country and the words to judge
   (`known` or `similar`). The answer is final: findings that do not overlap, with their kind, their canonical form and
   the parts of a name, and a verdict for each word judged; no scores. A kind, language or country that the recognizer
   does not know is an error that names it. `GET /v2/info` is the catalogue, and one digest names everything an answer
   depends on.
3. **The engine uses no Presidio.** The model `Horizon-Labs/pii-redactor-base`, in 8 bits, is read by adding the
   probabilities of the labels of a kind. Rules are regular expressions run by `regex`, checked by `python-stdnum` and
   `phonenumbers`. Some shapes are taken from Presidio and carry its licence notice. The server is that of v0.7.
4. **A module is a folder of data**: one for each of six countries, one for each of five languages, one international.
   The catalogue is what the folders hold. Adding a country or language is adding a folder and measuring it. Every
   shape of every module is bounded by a test on hostile text and has 1 s at run time.
5. **The repository holds the recipe and the sum.** The bytes are made by the recipe where it can be repeated (the
   model, the packages, the texts of the measures) and taken by sum from the project's own store where it cannot (the
   lists of names, whose sources change under the same address). Nothing that a recipe makes is committed.

## Consequences

- Protecting a value that nobody declared needs the recognizer, also for an e-mail address or an IBAN, which v0.7 finds
  in the binary.
- The shapes copied from Presidio are ours to maintain. The contract hides the engine, so the choice can be reversed
  without touching Pandokos.
- `python-stdnum` is LGPL 2.1 or later. It is used unmodified in the recognizer's image, with its notice; Pandokos does
  not include it.
- The model is young. Its revision is pinned, and it is built from files taken by sum.
- The lists of names cannot be made again. A list is changed by publishing a new archive.
- The limit of a request falls from 60,000 characters to 20,000, so that a request at the limit can be answered within
  the default time: see [the contract](../reference/recognizer-contract.md#limits-and-time).

## Alternatives considered

- **Presidio's analyzer as a library inside the server.** The same findings on the measure, with more packages, a larger
  image and an older `numpy`.
- **Presidio's service.** The six gaps above; replacing our server with it meant writing its guarantees again around it.
- **The rules of v0.7 ported to Python.** 657 lines of engine instead of 18 and about 85 lines of data, and lower
  figures on web addresses, network addresses, numeric dates and British plates, for which it has no rule.
- **Keeping the rules in the binary.** Two places that find data, and a change in Go for each country.
- **Presidio's anonymizer for the replacing.** It has no vault, gives no stable token and restores nothing.

## History

- 2026-12-31: proposed, for release v1.0.0.
- 2027-01-01: accepted by the maintainer.
