# 0115. What the module does alone, and who decides on a known word

- Status: accepted
- Date: 2027-01-01

Requirements PSN-02, PSN-03, PSN-04, PSN-08, PSN-11, PSN-13 and PSN-14. Follows
[ADR 0113](0113-the-recognizer-finds-and-pandokos-replaces.md) and
[ADR 0114](0114-kinds-their-levels-language-and-country.md). Amends
[ADR 0103](0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md) and
[ADR 0104](0104-detection-policies-and-refusal.md).

## Context

Version 0.7 finds personal data in two places: the recognizer has a model for Italian, and the program has lists of
names, checked patterns for six kinds, the rules that judge what the model returns and the rule that tells a first name
from a surname. All of it is about one language and one country. A recognizer for another language would have been
judged by Italian lists, and two places could disagree on what a value is.

## Decision

1. **The recognizer finds and Pandokos replaces.** By itself Pandokos replaces only what a scope already knows, and
   what the tenant's own expressions and terms describe. A test of the repository fails if a list of words or a new
   rule that finds data comes back into the program. The comparison of known values is the same for every kind (see
   [below](#what-the-module-does-alone)): the program knows how no kind of value is written.
2. **A verdict is obeyed without exception.** The texts are asked about first, with the kinds and no candidate, so
   that the answer about a text does not change with what a scope learns. The words a scope knows, and those the call
   creates, are then the candidates of a second question, where no finding touches them: where one does, the finding
   holds, or the known value takes its span. There is no third question. `name`: the word is replaced with its own
   token. `not_a_name`: the word is left. Without a recognizer configured there are no verdicts, and every occurrence of a known
   word is replaced. With one configured and down, a call that has a candidate is refused.
3. **A policy is checked when it is written and again when it is used**, by one function. A kind that the recognizer
   does not list, a national kind with no country, a custom label that became reserved: the policy is refused when
   written, and its calls are refused when used, with a reason. A policy of version 0.7 that lists `name` or `iban` is
   refused by the same check. No kind is dropped in silence and no policy is read as another.
4. **A policy lists its kinds.** A missing list is not "all". Without a policy only known values are replaced.
5. **Labels follow the language of the call**, never that of a marked part: one call writes one vocabulary, and a value
   has one token in it. There is a label for each of the nineteen kinds in five languages; every one is read back in
   any language.
6. **What cannot be replaced** is the name of a participant, the parts of a body that are searched and never changed,
   and the values of metadata headers. A known value, a known name word (in a kept part or a metadata value, unless the
   recognizer judges it not a name) and an expression or a term of the tenant
   refuse the call there, and so does a finding that a rule verified, which the recognizer gives with a canonical
   form. The name of a participant is refused also for a person that the recognizer finds. What only the model says of
   another kind refuses nothing. The names of tools, of functions and of their members, and ids such as
   `tool_call_id`, are not read, as in version 0.7: a value there reaches the provider.
7. **What the vault holds of version 0.7 stays.** No stored row is renamed or rewritten. The kinds `name`, `iban`,
   `text` and `other` stay in the vault beside the new ones. An `iban` is found, known and restored as before, and no
   new one is made; a bank account found from now on is `bank_account`, with its own label and numbers. Whether the two
   become one value is for the upgrade to decide.
8. **Pandokos guesses no role and joins no particle**, since both needed a list. A part of a person takes the role the
   recognizer gave the first time. A name declared as one text is not divided.
9. **The key of a found value comes from its canonical form** when the recognizer gave one, so two writings of one
   value have one token. The memory of the recognizer's answers, which therefore holds characters of values, is keyed
   by the whole question and each entry is encrypted under a key made from that question. The seal comes from the
   vault (`vault.Ephemeral`); the keyed hash under which an entry is found is in the module.

### What the module does alone

10. **Two functions compare values, and neither knows a kind.** One gives a value as written: NFC, lower case letter
    by letter, every apostrophe the plain one, each run of white space one space. The other, for a value somebody gave,
    takes from that, when it holds a digit, every sign: only letters and numbers stay. Accents tell two values apart
    and are ignored to find one. A value is found as whole words. One that holds a percent escape keeps every sign. A
    known value is searched by what was written; its canonical form only tells that a finding is it, and that finding is
    replaced whole. Searched too, the form would find a number beside a sign or a prefix that the writing stored does not
    restore.
11. **A value is given or kept as written, by who said what it is**, and only a given value loses its separators.
    Given: declared in any member but `addresses`, `emails` and `others`, a term of the tenant, or found by the recognizer with a canonical form
    that has no sign between its letters and digits. As written: found with no canonical form or with one that has such
    a sign, an address however it was found or declared, declared in `emails` or `others`, or matched by an expression.
    Without this two dates, two codes, two addresses ("Via Roma 1/2" and "Via Roma 12") or two e-mail addresses would be
    one token and one would be restored as the other. Of `others` nothing is known, so its
    signs count, also with a digit. Of a value as written the lower case counts, every sign of it.
12. **No migration: a new row says its nature inside its sealed value**, in a third form of it. A row of version 0.7 is
    read as 0.7 compared it: a phone, a tax code, an IBAN, a card, a VAT number and a name word as given values, every
    other value as written. That list of five kinds is in one place and is used to read old rows only.
13. **The index of a new row has its own first byte**, and no index of 0.7 is rewritten: an old and a new key can be
    the same text for two different values, and a rewrite could not be undone.
14. **Of two stored values that the comparison makes one, the lowest number answers**; both tokens restore, and erasing
    the value erases both.
15. **A name given as one text is one word, whole.** Dividing needs a list of particles, which the program no longer
    has: asked about "di", "de", "la" and "della" as known words in ordinary sentences, the recognizer said `name` 34
    times in 42. `given` and `family` are one word each.
16. **A known word of a name is judged, also a whole name given as one text** (decision 2, without exceptions). Found
    whole it is one candidate, and there is no stage of its own for whole names. Without a recognizer every occurrence
    is replaced. A term of a policy and a value of `others` are no name words and are never judged.
17. **A declared value is restored as declared**: no capitals are added.
18. **No declared value is refused for its form.** The program does not know what a phone is. A declared bank account
    is a `bank_account`; when the scope already holds it as the `iban` of version 0.7, that entry is used, so that
    erasing the person erases it.
19. **Similar words** are looked for among the name words the scope stores, one slip away, and judged by the
    recognizer: `misspelled` takes the known word's token, `name` is another person, `not_a_name` is left. A `name`
    at one place of a call is enough for no link in it. They need a recognizer and a language with lists of names.
20. **Terms are given values; expressions match values as written; the allow list compares as written**: one comparison
    for what the tenant gives, and never a wider one for what is left in clear.
21. **No migration, no setting and no error code** is added for this.

## What of ADR 0104 no longer holds

| ADR 0104 | Now |
|---|---|
| D-8: the kinds say what is looked for; what a scope knows is always replaced | kept, but for a known word of a name, which takes a verdict; the kinds have the names of the recognizer's contract, and the list is required |
| D-13: terms are found without regard to capitals and spacing, and stored as the policy writes them | found as a declared value is (decision 20), and stored as the policy writes them |
| D-16: the language of the labels belongs to the call | kept; the language is that of the tenant or the request, not a member of the policy |
| D-18: a policy that needs the recognizer is refused where there is none | every kind needs it |
| D-23: against no policy, weakening compares with names and addresses | no policy is compared as one with no kind |
| D-26: `address` needs `name` | `address` needs nothing: the recognizer finds an address by itself |
| S-6: the six structured kinds are checked in Go | they are found by the recognizer |

The policy members `ordinary_words` and `labels` are gone: the verdict does the work of the first, the language that of
the second.

## Measured

Asked about the name of a tool alone, the model marks 3 harmless English names in 100 written as words, 24 as they are
written, and 18 Italian ones. With thirty tools a call would be refused six times in ten. Asked about an
identifier-like value alone, it marks 65 UUIDs in 100 and 95 timestamps in 100 as phones. Findings that a rule verified
are rare there: 1 UUID in 200, no timestamp, and about one random number of 10 to 13 digits in ten. These are measures
of a design, on a few hundred invented values for each case, run once on the recognizer of this release.

## Consequences

- A name of a participant that the recognizer does not find reaches the provider. So does anything in the name of a
  tool, of a function or of a member, and in an id: they are not read, and a term of the tenant does not run on them.
- Without a recognizer nothing new is found, also no e-mail address or card number.
- A database of version 0.7, migrated, restores every token it holds and refuses the calls of its policies until they
  are written with the new names.
- The migration that widens the schema does not roll: a binary of 0.7 cannot read a value of a new kind.
- A name declared as one text such as "Paolo De Luca" is found whole only. With a recognizer "Paolo" alone is found
  as a person and gets a token of its own, which is not tied to the declared person; **without one a single word of
  such a name stays in clear**. Version 0.7 found it.
- A declared value with a digit that differs from another by its separators alone is the same value: a
  term, a name with a digit. An application that needs the difference keeps its scope `exact`.
- An address, an e-mail address and a value of `others` are compared with their signs: one declared as "Via Roma, 12"
  is not found in "Via Roma 12", and the application declares both writings.
- So `AB-123` declared in `others` is not found in `AB 123`.

- A declared name that is an ordinary word can be judged not a name, and then stays in clear: of nicknames that are
  ordinary words, used in lower case as the person, 5 of 256 in a measure of this design. `ordinary_left` counts them.
  In return an ordinary use in lower case is rightly left (14 of 24); with a capital it is replaced anyway (24 of 24).
  An application that wants a value replaced with no judgement gives it as a term of the policy, or declares it in
  `others` instead of as a name.
- An address stored by version 0.7 is found only with the signs it was stored with.
- A binary of the release of decisions 1 to 9 alone cannot read the rows of the third form: these changes do not roll.
- Without a recognizer, or in a language without lists, similar words do nothing. Links already stored go on
  restoring.
- A new text with a known name word that the model did not find is read twice, and a call near the end of its time can
  be refused for it. Nothing already asked is asked again: made again, the call is answered from memory.

## Alternatives considered

- **Keeping the checked patterns in the program** beside the recognizer. Two places that find, and one of them for one
  country.
- **Reading the names of tools and asking about them.** A request has one list of kinds, and the kinds of a policy
  would refuse `get_weather_rome` for its place; and see the measures above.
- **Refusing on any finding in kept parts and metadata.** It refuses on timestamps and identifiers.
- **Every declared value kept as written too**, so that no two declared values are ever one. A declared phone found in
  another writing would then get a second token, which erasing its person does not erase.
- **Dividing a declared name**: with the particles in the program, which is the list the program gave up, or by asking
  the recognizer for the parts at `register`, which makes declaring depend on it.
- **Always replacing a whole declared name.** A name that is also a common word ("Rosa") would take every such word
  of a text, which is what the verdict is there to avoid.
- **A setting to turn the verdict off for a scope.** A term of a policy and `others` already give a value with no judgement.
- **Every canonical form as written**, or every canonical form given: the first parts a declared phone from the same
  number found, the second makes two e-mail addresses one.
- **Reading a stored `name` as `person`.** A silent translation would protect differently from what was written.

## History

- 2027-01-01: proposed, for release v1.0.0.
- 2027-01-01: completed with decisions 10 to 21. Amends also points 2, 5, 6 and 7 of
  [ADR 0103](0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md) (one token for a name given as
  one text, what is restored, similar words, declared people) and the comparison of terms (D-13) of
  [ADR 0104](0104-detection-policies-and-refusal.md).
- 2027-01-01: accepted by the maintainer, with addresses compared as written.
