# The recognizer on Presidio

**Status: in progress, step 1 proposed.** 2026-12-29.

This document rebuilds, one step at a time, the design of how Pandokos finds personal data. It will replace the
[recognition boundary draft](recognition-boundary-high-level-design.md), which stays as it is until the steps here are confirmed. Each step is
confirmed by the maintainer before the next is written.

## Why a new start

The draft divided the work by **kind of knowledge**: what is certain and international in Pandokos, what belongs to a language or a country
in the recognizer. The maintainer saw where that leads. Finding data ended up in two places: the phone in Pandokos and the tax code in the
recognizer, though both are found by a rule; and Pandokos was about to write again, in Go, what recognizers of personal data normally do.

The established pattern divides by **function**. One component finds the data, the other replaces it. Microsoft Presidio, the best-known open
tool in this field (MIT licence), is built so: an *analyzer* that joins a language model and checked patterns, by language and by country,
and an *anonymizer*. The MVP of this project used it. It was left when the recognizer was thought of as living inside Pandokos with only a
model outside; now that all the finding moves outside, that reason is gone.

Presidio is taken as a **frame**. The model is ours: the one chosen and measured in the draft. spaCy, which the MVP used, is not used: the
maintainer found its results poor.

What was tried ([scripts](../../experiments/pseudonymization/presidio/README.md)):

- our model runs inside Presidio as one recognizer among the others, with no spaCy pipeline, no torch and no transformers loaded;
- the rules of Presidio alone find phones in every writing, the Italian tax code and VAT number, e-mail, IBAN and card, in 0.4 ms a text and
  131 MB;
- Presidio has 86 recognizers of national codes for 18 countries, each marked with its country.

What was **not** tried: the quality of its rules on our corpora, the product's image, and the 100 ms with everything together.

## The steps

| # | Step | State |
|---|---|---|
| 1 | The boundary: what Pandokos does, what the recognizer does | **proposed, below** |
| 2 | Inside the recognizer: Presidio, our model, and where the rules of a language go | |
| 3 | The kinds of data: their international names, and which ones 1.0 offers | |
| 4 | Language and country: what they mean and where they are said | |
| 5 | One value, one token: the same value written in two ways, declared values, parts of a name | |
| 6 | The contract between the two, and how the system grows | |
| 7 | Who comes from v0.7, and the plan of the sprints | |

## Step 1. The boundary

### The rule

> **The recognizer finds. Pandokos replaces.**

- **The recognizer** answers one question: *where is personal data in this text, and of which kind?* Every way of finding is inside it: the
  language model, the patterns with their check digits, the rules of a language, the codes of a country.
- **Pandokos** does everything else: it decides what to ask for (the policy), gives each value its token, keeps the vault, restores the
  answers, records what happened.

No kind of data is found in two places.

### What Pandokos replaces by itself

Without asking anybody, Pandokos replaces **what it already knows**. Knowing a value is not finding it: it is looking for an exact text that
somebody gave.

| What | Who gave it |
|---|---|
| Declared values: the people of a scope, with their names, phones, addresses, codes | the application, with `register` |
| Values already in the vault of the scope | an earlier call, in which they were found |
| The tenant's own expressions and terms | the tenant, in its policy |

To look for a known value Pandokos uses one comparison, the same for every kind: capital and small letters are the same, and spaces and
punctuation do not count. It needs no knowledge of what a phone or an IBAN is.

### What needs the recognizer

Everything that nobody declared: e-mail, IBAN, card, phone, tax code, VAT number, names of people, addresses.

**This changes what was confirmed in the draft**, where Pandokos alone found e-mail, IBAN, card and phone. The Go code that finds them is
deleted, with the Italian lists and rules that were already going away.

### The recognizer is optional, and so is its model

The image of the recognizer runs in two ways:

| | Finds | Memory | Time for a text |
|---|---|---|---|
| **Rules only** | e-mail, IBAN, card, phone, national codes | about 130 MB | under 1 ms |
| **Rules and model** | the same, and names and addresses | about 830 MB | about 90 ms |

So an installation chooses among three:

| Installation | What is protected |
|---|---|
| No recognizer | what Pandokos knows: declared values, values already seen, the tenant's expressions and terms |
| Recognizer, rules only | the same, and every value with a format |
| Recognizer with the model | the same, and names and addresses nobody declared |

The heavy part is the model, and it is the model that becomes optional. Who today runs v0.7 without a recognizer and protects e-mail or
phones adds the small one.

### No protection that is only promised

This rule of the draft stands. A policy lists the kinds to look for. A kind that the installation cannot find is refused when the policy is
written. If the recognizer does not answer, the calls that need it are refused: nothing goes out in clear because a component was missing.

### What it costs

- **More depends on the recognizer.** Today a call that protects only e-mail does not touch it. After, it does: one more hop on the network,
  and one more component that has to be up.
- **Who uses v0.7 without a recognizer has to install one** to keep finding e-mail, IBAN, card and phone.
- **spaCy remains installed as a library**, because Presidio requires it. It loads no model and recognises nothing.
- **Three chapters of the draft fall**: the module alone (3 and 4), the modules inside the recognizer (11), phones in Pandokos (13.2). The
  choice of the model and its measures (12) stand.

### Left for a later step

One question belongs to the boundary and is not answered here: **when are two writings the same value?** `+39 342 000 1234` and
`342 000 1234` are one phone, and only who knows the numbering plans can say so. It is step 5.
