---
title: The boundary between pseudonymization and recognition
status: draft
date: 2026-12-27
---

# The boundary between pseudonymization and recognition

This is a draft. It defines what the `pseudonymization` module does **alone**. What the recognizer adds, and how a language or a
country is configured, is the next step and is only listed here ([section 8](#8-not-designed-yet)). When accepted, it amends the
[design of epic 16](pseudonymization-high-level-design.md) and ADRs 0102, 0103 and 0104.

Each statement has one of three marks: **decided** (by the maintainer, 2026-12-27), **proposed** (to be confirmed) and **open**.

## 1. Why

v0.7 protects personal data well in Italian and only there. The Italian knowledge is not in one place: the model is in the
recognizer's image, while the lists of names, the rules on titles and streets, the national formats and the choice between first name
and surname are compiled into Pandokos. Two consequences:

- **another language needs a change of Pandokos**, not only another recognizer. The contract says so: "the rules and lists of Pandokos
  stay as they are";
- **the recognizer is optional only in name.** Without it, a call of `protect` with its default (`detect: all`) and no policy that
  applies answers `409 recognizer_not_configured`, and so does writing a policy that leaves `kinds` out, because the default lists names.

It has to be settled before v1.0.0, which freezes the names of the API and of the policies for the whole of 1.x
([ADR 0112](../../docs/adr/0112-what-1-0-keeps-stable.md)). The upgrade to v1.0.0 already stops every instance, so changing the
schema now asks nothing more of an operator.

## 2. The rule

**Decided.**

- **B-1.** What depends on a language or a country belongs to the recognizer.
- **B-2.** What is deterministic and international belongs to Pandokos.
- **B-3.** The recognizer is an optional module. Without it, the module is complete and useful, in any language.

The test of a doubtful case: *would this line of code be different for a customer in another country?* If yes, it is not in Pandokos.

## 3. What the module does alone

**Decided**, unless marked.

| Part | What it does |
|---|---|
| Finds | international formats, values declared by the application, the tenant's rules |
| Replaces | each value with a token, the same one everywhere in a scope |
| Keeps | the encrypted vault, with expiry, erasure and export |
| Restores | in the answers of the models, streaming included, and through the direct API |
| Applies policies | which account is protected, what is looked for, when a call is refused, what is audited |

### 3.1 International formats

| Kind | Rule |
|---|---|
| `email` | as today, without the words that Italian and French join with an apostrophe (`dell'`, `sant'`) |
| `iban` | country, length and check digits of the standard, for every country. The exception that takes an Italian IBAN with wrong check digits goes away |
| `card` | digits, network and Luhn check, as today |
| `phone` | a `+` and 8 to 15 digits. No national numbering, no announcing word ("tel", "cellulare"), no `00`, which is not the international prefix everywhere |

### 3.2 Declared values

The application says who is in the conversation (`register`): names, phones, e-mails, addresses, codes. **Every occurrence is replaced,
without interpretation.** If "Rosa" is declared, "rosa" the colour is replaced too. This protects too much at times, and the word is
restored in the answer. Today Pandokos asks for a second sign, using a list of common Italian words.

A code of any country can be declared and is found, because comparing characters needs no knowledge of the country.

### 3.3 The tenant's rules

They are two members of the policy, and both exist today: `terms`, a list of exact values, and `patterns`, regular expressions, each with
a label that the tenant chooses. A tenant that needs a national code without the recognizer writes it here:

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

`allow` lists the exceptions. It is applied last, wins over every source, declared values included, and leaves a value in clear only
when it covers the whole of it. Adding one needs the permission to weaken. All this is as today.

### 3.4 Tokens

- A name word is always `NAME`. The module does not tell a first name from a surname: the number is the identity, and restoring never
  used the label.
- A declared person keeps its token, `<PERSON_1:NAME_2 NAME_3>`, which tells the model that the words are one person.
- Labels are in English only.
- **Proposed.** Tokens already written, such as `<SURNAME_2>` or `<COGNOME_2>`, are read and restored for the whole of 1.x. Callers keep them in
  their own archives, where nobody can rewrite them.

### 3.5 A policy never promises what the installation cannot do

If a policy asks for a kind that nothing installed can find, writing it is refused, and the error says that the recognizer is needed. It is
never accepted in silence. This holds today for names and addresses; it extends to tax codes and VAT numbers.

### 3.6 Defaults

**Proposed.** Both defaults become what the module can do alone:

- a policy that does not write `kinds` has `email`, `iban`, `card` and `phone`;
- `protect` with no policy finds the declared values and the same four kinds, and no longer answers with an error.

A consequence to accept: installing the recognizer protects nothing more until a policy asks for it.

## 4. What the module no longer does

**Decided.** Without the recognizer, these are not found: names and addresses that nobody declared; tax codes, VAT numbers and
phones written without `+`, unless declared or covered by a pattern of the tenant. The guide says so in its first lines.

| Leaves Pandokos | Where it is today |
|---|---|
| Lists of names, towns and common words | `names/` |
| Rules on titles, streets and particles | `rules/` |
| First name or surname | `role/`, and a column of the vault |
| Tax code, VAT number, national phones, announcing words | `pattern/` |
| Second sign for ordinary words (`ordinary_words`) | `detect/`, a member of the policy |
| Labels in Italian (`labels`) | `token/`, a member of the policy |
| Typing errors (`similar_words`) | `scope/`, an option of the scope and of the settings |

## 5. Two Italian rules hidden in the vault

They were not visible in v0.7 and come out of applying the rule of section 2 to the code. **Open.**

**5.1 Surnames of more than one word.** Today "De Luca" is one word, thanks to a list of Italian particles (`canon.Words`). Without the
list, a declared "Mario De Luca" is three words, and since every declared word is replaced wherever it stands, each "de" of a text in
Spanish or French would become a token. *Proposal:* the application says where the name divides, with the members `given` and `family` that
exist today: "De Luca" given as `family` is one value. A name given as one `text` divides at the spaces, and its words of one or
two letters are replaced only inside the full name. The price: a surname such as "Li", alone in a text, is found only if it is given as
`family`.

**5.2 The same phone with and without prefix.** Today "+39 395 123 4567" and "395 123 4567" are one number, because the code removes
`39` (`canon.phoneKey`). *Proposal:* the digits are compared as they are. An application that has both writings declares both; they are two
tokens. The alternative, comparing the last digits, joins numbers of different countries.

Changing either rule changes the key by which stored values are found, and keys cannot be computed again without opening each
value. The sprint has to say what happens to the values of v0.7: they are always restored; whether they are also found again in new
texts is to be verified.

## 6. What changes for who uses v0.7

| Who | What changes | What to do |
|---|---|---|
| Protects tax codes, VAT numbers or national phones without the recognizer | these kinds need it | install it, or write a pattern |
| Has a policy with `labels` or `ordinary_words` | the members no longer exist | remove them |
| Uses `similar_words` | the option no longer exists | declare the other writings |
| Reads `SURNAME` in the texts sent to a model | it becomes `NAME` | adapt the prompt |
| Declares names that are common words | more is replaced | nothing, or an exception in `allow` |

**Proposed for the upgrade.** The check before the upgrade lists the policies that ask for something the installation will not be able
to find. A policy left so refuses its calls with a clear error: it never goes on with less protection.

## 7. How we know it is done

1. The module compiles and its tests pass with no list of words, no rule of a language and no format of a country. A test of the
   repository fails if one comes back.
2. With no recognizer configured, every operation of the module works, with its defaults, and nothing in the logs or in the
   errors suggests that something is missing.
3. The same tests of the module alone pass on texts in several languages and scripts.
4. Tokens and vaults written by v0.7 are restored, in the upgrade test.
5. The requirements (PSN-02 to PSN-05, PSN-11, PSN-12), the guides, the contract, the page of
   [what 1.x keeps stable](../../docs/reference/stability.md) and the release page of v1.0.0 say the same thing.

## 8. Not designed yet

To be discussed once sections 3 to 5 are confirmed, in this order:

1. **What the recognizer answers.** Today it returns uncertain results on purpose, for the Italian rules of Pandokos to judge. With this
   boundary it must return final ones: "from here to here, this kind". This changes the contract, before 1.0 freezes version 1.
2. **What happens to the knowledge that leaves Pandokos.** The rules are written in Go and the recognizer in Python. The figures published for
   v0.7 were measured on model and rules together, so they are measured again after the move.
3. **The international default**: which multilingual model, with which quality and at what cost in memory. To be measured before choosing.
4. **Localization on request**: what is configured (language of the text, country of the documents, or both) and where (installation, tenant,
   policy or request).
5. **First name and surname**: whether the recognizer may say it, as an optional hint for the model, or the distinction is dropped.
6. **The plan**: sprints, and the new place of v1.0.0 in the roadmap.

## 9. Questions for the maintainer

1. Section 5.1: is it right that the application says where a compound surname divides?
2. Section 5.2: is it right that a phone with and without prefix are two values?
3. Section 3.6: are the new defaults right?
4. Section 4: may `similar_words` be removed for good, rather than moved?
