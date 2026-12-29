---
title: The boundary between pseudonymization and recognition
status: draft
date: 2026-12-27
---

# The boundary between pseudonymization and recognition

## 0. How to read this document

This is a draft, written with the maintainer in a design conversation that began on 2026-12-27. Sections 1 to 7 and 10 to 13 are
confirmed; section 13 was written again on 2026-12-29 to be clearer. Sections 8, 9, 14 and 15 are **proposed**.

It answers one question: **what does the `pseudonymization` module do alone**, with no recognizer and with no knowledge of a language or of
a country? What the recognizer adds, and how a language or a country is configured, comes after and is only listed here
([sections 10](#10-what-the-recognizer-answers) to [15](#15-the-plan)). When accepted, this document amends the
[design of epic 16](pseudonymization-high-level-design.md) and ADRs 0102, 0103 and 0104.

Each part says how firm it is:

- **decided**: the maintainer said so;
- **proposed**: written here for the first time, or in a new form, and to be confirmed;
- **open**: a question with no answer yet.

Words used throughout. A **token** is what replaces a value in a text (`<EMAIL_1>`). A **scope** is the person or the matter that a set of
tokens belongs to, inside a tenant: the same value has the same token in every text of a scope. A **declared value** is a value that
the calling application gave to Pandokos in advance, saying what it is ("this conversation is with Mario Rossi, phone 342 000 1234").
A **policy** is the tenant's configuration of what is personal data ([section 6](#6-policies-say-what-is-looked-for)). The **direct API**
is the set of operations a program calls to protect and restore texts itself; a **protected model call** is a call to a model that
Pandokos protects on the way out and restores on the way back. The **recognizer** is the second container, optional, which today holds a
statistical model that finds names and addresses.

## 1. Why

v0.7 protects personal data well in Italian, and only in Italian. The first idea was that this depends on the model, which is
"Italian-first", and that a multilingual model would solve it. Reading the code showed that it is not so. The Italian knowledge is in two
places:

- in the recognizer's image there is the model, and nothing else;
- **compiled into Pandokos** there are four lists of Italian words (first names, surnames, towns, common words), the rules that judge
  what the model returns ("after *dott.* comes a surname", "an address starts with *via* or *piazza*"), the Italian tax code and VAT
  number, the Italian telephone numbering, the Italian words that announce a phone ("tel", "cellulare"), and the rule that
  decides whether a word of a name is a first name or a surname.

Two consequences follow, and both are defects of design.

**Another language needs a change of Pandokos.** Replacing the recognizer with one for French would leave the Italian lists and rules in
place, judging French names. The contract of the recognizer says it in so many words: with another engine "the rules and lists of Pandokos
stay as they are".

**The recognizer is optional only in name.** Without it, two operations fail when their defaults are left alone: protecting a text through the direct
API when no policy applies (the default asks for names, so the answer is `409 recognizer_not_configured`), and writing a policy that does
not list the kinds of data (the default list has names in it).

This has to be settled before v1.0.0. That version promises that the names of the API and of the policies are not removed or renamed for the
whole of 1.x ([ADR 0112](../../docs/adr/0112-what-1-0-keeps-stable.md)): what is wrong at the tag stays wrong until 2.0. The upgrade to
v1.0.0 already stops every instance, so changing the schema now asks nothing more of an operator.

## 2. The rule

**Decided.**

- **B-1.** What depends on a language or a country belongs to the recognizer.
- **B-2.** What is deterministic and international belongs to Pandokos.
- **B-3.** The recognizer is a really optional module. Without it, Pandokos is complete and useful, in any language.

The test for a doubtful case is one question: *would this line of code be different for a customer in another country?* If the answer is
yes, the line is not in Pandokos.

The review brought one refinement, which matters for phones (section 4.4). **Data that covers every country, and takes the country as a
parameter, is international.** The table of the length of an IBAN for each country is of this kind, and it is in Pandokos today. A rule
written for one country is not.

## 3. The module alone, in one picture

**Decided.**

| What | How |
|---|---|
| It finds | values with an international format; values the application declared; what the tenant's own rules describe |
| It replaces | each value with a token, the same one in every text of a scope |
| It keeps | the link between tokens and values, in an encrypted vault, with expiry, erasure and export |
| It restores | the values in the answers of the models, streaming included, and through the direct API |
| It applies policies | which accounts are protected, what is looked for, when a call is refused, what is audited |

Only the first row has anything to do with recognition. The other four are the same with or without a recognizer, and nothing in them
changes with this document.

**Where the recognizer plugs in.** The review noted that the first row is the place where localization attaches, and it is right. There
are four points, each described in its section, and no others:

1. it finds more values: names and addresses that nobody declared, and the formats of one country (section 4.1);
2. it says whether a word of a name **that it found** is a first name or a surname (section 5);
3. it decides whether a known word which is also an ordinary word is a name where it stands (sections 4.3 and 10.5);
4. it decides whether a word is a typing error of a known name (sections 4.5 and 10.5).

Tokens, the vault and restoring never ask the recognizer anything.

## 4. Finding values

### 4.1 International formats

**Decided**, with the detail of phones in section 4.4.

Four kinds of data have a format that is the same everywhere and can be checked without a doubt:

| Kind | How it is recognised |
|---|---|
| `email` | a local part, `@` and a domain |
| `iban` | the country code, the length that the standard gives for that country, and the check digits |
| `card` | the number of digits, the first digits of a card network and the Luhn check digit |
| `phone` | see section 4.4 |

Three Italian additions of v0.7 go away from these rules: the apostrophes of Italian inside an e-mail address (`dell'`, `sant'`), the
exception that takes an Italian IBAN even when its check digits are wrong, and the Italian words that announce a phone.

**The formats of one country belong to the recognizer.** The Italian tax code and VAT number are precise rules with a check digit: they
are not work for a statistical model. But they are the rules of one country, so by B-1 they are not in Pandokos. The maintainer asked
whether it makes sense for the recognizer to hold them, and it does: the second container stops being "the model" and becomes **the
place of everything that is local**, which is a model for a language and the rules of a country. How it is organised inside is for the
next step.

Meanwhile a tenant without a recognizer is not without means: a national code can be written as a pattern of the tenant (section 4.6), and a
code that the application declares is always found (section 4.2).

### 4.2 Declared values

**Decided** (the three cases of names were stated by the maintainer in the review).

The application knows its customers. Before it protects a text, or in the same call, it can tell Pandokos who is in the conversation:
names, phones, e-mail addresses, postal addresses, codes of any kind. From then on Pandokos finds those values in every text of the
scope, with no model and no rule of a language, because it only compares characters.

The principle is: **what the application declares is looked for as a whole.** Pandokos never cuts a declared value into smaller pieces on
its own initiative, because knowing where a name divides needs knowledge of a language. The application decides the pieces:

| The application declares | What is looked for | What is written |
|---|---|---|
| a person, with the name as one text: "Mario De Luca" | "Mario De Luca", whole | `<PERSON_1>` |
| a person, with the name divided: first name "Mario", surname "De Luca" | "Mario" and "De Luca", each whole | together `<PERSON_1:NAME_2 SURNAME_3>`; alone `<NAME_2>` or `<SURNAME_3>` |
| two words, not as the name of one person: first name "Mario", surname "De Luca" | "Mario" and "De Luca", each whole | `<NAME_1>`, `<SURNAME_2>`; together `<NAME_1> <SURNAME_2>` |

In the first case "Mario" alone in a text is not found: the application said that the value is the full name, and nothing else. In the
second and third "De Luca" is one value, so "de" alone is never touched. This removes the problem that the first draft had with surnames
of more than one word, and with it the list of Italian particles ("de", "di", "della") that v0.7 uses to keep "De Luca" together.

**Whole is not the same as exact.** These are two different questions, and the review asked to keep them apart:

- *whole* says **what** is looked for: the declared value in one piece, not its parts;
- *how it is compared* says **when** a piece of text counts as that value. There are three degrees. **Exact**: the same characters.
  **Normalized**: the same value written differently, where the difference can be removed by a rule that is certain: capitals,
  spaces, the dots and dashes of a phone or of an IBAN (section 4.4 for phones). **Similar**: one typing error away (section 4.5).

A scope already chooses between exact and normalized (its setting `restore`), and normalized is the default. That does not change.

**Numbers in the tokens.** In v0.7 people, first names and surnames take their numbers from one counter, which is why the example above
reads `<PERSON_1:NAME_2 SURNAME_3>` and not `<PERSON_1:NAME_1 SURNAME_1>`. It stays so: the tokens of v0.7 are in the archives of the
callers and must keep their meaning.

**Is there a normalized form of a name, as there is of a phone?** The maintainer asked, and the answer has two halves. A phone has one
official written form, and rules that lead to it. A name has none: nobody can say which of "De Luca Mario", "M. De Luca" and "mario
deluca" is the right one. What can be removed with certainty, in every language, is little, and v0.7 already removes it: capitals,
the spaces, the two shapes of the apostrophe. Everything beyond that needs to know how names are made in a language: which word is a
title, which is a particle, whether the surname comes first, whether "J." can stand for "John". That is knowledge of a language, so
by B-1 it is work for the recognizer. Section 10.4 says which library is a candidate for it.

One case stands between the two halves: accents. **Decided:** names are compared without their accents, so that "Nicolo" finds
"Nicolò". In v0.7 they are two values, and in a chat the accent is left out very often. It is a rule on characters, the same in every
language, so it is in Pandokos. The price is accepted: two different names that differ only by an accent become one value. What is
restored is the name as it was declared or first written, with its accents. The rule applies in the normalized comparison, not in
the exact one.

Two details for the design of the sprint, not decided here. In v0.7 a token `<PERSON_1>` without words restores nothing; with the first
case of the table it restores the full name. And whether the call that declares people can already express the third case has to be
checked on the API.

### 4.3 A declared word that is also an ordinary word

**Decided**, the part with the recognizer included (confirmed in the second review).

"Rosa" is a first name and a flower. If the application declares Rosa, what happens to "una rosa rossa"?

v0.7 answers with a list of common Italian words: a declared word that is in the list is replaced only where a second sign says that it
is a name. The list is Italian, so it leaves Pandokos.

**The module alone does not interpret: every occurrence is replaced.** The flower becomes a token too. It is protection in excess: the
model reads `una <NAME_1> rossa`, may be confused by it, and the answer comes back with "Rosa". Nothing personal leaves in clear,
which is the side on which the module must err.

**Telling a name from a flower by the context is the work of the recognizer**, and it is exactly what models of this family do: they
read the sentence and say "here there is a person". It is within the reach of a model like the one of v0.7, with errors on texts written
all in lower case, as chat messages often are. So with a recognizer the tenant can ask for the finer behaviour, where a declared word
that is ordinary in the language is replaced only where the recognizer sees a name. The price is stated: where the recognizer does not
see the name, a declared name stays in clear. For this reason the choice stays with the tenant, as it is in v0.7 (the member
`ordinary_words` of the policy), and the behaviour that needs no recognizer is the default.

One point is open and goes to the design of the recognizer: to apply the finer behaviour only to ordinary words, something has to know
which words are ordinary in a language. That knowledge is a list, and it lives with the recognizer.

### 4.4 Phones

**Decided**, the two notes at the end included (second review).

A phone number has one certain written form, the international one: `+`, the country, the number (`+393420001234`). Any other writing
of the same number can be brought to it by rules, not by guesses. The rules are the numbering plans of all countries, which are public
data, kept up to date and used everywhere through the library `libphonenumber`. Being data for every country, they are international
(section 2) and stay in Pandokos. There is a port to Go under the MIT licence (`github.com/nyaruka/phonenumbers`, about 2 MB), to be
evaluated in the sprint. The maintainer's earlier prototype normalized phones in this way.

One thing these data cannot know: **in which country a number without prefix was written.** "342 000 1234" is an Italian mobile if the
text comes from Italy, and something else, or nothing, elsewhere. So there is one parameter, the **country**.

**The country can be given with each request, and the tenant has a default.** The maintainer's example is a messaging service that
answers customers all over the world: each message comes from a different country, and only the application knows which. So a call
can say its country, and when it says nothing the default of the tenant is used. When there is neither, there is no country. Because
what is stored is always the international form, a number keeps its token whichever country the calls name: "342 000 1234" in a call
with `IT` and "+39 342 000 1234" in a call from anywhere are one value.

One consequence is stated here so that it is accepted with open eyes. The country a call gives changes what is found: with a wrong
country, the national numbers of the right one are not recognised. Numbers with a prefix and declared numbers are found all the same.
The caller is trusted with it, as it is trusted with the name of the scope, because it is the only one that knows where a message
comes from.

| | With a country (say `IT`) | Without |
|---|---|---|
| "+39 342 000 1234" in a text | found; stored as `+393420001234` | the same |
| "342 000 1234" declared | stored as `+393420001234`: **the same value and the same token** as the line above | stored as its digits; a value of its own |
| "342 000 1234" in a text, not declared | found, as a valid Italian number (see the first note) | not found |

Without a country the module does not guess: a number without prefix is compared by its digits, whatever the spaces and the signs
between them, and it is another value than the same number written with the prefix.

**There is no "similar" for phones.** The maintainer asked what is known about it. In a number every digit carries information and
nothing is redundant: a number with one digit changed is as a rule the valid number of somebody else, so tolerance to one error would
join two people. The practice of matching records treats phones as identifiers: they are normalized and then compared for equality. The
only looser comparison in use is on the form, not on the digits: with or without the prefix of the country, with or without the leading
zero. `libphonenumber` offers exactly that, and it is what the country gives here.

*First note.* With a country, the numbering plan also says whether a group of digits in a text is a valid number of that country, so
national numbers can be found even when nobody declared them, without a recognizer. **Only where the policy lists `phone`**: the country
says how a number is read, and the policy says whether phones are looked for at all (section 6). How many groups of digits that are
not phones (order numbers, amounts) are taken has to be measured first; v0.7 used Italian announcing words to decide, and those are
gone.

*Second note.* The country is the first setting of localization, and it is a value, not code. How a call names it (a member of the
direct API, a header of a model call), and whether a scope can have one of its own, is decided together with the rest of localization
(section 13). The language of the texts and the country of the documents are two different things, and this one is the country.

### 4.5 Typing errors

**Decided**: the requirement stays, with the division of the work below (confirmed in the second review). The first draft proposed to
remove the function, and the maintainer refused: in messages that come from a chat, full of slips, a pseudonymizer that needs the exact
spelling protects little.

**What it is.** The application declared Giovanni. In a message somebody writes "Giovani". Without tolerance, two things go wrong. The
first is privacy: the module alone finds names only by comparing them with the declared ones, so "Giovani" is not found and
**leaves in clear**. The second is sense: even where the word is protected in some other way, the model sees two different people.

**How v0.7 does it** (`similar_words`, an option of the scope, off by default). A word is taken for a declared one when it is one slip
away from it: one letter changed, added or missing, or two neighbours exchanged. The word then takes **the token of the declared word**,
and the answer of the model is restored with the right spelling. Four guards limit the mistakes: the word has five letters or more; one
candidate only; the word is not itself in the list of names; the word is not in the list of common words. The last two are Italian
lists. Measured on invented scopes: a slip is recovered in about 8 cases of 10, and the word of another person is taken for a slip in at
most 0.06% of the cases.

**What a mistake costs.** If "marzo", the month, is taken for a slip of "Marco", the model reads the token of Marco in the place of the
month, and its answer can come back saying "Marco" where the user meant March. A text is altered. This is why the function is off unless
asked for, and why the guards matter.

**The work has three parts, and they are not of the same nature.**

| Part | Example | Who can do it |
|---|---|---|
| Find the declared word nearest to a word of the text | "Giovani" is one slip from "Giovanni" | an algorithm on characters: deterministic, the same in every language |
| Say whether there is a name at that place | "a marzo" is not Marco; "ho visto Marzo ieri" may be | whoever reads the context: the recognizer's model |
| Say whether the word exists on its own | "Giovanna" is one slip from "Giovanni", and is another person | whoever knows the words of the language: a list, with the recognizer |

This is the usual pattern in the literature on linking mentions to known entities: first *candidates* by resemblance of the strings,
then a *decision* from the context. The third row is its known limit: the distance between strings cannot tell two real names that are
almost equal (Mario and Maria, Giovanni and Giovanna); only knowledge of the language can. The maintainer's remark that the two aspects
are intertwined is the second row: an error is confirmed or denied by what the context says.

**The division.**

- The algorithm stays in Pandokos, with the guards that need no language: one slip, five letters or more, one candidate only, and the
  word is not itself another declared value of the scope.
- **Without a recognizer** the function can still be turned on, and it is then the only protection of a misspelled declared name. The
  risk is stated in the guide in plain words: with no knowledge of the language, a real word or the name of another person that is one
  letter away from a declared name is taken for it.
- **With a recognizer** Pandokos points at the word and the recognizer decides, with the two judgments of the table (section 10.5),
  and the risk goes down.
- It stays off by default in both cases, because a mistake alters a text.

**To be measured before the sprint is designed**, on invented texts: how often the module alone mistakes a word, without the two Italian
lists; and how well a model recognises a misspelled name from its context, on which there is no figure today.

### 4.6 The tenant's rules

**Decided.** Nothing changes here; the section is for context.

A tenant has data that no general rule knows: the codes of its practices, the names of its projects. Two members of the policy describe
them, and both exist in v0.7:

- `terms` is a list of exact values, with a label that the tenant chooses: "Aurora" becomes `<PROJECT_1>`;
- `patterns` is a list of regular expressions, each with its label: "PR-004512" becomes `<CASE_1>`.

And one member takes away: `allow` lists the values that must stay in clear, typically the public data of the tenant itself (its own
name, the address of its help desk). It is applied last and wins over every other source, declared values included; it leaves a value in
clear only when it covers the whole of it; adding one is a weakening of the protection and needs a permission of its own.

```yaml
name: standard
default: true
kinds: [email, iban, card, phone]
patterns:
  - {label: CASE, expression: 'PR-[0-9]{6}'}
terms:
  - {label: PROJECT, values: [Aurora, Boreale]}
allow: ["Studio Esempio"]
```

## 5. Names, first names and surnames

**Decided** in the review. The first draft said that the module writes `NAME` for every word of a name. That was wrong, and this section
replaces it.

A token says what the value is: `<NAME_2>` is a first name, `<SURNAME_3>` a surname. The distinction is a help for the model: it reads
`<NAME_2> <SURNAME_3>` as one person, where two `NAME` would look like two, and it can write "Dear Mr `<SURNAME_3>`". The number is the
identity: restoring never reads the label.

The defect of v0.7 is not the label. It is **who decides it**: Pandokos, with the lists of Italian names and the usual order of the words
in Italian. The correction is that Pandokos never decides it:

- for a declared name, **the application says it** (section 4.2). It has the information: its records have a field for the first name
  and one for the surname;
- for a name found by the recognizer, **the recognizer says it**, if it can (section 10.3);
- where nobody says it, the word is a `NAME`. This happens only with a recognizer that does not make the distinction.

Without a recognizer the module finds names only among the declared values, so every name it writes has the label that the application gave.

Tokens written by v0.7 keep working: they are read and restored for the whole of 1.x, whatever their label and in both languages of the
labels. Callers keep texts with tokens in their own archives, where nobody can rewrite them.

**The language of the words inside the tokens. Decided:** it stays as it is in v0.7. The first draft was unclear here, so the whole
matter is explained.

A token is made of a word and a number: `<PHONE_1>`. v0.7 lets a policy choose in which language that word is written, with the member
`labels`. With `labels: en`, the default, the model reads `<NAME_1>`, `<SURNAME_2>`, `<PHONE_1>`, `<ADDRESS_1>`; with `labels: it` it
reads `<NOME_1>`, `<COGNOME_2>`, `<TELEFONO_1>`, `<INDIRIZZO_1>`. The reason is the model: in a conversation held in Italian, a
placeholder in Italian reads more naturally to it. Nothing else changes: the values, the numbers and the restoring are the same, and a
token is read back in either language.

Inside Pandokos this is a small table that pairs each English word with its Italian one. It finds nothing in a text and judges nothing,
so it is not part of the problem this document solves. The first draft took the option away only because it had the word "Italian" in
it. The better choice is to leave it alone: it works, somebody may use it, and another language is one more column of the table, to be
added when somebody asks.

## 6. Policies say what is looked for

**Decided** (second review). The first review found this part of the first draft contradictory, so it was written again from the start.

**The context.** A policy is a document that the administrator of a tenant writes. Its member `kinds` lists the kinds of data to look
for: `email`, `phone`, `iban`, `card`, and, with a recognizer, names, addresses and the national codes. A policy is then bound to
service accounts, or is the default of the tenant. When a call arrives, Pandokos takes the policy of the account that makes it and looks
for what the policy lists.

**The problem is what happens when something is left unsaid.** There are two such cases.

*First case: a policy that does not write `kinds`.* In v0.7 the missing member means "all the kinds", names included. So a policy
written in the simplest way needs the recognizer, and is refused without it. Any other fixed meaning has a defect of its own:

- if it means "the four international kinds", an operator who installs the recognizer sees no change, and may believe that names are
  now protected while they are not;
- if it means "everything this installation can find", the same policy protects different things on two installations, and protects
  less, in silence, on the day the recognizer is taken away.

*Second case: no policy at all.* A program can call the direct API in a tenant where no policy applies to it. In v0.7 its texts are then
searched for names and addresses, so the call fails without a recognizer.

**The proposal is to have nothing unsaid.**

1. **A policy always lists its kinds.** A policy without `kinds` is refused when it is written, with an error that names the member.
   An empty list is allowed and means: only declared values and the tenant's own rules.
2. **A kind that the installation cannot find is refused** when the policy is written, with an error that says what is missing. This is
   the rule of v0.7 for names, extended to the national codes. A policy never promises what the installation cannot do.
3. **Without a policy, the direct API replaces only what the scope already knows**: the declared values, and the values that earlier
   calls stored. It never fails for want of a recognizer. Protected model calls do not change: without a policy nothing is replaced
   and nothing is refused, as today.

**What this means for the operator.** Installing the recognizer is the first of two steps. The second is to add `name`, `address` or a
national code to the policies that should have them. It is one more action, and an explicit one: what a tenant protects is written in
its policy and can be read there, on every installation, without knowing what is installed.

**How an administrator knows which kinds can be written.** The maintainer asked, rightly: a policy that must list its kinds cannot be
written by somebody who has to read the code to know them. Three things answer, and the first exists today:

- the guide has the table of the kinds, each with the rule by which it is found, and the description of the API lists them;
- the kinds are no longer the same on every installation, since some come with the recognizer. So Pandokos has to say which are
  available **here**: a command and an operation of the administration API list the kinds this installation can find, and for each
  whether Pandokos finds it alone or the recognizer does;
- the error that refuses a policy names the kind that cannot be found and lists the ones that can.

Two consequences for the design of the sprint: the parameter `detect` of the direct API, which today chooses between "everything" and
"known values only", loses its purpose; and the rule on weakening, which today counts "no policy" as a policy of names and addresses,
counts it as a policy with no kinds.

## 7. What leaves Pandokos

**Decided** in principle; the detail is settled when the recognizer is designed.

| What | Where it is in v0.7 | Where it goes |
|---|---|---|
| Lists of Italian first names, surnames, towns, common words | `names/` | with the recognizer |
| Rules on titles, street words, particles; the thresholds on the model's answers | `rules/` | with the recognizer |
| The choice between first name and surname | `role/` | the application, or the recognizer (section 5) |
| Italian tax code and VAT number | `pattern/` | with the recognizer |
| Italian numbering of phones, announcing words | `pattern/`, `canon/` | replaced by international data and a country, of the call or of the tenant (section 4.4) |
| The two Italian guards of typing errors | `scope/` | confirmations asked of the recognizer (section 4.5) |

**Addresses, and whether they can be normalized.** The maintainer asked to look for a library that normalizes addresses, as one does
for phones. A declared address is compared today after removing capitals, spaces and punctuation, which is certain in every
language, and that stays in Pandokos. More than that ("v. Roma 1" and "via Roma, 1" as one address) means knowing the abbreviations and
the order of the parts in each country. The library of reference is `libpostal` (C, MIT licence, more than 60 languages, with bindings
for Go and Python). It does what is asked, at a price: its data are about 2 GB on disk, and a server built on it is documented at about
4 GB of memory, against the 600 MB of today's recognizer. Part of it is a statistical model trained on public maps, so it is not a
set of certain rules as the numbering plans are. It is therefore not for Pandokos, and it is too large for the default recognizer; it
stays a candidate for a larger, optional variant, when somebody needs it. **Decided:** nothing more than today for addresses in this
work.

Without a recognizer, then, these are **not found**: a name or an address that nobody declared; a tax code or a VAT number that
nobody declared and no pattern of the tenant describes. The guide says so in its first lines.

## 8. Values stored by v0.7

**Proposed**, after reading the code.

A stored value is recognised in a new text through a **key**, a form of the value that does not depend on how it was written. This document
changes that form for phones (section 4.4) and for names (accents and particles, section 4.2). The doubt was whether the values
stored by v0.7 would still be recognised, since converting them all would mean opening every value of every tenant.

**No conversion is needed.** At each call Pandokos already opens the values of the scope that the call names, and works out their keys in memory from
the text to restore. With the new version it works them out with the new rule. The key written in the database serves only to prevent
two equal rows. So:

- the tokens of v0.7 are restored, as before;
- a value stored by v0.7 is found again in a new text and keeps its token.

Two cases need a rule.

- **Two old values that become one.** "Nicolò" and "Nicolo" had two tokens, and with names compared without accents they are one value. New texts
  receive the token with the lower number, and both tokens go on being restored.
- **Old phones without prefix.** Version 0.7 read every number as Italian. A phone stored by it is therefore read as Italian also by the new
  version, whatever the country of the request. The stored value carries the version of its format, so old and new can be told
  apart.

A person declared to v0.7 as one text is stored divided into words, and stays so until the application declares it again.

The upgrade test covers all these cases on a vault made by v0.7.

## 9. What changes for who uses v0.7, and how we know it is done

**Proposed**, written again now that the rest is settled.

### 9.1 What changes

| Who | What changes | What to do |
|---|---|---|
| Everybody | The recognizer of v0.7 does not work with 1.0 | Upgrade the two images together, as always |
| Who has the recognizer | It uses about 740 MB instead of 350 | Raise the memory limit to 1,000 MB |
| Who protects Italian texts | Nothing: the upgrade writes `it` and `IT` in the settings | Check them |
| Who writes policies from a file or a program | A policy without `kinds` is refused | List the kinds. Policies already stored have them listed |
| Who calls the direct API with no policy | Names are no longer looked for: only known values are replaced | Write a policy with `name` |
| Who declares a person as one text | The name is looked for whole; the single words no longer | Declare first name and surname apart |
| Who declares names that are also ordinary words | They are replaced everywhere | Ask for the finer behaviour in the policy, with the recognizer |
| **Who protects `tax_code` or `vat` without a recognizer** | **These kinds now need it, and calls under such a policy are refused** | **Install the recognizer, or replace the kind with a pattern of one's own, before the upgrade** |

The last line is the only one that can stop a service. Letting the call through without looking for the code would be worse: it is what
Pandokos promises never to do. So a command, to run **before** the upgrade, lists the policies that ask for a kind the installation will not
find. The checklist of the upgrade starts with it.

### 9.2 Done means

- The module is built and tested with no list of words, no rule of a language and no format of one country, and a test of the repository
  fails if one comes back.
- With no recognizer configured, every operation works and nothing fails for want of it, except what a policy asks and only a recognizer
  can give.
- Names and addresses are measured in five languages on the published image, and the figures are in the guide, by language.
- Italian is within one point of v0.7, or the maintainer accepted the difference.
- A vault, the policies and the settings of v0.7 pass the upgrade test, section 8 included.
- Requirements, guides, contract, stability page and release page say the same thing.

## 10. What the recognizer answers

**Decided** on 2026-12-28. This is the first of the steps that the earlier versions
listed as "not designed yet". It is the contract between the two components, and v1.0.0 freezes it, so it comes first.

### 10.1 Today, and why it changes

In v0.7 the recognizer is a model behind an HTTP call. Pandokos sends texts and receives, for each, a list of *spans*: "from character
5 to character 18 there is a person, with score 0.999". The scores go down to 0.05, and the contract says why: "low scores are returned
on purpose: the rules of Pandokos use them". The model proposes, and Pandokos judges with its Italian rules and lists: it keeps a weak
span if a title comes before it, it extends a surname over its particle, it decides that a span is an address because it starts with
"via".

With the boundary of section 2 that judging is knowledge of a language, and it leaves Pandokos. So the first rule of the new contract
is this: **the recognizer gives final answers.** It says "this is a person, this is an address, this is a tax code", and Pandokos applies
what it is told without judging it. Scores leave the contract: how sure the model has to be is a setting inside the recognizer,
where the knowledge to choose it is.

### 10.2 What happens inside the recognizer

The maintainer described the division of the work in the last review, and the proposal follows it. Inside the recognizer a text goes through four
steps, and only the first is a statistical model:

1. **The model reads the text and says where there is a person or an address.** It works from the context, which is what a model is good
   at and rules are not.
2. **The rules of the language correct the model**, as the rules of Pandokos do today: titles that announce a name, the particles of
   surnames, the parts of an address.
3. **The rules of the country find the national codes**: tax code, VAT number, and whatever a country has.
4. **A library for names divides each person found into its components**, with the lists and rules of the language.

The fourth step is new. v0.7 knows two components, first name and surname. A name can have more, and the maintainer listed them: a
title ("dott."), one or more first names, middle names, initials ("M."), one or more surnames, a suffix ("Jr."), a nickname. Telling
them apart is the work of a library such as `nameparser` (section 10.4): the model says "a person is here", the library says what each
word of that person is.

### 10.3 The answer, and what Pandokos does with it

For the text "Buongiorno, sono il dott. Mario De Luca, codice fiscale RSSMRA80A01H501U" the recognizer would answer, in substance:

```json
{"findings": [
  {"start": 20, "end": 39, "kind": "person", "parts": [
     {"start": 20, "end": 25, "role": "title"},
     {"start": 26, "end": 31, "role": "given"},
     {"start": 32, "end": 39, "role": "family"}]},
  {"start": 56, "end": 72, "kind": "tax_code"}]}
```

A finding is a place in the text and a kind. A person also has its parts, each with a role. "De Luca" is one part: where a surname
begins and ends is decided here, by who knows the language, and Pandokos no longer needs the list of particles.

**The contract carries every component; Pandokos uses a few.** The roles of the contract are the ones a library for names gives. What
Pandokos does with each is a separate choice, and the proposal is to keep the tokens as few as they are today:

| Role | Example | What Pandokos writes | Why |
|---|---|---|---|
| `given`, `middle` | Mario, Anna Maria | `<NAME_n>`, one for each word | they are first names |
| `family` | De Luca | `<SURNAME_n>` | |
| `nickname` | Betta | `<NAME_n>` | it names a person as a first name does |
| `title` | dott., sig.ra | left in clear | it is not personal data, and it helps the model: it tells the gender and the courtesy to use |
| `suffix` | Jr. | left in clear | the same |
| an initial | M. | left in clear | one letter identifies nobody, and beside `<SURNAME_n>` it lets the model see who is meant |
| no role known | | `<NAME_n>` | the word is protected all the same |

This is what v0.7 already does with titles, which stay in clear. The rule that never changes: **every word that the recognizer marks
as part of a person and that is not in the three rows "left in clear" gets a token.** A role decides the label, never whether a word
is protected.

### 10.4 The library for names

`nameparser` is the candidate, on the maintainer's indication; the earlier prototype used it. Read on 2026-12-27 (version 3.2.2, licence
LGPL 2.1 or later, Python 3.11 or later): it divides a written name into title, first name, middle names, surname, suffix and nickname,
using the words of each language (titles, particles, conjunctions). Its default vocabulary covers several languages and scripts at once;
a "locale pack" is asked for by name where a tradition needs rules of its own (Spanish double surnames, Russian patronymics, Chinese and
Japanese names written without spaces), and a pack of one's own can be written without changing the library. There is no pack for
Italian; the default vocabulary knows the Italian particles.

It is Python and it is knowledge of languages, so its place is the recognizer, as the maintainer supposed. Two things have to be said
plainly before it is chosen.

- **It was measured for v0.7, and alone it was not enough.** A library of this kind goes mainly by position: the last word is the
  surname. On invented Italian names the version of then labelled "Mario Rossi" right in 98.6% of the cases, and "Rossi Mario" and
  "Rossi" alone in none. The rule that v0.7 adopted, position together with the lists of Italian first names and surnames, reached
  99.8% and 96.9% on the same two cases. The library has changed much since, and the lists move to the recognizer anyway, so the
  natural design is **the library for the structure and the lists for the doubt**: the library knows titles, particles, suffixes and
  the traditions of other languages; the lists say that "Rossi" is a surname wherever it stands. It is measured again on the same
  names before it is chosen.
- **The licence** is LGPL. In a Python image that we distribute it is usually compatible with ours, and has to be checked.

### 10.5 Words that Pandokos found by itself

**Decided** on 2026-12-28. This is the third form of this section. The first two had Pandokos ask the recognizer for two facts about the words it
found "doubtful", and then decide with a table of its own. The maintainer objected twice, and rightly: Pandokos has no way to tell which
word is doubtful, and it should not be the one that decides. The form below is the maintainer's.

**What it is about.** Pandokos also finds things without the recognizer: the values a scope already knows, by comparing characters
(section 4.2). A value is known either because the application declared it, or because an earlier text had it and it has a token in the
vault. Comparing characters says that a word *is written like* a known name. It cannot say that the word *is* that name: "rosa" in "una
rosa rossa" is written like the known "Rosa"; "Giovani" is one slip from the known "Giovanni".

**Pandokos points, the recognizer decides.** In the request that carries a text, Pandokos adds the positions of the name words it found
by itself, each with one of two marks:

- **known**: the word is written like a name the scope knows;
- **similar**: the word is one slip from a name the scope knows (section 4.5).

Pandokos marks every such word, without choosing among them. It sends positions and marks, never the values of the scope. The
recognizer reads the text once, as it does anyway, and answers for each position with a verdict: **it is a name here, or it is not**.
Pandokos applies the verdict as it applies everything else the recognizer says.

**How a verdict is reached, and what the model has to do with it.** The maintainer asked whether a model of this kind can answer such
questions. It cannot, and it does not have to. A model like the one of v0.7 cannot be asked anything: it receives a text and nothing
else, and gives back, for every word of it, how likely it is that the word is part of a person's name or of an address. There is no
way to tell it "look at this word" or "this one is already known".

So the verdict is not given by the model. It is computed by the code of the recognizer that stands around the model, from two things
it has at hand for the position it was pointed at:

- **the number that the model gave to that word**, which it computed anyway while reading the text. It can be read with a lower bar
  than the one used for finding names unaided, because here somebody already has a reason to suspect a name;
- **the lists of the language**, which say whether the word is an ordinary word, a first name, a surname, or unknown.

A fixed rule joins the two, and it is the table below. Nothing here is new as a technique: v0.7 does exactly this for the first three
rows, inside Pandokos, with the low scores that the model returns and the list of common Italian words. The same rule moves to the
recognizer. What is new is its use for misspelled words (the last three rows), and for that there is no measure yet: how the model
scores a name written with a slip has to be measured before the option is offered with a recognizer (section 4.5).

| Word, with the name the scope knows | Mark | Verdict | Result |
|---|---|---|---|
| "rosa" in "una rosa rossa" (Rosa) | known | not a name here | left in clear |
| "Rosa" in "ho sentito Rosa ieri" (Rosa) | known | a name | the token of Rosa |
| "Zorvan" in "chiedi a zorvan" (Zorvan) | known | a name | the token of Zorvan |
| "Giovani" in "ha chiamato Giovani" (Giovanni) | similar | a name, misspelled | the token of Giovanni |
| "Giovanna" in "ha chiamato Giovanna" (Giovanni) | similar | another name | a token of her own |
| "marzo" in "ci vediamo a marzo" (Marco) | similar | not a name here | left in clear |

**The contract fixes on which side the recognizer errs**, because the two marks have opposite risks, and a recognizer that got this
wrong would leave names in clear:

- for a **known** word the risk is to leave a person in clear. So the verdict is "a name" unless there is positive evidence against
  it: the word is an ordinary word of the language *and* the context shows no person. A word the recognizer knows nothing about is a
  name. That is the row of "Zorvan": a rare name, in lower case, which the model alone might not see;
- for a **similar** word the risk is to write one person in the place of another. So the verdict is "a name, misspelled" only with
  positive evidence for it: the context shows a person *and* the word does not exist on its own.

The tests of the contract hold both rules, so that another engine cannot pass them with the opposite habit.

**Only names.** The maintainer asked whether Pandokos should also point at every other known value it found (phones, e-mail addresses,
codes), since it finds them with certainty, and whether that would help the model. It would not help the model, for the reason above:
the model takes no hint, so it would read the text exactly as before. It could only serve the code around the model, and that code has
no use for it: a known phone needs no verdict, because nothing about it is in doubt, and when the model marks as a name something
that lies inside a known value (the "mario.rossi" of a known e-mail address), it is Pandokos that settles the overlap, with the
rule of v0.7 that a known value wins. So the information would travel and be used by nothing. The contract leaves the door open: a
later version can add marks without breaking, if a use appears.

**Only when asked.** The positions are sent only for the two options of section 4, which are off unless a tenant turns them on:
with the finer behaviour for ordinary words off, a known word is replaced without asking anybody (section 4.3); with similar words off,
no slip is looked for.

**Which names a slip can be measured against.** Every name the scope knows, declared or seen before. No information has to be stored
for this. If the misspelling comes first ("Giovani" is stored, then "Giovanni" arrives), the new word exists on its own, so the verdict
is "another name" and it gets its own token: a right spelling is never bent towards a wrong one.

### 10.6 What a request says, and what a recognizer declares

A request says the **language** of the texts, when the caller or the tenant knows it, and the **kinds that are wanted**, which come from the
policy. It does not say a country: the country of the phones is used by Pandokos alone, and national codes are asked for as kinds (section 13).

The recognizer declares, in its description, **the languages it reads**, each with a level, and **the kinds it finds**: person, address, and each
national code with the word to write in its token. It is from here that Pandokos knows which kinds can be written in a policy on this
installation (section 6), and which recognizer to ask when there is more than one (section 14).

### 10.7 The same person over time

The maintainer asked to look again at a decision of v0.7: whether Pandokos should recognise that the "Mario" of yesterday and the "Mario
Rossi" of today are one person, and build up what it knows of that person message after message, as the earlier prototype did.

**What the prototype did.** It kept one record for each person of a conversation, found by the first name. The first "Mario" created
`<PERSON_1>`; when "Mario Rossi" arrived, the same record took the surname, and the token said which parts were written:
`<PERSON_1:first_name last_name>`. The aim is right: the model must be able to tell that it is the same person.

**Its defect** is in the assumption "same first name, same person". When a Mario Bianchi enters the same conversation he is the same
record: the surname is overwritten, and an answer about the first Mario comes back with the name of the second. The review of the
prototype for v0.7 listed it among the defects not to inherit.

**How v0.7 reaches the same aim.** Each word has its token, and the same word always has the same one:

| Written | The model receives |
|---|---|
| Mario arriva alle 5 | `<NAME_1>` arriva alle 5 |
| Sono Mario Rossi | Sono `<NAME_1> <SURNAME_2>` |
| Viene anche Mario Bianchi | Viene anche `<NAME_1> <SURNAME_3>` |

The model sees in the tokens exactly what it would see in the names: that the first two lines share a word and may be one person, and
that the third is somebody else with the same first name. **Who is who is left to the model, which reads the whole conversation and is
good at it, and Pandokos asserts nothing that could be false.** The measures of v0.7 on two models: 92.9% of right answers with a token
for each word, 99.0% when the application had also declared the people, and in no answer one person in place of another.

**What the new design changes, and what it does not.** The components now come from the recognizer and are richer, and that improves the
linking: "M. Rossi" becomes `M. <SURNAME_2>`, "dott. Rossi" becomes `dott. <SURNAME_2>`, and both point at the same word. The
principle does not need to change, and the proposal is to **confirm it: Pandokos never deduces who is who.** A person exists only when the
application declares it.

**What stays unlinked**, so that it is decided knowingly: a short form that shares no word with the name ("Betta" for Elisabetta) is
linked only if the application declares it. A list of short forms of a language could suggest the link; it would be an assertion about
people that can be wrong, so it is left out for now. The contract can take it later without breaking.

### 10.8 Consequences

- **The contract changes in a way that is not compatible**, so it becomes version 2. Pandokos 1.0 speaks version 2 only: the
  recognizer of v0.7 does not work with it, and the two images are released together as today.
- **Another engine has more to do.** In v0.7 a replacement only had to return spans. Now it has to return final answers with their
  parts. It is the cost of putting the knowledge of a language in one place.
- **The figures are measured again.** Those published for v0.7 are of the model and the rules of Pandokos together; after the move the
  same measure is repeated on the recognizer alone.

## 11. Where the knowledge that leaves Pandokos goes

**Decided on 2026-12-28.** Section 7 lists what leaves Pandokos. This section says where it arrives, in what form, and how we make sure that
nothing is lost on the way.

### 11.1 What has to move

| What | In Pandokos today | Size |
|---|---|---|
| The rules that correct the model: titles, particles, streets, the two thresholds | Go, package `rules` | about 780 lines |
| The lists of Italian first names, surnames, towns and common words | four text files, package `names` | about 1.5 MB |
| The choice between first name and surname | Go, package `role` | about 100 lines |
| Italian tax code and VAT number, with their check digits and announcing words | Go, package `pattern` | part of the package |
| A check on the names of things | Go, in the path of model calls | a few lines; see section 11.6 |

### 11.2 A fortunate fact: the originals are in Python

For epic 16 each of these rules was first written as a prototype in Python, measured, and only then translated into Go for the
product. The prototypes are still in the repository (`experiments/pseudonymization`): `rules.py`, 160 lines, is the original of the
780 lines of Go, and the Go package says of itself that it behaves as the prototype does "word for word". A test holds the two
together: on recorded answers of the model, the findings of the Go rules must be equal to those of the prototype.

The recognizer is written in Python. So this is not a translation into a new language, with the risks of one: it is **a return to the
originals**, with what the product needs around them (limits, tests, no surprise on strange input). The lists do not have to be built
again either: the four files of the product go into the recognizer as they are, with their notice of sources and licences, which the
recognizer's image already carries.

Two parts have no Python original, because they were written directly in Go: the tax code and the VAT number (section 11.4).

### 11.3 The shape inside the recognizer

The recognizer of v0.7 is one thing: a server around a model. The proposal gives it three kinds of parts.

- **The engine**: the server, the model, and the sequence of the four steps of section 10.2. It knows no language.
- **A module for each language**: the rules that correct the model in that language, its lists, and the settings of the library for
  names. For Italian it is made of the originals above.
- **A module for each country**: the national codes of that country.

The engine asks a language module three things, and they are the three things the contract of section 10 needs: *correct what the
model found in this text*; *say what this word is in the language* (a first name, a surname, an ordinary word, unknown); *divide this
name into its parts*. It asks a country module one thing: *find the codes of this country in this text*.

**A module is code and data, not a configuration file.** It would be tempting to describe a language with a file of words ("the titles
are these, the street words are these") read by general rules. The rules themselves differ from one language to another, though, and
not only their words: in Italian the number follows the street ("via Roma 12"), in English it comes before ("12 Baker Street"). With
one language written, any general form would be a guess. So for now the Italian module is its own code with its own data, behind the
three questions above; the day a second language is written, what the two have in common will be visible, and can be taken out then.

How many languages one image holds, which module answers a text, and how other models are added, is in sections 12 to 14.

### 11.4 National codes

The tax code and the VAT number exist only in Go. There are two ways to have them in the recognizer.

- **Write them again in Python**, with their tests. They are small, and their behaviour is known.
- **Use a library.** `python-stdnum` (version 2.2, licence LGPL) checks the official numbers of a great many countries, the Italian
  tax code and VAT number among them. It is for national codes what `libphonenumber` is for phones: with it, a country module would
  be mostly a list of which numbers to look for.

The proposal is to evaluate the library, for the same reason as for phones and names: codes of other countries would come without
writing each by hand. Two behaviours of v0.7 are kept whichever way is chosen, because they protect more: a tax code is taken even
when its last character, the check, is wrong, so that a mistyped code does not leave in clear; and a VAT number is recognised also
by the words that announce it ("p.iva"). A library only says whether a number is valid, so finding a number in a text and these two
rules stay our code.

### 11.5 How we know that nothing was lost

There are two checks, and the first is exact.

- **The same answers, to the letter.** The repository holds recorded answers of the model and, for each text, what the Go rules made of
  them. Before the Go code is deleted, the recognizer is run on the same recorded answers, and its final findings must be the same,
  text by text. This is a comparison, not a statistic: one different finding is a defect to explain.
- **The same figures.** The measures published for v0.7 (95.7% of names and 98.4% of addresses on the invented corpus, and the
  structured kinds) are repeated against the recognizer alone. If the first check passes, they cannot differ; they are repeated
  because they are what is published.

The discipline of the measures stays as it is: whoever writes or moves the rules does not open the part of the corpus that is used
to measure.

One thing is measured for the first time: **the time**. The recognizer has to answer a chat message within 100 ms, and the rules now
run in Python inside it. They are regular expressions over the text and grow linearly with it, so no surprise is expected, and it is
measured all the same.

### 11.6 What changes in Pandokos because of the move

Three consequences that are not obvious.

**The identity of a recognizer is no longer the model alone.** Pandokos remembers the answers of the recognizer for texts it has
already sent, and an operator can pin the recognizer he trusts; both use the digest of the model. From now on the answers depend on the
rules and the lists as well. So the recognizer declares one digest that covers everything its answers depend on, and Pandokos uses
that one.

**A check that uses the lists without the recognizer.** In a model call some words cannot be replaced, because they are names of
things: the name of a tool, the name of a member of a JSON object. If one of them holds a personal name ("mario_rossi_notes"), v0.7
refuses the call, and it finds the name by looking in the Italian lists directly. With the lists gone from Pandokos, the proposal is
that these words are sent to the recognizer with the rest of the call, and judged there. Without a recognizer the check is not made,
which is coherent: without it a policy cannot ask for names at all (section 6).

**The Go packages are deleted, not kept beside.** `rules`, `names` and `role`, and the Italian parts of `pattern`, are removed from
Pandokos once the two checks of section 11.5 pass. A test of the repository then fails if a list of words or a rule of a language
comes back (section 9).

## 12. The international default

**Measured, and decided on 2026-12-28.** Sections 12.1 and 12.2 say what is measured and how the choice is made. They were written before the
first measure, so that the results could not bend the criterion. The results and the proposal follow.

### 12.1 What is measured

The recognizer of v0.7 knows Italian only. The default of 1.0 has to serve who installs Pandokos without configuring any language. The
rules and the lists exist for Italian alone, so for a text in German or in Spanish this model works **almost by itself**, and that is
how it is measured.

**What is decided.** Quality is measured, and declared, for five languages: Italian, English, French, German and Spanish. A model may
cover others, but nothing is promised about a language that was not measured. The memory limit of the recognizer is 600 MB today; it
may rise to 1,200 MB if a better model needs it.

**The texts.** A new corpus, the same in structure for the five languages: invented chat messages with names of persons (first name
alone, surname alone, both, surname first, names that are also ordinary words, foreign names, typing errors), postal addresses written
as each country writes them, and harmless messages full of traps. Four messages in ten are in lower case, as people type. Each language
has two halves with no name, street or sentence in common: one to choose the threshold of a model, one only to measure.

**What is counted.**

- *Found*: the names, and the addresses, that are covered entirely. A surname left in clear is a miss, even if the first name was found.
- *Marked by mistake*: harmless words taken for a name or an address, on every hundred harmless words.
- *Memory* of the running recognizer and *time* for a chat message, with the model reduced to 8 bits as in the product.

### 12.2 How the choice is made

A model can always find more by being less careful, so models are compared at the same cost: for each one the
threshold is set, on the first half, where it marks by mistake at most one harmless word in a hundred over the five languages together.
At that threshold, on the second half, the best is the one that finds more names **on average over the five languages**, with the worst
language shown beside the average. Addresses decide between models that are close on names (less than two points). A model above 600 MB
is preferred to a smaller one only if it finds at least five points more names. The limit of 100 ms for a chat message holds for all.
For Italian the solution of v0.7 is measured on the same texts, model alone and model with rules and lists.

### 12.3 The results

Eight recent multilingual models were measured, all with a licence declared MIT or Apache 2.0, and beside them the model of
v0.7 in its whole form: that model was built on a multilingual base, which v0.7 cut down to the Italian vocabulary. The four best on
names, at the threshold fixed by the criterion, **with no rules and no lists**:

| Model | Names, average | Names, worst language | Addresses, average | Addresses, worst language | Marked by mistake | Memory |
|---|---|---|---|---|---|---|
| `rizzo-pii-0.3B`, whole vocabulary | 93.5% | 90.8% (Italian) | 74.0% | 45.2% (English) | 1.5% | 736 MB |
| **`Horizon-Labs/pii-redactor-base`** | **93.0%** | **91.0%** (Italian) | **87.8%** | **80.0%** (Spanish) | 1.5% | 736 MB |
| `Mozilla/smart-pii-redactor-v1` | 84.4% | 82.7% (Spanish) | 48.7% | 39.1% (French) | 1.3% | 110 MB |
| `Horizon-Labs/pii-redactor-small` | 82.8% | 81.7% (Spanish) | 22.4% | 14.8% (Spanish) | 1.2% | 548 MB |

The addresses of `pii-redactor-small` are low because the criterion made it leave out the towns; with them it finds 73% of the addresses
and 81% of the names. The other models find between 52% and 77% of the names. The threshold was set at one harmless word in a hundred on the first half; on the
second half the models mark a little more, up to 1.5.

The first two are level on names (half a point, well inside the uncertainty), and the criterion then looks at addresses, where
`pii-redactor-base` is far ahead. It is above 600 MB, and the best model below that limit finds 8.6 points fewer names, more than the
five that the criterion asks for. **By the criterion written beforehand, the choice is `Horizon-Labs/pii-redactor-base`.**

What this model does less well, on the five languages together: texts in lower case (85.6% of names, against 98.3% as written), names
that are also ordinary words (86.8%), surnames alone (88.4%). It also takes for an address nearly every town named alone ("it is snowing
in Leeds"), as the model of v0.7 does; those messages are counted apart, and are not in the share of mistakes above.

Time could not be judged on the machine of the experiment, which is shared and varies by half from one run to the next. The new model has the
same architecture and size as the model of v0.7, and took the same time beside it (164 ms against 172 ms for the slowest twentieth of the
messages). The limit of 100 ms has to be verified with the product's own test before the model is adopted.

### 12.4 One model for all, Italian included

The next question was whether Italian still needs a model of its own, or whether the international model with the Italian rules and
lists is enough. It was measured on three invented Italian sets: the new one and two of epic 16.

| Set | Names: v0.7 | Names: new model | Addresses: v0.7 | Addresses: new model |
|---|---|---|---|---|
| New corpus, 500 names | 95.2% | 94.0% | 97.9% | 99.1% |
| Holdout of epic 16, 1,282 names | 95.8% | 93.3% | 98.7% | 93.6% |
| Final set of epic 16, 1,090 names | 94.7% | 94.0% | 96.8% | 94.7% |

Both columns are the model with rules and lists. The new one loses between 0.7 and 2.5 points on names; only on the holdout is the
difference larger than chance explains. These rules were written by looking at the mistakes of the old model and were not adapted to the
new one, so part of the loss may be recovered; how much is not known. The measure also showed a defect of v0.7. An address counts as found when it is covered, whatever the kind; but with the Italian rules
only 52% of the addresses of the new corpus are covered entirely **as addresses**. The rules call a town found by the model alone a name,
so "via Roma 12, 20100 Milano" can become an address followed by a name. Nothing leaves in clear, but the token says the wrong thing.
Section 10 asks the recognizer for final kinds, so this has to be corrected in the move.

Without rules and lists the new model finds 91.0% of the Italian
names of the new corpus: **the Italian module is still worth three points.**

### 12.5 The licence of the model of v0.7

A fact that came out of the research, and weighs on the choice. `rizzo-pii-0.3B` is published under the MIT licence, and its author says
it was trained also on `open-pii-masking-500k`. The card of that data set asks who distributes a model trained on it to put "Llama" at the
beginning of the model's name and to show "Built with Llama". Whether this binds who redistributes a model made by somebody else is a
legal question that this document does not answer. The notice inside the recognizer's image mentions the data, but says that their
terms concern first of all who redistributes the data, which is incomplete.

`pii-redactor-base` is published under Apache 2.0, and its card names three training sets: two under CC BY 4.0, which ask to be named in
our notice, and one under Apache 2.0. It is young (September 2026) and little used. We keep a copy of the exact version, as for the
model of v0.7, so its disappearance would not stop us.

### 12.6 What was decided

1. **The default model is `Horizon-Labs/pii-redactor-base`**, with its whole vocabulary: cutting it, as v0.7 did, would save memory and
   damage the languages left out.
2. **There is one image of the recognizer, with this one model.** Italian becomes what any other language will be: a module of rules and
   lists on top of the common model, not a model of its own. The model of v0.7 is retired, and with it the question of its licence.
3. **The Italian rules are adapted to the new model before v1.0.0**, on the half of the corpus made for writing rules, and
   the kind of towns is corrected. The aim is to come within one point of v0.7 on names and addresses. If it is not reached, the figures come back to the maintainer.
4. **The memory limit of the recognizer goes from 600 MB to 1,000 MB** (736 MB used at the peak, and some margin). Who uses Italian today
   goes from about 350 MB to about 740 MB.
5. **What is declared for each language** are the figures measured with the final version, with the invented corpus and its limits
   stated beside them.

The small model of Mozilla deserves a note: 110 MB, five times faster, 84% of names but less than half of the addresses. It is not a
default, and could one day be the choice of who has little memory. It is not proposed for 1.0.

The corpus, the code and all the tables are in `experiments/pseudonymization/languages`.

## 13. Who finds what, and what is configured

**Written again on 2026-12-29**, after the maintainer found the first form confused: it did not say plainly where the lists and the rules are,
nor who finds the tax code and the VAT number. The decisions of 2026-12-28 stand; what changes is how they are told, and three points marked
**proposed**.

### 13.1 The map

There are two actors. **Pandokos** finds what has an international format, and holds no knowledge of a language or of a country. **The
recognizer** finds everything else, and all the lists and all the rules are inside it.

| Data | Who finds it | With what knowledge | Looked for when | Setting that helps |
|---|---|---|---|---|
| E-mail, IBAN, card | Pandokos | the international format and its check digits | the policy lists the kind | none |
| Phone written with its prefix (`+39 342…`) | Pandokos | the numbering plans of all countries, one international data set | the policy lists `phone` | none |
| Phone written without prefix (`342…`) | Pandokos | the same data set, told which country to read the number in | the policy lists `phone` | **country of the phones** |
| Values the application declared, the tenant's own expressions and terms | Pandokos | none | always, or as the policy says | none |
| Names of people, addresses | **the recognizer** | the model; and, for the language of the text, a module of rules and lists | the policy lists `name`, `address` | **language** |
| Italian tax code and VAT number | **the recognizer** | the module of Italy: format, check digit, the words that announce the number | the policy lists `tax_code`, `vat` | none |

Three things follow, and they are the answers to what was unclear.

- **The word "module" means one thing only: a part of the recognizer.** There are two kinds. A *language module* holds the rules and the lists
  that help the model with names and addresses in that language. A *country module* holds the national codes of that country. Today there is
  one of each: Italian, and Italy.
- **Pandokos has no module.** For phones it has one data set that covers every country, and the country is a value passed to it, as a date
  library is told a time zone. That is why phones stay in Pandokos (section 4.4) while the tax code does not.
- **The tax code and the VAT number are found by the recognizer, and asked for by the policy.** They are not in Pandokos any more. No setting
  of language or country turns them on or off: section 13.3.

### 13.2 The two settings

Only two things depend on where a text comes from. They are independent: an Italian customer can write from a Swiss number, and a German
office can receive messages in English.

| Setting | Example | What it does | Who uses it | Without it |
|---|---|---|---|---|
| **Language** of the texts | `it` | the recognizer adds the module of that language to the model | the recognizer | the model works alone |
| **Country of the phones** | `IT` | Pandokos reads the numbers without prefix as numbers of that country | Pandokos | only numbers with a prefix are found |

For Italian, on the new corpus, the language is worth three points on names (from 91.0% to 94.0%) and seven on addresses (from 91.5% to 99.1%).

**Where they are said.** The tenant has a default for each, in its settings. A request can say otherwise: two optional members in the direct
API, two headers in a model call, beside the one that names the scope. When neither says anything, there is no language and no country.

**Proposed: the second setting is named for what it does**, `phone_country`, and not just "country". In the first form the same word was used for
the setting of the phones and for the modules of the national codes, which have nothing to do with each other, and that was the confusion.

Three other places were considered for these settings and left out:

- **The installation.** One installation serves many tenants with different languages. And nothing has to be turned on: the modules are inside
  the image of the recognizer.
- **The policy.** It says *what* is protected. The language says how the text is written, and the same policy is right for messages in two languages.
- **The scope.** The application already knows the language of a person and can send it with the request. It can be added later.

### 13.3 National codes

A national code is looked for **because the policy lists it**, and for no other reason. An Italian tax code stays one when it is written by
somebody who calls from abroad, or inside a message in English. If a setting could turn the search off, a wrong value in a request would
leave in clear something the policy promised to protect.

So the recognizer runs the module of Italy whenever a policy asks for `tax_code` or `vat`, whatever the language and the country of the phones.

| | Without a recognizer | With the recognizer |
|---|---|---|
| A policy that lists `tax_code` | refused when it is written, with the reason (section 6) | accepted, and the code is found |
| A tax code that the application declared | found, as every declared value | found |
| A tax code described by an expression of the tenant | found | found |

The names `tax_code` and `vat` keep meaning the Italian codes, as in v0.7. The codes of another country will have names that say the country.

### 13.4 A language without a module

Today only Italian has a module. An application that serves the whole world will send `de`, `fr` or `ja` with each message, because that is
what it knows. Refusing the call would punish it for telling the truth, so **every valid language code is accepted**. Without a module the
model works alone, as when nothing is said.

This must not be a silence. The answer to a change of the settings says what the installation has for that language (section 14.4), and so
does the operation that lists the kinds available on the installation (section 6).

### 13.5 Texts in more than one language

A model call often mixes languages: instructions in English and messages in Italian. **One language is said for the whole request, and its
module reads all the texts.** Recognising the language of each text was considered and left out: chat messages are too short ("ok Mario, a
domani"), and a wrong guess would change what is protected in a way nobody could explain.

So it matters what a module does to a text that is not in its language. It was measured, with the Italian module as it is in v0.7 on the new model:

| Texts | Addresses, model alone | Addresses, with the Italian module | Names, model alone | Names, with the Italian module |
|---|---|---|---|---|
| English | 97.0% | **6.1%** | 94.6% | 93.6% |
| French | 89.4% | **7.9%** | 91.5% | 91.7% |
| German | 81.2% | **10.3%** | 93.7% | 93.1% |
| Spanish | 80.0% | **29.1%** | 94.3% | 94.1% |

Names are not touched, and addresses are destroyed. The rules do not look at what the model said a piece of text is: they decide again by
themselves, an address is for them something that starts with an Italian street word, and what is left over loses its numbers. Of "12 Baker
Street, Leeds LS1 4AB" they keep "Baker Street" and "Leeds", as names, and leave in clear the number and the postcode. Version 0.7 has this
defect in every installation, since its Italian rules are always on.

**The remedy is a rule for every language module: it can add and complete, and never takes away an address that the model found.** Tried in the
simplest form, it brings the addresses back to 94.5% in English, 76.7% in French, 80.3% in German and 75.8% in Spanish, and leaves the
Italian ones at 99.1%. What is still missing in French and Spanish comes from the threshold used in the trial, more severe than the one of
the model alone; it is adjusted when the module is adapted (section 12.6).

One cost remains. A module marks more harmless words in a language that is not its own: in English 4.2 in a hundred, against 1.5. The text
is over-protected, not under-protected, and who knows the language of a message avoids it by saying it.

### 13.6 Who can change the settings, and what is recorded

The settings of the tenant ask for the permission they ask for today, and a change is written in the audit log. A request can say its
language and the country of its phones without a permission of its own: whoever calls is trusted with them as with the name of the scope.
Neither is a weakening in the sense of the policies, because the kinds that are looked for stay the same.

What Pandokos remembers of the answers of the recognizer is kept by language, since the same text can have two answers.

### 13.7 Who comes from v0.7

In v0.7 everything is Italian, for everybody. If the upgrade left the two settings empty, who protects Italian texts today would lose some
protection without having touched anything. **The upgrade therefore writes `it` and `IT` in the settings of the tenants that already use
pseudonymization.** They can be read and changed there. New tenants start with neither.

### 13.8 Four installations

| | What is found |
|---|---|
| **No recognizer, nothing configured** | e-mail, IBAN, card, phones with prefix, declared values, the tenant's expressions and terms |
| **No recognizer, phones of `IT`** | the same, and Italian phones without prefix |
| **Recognizer, nothing configured** | the same as the first line, and names and addresses in every language of the model; tax code and VAT number where the policy lists them |
| **Recognizer, language `it`, phones of `IT`** | everything above, with names and addresses found better in Italian texts |

## 14. How the system grows

**Proposed.** The maintainer asked how other languages will be added, Chinese, Arabic or Russian for example, when today's model is not
enough for them; whether that means other models and other recognizers; and whether they can all work together. Nothing of this is built
for 1.0 beyond what is listed in section 14.5, but 1.0 fixes names and contracts, so the way to grow has to be drawn before.

### 14.1 The parts

A **recognizer** is one running container, and it is made of four parts:

- the **engine**: the server, the contract, the sequence of the steps. It knows no language. It is the same code in every recognizer we build;
- **one model**;
- the **language modules** written for that model;
- the **country modules**, which do not depend on the model.

*A language module belongs to its model.* The measures showed it: the Italian rules, written on the mistakes of the old model, lost up to two
points and a half when put on the new one without changes (section 12.4). Rules correct the habits of one model, so they are written and
measured with it. A country module is different: a tax code is found by its format, whatever the model beside it.

### 14.2 Three ways to grow

From the cheapest to the dearest.

**1. A country module**, to find the codes of another country. It is code and data inside the image, with no cost in memory. Its kinds appear in
the description of the recognizer, and from that moment a policy can list them.

**2. A language module on the common model**, to find names and addresses better in a language the model already reads. It is rules and lists
inside the image; the Italian lists take 1.5 MB. This is the first thing to try for any language. The author of the common model declares
more than thirty languages, Russian, Chinese and Arabic among them. We measured five, so for the others the first step is a corpus and a measure,
and they may turn out to be served already.

**3. Another model**, when the common one is not good enough for a language and no module can repair it. **Another model is another recognizer**:
a second container, built from the same engine with that model and its modules. It is not a second model inside the same container, for three
reasons. Each container keeps a memory limit of its own, so who does not need Chinese does not pay for it. A recognizer that fails or is slow
does not take the others with it. And somebody else can write one, since the contract is public.

### 14.3 Several recognizers together

Yes, they work together, and the cost is the memory of each container. The rule is short.

- **The installation lists its recognizers.** One is the default: the one of today.
- **Each recognizer says what it is good for**, in its description: the languages, each with a level (section 14.4), and the kinds it finds.
  Nothing of this is written twice in the configuration.
- **For names and addresses, Pandokos asks the recognizer that is best for the language of the request**: the one with the highest level for
  that language, and the default when two are equal or when no language is said.
- **For a national code, Pandokos asks a recognizer that finds it**: the same one if it does, so that most requests are still one call;
  otherwise the default, or the first that declares it.
- **Pandokos joins the findings**, with the rule it already uses to join its own with those of the recognizer.
- **A policy can list a kind if some recognizer of the installation finds it.** A recognizer that is down refuses only the calls that need it.

An example. An installation has the default recognizer and a second one for Chinese. A request in Chinese under a policy with `name` and
`tax_code` goes to the second for names; if that one was built from our engine it has the module of Italy too, and one call is enough. If it
was written by somebody else and has no such module, Pandokos asks the default for the tax code, and the request costs two calls.

What is **not** done: asking two models about the same text and joining their opinions on names. It would double the time of every call, and
the two would have to be weighed against each other, which is the knowledge of a language coming back into Pandokos.

### 14.4 What makes this possible: the contract

Two things in the contract of the recognizer, both small, and both have to be there in version 2 because 1.0 freezes it.

**The request says the language and the kinds that are wanted.** The kinds come from the policy. A recognizer asked only for `tax_code` does not
run its model at all, which is also faster than today.

**The description lists the languages with a level, and the kinds.**

| Level | Meaning | The default recognizer of 1.0 |
|---|---|---|
| `module` | the model, with rules and lists for this language, measured | Italian |
| `measured` | the model alone, measured by who built the recognizer | English, French, German, Spanish |
| `declared` | the author of the model says it reads the language; nobody measured it here | the others the model lists |

The level is what the settings show to an administrator who writes a language (section 13.4), and what Pandokos compares when there is more
than one recognizer.

### 14.5 What 1.0 builds, and what it only makes possible

| | In 1.0 | Later, without breaking anything |
|---|---|---|
| Engine with the places for language and country modules | built | |
| The request with language and wanted kinds; the description with levels and kinds | built | |
| The Italian module and the module of Italy | built | other modules |
| One recognizer in the configuration | built, as today | |
| A list of recognizers, and the choice among them | | added beside the key of today, which stays the default |
| A second model | | a second image, from the same engine |

The right column is only additions: new configuration keys, new values of the chart, one more attribute on the metrics. What 1.0 promises to
keep stable allows additions in a minor version. Building the list now, with one recognizer to choose from, would be code that nothing
exercises; drawing it now is what keeps the names of 1.0 from standing in its way.

## 15. The plan

**Proposed.** The work is a new epic, [17, Recognition boundary](../epics/17-recognition-boundary/epic.md), of five sprints. **v1.0.0 is tagged when it
is done**: 1.0 promises that names and contracts stay stable, and this work changes them.

| Sprint | What it delivers | Before going on |
|---|---|---|
| 17.1 The common model | The new recognizer: multilingual model, final answers, contract version 2 | Quality in five languages, 100 ms, 1,000 MB |
| 17.2 The Italian module | Italian rules, lists and codes inside it, adapted to the new model | Within one point of v0.7 |
| 17.3 Pandokos uses it | The new contract, the language, and the Italian knowledge deleted from the binary | |
| 17.4 The module alone | Declared values, phones with a country, policies that list their kinds | |
| 17.5 Upgrade, proof and 1.0 | Upgrade from v0.7, figures and load repeated, review, documents | |

**Why this order.** What can fail comes first: if the new model were too slow, or Italian got too much worse, we would know before touching
Pandokos. In the first two sprints the new recognizer grows beside the old one, and Pandokos goes on using the old one. Sprint 17.3 makes the
switch. So `main` works after each sprint.

**What of epic 10 has to be done again.** It was closed on a product that now changes. Only what these changes touch is repeated: the upgrade
test, the load of protected calls, the security review of the module and of the recognizer, and the documents. The rest stands.

Two sprints end with a gate. When a gate is missed the maintainer decides; the implementation does not go on by itself.

## 16. What is left to confirm

Sections 1 to 7 and 10 to 13 are confirmed. These points are open:

| # | Section | Question |
|---|---|---|
| 1 | 13.1 | The map of who finds what says what was decided, and is clear |
| 2 | 13.2 | The setting of the phones is named `phone_country` |
| 3 | 14.1, 14.2 | A recognizer is an engine, one model, its language modules and the country modules; another model is another recognizer |
| 4 | 14.3 | Several recognizers: the best for the language of the request finds names and addresses, and a code is asked of one that finds it |
| 5 | 14.4, 14.5 | The contract of 1.0 has the language, the wanted kinds and the levels; the list of recognizers is drawn now and built later |
| 6 | 8 | Values of v0.7 are not converted: they are read with the new rules. Of two that become one, the lower number is used |
| 7 | 9.1 | `tax_code` and `vat` without a recognizer: calls are refused after the upgrade, and a command finds the policies concerned before it |
| 8 | 15 | Epic 17 with its five sprints in this order, with their gates, and v1.0.0 after it |

When they are confirmed this document becomes accepted, and the design of sprint 17.1 can start.
