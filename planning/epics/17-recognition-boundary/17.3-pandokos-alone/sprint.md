---
id: SPRINT-17.3
title: Pandokos alone
epic: EPIC-17
release: v1.0
status: in-progress
design: accepted 2027-01-01
---

# Sprint 17.3 — Pandokos alone

- Epic: [17 — Recognition boundary](../epic.md), section 17.3, which is the authority on scope.
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted [recognition design](../../../proposals/recognition-design.md)
  ("step n" below; above all steps 1, 5, 6 and 7), [ADR 0113](../../../../docs/adr/0113-the-recognizer-finds-and-pandokos-replaces.md),
  [ADR 0114](../../../../docs/adr/0114-kinds-their-levels-language-and-country.md),
  [contract version 2](../../../../docs/reference/recognizer-contract-v2.md), and the design of
  [sprint 17.2](../17.2-pandokos-uses-it/sprint.md) ("17.2 §n"), above all its §5.5, §5.6, §5.8 and §10.
- **This design was written while 17.2 was being built.** It stands on what the design of 17.2 says will exist, not
  on code. Every such claim is marked **[17.2]** and listed in §12; part 0 of the plan checked each against the code.
  References to code are `file:line` in the code of 17.2; those to what v0.7 did say `at v0.7.0`.
- The maintainer delegated the open points of this design, and on 2027-01-01 they were decided as taken, with one
  correction (§11); he later rejected what was taken for M-3 (§11). Those marked **M** are listed for him at the end of the epic, and each can be changed in 17.4.

## 1. Outcome

What Pandokos does by itself is one thing: it looks for the values it was given, with one comparison that is the
same for every kind, and gives each its token. It no longer knows how a phone, a tax code, a bank account or a card
is written, and the Italian prefix is gone from the binary: `canon` goes from 432 lines to about 130, and the
exception of T-R277 ends.

A known word of a name, also a whole name given as one text, is judged by the recognizer when there is one, and
replaced everywhere when there is none. Similar words come back, judged by the recognizer. The tenant's
terms use the same comparison.

Nothing stored is rewritten and no migration is added. The values a vault of v0.7 holds are compared with the new
rule in memory, each time the scope is read.

## 2. Scope

### In scope

1. The one comparison: how a known value is found in a text, and when two writings are one value (§5.1 to §5.3).
2. The values stored by v0.7 under the new rule, and the index of the vault (§5.4).
3. Declared values: a person given as one text, a person given with first name and surname, words that are not a
   person (§5.5).
4. Name words: who decides (§5.6).
5. Similar words through `similar` candidates (§5.7).
6. The tenant's terms and expressions, and the order of the stages (§5.8).
7. What is deleted (§4), and T-R277 without its exception (T-R280).
8. PSN-04, PSN-11 and PSN-14 amended; ADR 0115 completed; the guides.

### Not in scope

- The upgrade: `it` and `IT`, stored policies translated, the command for before the upgrade, a phone of v0.7
  without a prefix read as Italian, `iban` and `bank_account` as one value, the proof on a vault of v0.7: **17.4**
  (§10 says precisely what is left).
- Figures on the reference server, the review, the stability page: **17.4**.
- Deciding that two names are one person; a short form deduced from a name; correcting a word towards a name the
  scope does not know (epic, out of scope).

## 3. Requirements

| ID | What this sprint does |
|---|---|
| PSN-04 | Amended, text below: it said a value "is found with a blind index", which was never so. T-2781, T-2793, T-2794 |
| PSN-08 | Kept: erasing a value erases every entry the comparison says is that value. T-2783 |
| PSN-09 | Kept: candidates are places, never words; a similar word is reported by its tokens. T-2797 |
| PSN-11 | Amended: the limits of §5.5 and §5.7 are stated (a name given as one text is not found word by word, and without a recognizer a single word of it stays in clear; a declared name that is an ordinary word can be judged not a name and stay in clear; similar words need a recognizer and a language with lists) |
| PSN-13 | Kept: with a recognizer configured and down, a call with a word to judge is refused. T-2785 |
| PSN-14 | Amended, text below. T-2778 to T-2787 |

**PSN-04, amended** (one sentence changes). "… A value is stored encrypted in the module's key domain, bound to
tenant, token and key version, and a keyed index keeps it from being stored twice; it is compared in memory, and
nothing by which it could be compared is stored in clear. …"

**PSN-14, amended.** "Values already known to a scope, or declared by the caller, are found without the recognizer,
with one comparison for every kind: capitals and accents do not count, a value is found as whole words, and in a
value that holds a digit spaces and punctuation do not count. A known word of a name, also a whole name declared as
one text, is judged by the recognizer when the installation has one, and replaced everywhere when it has none.
Amended on 2027-01-01."

## 4. What goes

Counted at the commit this branch was cut from; the as-built section counts again after 17.2.

| Path | What | Lines |
|---|---|---|
| `canon/canon.go:14-39` | the constants of the kinds move to `scope`, where they are used | |
| `canon/canon.go:66-128` | `Key` by kind, `phoneKey`, `nationalKey`, `maxNational`: the Italian prefix | 60 |
| `canon/canon.go:130-168` | `Shown` for names, `Words` | 40 |
| `canon/canon.go:170-359` | `Candidate`, `Candidates`, `Spans`, `WrittenAsPhone`, `PhoneOf`, `phones`, `neighbours`, `groups` | 190 |
| `detect/known.go:17-28`, `55-95`, `155-163` | five foldings become three views; the cut by kind | about 40, net |
| `detect/scan.go:222-244` | the folding of terms, with its rule for `+` and for `, . ;` | 20 |
| `scope/scope.go:332-341` | `keyOf` and its case for digits of another script | 9 |
| `scope/register.go:141-146`, `167-174` | the check that a declared phone is written as one | 15 |
| `scope/answers.go:98-100` (the case of a phone) | a phone shown without the words stored with it | 3 |
| `scope/register.go:188`, `canon/canon.go:149-168` | a name given as `text` divided at white space | |

17.2 has already deleted `detect/inside.go`, `scope/similar.go` and the similar words among the words of one call.

What stays in `canon`: `NFC`, `Lower`, `Plain` (`canon.go:50-64`), `Joined` with its tables (`:361-444`), which says where
a word ends in every writing and knows nothing of personal data, `Mode`, and the two new functions of §5.1.

## 5. Design

### 5.1 The comparison

Two functions, and no kind in either:

```go
// Written is a value as it is compared when nobody said what it is: in NFC, lower case letter by letter,
// every apostrophe the plain one, each run of white space one space, none at the ends.
func Written(s string) string

// Form is a value as it is compared when somebody gave it: Written, and, when that holds a digit, its letters
// and numbers (`unicode.IsNumber`, so that "1½" is not "1") alone. A value with neither a letter nor a digit keeps its Written.
func Form(s string) string
```

- "A digit" and "a letter" are those of Unicode (`unicode.IsDigit`, `IsLetter`, and a mark belongs to its letter).
  No script is special.
- `Form("+39 342 000 1234")` is `393420001234`; `Form("IT60 X054 2811 1010 0000 0123 456")` has no space;
  `Form("sofi_85")` is `sofi85`; `Form("De Luca")` is `de luca`; `Form("per la")` is not `Form("Perla")`, and
  `Form("P. IVA")` is not `Form("Piva")` (the discovery of step 5, test 3).
- Accents are part of a key: "Nicolò" and "Nicolo" are two values, as in v0.7. They are ignored **to find**
  (§5.2): `Plain` of either function, as `canon.go:56-64` does today.
- The typographic apostrophe (U+2019, U+02BC) is the plain one: a phone keyboard writes "D’Amico". It is one
  line, it is about typing and not about names, and without it a declared value stays in clear on most phones.
  The rule of v0.7 that drops a space after an apostrophe (`canon.go:75-77`) goes.

### 5.2 Finding a known value

Every known value of a scope that keeps its values normalized is looked for in one of two views of the text, by
the walk that exists (`detect/known.go:173-196`: sorted keys, narrowed byte by byte, on the boundaries of
`canon.Joined`):

| View | What it is | Which keys |
|---|---|---|
| **words** | `Plain(Written(text))`, with the place each byte came from | every key without a digit, and every key of a value that is kept as written (§5.3) |
| **joined** | the letters and digits of the text, lower case, without accents; a run of anything else is dropped when it is at most 3 characters with no line break, and is one space otherwise (a key never holds one) | the keys of given values that hold a digit |

- **Whole words.** A match begins and ends where `canon.Joined` says a word or a number does: "Rosa" is not in
  "Rosario", `3420001234` is not in `13420001234`. In the joined view this is asked of the text at the place the
  match came from, so a value does not start inside a group of digits.
- **Three characters.** "342 - 000", "(342) 000" and "342.000" are one number; a number at the end of a sentence
  and the next at the start of another are not. v0.7 allowed one separator, or two for a phone
  (`canon.go:285-296`). The bound is a choice, not a measure (T-2 of §11).
- **A percent escape ends a value**, as today (`canon.go:364-369`), so `Form` keeps every sign of a value that holds
  one, and it is looked for in the words view: declared values, names and terms alike; what v0.7 did for `%2B` before a phone goes
  with the phones. The readings of a text with backslashes (ADR 0104, D-30) and a JSON number taken whole
  (`known.go:118-144`) are unchanged.
- **A scope that keeps its values exact** is compared as written, as today (`known.go:49`, `62-66`, `79-80`, `86-87`):
  no view, no canonical form.
- **The filter** that tells which texts cannot hold a value (`detect/holding.go:46-112`) rests on one fact: every
  comparison changes capitals, accents, spaces and signs alone. That stays true, and T-2796 holds it.

**Time.** A view is made in one pass. The walk costs, for each place where a word can begin, at most the length
of the longest value (512 bytes, `scope/scope.go:26`; its key can be less than three times that) times a binary search. So the time is in proportion to the
text for a given scope, and a text cannot make it worse than that: nothing is tried for every pair of groups, as
`groups` did with its bound of 40 (`canon.go:298-359`). T-2795 holds it on hostile texts.

### 5.3 When two writings are one value

Step 5 says: "the recognizer says what a value is, Pandokos compares", and "knowing when two writings are the
same value is knowledge, and it sits in the recognizer". This sprint takes that to the letter, and it has one
consequence the design did not draw.

**The comparison of step 5 cannot be the key of every value.** Without its separators, `1.12.2026` and `11.2.2026`
are the same seven digits; so are `10.0.1.12` and `10.0.11.2`. Ten days of the 365 of a year, written without
zeros, have the digits of another day (computed, §11). One token for both means that the second date is
**restored as the first**, in an answer or in the arguments of a tool: a wrong value, silently. v0.7 never met this
because it dropped separators only in the five kinds it knew were numbers (`canon.go` at v0.7.0). With nineteen kinds,
Pandokos cannot know it, and must not.

So a value is one of two things, and what tells them apart is **who said what it is**:

| | Who | Key | Looked for |
|---|---|---|---|
| **Given** | The application declared it, in any member but `emails` and `others`; or the tenant wrote it as a term; or the recognizer found it and gave a canonical form **with no sign inside** | `Form` of the canonical form when there is one, else of the writing | in its view of §5.2 |
| **As written** | The recognizer found it and gave no canonical form, or one **with a sign inside**; it is an address, however it was found or declared; or the application declared it in `emails` or `others`; or an expression of the tenant matched it | `Written` of the canonical form when there is one, else of the writing | in the words view, every character of it |

- **A sign inside** is a character that is neither a letter nor a digit and stands between two that are. A
  canonical form is already the one way to write a value, so the recognizer has taken out of it every sign that
  does not count. When one is still there, the recognizer says that signs matter in this value, and Pandokos
  drops none: `j.doe1@example.com` and `jdoe1@example.com` are two values. When none is there (`+393420001234`,
  a card, a code) the form is given. No kind is named: the form itself says it. Read in the engine
  (`recognizer/app/modules.py:96-110`): an e-mail address is its lower case, signs kept; a phone is E.164, with
  its `+` in front; every other canonical form is letters and digits alone.
- **A value declared in `others` is as written** (the maintainer, 2027-01-01: nothing says what it is, so no sign
  of it can be dropped; `1-11` and `11-1`, `1.12.1980` and `11.2.1980` stay two values). Its cost: `AB-123`
  declared is not found in `AB 123`, and the application declares both writings.
- **An address is as written** (the maintainer, 2027-01-01, on ADR 0115: "Via Roma 1/2" and "Via Roma 12" were one
  value, so a wrong address could be given back silently). Declared or found, every sign of it counts, and no canonical
  form of an address is used. Its cost: a declared "Via Roma, 12" is not found in "Via Roma 12".
- **An address declared in `emails` is as written.** The member says what the value is; the comparison does not
  ask. So a declared address and a found one are one value exactly when their lower case is the same.
- A given value is what step 5 decided, unchanged: one comparison, the same for every kind; two writings of a
  declared phone are one token, and a found phone with a canonical form meets the declared one
  (`Form("+393420001234")` is `Form("+39 342 000 1234")`).
- A value as written is what step 5 already says of an address: "the same address written in two ways stays two
  values". It holds for everything the recognizer does not vouch for: a date, a network address, coordinates, a
  place, an organization, a secret, a web address, and any value of a rule that was not verified.
- **A name word is given**: its key is `Form` of the word. Almost no name holds a digit; a handle such as
  `sofi_85` does, and is then found as `sofi 85` and `SOFI-85` too.
- **The token of what is found.** A place found by the comparison is replaced. It takes the token of the value
  it was found by when its own key, made as that value's was, is that value's key; otherwise it is a new value of
  the same kind, label and nature, with its own token. So "Nicolo" is found by "Nicolò" and gets its own token,
  as in v0.7; nothing found is ever left for being almost a value.
- **A value with a canonical form is looked for by what was written, and is known by its form too.** In a text only the
  key of its writing is searched; the key of the form tells that a finding is that value, and the finding is then
  replaced whole. Searching the form as well would find a phone learnt as `342 000 1234` in `+39 342 000 1234`, leave
  the `+` outside and restore `+342 000 1234`, another number. So with no finding `+39 342 000 1234` becomes
  `+39 <PHONE_1>` and comes back as it was. Its price: a phone learnt as `342 000 1234` and declared later as
  `+39 342 000 1234` keeps the writing first stored, and `+393420001234` in one group then needs the recognizer.
- **A finding with a canonical form takes its whole place**, also over a known value of its kind that stands inside it.
  A phone declared as `342 000 1234` and found as `+39 342 000 1234` is then a second value: the two keys differ.
- **The signs at the ends of the writing that a token restores go into the place** where the text has them beside it,
  for a name as for any value, in the same leaf of a document; of several, the longest part that is there. One
  function writes every token.
- A value of the kind `text` (token-shaped input) is compared exactly, as today.

**What is accepted**, and is **M-1**: a *declared* value still loses its separators when it holds a digit,
because the maintainer decided so (step 5, point 3) and a declared phone needs it. Two declared values of one
kind and label whose letters and digits are equal are one value. Every way a value reaches `Form`, checked: a
declared phone, tax code or bank account (wanted); a found value with a canonical form without a sign inside
(the recognizer vouches); and two where a sign can matter: a term of the tenant with a digit, and a name with a
digit (`sofi_85` and `sofi.85`). E-mail addresses, addresses and values of `others` are not among them (M-1 changed on
2027-01-01 for `others`, and the same day for addresses). An application that declares
such values keeps its scope `exact`.

**The nature of an entry is kept in its sealed value**, with no column: §5.4.

**What is shown.** In a normalized scope the text to restore is the writing with its runs of white space as one
space, for every kind (`canon.go:135-137`): the rule that gave a declared name its capitals (`:138-146`) goes, and a
declared name comes back as it was declared. `sofi_85` is not made `Sofi_85`. A part of a person the recognizer
found is shown with the capitals the recognizer gave **[17.2 §5.6]**.

### 5.4 The vault of v0.7, and its index

How a value is stored, read at this commit:

- The sealed value of an entry holds the token it belongs to and the **text to restore**. It holds the key only
  in "the few values whose text to restore would give another key" (`psstore/values.go:22-25`, `67-74`). For the
  others the key is **computed from the text each time the scope is opened** (`values.go:58-65`, `86-89`,
  `read.go:183-197`).
- The column `lookup` is a keyed hash of scope, kind, label, marks and key (`values.go:101-109`,
  `write.go:458`). **Nothing reads it**: no query has it in a `WHERE` (`queries/sql/entry.sql:59-63` is its only
  use). It serves the constraint `UNIQUE (tenant_id, scope_id, kind, lookup)`
  (`0041_pseudonymization.sql:86`), which stops two calls from storing one value twice.

So step 7 holds as written ("the values stored by v0.7 are not converted: at every call Pandokos opens the values
of the scope and recomputes in memory their comparison form"), and this sprint needs no old code to do it:

1. **A row of v0.7 is read as v0.7 compared it.** It is a given value, with `Form` of its text as its key, for
   the five kinds whose separators v0.7 dropped (`phone`, `tax_code`, `iban`, `card`, `vat`:
   `canon.go` at v0.7.0) and for a name word. For every other kind (`email`, `address`, `other`) it is a value as
   written. The list of five is in **one place**, the function that reads a sealed value of the forms of v0.7,
   with this reason beside it; it is a fact about old rows, and the comparison never sees it. Nothing is written.
2. **The sealed value gets a third form, which says its nature.** `0x01` (text) and `0x02` (key and text) are the
   forms of v0.7 and are never written again. Every row written from this sprint is `0x03`: after the head, one
   byte that says given or as written and whether a key follows, then the key when the recognizer gave a canonical
   form, then the text. The column is opaque bytes and its length check holds (`0041_pseudonymization.sql:99`):
   no migration.
   - **Rows written by 17.2** are in the forms of v0.7 too, and are read by the same rule: what the recognizer
     found of a new kind is as written, which is right for them; a phone is given; an e-mail address is as
     written. A `bank_account` found by 17.2 is read as written: its row holds the text as it was written and not the
     canonical form, so a new finding of it in another writing takes a second token. That errs on the safe side, and
     17.2 is not released, so no installation holds such rows.
   - **An `other` value of v0.7 that holds a digit** keeps its signs, as v0.7 kept them; only capitals and white
     space stop counting.
3. **The index of a new row has another first byte.** The message of v0.7 begins with `0x01`
   (`values.go:104`); from this sprint it begins with `0x03` (`0x02` is taken, `values.go:112`). Without this, a
   call would fail for ever on one case: a vault of v0.7 holds `+39 342 000 1234`, whose old key is
   `3420001234`; its new key is `393420001234`; a new text holds `342 000 1234`, whose new key is `3420001234`,
   which no entry in memory has; the insert computes the index of v0.7 for that key and the constraint refuses
   it. With its own first byte a new index never equals an old one. The constraint keeps doing its work among
   the rows written from now on; for the rows of v0.7, which no call writes again, it has none left.
4. **No index of v0.7 is rewritten.** It could not be undone: the old key cannot be computed again without the
   code this sprint deletes. It is not needed, now or in 17.4.
5. **Two stored values that become one.** Under the new rule two rows of v0.7 can have one key: two `other` values
   that differ by capitals or white space alone; or two values of the five kinds that differ by a sign v0.7 kept
   (it dropped spaces, dots and hyphens, `canon.go` at v0.7.0: `12/34` and `1234`). Two addresses cannot. `State.add`
   (`scope/scope.go:436-457`) then lets the **lowest number** answer for the key; both entries stay, both tokens
   are restored, and erasing the value erases both (`scope/erase.go:193-202` asks for every key a value can
   have). This is the rule of step 7, built here because the comparison that makes the case is built here; 17.4
   proves it on a vault of v0.7.

**This does not roll, between 17.2 and 17.3**: a binary of 17.2 cannot read the third form and answers that the
entry is unreadable (`values.go:127-130`). It is the same stop, migrate, start of 17.2 (M-1 there); no release
stands between the two sprints.

### 5.5 Declared values

What the application declares is looked for whole, and the application decides the pieces (step 5, first row).

| Declared | Stored | Found |
|---|---|---|
| A name as `text`: "Mamma di Leo", "Paolo De Luca", "Betta", "sofi_85" | **one** name word, the whole text | whole, with any white space between its words |
| A name as `given` and `family`: "Paolo", "De Luca" | one name word each, whole **[17.2 §5.6]**; together, in either order, a person | each alone, and together in either order (`scope/protect.go:179-203`) |
| A phone, a tax code, a bank account | a given value of its kind | §5.2 |
| A postal address | a value as written (§5.3) | whole, capitals apart, every sign of it |
| An e-mail address | a value as written (§5.3) | whole, capitals apart, every sign of it |
| `others`: a label and a text: the words that are not a person's name (a pet, a project, a ward) | a value as written (§5.3) under the tenant's label | whole, capitals apart, every sign of it; never judged |

- **A name given as one text is not divided**, by white space or otherwise. This replaces the rule of 17.2 §5.6,
  and ends its weakness: "di" and "De" never enter the vault. The reason is measured (§11): asked about "di",
  "de", "la", "della" as known words in ordinary sentences, the recognizer says `name` 34 times in 42. Dividing
  needs the list of particles, which is in the recognizer and not here.
- **The price, and M-2.** "Paolo De Luca" declared as one text is found as "Paolo De Luca", and "Paolo" alone is
  not a known word. With a recognizer "Paolo" is found as a person and gets a token of its own, which is not tied
  to the declared person; without one it stays in clear. v0.7 found it, with its list. An application that wants
  the words found gives `given` and `family`: that is what the two forms are for, and the guide says it first.
  **The limit, stated in the guide beside the example and in PSN-11: without a recognizer, a single word of a
  name declared as one text stays in clear.**
- A whole text is one word of a token, so the limit of eight words of a name (`scope/register.go:106-112`) is
  about `given` with `family` only.
- **No declared value is refused for its form.** The check that a phone is "written as a phone" goes
  (`register.go:141-146`): Pandokos does not know what one is. A declared value is refused when it is empty or
  too long, as the other kinds are. "Casa 342 000 1234" declared as a phone is compared whole, with its word:
  the guide says to declare the value alone.
- **A declared bank account is stored as `bank_account`** **[17.2: §5.5 says no new `iban` is created, and does
  not say what `ibans` of `register` does]**, so that it is the value the recognizer finds.
- Names declared by v0.7 are stored as words with their places in the name (`scope/scope.go:529-561`), particles
  joined by its list. They are read as they are: name words. Nothing is converted. Declared again with 1.0, a person has what is
  declared then and nothing of before.

### 5.6 Name words: who decides

Step 6 of the accepted design: a known word of a name ("Rosa", "Di Molfetta") is pointed out by Pandokos as a
candidate, the recognizer decides, and Pandokos applies the verdict, without exceptions. A name given as one text
("Mamma di Leo", "Rosa") is one name word, whole: found whole it is one candidate, judged like any other. There is
no stage of its own for whole names.

| What is found | Recognizer | What happens |
|---|---|---|
| **A name word**: a name given as one text, `given`, `family`, or a word learnt from a finding | asked, as a `known` candidate, where no finding touches it **[17.2]** | the verdict, without exception; under a finding it is replaced without being asked |
| The same, with no recognizer configured | — | replaced, every occurrence (step 7) **[17.2]** |
| The same, with a recognizer configured that does not answer | — | the call is refused **[17.2]** |

- **The token of a person** stays as `personNamed` decides it (`scope/protect.go:113-151`, `179-203`): the words of
  one declared name of an active person, parted by one space, two words in either order. It does not change who
  is judged: `given` and `family` standing together are two candidates.
- **Its cost**, on the measures of §11. A declared nickname that is an ordinary word, used as the person in lower
  case, can be judged not a name and stay in clear: 5 of 256. Of the ordinary uses of names that are ordinary words,
  the verdict rightly leaves 14 of 24 in lower case; with a capital all 24 are replaced anyway. Where a declared
  nickname is the person, the verdict is `name` 912 times in 912 for short forms, handles and names of several words.
- **A value with no judgement.** An application that wants a value replaced wherever it stands gives it as a term of
  the policy, or declares it in `others` instead of as a name: neither is a name word, so neither is a candidate
  (`candidates`, `detect/recognize.go`).
- **A known word in a kept part or a metadata value is judged too** (the maintainer, 2027-01-01, the same rule as
  for a text; it replaces the refusal with no verdict of 17.2 §5.8): `not_a_name` refuses nothing, any other
  verdict refuses the call. No similar word is asked about there. The name of a participant is not asked about.
- **A finding over a name** follows the rules between stages (§5.8), with no rule of its own.
- **A word left in clear is counted.** The member `ordinary_left` of the answer of `protect`
  (`psadmin/protect.go:273`) counts the known words judged `not_a_name` **[17.2: the stage `ordinary_left` of
  the metric goes; this design takes it that the member stays]**, and a metric counts the verdicts (§5.9).
  Nothing is left in clear without a number that says so.
- There is no setting that turns the verdict off (M-3b, closed).
- The recognizer is asked two separate questions **[17.2]**: the kinds, with no candidate; then, with no kinds, the
  verdicts of the known words and of those learnt in the call that no finding touches.

### 5.7 Similar words

The character rule stays in Pandokos, the judgement is the recognizer's (step 5). The guards on the lists
(`scope/similar.go` at v0.7.0) went with the lists, and 17.2 deleted the whole file; the verdict takes their place.

**Found.** A word of a text is a `similar` candidate when all of these hold:

1. The scope has `similar_words` on and keeps its values normalized (the constraint exists,
   `0041_pseudonymization.sql:44`).
2. A recognizer is configured, and the catalogue held says `similar` for the language of that text
   (`/v2/info`, `languages.<code>.similar`) **[17.2 §5.1: `Catalogue.Languages`]**. With no language, or a
   language without lists, no candidate is sent: the contract would answer `similar_unavailable`.
3. The word is a run of letters of 5 to 39, on the boundaries of §5.2, that is not a known value, not inside one,
   and not inside what a term or an expression of the tenant found. A text that holds an escape before a letter
   (`c:\tmp`) has none: that letter may be the first of a word.
4. **Exactly one** name word that the scope **stores** is one slip from it (one letter changed, added or missing,
   or two neighbours exchanged: `oneSlip` of `similar.go` at v0.7.0), and that word is not itself taken for another.

- **Bounded, and of the scope alone.** The index is that of v0.7 (`slipIndex` of `similar.go` at v0.7.0): the stored name
  words of this scope, each under itself and under each way of leaving a letter out, built the first time a call
  asks and dropped with the state of the call. A word of the text costs one lookup for each of its letters. The
  words a call itself learns are not in it, as they were in v0.7: one question, and no word of a
  text is taken for another word of the same text.
- **How many.** Known and similar candidates of one request are at most as many as its words. A request holds at
  most 3,000 characters **[17.2 §5.2]**, so it stays under the 4,096 of the contract; the client refuses a
  question over the limit as `too_large` rather than drop a candidate **[17.2 §5.1]**.
- `recognizer.Candidate` gets its mark: `Mark` is `Known` or `Similar` **[17.2 §5.1 left it for this sprint]**.

**Verdicts** (step 6, the table of candidates, to the letter):

| Verdict on a `similar` word | Pandokos |
|---|---|
| `misspelled` | stores the word with a link to the known one and writes the **token of the known word**; the answer of `protect` lists it (`similar_words`) and, in the direct API, the audit log records it with its two tokens, as v0.7 did (`psadmin/protect.go:146`); a model call stores the link and records nothing |
| `name` | it is another person's name: a new name word, with its own token; its role is that of the part of the `person` finding that holds it, else unknown |
| `not_a_name` | nothing; what the recognizer found there holds |

- **One `name` is enough for no link.** A word judged `name` as a similar word at any place of a call is an entry of its own at every
  place of it, also where another verdict said `misspelled`: a wrong link would restore a person as another.
- **Links stored by v0.7, and by a `misspelled`.** The word is an entry with `alias_of`
  (`0041_pseudonymization.sql:77`). It is a known word: found again it is a `known` candidate, and `name` writes
  the token of the word it is taken for. Without a recognizer it is replaced with that token, every time.
  Declaring the word ends the link (`register.go:245-248`).
- **Without a recognizer the function does nothing**, and says nothing: step 5 measured that without lists
  another person takes the wrong token once or twice in a hundred. The setting is accepted and kept (17.2 §5.6).
  `GET …/pseudonymization/kinds` already lists the languages **[17.2 §5.10]**; it gains `similar_languages`, those of
  them where the setting acts, so that an administrator sees it.
- Measured (§11): of 18 slips of a name, 15 were `misspelled` and 3 `name`; of 18 real names one slip from
  another, 18 were `name`. An ordinary word one slip from a name, in ordinary use, was `not_a_name` 22 times in
  22 in lower case, and `name` 6 times in 22 with a capital: those six get a token they did not need, which is
  restored. It is the cost of the row `name` of step 6, and it is **T-4**.

### 5.8 Terms, expressions, the allow list, and the order

- **A term is a given value**: the tenant wrote it. It is looked for in the views of §5.2, like a declared value,
  and every occurrence is the term as the policy writes it, as today (`detect/scan.go:270-285`). The folding of
  terms of v0.7 (`scan.go:222-244`) goes, with its two special rules. "C++" is compared with its signs and is not
  "c"; a term with a digit ("ORD 2024") is found as "ORD-2024" too.
- **An expression** is the tenant's own; what it matches is a value as written (§5.3). Two matches that differ by
  a sign are two values, as in v0.7.
- **The allow list compares as written** **[17.2 §5.5]**, capitals and white space apart (`Written`). It is the
  one list where a wider comparison would leave more in clear, so it does not get one. The code of 17.2 still
  compares it as it compares a term (`scan.go:118`): this sprint gives it `Written`.
- **The order** of 17.2 §5.5, with the two additions of this sprint:

  1. what the scope knows that is no name word: given values, values as written;
  2. the tenant's expressions and terms;
  3. the findings of the recognizer;
  4. the name words the recognizer judged: `known`, then `similar`.

  Containment between two stages and the allow list are those of v0.7 (ADR 0104, D-14 and D-15).

### 5.9 API, schema, configuration, errors, telemetry

| | Change |
|---|---|
| Schema | **None.** No migration; §5.4 says what changes inside the sealed bytes |
| Configuration | None |
| Problem codes and codes of a model call | None new. `register` no longer answers `422` for a phone "not written as one" |
| `DeclaredName` (`api/openapi/admin.v1.yaml:11352-11358`) | the description says: `text` is one word, looked for whole; `given` and `family` are each looked for; every one is judged by the recognizer when there is one |
| `DeclaredPerson` | the description says: compared whole, capitals apart; with a digit, spaces and punctuation apart, but for `emails` and `others` |
| `PseudonymizationCatalogue` **[17.2 §5.10]** | `languages` stays a list of strings, as 17.2 shipped it; a member `similar_languages` is added |
| `ProtectResponse.ordinary_left` | description: known name words the recognizer judged not to be a name |
| Telemetry | `pandokos.pseudonymization.verdicts`, a counter with `mark` (`known`, `similar`) and `verdict` (`name`, `misspelled`, `not_a_name`): nine series at most, no tenant, no value. The stages stay those of 17.2 §5.10 |
| Audit | `pseudonymization.similar_word`, unchanged |

### 5.10 Documents

- `docs/requirements/README.md`: PSN-04, PSN-11, PSN-14, with the date.
- **ADR 0115** (written by 17.2, "What the module does alone, and who decides on a known word") gets the decisions of
  §7. It amends ADR 0103 (points 2, 5, 6 and 7) and ADR 0104 (the comparison of terms). If 17.2 did not
  write it, this sprint writes it whole and says so.
- `docs/operations/pseudonymization.md` and `pseudonymization-integration.md`: how to declare (whole name, or
  pieces; nicknames and handles as `text`); the comparison, with examples; what is kept as written; similar
  words; the limits of §11. `docs/reference/admin-api.md` and `metrics.md` follow the API and the metric.
- The page of the contract is not changed: this sprint uses what it says.

## 6. Security

- **Tenants and scopes.** Everything compared is the state of one scope of one tenant, built for one call and
  dropped with it: the views, the keys, the index of similar words. No key, view or verdict is remembered between
  two calls but in the memory of answers of 17.2, which is keyed and sealed by tenant **[17.2 §5.2]**. T-2800.
- **What leaves.** A candidate is two places and a mark, never a word, a key or a token (step 5, way A). A
  `similar` candidate tells the recognizer that some word of the scope is one slip away, and not which.
- **Values.** No key and no view is logged, counted or put in an error. The new metric has two fixed labels. The
  canary gets a whole name, a nickname, a handle and a misspelled word (T-2797).
- **Fail closed.** A name word to judge with a recognizer that does not answer refuses the call. A question over
  the limit of candidates is refused, never cut. A sealed value of an unknown form, or whose token is not the one
  of its row, is unreadable, as today (`values.go:78-99`). A verdict for a place that was not asked is
  `invalid_response` **[17.2 §5.1]**.
- **Nothing declared is left in clear silently.** A name word, declared or learnt, is left only on a verdict, and
  is counted; a found place that is almost a value is replaced under its own token, not skipped (§5.3).
- **No wrong restoration** for what only the model found (§5.3). What remains for declared values is M-1.

## 7. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | Two functions, `Written` and `Form`, and no kind in the comparison | Step 1; the binary knows no form |
| D-2 | A value is given or kept as written, by who said what it is; only a given value loses its separators. A canonical form with a sign inside, an address, and a declared e-mail address, are as written | Step 5 says the recognizer knows when two writings are one value. Without this, two dates, or two e-mail addresses, are one token and one is restored as the other |
| D-3 | Every new row says its nature in a third form of its sealed value; no column. A row of v0.7 is read as v0.7 compared it, by a list of five kinds in one place | Nothing stored changes, and no value of v0.7 loses a sign v0.7 kept but in the five kinds |
| D-4 | The index of a new row has its own first byte; no index of v0.7 is rewritten | An old and a new key can be the same text for two different values; a rewrite could not be undone |
| D-5 | Of two stored values with one key the lowest number answers, and both restore | Step 7; the case is made by this sprint's comparison |
| D-6 | A name given as one text is one word, whole | Dividing needs particles; measured, the recognizer calls "di" a name 34 times in 42 |
| D-7 | A name given as one text is judged like any known word; no stage of its own for whole names | Step 6, without exceptions. Decided by the maintainer on 2027-01-01 in place of "a whole declared name is always replaced" |
| D-8 | A declared value is restored as declared; no capitals are added | The rule needed the particles; a handle must not be changed |
| D-9 | No declared value is refused for its form | Pandokos does not know what a phone is |
| D-10 | Similar words: found among the stored name words of the scope, judged by the recognizer, off without one | Step 5, point 5 |
| D-11 | Terms are given values; expressions match values as written; the allow list compares as written | One comparison for what the tenant gives; never a wider one for what is left in clear |
| D-12 | No migration, no setting, no error code | Nothing needs one |

## 8. Tests

IDs continue from T-2776 and T-R279. Tests first: plan, rule 2. Every value is invented; no test holds a rule
for a kind of data (plan, rule 4).

### Unit (Go, no database)

| ID | Test |
|---|---|
| T-2777 | `Written` and `Form`: capitals, NFC, the three apostrophes, white space; a digit drops everything but letters and digits, in any script; no digit keeps the words ("per la", "P. IVA"); neither letter nor digit keeps `Written`; both are idempotent; fuzz: no panic, `Form` never longer than `Written`, nor `Written` than the NFC lower case of the input (which can itself be longer than the input) |
| T-2778 | Given values with a digit: a phone, a bank account, a card, a code and a handle, each declared in one writing, found in each of spaces, dots, hyphens, slashes, brackets and a `+`; not inside a longer number or word; not across 4 characters or a line break; a percent escape ends it; a JSON number taken whole; the three readings of a text with backslashes |
| T-2779 | Words: whole words only ("Rosa" is not in "Rosario" or "prosa"); capitals and accents ignored to find; U+2019 finds the plain apostrophe; a value of several words with any white space; the tests of `Joined` for writings without spaces kept as they are |
| T-2780 | Values as written: `1.12.2026` found by the recognizer's double is not found in `11.2.2026`, and `10.0.1.12` not in `10.0.11.2`; each of the four has its token and restores to itself; the same writing in other capitals is the same value. **E-mail addresses**: `j.doe1@example.com` and `jdoe1@example.com`, both found with their canonical forms, are two tokens and each restores to itself; the same with the first declared in `emails` and the second found, and the other way round; a declared address found in other capitals is the same value |
| T-2781 | Identity: a declared phone in five writings is one token; a finding with a canonical form has the key of that form, `Form` when it holds no sign inside and `Written` when it holds one (a sign in front, as the `+`, is not inside); it meets the value declared in another writing, and is found again by its text with no recognizer; without a canonical form two writings are two tokens; in an exact scope nothing changes and the canonical form is not used |
| T-2782 | "Nicolo" is found by "Nicolò", gets its own token and is restored as written; a place found by a value and not that value is replaced, never left |
| T-2783 | Two stored values with one key (built in the test: two `other` values of v0.7 that differ by capitals): the lowest number takes new texts; both tokens restore; erasing the value erases both; the order of the rows does not count |
| T-2784 | Declared names: a text is one word ("Mamma di Leo" makes no entry for "di"); found whole across any white space; its words alone are not known; found whole it is one name word; `given` and `family` each whole, found together in either order as one person; declared again, the person takes the new words; the role of a text is the unknown one |
| T-2785 | Who decides, with the double: a name given as one text ("Mamma di Leo", "Rosa") is one candidate and the verdict is obeyed both ways; `given` and `family` together are two candidates; a learnt word is one; a value of `others` and a term are never candidates. Recognizer configured and down: a call with a name word to judge is refused, also with no kinds |
| T-2786 | A `person` finding over a declared name of several words: the name keeps its one token, what the finding has outside it is replaced, nothing between is left; of a finding of another kind over a known value the known value keeps its token and the rest is replaced, as 17.2 |
| T-2787 | No recognizer configured: every occurrence of a name word replaced, nothing asked, no similar candidate, `ordinary_left` 0 |
| T-2788 | Similar candidates: each of the four conditions of §5.7, one at a time; none with two words one slip away; none for a word of the same call; the mark is `similar`; a question never holds more than the limit and is refused over it |
| T-2789 | Similar verdicts: `misspelled` writes the known word's token, stores the link, lists it and records it with tokens alone; `name` makes a new word; `not_a_name` leaves it. The next call: the linked word is a `known` candidate, `name` writes the other's token; with no recognizer too; declaring it ends the link. A link written by v0.7 (built in the test) behaves the same |
| T-2790 | Terms: capitals, accents and white space apart; with a digit, separators apart; "C++" is not "c"; an occurrence is the term as the policy writes it; an expression's match is as written; the allow list compares as written; the order of §5.8 and containment |
| T-2791 | Shown: a declared name and a handle come back as declared; white space joined; a found part with the recognizer's capitals |
| T-2792 | `register`: a phone in any writing is accepted; an empty value and one too long are refused, naming the member; a value of signs alone is compared as written; a declared bank account is `bank_account` |
| T-2793 | Sealed values: the third form written and read, given and as written, with and without a key; the forms of v0.7 are never written; bytes of v0.7 in both forms (built in the test), one row of each of its ten kinds: the five and a name are given, `email`, `address` and `other` are as written, `text` exact; two addresses of v0.7 with the same letters and digits stay two keys; an `other` with a digit keeps its signs; a row of a new kind in a form of v0.7 (as 17.2 wrote it) is as written; an unknown form and a token of another row are unreadable; the check of a moved bundle (`psstore/movecheck.go`) reads all three |
| T-2795 | Hostile texts, 60,000 characters: the longest key less its last byte, repeated; digits and signs in turn; runs of marks; percent escapes; one known word 20,000 times. Each ends within a bound, and twice the text takes at most 2.5 times as long |
| T-2796 | The filter: for generated values and texts, whatever §5.2 finds, the filter lets through |
| T-2797 | The metric of verdicts; no key, view or word in a log line, a metric, a trace or an error (planted values) |

### With PostgreSQL and the API

| ID | Test |
|---|---|
| T-2794 | The index: a scope of v0.7 holds `+39 342 000 1234` (row built with the message of v0.7); a new text with `342 000 1234` is stored and the call succeeds; two calls that store one new value at once give one row |
| T-2798 | The carried question, end to end: "Mamma di Leo", "sofi_85" and "Betta" declared as `text`; a double that answers `not_a_name` to everything; all three are left and `ordinary_left` says how many; with `name` all three are replaced and restored. Without a recognizer every occurrence is replaced |
| T-2799 | The vault of v0.7 (the fixture of T-2773): every value is found in the writing it was stored in, with its token; a stored e-mail address is not found in an address that differs by a dot; no two of its values have one key unless the test says which and why; nothing is written to its rows; the list of §10 is what is not found, and the test states it |
| T-2800 | Two tenants and two scopes of one: the similar words and the whole names of one are not found in the other; each question holds the places of its own texts alone |
| T-2801 | Canary (the existing one, widened): a whole name, a nickname, a handle, a misspelled word and its link, searched in logs, metrics, traces, audit, events, errors and the export |

### Against the built images (`-tags recognizer`)

| ID | Test |
|---|---|
| T-2802 | Pandokos and the recognizer: a nickname declared as `text` is judged, and replaced in a sentence where it is a person; a misspelled declared name takes its token, in a language with lists; in a text with no language no similar word is taken |
| T-2803 | The measures of §11 as a report, on sets generated at run time: nicknames, particles, names that are ordinary words, similar words. No floor: it is the evidence for M-2, T-4 and the cost of §5.6, repeated on the final image |
| T-2804 | Time of `protect` with no recognizer, for a scope of 1,000 people and a text of 1,500, 14,000 and 60,000 characters: reported, no bar |

### Repository

| ID | Test |
|---|---|
| T-R280 | **The exception ends.** T-R277 no longer names `canon`. The files of the comparison (`canon/*.go`, `detect/known.go`, `detect/holding.go`) name no kind of data but `name` and `text`, hold no digit string of two or more digits outside a test, and `canon` imports nothing of the module |

## 9. Definition of done

- Every test of §8 passes in CI; the tests of 17.1 and 17.2 pass; both canaries and `make secrets` pass.
- `git grep -n -E 'phoneKey|nationalKey|WrittenAsPhone|PhoneOf|MinPhoneDigits|canon\.(Candidates|Spans|Words|Key)\b'`
  finds only history and planning.
- With no recognizer configured, a new installation declares a person with a name, a phone and a nickname, and
  each is replaced in every writing of T-2778 and restored (T-2787, T-2798).
- Every claim of §12 is checked in part 0 and the report says what each was.
- PSN-04, PSN-11 and PSN-14 are amended; ADR 0115 has its second section; the two guides say how to declare.
- `sprint.md` has its section 13, as built, with the lines deleted and added counted. The sprint deletes more than
  it adds, tests apart.

## 10. Consequences for 17.4

**What is found again of a vault of v0.7, after this sprint, and what is not.**

| Stored by v0.7 | New text | After 17.3 |
|---|---|---|
| A phone, a tax code, an `iban`, a card or a VAT number, in the writing it was stored in or another that differs by separators | | found, same token |
| An e-mail address, an address, an `other` value, in the writing it was stored in, capitals and white space apart | | found, same token |
| An address stored as "Via Roma, 12" | "Via Roma 12" | **not found as known**: v0.7 read `, . ;` as a space (`canon.go:78-81`), and this sprint keeps every sign of a value nobody vouches for. The recognizer finds it as an address, under a second token. The price of having no rule for one kind |
| A phone without prefix, `342 000 1234` | `+39 342 000 1234` | found from `342`: the text reads `+39 <PHONE_1>`, same token |
| The same | `+393420001234`, one group | **not found as known**; the recognizer gives `+393420001234`, another key: a second token. This is the rule of step 7 for old phones ("read as Italian"), and it is 17.4's |
| A phone with prefix, `+39 342 000 1234` | `342 000 1234` | with a recognizer and the country `IT`: same token, by the canonical form. Without: not found |
| An `iban` | the same account | found as known, `<IBAN_n>`. Found new by the recognizer it is `bank_account`: two kinds, two tokens, for 17.4 (17.2 §10) |
| A name declared as text, stored as words | the words alone | known words, each judged |
| Two `other` values that differ by capitals or white space alone; two values of the five kinds that differ by a sign v0.7 kept | | one key: the lowest number answers, both restore (§5.4) |

- 17.4 proves the table on a real vault of v0.7 and counts, in its command for before the upgrade, the pairs of
  the last row: it is the only case where a stored value stops getting its own token.
- 17.4 does not need the old `canon`, and must not rewrite an index (§5.4, point 4).
- The guide of the upgrade states: a name declared as one text is no longer found word by word (M-2); a declared
  name comes back as declared, with no capitals added; a declared phone is no longer checked; similar words need
  the recognizer and a language; the answer of `register` for a phone of three digits is no longer an error.
- T-2803 and T-2804 are measured again on the reference server.
- The review of 17.4 reads §5.3 and §5.4 first: they are where a mistake restores a wrong value.

## 11. Verified, measured, risks

### Verified while designing (2027-01-01)

- No query reads the column `lookup` of an entry (`queries/sql/entry.sql`; the only other `lookup` is the name of
  a scope, `scope.sql:9`).
- The key of an entry is computed from its text when a scope is opened, but in the second form
  (`psstore/values.go:78-99`).
- Days of 2026 written as day, month, year without zeros whose digits are those of another day: 10 of 365, in 5
  pairs (`1.11` and `11.1`, `1.12` and `11.2`, `2.11` and `21.1`, `2.12` and `21.2`, `3.11` and `31.1`). With
  zeros: none.
- `canon` is imported, outside the packages 17.2 deletes, by `detect`, `scope` and `psstore`: the uses are those
  of §4.

### Measured

On the image of 17.1 (`/v2/info` gave `contract` 2.0 and the digest `sha256:59e9dd4c40a9…`), in a container with
2 CPUs, not the reference server, run once. Every name is invented; each word was put in eight sentences where it
is a person, or in two or three where it is an ordinary word, and asked as one candidate, with `it` and `IT` or
`en` and `GB`.

| Asked as `known` | `name` | `not_a_name` |
|---|---|---|
| 12 Italian short forms ("Betta", "Gigi"), in prose; the same in lower case; the same in lines that are not prose (a field, a table row, JSON, `@`) | 288 of 288 | 0 |
| 10 Italian names of several words ("Mamma di Leo", "Zia Pina"), the same three ways | 240 of 240 | 0 |
| 10 handles (`sofi_85`, `leo.b99`), in Italian and English prose, and in Italian lines that are not prose | 240 of 240 | 0 |
| 18 English short forms and names of several words | 144 of 144 | 0 |
| 16 nicknames that are ordinary words ("Stella", "Capo", "Orso"), as the person, with a capital | 128 of 128 | 0 |
| The same, lower case, in prose and not | 251 of 256 | 5 |
| 8 names that are ordinary words ("rosa", "franco", "luce"), in **ordinary** use, lower case | 10 of 24 | 14 |
| The same with a capital | 24 of 24 | 0 |
| "di", "de", "la", "della", "del", "da", "lo" in ordinary Italian sentences | 34 of 42 | 8 |
| "of", "de", "van", "la", "von", "the" in ordinary English sentences | 16 of 18 | 2 |

With `person` asked as well, the recognizer had a finding of its own over the word for all the short forms and the
Italian names of several words, for 57 of 64 English ones, and for 59 of 160 handles.

| Asked as `similar` | `misspelled` | `name` | `not_a_name` |
|---|---|---|---|
| 6 slips of a name ("Giovani", "Chiarra"), in 3 sentences | 15 | 3 | 0 |
| 6 real names one slip from another ("Giovanna") | 0 | 18 | 0 |
| 11 ordinary words one slip from a name ("parco", "pietra"), ordinary use, lower case | 0 | 0 | 22 |
| The same with a capital | 0 | 6 | 16 |

A `similar` candidate with no language is answered `similar_unavailable`.

These are measures of a design, on a few hundred sentences written for it. T-2803 repeats them as a report.

### Risks

1. **The design of 17.2 is not its code.** §12 lists what this design takes from it. Part 0 checks each; where
   the code differs, the plan says which choice keeps §6.
2. **A wrong restoration is the worst failure of this sprint**, worse than a value in clear, because nobody sees
   it. It can come from §5.3 (a value taken for another) and §5.4 (two rows, one key). T-2780, T-2781, T-2783 and
   T-2794 are there for it, and the review of 17.4 starts from them.
3. **A declared value with a digit that differs from another by its separators alone** is one value (M-1):
   terms, names with a digit. Not e-mail addresses, addresses, nor values of `others`, which are found only with
   their own signs (`AB-123` is not found in `AB 123`).
3b. **The rule of the sign inside rests on what canonical forms look like today.** A recognizer that gave a
   phone as `+39 342 000 1234` would make it a value as written: two tokens for two writings, never a wrong one.
   The mistake goes to the safe side.
4. **A name given as one text is found less than in v0.7** (M-2). Integrators that have one field for the whole
   name are the ones it touches.
5. **The joined view finds more than v0.7**: "342 - 000 - 1234", a code parted by slashes. More is replaced,
   under the token of the known value; nothing is lost.
6. **An address stored by v0.7 is found only with the signs it was stored with** (§10). v0.7 found it across a
   comma or a dot. With a recognizer it is found again as an address, under another token; without one it stays.
7. **The verdict is not measured on the reference corpus for nicknames.** The figures above are a probe.
8. **Similar words give a token to some ordinary words written with a capital** (T-4).
9. **A declared name can stay in clear on a verdict**: a nickname that is an ordinary word, in lower case, 5 times
   in 256. `ordinary_left` counts it; a term or `others` takes the value out of the judgement (§5.6).

### Open points

| | Point | Taken | Who |
|---|---|---|---|
| M-1 | A declared value with a digit loses its separators (step 5, point 3), so two declared values can be one: terms, names. An e-mail address does not: it is as written, declared or found. Nor does an address, since the maintainer's decision of 2027-01-01 on ADR 0115: "Via Roma 1/2" and "Via Roma 12" were one value, and a wrong address could be given back silently. Nor does a value of `others`, since the maintainer's decision of 2027-01-01: nothing says what it is, so its signs count, and `AB-123` is declared also as `AB 123` to be found there | As the design says, but for e-mail addresses, addresses and `others`. The other way is to keep every declared value as written too, and then a declared phone in another writing is found under a second token, which erasing its person does not erase | maintainer |
| M-2 | A name given as one text is not found word by word | Whole only. The other ways: the particles in the binary (what the epic removes), or `register` asking the recognizer for the parts, which makes declaring depend on it | maintainer |
| M-3 | Closed on 2027-01-01: a name given as one text is judged like any known word | The maintainer rejected "always replaced": it contradicts step 6, where the recognizer decides on a known word, without exceptions, which is what keeps a name that is also a common word from taking every such word of a text | maintainer |
| M-3b | A setting to turn the verdict off for a scope | Closed on 2027-01-01: no setting. A term or `others` gives a value with no judgement | maintainer |
| M-4 | PSN-04, PSN-11 and PSN-14 amended with the text of §3 | Written as proposed texts, with the date | maintainer |
| T-1 | The third form of a sealed value and the first byte of the index (D-3, D-4) | Taken. The other way is a column and a migration | reviewer of 17.4 |
| T-2 | Three characters between two groups of a value | Three, no line break; v0.7 had one, two for a phone | — |
| T-3 | A declared name is restored as declared, with no capitals added | Taken; v0.7 turned "mario rossi" into "Mario Rossi" | maintainer may reverse |
| T-4 | `name` on a similar word makes a new word, as step 6 says, also when the policy does not list `person` | As the design says; measured, 6 capitalised ordinary words of 22 | — |
| T-5 | `others` is the reading taken of "words that are not one person" in the epic | The member exists and does it | maintainer confirms the reading |
| T-6 | The phone check of `register` goes | Gone; a phone of three digits is accepted and replaced wherever those digits stand alone | — |

**Decided on 2027-01-01.** The maintainer delegated the open points. M-1, M-2, M-4 and T-1 to T-6: as taken, with
one correction to the first design (M-3 and M-3b: see their rows). It made every finding with a canonical form a given value, so two e-mail
addresses that differ by a dot and hold a digit were one token, and the second was restored as the first; it
also read every row of v0.7 as given, which made two stored addresses one key. Corrected as §5.3 and §5.4 now
say: a canonical form with a sign inside and a declared e-mail address are as written; a row of v0.7 is read
as v0.7 compared it; every new row says its nature. A simpler rule was looked for and not found: "every
canonical form as written" parts a declared phone from the same number found, and "every canonical form given"
is the defect. M-1, M-2 and M-4 are listed for the maintainer at the end of the epic.

### What the accepted design did not say, or said wrongly

1. **One comparison cannot be the key of every kind** (step 1, step 5 "when there is none it uses its generic
   comparison"): two dates, two network addresses. And a canonical form is not always free of signs that
   matter: an e-mail address. D-2.
2. **Nothing says how the index of the vault lives with new keys**, and one case fails for ever without D-4.
3. **"Searched for whole" and "one token for each word" meet in the particles**, which Pandokos no longer has:
   D-6, M-2. The rule of 17.2 made "De" a known word.
4. **A name given as one text is a known word of step 6**, judged like any other. D-7.
5. **The capitals of a declared name and the check of a declared phone** were knowledge too. D-8, D-9.
6. **"Two old values that become one"** is placed in 17.4 and is made by 17.3. D-5.
7. **"Words that are not one person"** (epic) is defined nowhere. T-5.
8. **PSN-04 says a value is found with a blind index.** It never was: the index only keeps a value unique.

## 12. What this design takes from 17.2, to check before building

Checked by part 0 against the code: all hold but 2 (`bank_account` also drops its separators, §5.4), 12 (a declared
`ibans` value is still `iban`), 14 (the fake knows `not_a_name` by word alone) and what is said under claim 8, whose
file is gone whole.

| # | Claim | Where | If it is not so |
|---|---|---|---|
| 1 | `scope.Found` has `Canonical`, and the key of a finding comes from it | 17.2 §5.5, D-7 | this sprint adds it |
| 2 | `canon.Key` of a new kind is the text but for capitals and white space | 17.2 plan, G3.1 | it is `Written`; nothing to keep |
| 3 | Known name words are sent as candidates; `name` and `not_a_name` are applied; the second question exists | 17.2 §5.6 | stop: it is the base of §5.6 |
| 4 | `recognizer.Candidate` has no mark and sends `known` | 17.2 §5.1 | adapt the member's name |
| 5 | `Catalogue.Languages[code].Similar` is read from `/v2/info` | 17.2 §5.1 | this sprint reads it |
| 6 | A question over the limits is `too_large` and nothing is cut | 17.2 §5.1 | this sprint makes it so |
| 7 | A request holds at most 3,000 characters | 17.2 §5.2 | compute the bound of candidates again |
| 8 | `State.Lists`, `role.Decide`, the titles and the guards of similar words are gone; `similarTo` links no new word | 17.2 §4, §5.6 | delete what is left |
| 9 | A name given as `text` is divided at white space | 17.2 §5.6 | nothing to replace |
| 10 | The answer of `protect` still has `ordinary_left` and `similar_words` | 17.2 §5.10 is silent | if `ordinary_left` went, this sprint puts it back with its new meaning |
| 11 | `GET …/kinds` exists with `languages` | 17.2 §5.10 | §5.9 says the two shapes |
| 12 | A declared `ibans` value: which kind it is stored as | 17.2 is silent | §5.5: `bank_account` |
| 13 | ADR 0115 exists | 17.2 §9 | written whole here |
| 14 | One fake recognizer that answers what a test told it, verdicts included | 17.2 D-13 | part F of the plan adds the mark |
| 15 | `detect/inside.go` and the stages `pattern` and `ordinary_left` are gone | 17.2 §4, §5.10 | deleted here |
| 16 | T-R277 names `canon` as its one exception | 17.2 §8 | T-R280 still adds its own checks |

## 13. As built

### The first review, and what was done

| | Finding | Done |
|---|---|---|
| F1, high | A phone learnt as `342 000 1234` was found by its canonical form in `+39 342 000 1234` and restored as `+342 000 1234` | Only what was written is searched; a finding with a canonical form takes its whole place (§5.3) |
| F2, medium | The signs at the ends of a declared name came back twice (`@sofi_85`, `_leo99_`, also written as an escape in a document), and `+39 …` under a declared `(+39) …` | One function writes every token, and takes the longest part of the signs that the text has (§5.3) |
| F3, medium | One `misspelled` linked a word that the recognizer also called `name` | One `name` in a call, and there is no link (§5.7) |
| F4, low | A term with a percent escape and a digit was never found; a term was stored as the text wrote it | The rule for escapes is in `canon.Form` alone; a known value gives way to a term of its place (§5.2) |

Also: a word that a person had is no longer kept when the person is declared again; the client does not check the
language of a similar word a second time; the rule for words beside an escape is "none in such a text".

Tests changed for it, each with its reason in its commit: T-2758 and the test of a known value found with signs (the
place is that of the finding), T-2781 and the test of what is looked for (one key, not two), T-2784 (declared again),
T-2788 (the client's check).

What stays as it is: signs inside a value are not kept when two writings are one value, so `(342) 000 1234` under a
declared `342 000 1234` comes back as `(342 000 1234`, the same number with a bracket of the text left alone.

### The second review

Two findings, both medium. The `name` of a word asked about as known cancelled a link: only the `name` of a similar
word does now. And a value that the scope learnt without its prefix stays in clear in `+393420001234` when no finding
covers it, also after a declaration with the prefix: a limit, written in the guide. Its correction would rewrite a
stored value at a declaration, for a case that needs a scope used first with a recognizer and then without one, or a
number with its prefix that the recognizer misses. The count of a word and its own misspelling as one was taken back: it was more code for a rare case.
