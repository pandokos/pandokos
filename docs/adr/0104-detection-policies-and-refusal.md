# 0104. Detection policies, the checked patterns and refusal

- Status: accepted
- Date: 2026-12-24

Records decisions S-2, S-3, S-6 and S-13 of the accepted
[pseudonymization proposal](../../planning/proposals/pseudonymization-high-level-design.md) as built, and the decisions
of the [design of sprint 16.3](../../planning/epics/16-pseudonymization/16.3-detection-and-policies/sprint.md);
requirements PSN-02, PSN-03, PSN-09, PSN-12, PSN-13 and PSN-16. Refines
[ADR 0103](0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md) and
[ADR 0102](0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md). The guide is the
[pseudonymization guide](../operations/pseudonymization.md#14-policies).

## Context

The direct API of ADR 0103 finds values that a scope knows, declared values and, through the recognizer, names and
addresses. A tenant must be able to say what is personal data for it, structured values must be found without the
recognizer, a change that protects less must be deliberate, and where protection cannot be given nothing may pass.

## Decision

### The accepted decisions as built

- **S-2.** A policy is a named row of the module: kinds, the tenant's expressions, term lists, an allow list, three
  settings and exempt models. A tenant has at most one default. A service account can be bound to another policy or
  exempted; the kernel's table of accounts is not touched. No member of a request names or weakens a policy.
- **S-3.** A call under a policy returns its texts only if every stage the policy asks for ran; otherwise it has a
  stable code, no text and no write. A policy with names is refused when written where no recognizer is configured.
- **S-6.** Known values, checked patterns and the tenant's expressions, terms, the recognizer; then the allow list. A
  finding that contains another takes it whole, between any two stages; a partial overlap leaves a part; no token
  already in a text is ever inside a finding. A value is left by the allow list when it lies wholly inside an allowed
  occurrence, and an allow value never uncovers a part of a value. The six structured kinds are checked in Go.
- **S-13.** The stages work leaf by leaf in a JSON document and never across two leaves; dates and times are not names;
  dates of birth stay in clear.

### The decisions of the sprint

| # | Decision |
|---|---|
| D-1 | A policy is a row of the module, with bindings in a second table |
| D-2 | One rule says which policy applies, for the direct API and for a call to a model: binding, exemption, default, none |
| D-3 | Expressions, terms and allow values are sealed as one value for each policy; counts and labels are in clear |
| D-4 | The content is read only with the permission to write; reading gives the counts |
| D-5 | Writing replaces the whole policy |
| D-6 | "Protects no less" is one pure function, asked where a policy, a binding or the default changes; weakening is refused without its permission and audited with it |
| D-7 | A policy in use cannot be deleted |
| D-8 | The kinds say what is looked for; what a scope knows is always replaced |
| D-9 | Checked patterns start from the same candidates as known values |
| D-10 | The checksum decides, with the shape, the card network or the office code where a checksum alone is weak |
| D-11 | A custom expression is RE2 with every repetition bounded, at most 200 instructions (400 for a policy) and 64 characters of match |
| D-12 | A value of a pattern or a term is of kind `other` with the tenant's label |
| D-13 | Terms are found without regard to capitals and spacing, and stored as the policy writes them |
| D-14 | Containment holds between any two stages |
| D-15 | The allow list never uncovers a part of a value |
| D-16 | The language of the labels belongs to the call, not to the scope |
| D-17 | A policy whose content was lost refuses its calls; the recovery never deletes a policy |
| D-18 | A policy that needs the recognizer is refused where there is none, and its calls when it does not answer |
| D-19 | No grant to the gateway yet: the sprint of the gateway adds what it reads |
| D-20 | The corpus and the criterion of the measurement were fixed before the patterns; each kind is measured alone |
| D-21 | No new built-in role; three permissions |
| D-22 | The limits are constants |
| D-23 | Against no policy, weakening compares with names and addresses; a content that cannot be read is `content_unknown` |
| D-24 | What depends on the text and the policy alone is found once a call, before the scope is read |
| D-25 | No finding is cut, and no pattern or term gives one over the limit of its kind |
| D-26 | `address` needs `name`; `name` alone is allowed |
| D-27 | An exempt model is `provider/name`, compared with what the call resolved to |
| D-28 | A declarative document with the member says every binding and exemption; policies not in it are left |
| D-29 | Only the writes wait for the upgrade; the declarative read keeps a refusal instead of returning it |
| D-30 | What a policy looks for is searched in every reading of a text with backslashes: decoded, once more decoded, and, in a text that is no document, as written; what either finds is replaced |
| D-31 | A plain text with an escape directly before a letter is given to the recognizer a second time, as written, in one more request |
| D-32 | A string of a document, or a text once decoded, with an escape still before a letter is given to the recognizer once more decoded too |
| D-33 | Where a finding is the letter of an escape and then exactly a value that the scope holds, the value keeps its token and the letter stays |
| D-34 | The expressions of a policy run over at most 36,000,000 instruction-characters, every reading counted: in a call of the direct API; for each text in a protected call. What is over it is refused before the recognizer is asked |

### The open points

| Point | Answer |
|---|---|
| O-1 | With no policy the direct API finds known values, names and addresses, as before |
| O-2 | `detect: known` is refused under a policy |
| O-3 | Terms, allow values and expressions are sealed, and in clear in the tenant's own declarative file |
| O-4 | Dates of birth stay in clear, with no kind; the guide gives an expression for those that words announce |
| O-5 | `unreadable` is stored and audited now, and read by the gateway later |
| O-6 | Exempt models are a member of the policy |
| O-7 | A known value is replaced whatever the policy's kinds |
| O-8 | Decided by the maintainer: a tax code or an Italian IBAN with one wrong character is protected. See the amendment |
| O-9 | A value wholly inside an allowed occurrence is left; an allow value never uncovers a part of a value |
| O-10 | No second person checks the corpus; stated as a limit of the figures |

### The measured figures

On a corpus of invented texts, each kind asked alone (second draw): e-mail, phone, tax code, IBAN, card and VAT number
each cover 2000 of 2000 values (95% Wilson interval 0.99808 to 1.00000), and 300 of 300 in writings that the patterns
had not seen (0.98736 to 1.00000). Of 3000 texts with no value, a phone is found in 78 of 3000 (order numbers and
numbers with a wrong VAT check) and no other kind finds anything. No mistyped value of 300 is covered for tax code,
IBAN, card or VAT number. The first draw failed for phone, tax code, IBAN and card; the patterns were corrected on the
tuning part and the measure parts drawn again. A change for phones in long runs of digits followed the second run,
and the same files gave the same tables, as a regression and not as a third measure.

**What the figures do not say.** The same hands wrote the generator and the patterns, and nobody else checked the
corpus. The writings were chosen to be difficult, not to resemble real traffic. The figures show that well-formed
values in the listed writings are found; they do not predict the coverage of an installation. Values with a wrong check
are not in the coverage.

## Consequences

- A tenant says what is personal data for it, and the structured kinds are found with no second container.
- The content of policies is a second store that can hold personal data, sealed and shown only to who may write.
- A change that protects less needs its own permission; whoever can issue keys of an exempt or weakly bound account
  gets its protection without that permission.
- An exemption of a model trusts the operator of the catalogue, who decides where the model's provider points.
- A caller that may protect can fill a scope with invented values; retiring the scope or erasing them is the way out.
- A policy of more than 200 instructions refuses a call whose texts are long and full of backslashes (D-34).
- A name that the lists do not know and the scope does not hold, written after a backslash, can keep its first letter in
  clear; declaring it, or listing it as a term, finds it whole.
- The sprint of the gateway adds the grants of the gateway role, markers and the required scope.

## Alternatives considered

- **A column or a flag on the service account.** The table is the kernel's, and a flag would be a second source of truth.
- **The content in clear in the row.** Personal data in backups, in logs of parameters and in what a read-only role sees.
- **A kind for dates of birth.** It would promise what an expression after two words cannot give.
- **A checksum that accepts a weak shape or none.** One random number in ten passes a Luhn digit.
- **Deleting a lost policy at the recovery.** Its accounts would be left unprotected without a word.

## Amendment (2026-12-24, O-8)

The maintainer decided O-8. It changes S-6 ("with the checksum where it exists") for two shapes that nothing else has:

- **Protected**: the sixteen characters of an Italian tax code in their order, and an Italian IBAN (`IT`, two digits, a
  letter, ten digits, twelve letters or digits), whether the check is right or not. The token has the kind of the
  value, which is restored as written; a mistyped value and the right one are two values.
- **Not protected**: a missing or an added character, or one of the wrong sort in its place; an IBAN of another
  country, a card or a VAT number with a wrong check. For cards and VAT numbers the check is what tells them from any
  other number.

Measured on parts drawn again after the rule was written (section 10 of the design): 2,000 of 2,000 mistyped values
covered for each of the two kinds; on 2,400 texts with no value, an IBAN found in 1 and a tax code in none. The
corpus holds no foreign IBAN with a wrong check.

## History

- 2027-01-01: amended by [ADR 0115](0115-what-the-module-does-alone-and-who-decides-on-a-known-word.md) (D-8, D-16, D-18, D-23, D-26, and S-6 for the six checked kinds): the recognizer finds every kind, a policy lists its kinds, and `ordinary_words` and `labels` are gone; terms are compared as declared values are (D-13).
- 2026-12-24: accepted by the maintainer after review, for release v0.7.0.
