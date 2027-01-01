# 0114. Kinds and their levels; what language and country choose

- Status: accepted
- Date: 2026-12-31

Requirement PSN-12; sprint 17.1. Follows [ADR 0113](0113-the-recognizer-finds-and-pandokos-replaces.md); the kinds are
listed in [contract version 2](../reference/recognizer-contract.md#kinds). The recognizer does its part, and Pandokos
does its part (points 5 and 6).

## Context

Version 0.7 has a few kinds, one language and one country. The model reads 29 labels, and on national codes it names the
wrong one often: it cannot tell a tax code from a VAT number or a document. A kind also works differently from one
language or country to another, so one figure for a kind says little.

## Decision

1. **A kind is a meaning, not a source.** Whether a rule, the model or both find it is the recognizer's matter. There are
   nineteen kinds.
2. **`id_code` is any code of a person or a firm.** `tax_code`, `vat` and `identity_document` are named only where a
   rule of the country verified the form. Who lists `tax_code` alone gets the verified codes; who wants every code lists
   `id_code`.
3. **Two levels, per kind and pair of language and country**: `measured` and `declared`. The bar for `measured` is at
   least 90 values replaced in 100 and at most 3 harmless words in 100 marked. A value is replaced when every letter and
   digit of it lies in findings, of whatever kind. The share with the right label is published beside it and is not part
   of the bar. A test holds that no pair listed in the catalogue is under the bar.
4. **The language chooses the words, the country chooses the forms.** The language gives titles and lists of names, and
   so given and family names; the country gives national codes, phone numbers and the form of an address. The model and
   the international rules need neither. A module belongs to a country or a language, never to a pair.
5. **Where the two values are said.** A default of the tenant, a member of the direct API, a header of a model
   call, an attribute of a marker: the one nearest to the text wins. The labels of the tokens follow the language of the
   call, not that of a marker.
6. **No protection only promised.** A policy lists its kinds. A kind the installation cannot find is refused when
   the policy is written and when it is used, and so is a national kind for a tenant without a country. The recognizer already refuses a
   kind, language or country it does not know, and a national kind asked without a country.

## Measured

On the built image, on 16,087 invented texts written by this project, asking the nine kinds of the table together:
`person`, `address`, `place`, `email`, `phone`, `card` and `id_code` met the bar in `it-IT`, `en-GB`, `en-US`, `fr-FR`,
`de-DE` and `es-ES`; `tax_code` too; `vat` in all but `en-US`, which has none. The other ten kinds are declared.

On the two Italian sets of v0.7, asked for names and addresses:

| Set | Names | Addresses | Harmless words marked |
|---|---|---|---|
| Holdout, the new recognizer | 1,221 of 1,282 | 989 of 999 | 501 |
| Holdout, v0.7 | 1,228 of 1,282 | 986 of 999 | 132 |
| Final, the new recognizer | 1,034 of 1,090 | 1,077 of 1,100 | 655 |
| Final, v0.7 | 1,032 of 1,090 | 1,065 of 1,100 | 277 |

Names and addresses are within one point of v0.7 or better. **Two to four times as many harmless words are marked.**
The maintainer accepted this with the bar at which a word is taken as a person, which is what keeps the names.

## Consequences

- The kind `iban` of v0.7 becomes `bank_account`. No stored policy is translated: the upgrade stops on it ([ADR 0115](0115-what-the-module-does-alone-and-who-decides-on-a-known-word.md)).
- With every kind asked, more harmless words are marked than with the measured ones alone, structured texts most of all.
- A new country or language starts as `declared` until it is measured.
- The texts are invented and written inside the project. No native speaker has reviewed the titles of English, French,
  German and Spanish.

## Alternatives considered

- **One kind for each label of the model.** The labels of codes are swapped too often to promise anything.
- **One level for a kind in all languages.** A figure that holds in one language would be promised in another.
- **The language and the country in one value**, such as `en-IT`. Every rule would list the pairs it serves.
- **Running every national rule when no country is given.** It marks harmless data.
- **A gate on the right label.** A value replaced under another label is still not sent in clear.

## History

- 2026-12-31: proposed, for release v1.0.0.
- 2027-01-01: accepted by the maintainer.
- 2027-01-01: amended by sprint 17.4: the upgrade translates nothing, and 1.0 reads no pseudonymization data of 0.x.
