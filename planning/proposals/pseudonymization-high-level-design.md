---
title: Pseudonymization — requirements, high-level design and experiments
status: accepted
date: 2026-12-23
---

# Pseudonymization: requirements, high-level design and experiments

## 0. How to read this document

This is the high-level design of [epic 16](../epics/16-pseudonymization/epic.md). It starts from two
earlier bodies of work and joins them:

- the accepted [kernel and modules design](kernel-and-modules-high-level-design.md) (called KM below),
  sections 9.2 to 9.4, which decided the module, its token vault and its port;
- the requirements of the **first integrator**, a multi-tenant conversational agent whose texts are
  short, informal messages in Italian, and the defects it found in the pseudonymization service it runs
  today (pattern rules, Presidio and spaCy).

Where the two disagree, this document proposes one answer and says why. Every decision has an
identifier (`S-1`, `S-2`, …). The maintainer accepted them on 2026-12-23; the plan of record is the epic. **The
model that recognises names and addresses has been chosen by the maintainer** after the measurements of
section 5.2: Rizzo-PII, reduced (S-11). Section 9 lists what is still to be measured. The vault, the tokens and the
register (section 4) come from a review in three rounds against the literature and an executable model of the rules.

Words used throughout: a **token** is the substitute of a value (`<EMAIL_1>`); a **scope** is the
person or matter inside a tenant that a set of tokens belongs to (S-4); the **recognizer** is the
statistical component that finds names and addresses; the **register** holds the people a caller has declared (S-12); to **protect** is to replace values with tokens
and to **restore** is the reverse. The module pseudonymizes; it does not anonymize (GDPR, article 4(5)).

## 1. Summary

1. **Where things run.** `llm-gateway` calls our module as a function, inside the same program: the texts still in clear do not travel to
   an address set by configuration (S-1). The recognizer is another container, called over HTTP: it is the part that can be replaced
   when a better model appears (S-7).
2. **The switch.** A tenant's policy says which service accounts are protected. The gateway asks for
   every call and refuses the call when protection is required and cannot be given (S-2, S-3).
3. **The vault** of KM stays, but belongs to a scope (S-4). Without a scope, tokens live only for the call.
4. **Finding personal data** is the largest risk. Four stages, from the most certain to the least: values
   already known, checked patterns, term lists, the recognizer (S-6).
5. **The recognizer runs beside Pandokos**, as an optional, stateless process. In pure Go the same model
   was about 45 times slower (section 5.2).
6. **The recognizer is Rizzo-PII with a reduced vocabulary, with rules and lists of Italian names around it**
   (S-11). On an invented and difficult corpus it covers 95.7% of names and 98.4% of addresses in 352 MB of
   memory. The target for names is missed by half a point at the lower end of the interval.
7. **Each word of a name has its token.** The service never deduces who is who: the caller may declare it, and only
   then does a token name a person (S-5, S-12). Tolerance to typing errors is an option.
8. **The first integrator uses the protection inside the gateway** (section 7). The direct API is built all the same.
9. **The text of a protected call can be exported to the caller's trace viewer**, with tokens and never for an account that is not
   protected (S-15).
10. **The order of the sprints changes**: the recognizer comes first, because it can stop the epic
   (section 10).

## 2. Requirements

### 2.1 Use cases

| # | Use case | Path |
|---|---|---|
| A | An application calls a model through Pandokos, unaware of pseudonymization. Its service account is protected; it sends and receives real values | gateway |
| B | An agent works on tokens only: it protects what enters its loop, restores what leaves it, and keeps its history and traces with tokens | direct API |
| C | A tool of that agent needs real values: its arguments are restored, its result is protected before the model reads it | direct API |
| D | A person asks to be erased, or two records turn out to be the same person | direct API, administration |
| E | A program replaces values in data it stores and restores them later | direct API |

### 2.2 What the current requirements lack

PSN-01 to PSN-12 stay. The comparison with the first integrator and with the products of section 8 shows
these gaps; section 11 gives the wording.

| Gap | Why it matters | Decision |
|---|---|---|
| Nothing says what happens when protection fails | "Without the module the gateway works as before" is right for a tenant without rules and a leak for a tenant with them | S-3 |
| The vault does not know whose value it is | A person cannot be erased unless the caller lists all their values again | S-4 |
| Known values are not used | The caller often knows the names already; finding them needs no model | S-6 |
| Parts of a request that cannot be read | An image or a PDF carries personal data past every rule | S-8 |
| No hardware budget | The module must run on a small server, beside PostgreSQL and the rest | S-7, 5.1 |
| Unknown tokens are only "left untouched" | A program that talks to people must know, so as not to send `<NAME_1>` to a customer | S-10 |

### 2.3 Defects of the current service not to inherit

Read in the code of the service the first integrator runs: values stored in clear; the storage key derived
from the person's phone with a deterministic cipher, so it cannot be rotated; token numbers assigned by
counting rows, so two concurrent writes can get the same number; two people with the same first name merged
into one; no deletion; **free text inside JSON never analysed** (only known keys are masked); locations
switched off because of false positives, so addresses leave in clear; every token the vault does not know
passed on to the reader.

One more, of a different kind: the Italian spaCy model it uses is licensed CC BY-NC-SA 3.0, which excludes
commercial use.

## 3. The dependency between the two modules

### S-1 — A port in the same process, not an endpoint

**The question.** Should `llm-gateway` hold, for each service account, a generic "needs anonymization" flag
and the address of any anonymization service, or be bound to our module?

| | Configurable HTTP endpoint | Port in process |
|---|---|---|
| Coupling in the code | none | none: the gateway knows only its own interface (KM, K-6) |
| Coupling in deployment | none | both modules are in the binary (KM, K-2) |
| Clear personal data | travels to an address chosen by configuration: a new way out, with its own credentials, TLS and address checks | never leaves the process, except towards the recognizer |
| Contract | public and versioned from day one, streaming included, before a second user exists | internal, free to change |
| Failure | one more network dependency on every call | one database query |
| Value for users | can plug in another vendor's anonymizer | cannot |

**Decision: the port**, as KM decided (K-11). The port already is the abstraction: an adapter that calls an
external service can be written behind it later, without touching the gateway, if someone needs it. The
genuinely replaceable part is the engine that finds personal data, which changes every few months. So the
network contract is placed there, one level below (S-7):

```text
 llm-gateway ──port──▶ pseudonymization ──port──▶ recognizer (separate process)
              Go        policy, detection,   HTTP   names and addresses,
              calls     vault, restoration          no database, no keys
```

**Shape of the port**, in the gateway's words, to be finalised in the sprint design:

```go
// Pseudonymizer protects the text of a call. Protect answers for every call: Required false means that no
// policy applies and the body goes out unchanged. An error means that the call must not be forwarded.
type Pseudonymizer interface {
	Protect(ctx context.Context, p authz.Principal, c Call, texts []string) (Protected, error)
}

// Protected holds the texts in the same number and order, and restores the tokens issued for this call only.
type Protected interface {
	Required() bool
	Texts() []string
	Restorer() Restorer // one per answer; keeps the state of a stream
}
```

The gateway knows where the text is in each provider's format; the module knows what is personal. Neither
learns the other's part, and nothing of the module's types reaches the gateway.

### S-2 — The policy belongs to the tenant and names the service accounts

A **policy** is owned by the `pseudonymization` module and holds: the kinds protected, custom patterns, term
lists, an **allow list** (values never replaced, such as the tenant's own name and address) and what to do
with parts that cannot be read (S-8). A tenant has at most one default policy. A service account can be bound
to another policy or explicitly exempted. Models can be exempted too, for example one on a private endpoint.

- **Not a column of the service account.** That table belongs to the kernel (KRN-04), and a flag in
  `llm-gateway` would be a second source of truth. The administrator still sees it as a property of the
  account, in the API and the command line.
- **The caller cannot switch it off.** No header or body field weakens a policy.
- **Removing or weakening protection** needs its own permission and is audited.

### S-3 — If protection is required and cannot be given, the call is refused

Database unreachable, recognizer down or late, a kind enabled that the installation cannot detect, text over
the size limit: the call is answered with a stable error code and **nothing is forwarded**. There is no
setting to continue in clear. A policy that needs the recognizer is refused when written if none is
configured. The null implementation of the port is only for a binary without the module: it starts, and refuses the calls of
accounts that have a policy.

**Only for accounts with protection enabled** (maintainer, 2026-12-23). For the others nothing is analysed, nothing is refused and no fault of
this module is felt: a recognizer that is down, an attachment or `previous_response_id` change nothing for them. A protected account, too, depends only on what its policy
asks: one that protects e-mail addresses and phones alone does not need the recognizer. Whether an account is protected is read together
with the account itself, so there is no state in which the gateway serves a call without knowing it.

This follows OPS-11 for credentials. LiteLLM and Bifrost both have paths that continue in clear (section 8).

## 4. The token vault

KM, section 9.3, decided a table owned by the module, a blind index and encrypted values. They stay. What
follows changes who the entries belong to and what a token is.

### 4.1 Three layers

| Layer | What it holds | Who writes it | Known as |
|---|---|---|---|
| **Entries** | a word or a value, and its number | the service, on what it finds | tokenization with a lookup table ([ENISA](https://www.enisa.europa.eu/publications/pseudonymisation-techniques-and-best-practices), 5.1 and 5.2) |
| **People** | which entries make up a person | only the caller | asserted, as opposed to inferred, entity resolution |
| **Text for the model** | tokens, with the person only when it is certain | nobody: computed at each call | entity linking, where "no link" is an answer |

**One rule holds it together: what a token restores depends on its entry only.** A wrong or outdated person can confuse
the model; it cannot put the surname of somebody else in a text. The order in which messages and records arrive
stops mattering, because nothing was deduced that later has to be undone.

Recognising that two mentions are one person is a matter of the whole conversation, which the service does not
see: it keeps no memory between calls. So the caller declares, the service writes, the model understands, as a reader would.
Where the evidence is not enough, record linkage has a third answer, "possible link", and sends it to a person
([Fellegi and Sunter, 1969](https://cs.cornell.edu/~shmat/courses/cs6434/fellegi-sunter.pdf)); here there is
nobody to ask, so it counts as no link.

### S-4 — A vault for each scope; without a scope, tokens for one call

A **scope** is an opaque identifier chosen by the caller: a contact, a case. It must not be personal data. It comes in a field of
the direct API or, through the gateway, in a header that is not forwarded, logged or put in the usage record. A policy can require it. It belongs to
the tenant: all its service accounts that name the same scope share its tokens.

| | With a scope | Without |
|---|---|---|
| Where tokens live | in the vault, until erased | in memory, until the answer is restored |
| Same token in the next call | always | yes while the history only grows: numbers follow the order of appearance |
| What the provider can link | the calls about one person | nothing |
| Erase one person | yes | nothing is stored |
| Register, similar words | yes | no |

**This changes K-12**, which gave every value one token in the whole tenant, and had discarded tokens for one call because an
application may compact its history. The objection holds less than it seemed: the application receives real values and sends them again, so each
call is coherent in itself, and compacting loses the provider's cache in any case. In exchange, the store of
all the names of all the customers of a tenant, which nobody could erase by person, is not created. The European guidelines ask for the
smallest set of data with consistent pseudonyms, and prefer pseudonyms for one transaction where they are enough
([EDPB 01/2025](https://www.edpb.europa.eu/our-work-tools/documents/public-consultations/2025/guidelines-012025-pseudonymisation_en), 117-121, version for
consultation).

What is lost without a scope, and must be said to who uses it: **embeddings** of different texts are not comparable, so they
need a scope; **batch and asynchronous answers** are refused, because the call that reads them no longer has the
tokens; a **signed reasoning block** cannot be renumbered if the application changes what comes before it.

**Amended by the maintainer on 2026-12-24.** For a protected account the scope is **required by default** through the
gateway. It is turned off only explicitly, in the single policy (`scope_required: false`), for callers that want calls
that store nothing, and turning it off is a weakening. "Without" in the table above is what such a policy gives.

**Two contacts turn out to be one.** The absorbed scope is *retired*: it still restores its tokens, new texts go to the other, and
erasing the second erases both. Nothing is moved or renumbered.

Made precise by the design of sprint 16.2 (2026-12-23): in the direct API, `protect`, `register`, `remove` and the configuration of a scope under a retired name are refused with the code `scope_retired`, whose answer names the other scope; `restore` and `check` under that name read only the retired scope's own tokens. A text is restored under the scope whose tokens it holds. Through the gateway, which restores only the tokens of the same call, the module may follow the other scope by itself.

### S-5 — One token for each word of a name

| Written | The model receives |
|---|---|
| Sono Mario Rossi | Sono `<NAME_1> <SURNAME_2>` |
| Mario arriva alle 5 | `<NAME_1>` arriva alle 5 |
| Viene anche Mario Bianchi | Viene anche `<NAME_1> <SURNAME_3>` |

- **Numbers, not random codes.** They follow one counter for each kind in the scope, and
  **one shared by people, first names and surnames** (amended by the maintainer on 2026-12-23), and are never used twice, not even after an
  erasure. The only measurement available favours them (see below). They can be guessed, so the defence is elsewhere: a text
  coming in cannot contain valid tokens.
- **Token-shaped text in the input is a value like another**: `<NAME_1>` typed by a user becomes `<TEXT_1>` and comes back as
  it was. A caller that sends texts already protected, such as its own history, says so for that text; its tokens are
  then checked against the scope. Only the exact shape and its near misses count, not every tag, or HTML and XML would be swallowed.
- **Words.** A particle or an apostrophe belongs to the word that follows ("De Santis", "D'Angelo"); "Anna Maria" is two. Other
  kinds have one token for the whole value (`333 123 4567` and `+39 3331234567` are one).
- **The label says whether the word is a first name or a surname** (maintainer). `<NAME_1> <NAME_2>` looks like two people; `<NAME_1> <SURNAME_2>` like
  one. **The number is the identity, the label is a help for the model**: names, surnames and people share one counter, and restoring looks at the number only. So a
  wrong label may confuse the model, but never changes what is restored, and `<NAME_2>` still gives back the right word.

**How the label is chosen.** The current service of the first integrator uses the Python library `nameparser`, which goes by position: the last word is the surname. That is
right for "Mario Rossi" and wrong for "Rossi Mario" and "Rossi" alone. The lists of names and surnames that S-11 already needs say, with their frequencies, what a word
usually is; position decides when they do not. If the caller has declared the word, the declaration wins; after "sig." or "dott.", a word alone is a surname.

| Right label | `nameparser` alone | Position and lists |
|---|---|---|
| "Mario Rossi" | 98.6% | 99.9% |
| "Rossi Mario" | 0% | 99.8% |
| "Mario" | 100% | 100.0% |
| "Rossi" | 0% | 96.9% |

23,680 cases, half in lower case: names of one town with surnames of another, as frequent as they are there (`roles.py`). If the lists of those two towns
are left out, "Rossi" alone falls to 76.5% and the others stay above 99%: a rare surname, alone and in no list, is taken for a first name.
Lists are Italian: for other languages position remains.

**No library is added.** The rule is a small part of `nameparser` (position, particles) plus the lists, and is written in Go. The library itself would need Python in the main process or a
call to the recognizer, which is optional (S-7), and is under LGPL. The Go packages found are [gonameparts](https://github.com/polera/gonameparts) and a port
of `nameparser`: both without a declared licence, and neither has lists of Italian names.

**The price**: the provider sees that two people share a name, without knowing which.

**A declared person** is written around the tokens of the words, which are those already issued:
`<PERSON_3:NAME_1 SURNAME_2>`. It appears only if the words are a declared name of **one** person of the scope: two words in any
order, three or more as declared ("Rosa Maria Costa" is not "Maria Rosa Costa"). In every other case the words stay alone. The model
may answer with a part, `<PERSON_3:NAME_1>` or `<NAME_1>`; `<PERSON_3>` alone is not restored but reported, because it does not say
which words to write. (X-4 saw it twice in 616 answers.)

**Why a person has no number of a word.** With a counter of its own, "1" was both the person Mario Rossi and the word "Mario", which Mario Bianchi has too:
`<PERSON_1:NAME_1 SURNAME_2>` and `<PERSON_2:NAME_1 SURNAME_3>`. In long conversations the models at times gave the phone or the address of the other. Now they are
`<PERSON_3:NAME_1 SURNAME_2>` and `<PERSON_4:NAME_1 SURNAME_5>`: "Mario" keeps one token for both, and a model that writes `<NAME_3>` for `<PERSON_3>` is
reported, where before another word came back with no warning. A person takes its number when it is declared. Phones, e-mails and addresses keep their own counters. The
executable model (section 4.2) holds with it: 4,000 random histories, none broken.

**The shape** is `<LABEL_n>` or `<PERSON_n:NAME_a SURNAME_b>`, with at most 8 words, 6 digits and 120 characters, so that a stream
knows how much to hold. What resembles a token and is not one is reported by `check`. The language of the labels is a setting of the policy.

**What is known about models and tokens.** The first integrator measured one model, 30 runs for each of two shapes: no
token altered or exchanged in either; where the answer had to repeat phone and address, 10 times out of 10 with
`<EMAIL_1>` and 5 out of 10 with `<EMAIL_1a2b3c4d>`.

**X-4, run on 2026-12-23** on `gpt-6-luna` and `claude-haiku-5-5`, medium effort, 14 short invented conversations. First 5 runs of each in four shapes:

| Right answers of 70 | Real names | One token per written name | One per word | Words and person |
|---|---|---|---|---|
| `gpt-6-luna` | 70 | 25 | 65 | 70 |
| `claude-haiku-5-5` | 68 | 25 | 65 | 69 |

Then 22 runs of the two shapes left, 616 answers each:

| | One per word | Words and person |
|---|---|---|
| Right answers | 572 (92.9%) | 610 (99.0%) |
| Short form of a declared name ("Betta") | 0 of 44 | 44 of 44 |
| Answers with an altered token | 3 (0.5%) | 4 (0.6%) |

- **One token per written name is out**: "Mario" and "Mario Rossi" have nothing in common, so the model cannot link them.
- **The person stays in the text**: it is what links a short form. Every error of the words alone is that case, where the models do not invent: they repeat the
  short form, and mostly say that the surname is not given.
- **No answer put one person in place of another.** Of the six wrong answers with the person, four split first name and surname inside a JSON whose form was only described in words.
- **The target of 0.5% is missed by little as things are.** Of the 7 altered tokens, 4 have only a space too many (`< NAME_5 >`), 2 are a person without words
  (`<PERSON_3>`), 1 has lost its brackets.

So the reading of tokens in an answer **accepts spaces next to the brackets**, which cannot create a wrong name: 3 altered answers of 1,232 remain (0.2%). This count comes from the same answers that suggested the
rule, so it is to be repeated. Not measured: long conversations of real size, tool calls through the API, agreement of gender, other models.

**X-4, second part, on 2026-12-23**, same models and effort: tool calls through the API, histories of about 5,000 tokens. Two changes were chosen on other
conversations and measured again on new ones: the shared counter, and a sentence that asks to always write `<` and `>`.

| 95% interval | `claude-haiku-5-5` | `gpt-6-luna` |
|---|---|---|
| Altered, prose (602 and 541 answers) | 0.2% (0–0.9) | 0.6% (0.1–1.6) |
| Altered, arguments of tools (400) | 0.8% (0.2–2.2); 8.8% before | 0% (0–0.9) |
| the same, tokens without brackets accepted (400) | 0% (0–0.9) | 0% (0–0.9) |
| Phone or address right, long history (120) | 87.5% (80–93) | 99.2% (95–100) |
| Phone or address of another person (120) | 0 (0–3.0); 1 before | 0 (0–3.0); 2 before |

- **The target of 0.5% is met but for the prose of `gpt-6-luna`** (3 of 541, all tokens without brackets), whose interval holds it.
- **Few errors were seen before too**, so each model alone does not prove the gain. On `gpt-6-luna`, over both runs, another person's value went from 7 of 240 to 0 of 240.
- **`claude-haiku-5-5` declines about one question in ten** on a value, saying that it has only references. No change helped: a limit to document.
- **Gender cannot be known** from a token: without a hint in the text the models agree in 17% and 40% of the answers. A limit to document.
- **A sentence that says that the same number is the same person is left out**: with it `claude-haiku-5-5` gave wrong surnames.
- Whether to accept tokens without brackets in the arguments of tools, and where the sentence is given, are of sprint 16.4.

#### Two options

`restore` is fixed when the scope is created, because it decides which words are the same entry. `similar_words` can be turned on or off at any time, and applies to
words that arrive afterwards: a word that already has its own token keeps it.

| Option | Values | Meaning |
|---|---|---|
| `restore` | `normalized` (default) | "mario rossi" comes back as "Mario Rossi" |
| | `exact` | every text comes back as it was |
| `similar_words` | `off` (default), `on` | a typing error gets the token of the right word |

**Normalised** restoration is a function of the entry and of nothing else, so it gives the same result today and in a year:
the word in lower case with capitals added, after an apostrophe and on particles too ("De Luca", "D'Angelo"). Capitals and spaces after an apostrophe do not
distinguish two words; accents do ("Nicolò", "Nicolo"). "McDonald" comes back as "Mcdonald". In **exact**, "mario" and "Mario" are two entries: the model loses that link.
Finding a known word ignores capitals and accents in both.

**Similar words**, refused with `exact`. A word *arriving* in no list, not an ordinary word, of five letters or more, takes the token of the
only word one slip away, if that one is declared or in the lists. Never the reverse: if the error comes first it stays apart. Measured:
91% of one-letter errors recovered with no limit of length, 82% with it; the word of another person exchanged in at most 0.06% of cases. An exchange
is a wrong name in a text, so the option is off by default, each one is reported and recorded, and **a person is never asserted through a similar word**. Declaring
the word ends the relation for new texts. Short forms ("Betta") are not deduced: the caller declares them.

Realistic fake names in place of tokens are excluded: a reader cannot tell them from real data.

### S-12 — An optional register of known people

A caller that has records can declare people; nothing depends on it, because the service cannot know whether a caller has any.

```json
{
  "scope": "c-42",
  "people": [
    {"id": "42", "names": [{"given": "Mario", "family": "Rossi"}], "phones": ["+39 333 1234567"],
     "others": [{"label": "PLATE", "value": "AB123CD"}]},
    {"id": "57", "names": [{"text": "Elisabetta Rossi"}, {"text": "Betta"}]}
  ]
}
```

**The schema is part of the OpenAPI document of Pandokos**, the source of truth of its API (API-02), published with every
release. The caller translates its records into it; the service knows no format of its callers.

| Field of a person | Required | Content |
|---|---|---|
| `id` | yes | identifier in the caller's system; never personal data, never given to another person |
| `names` | no | full names and short forms, each as `{text}` or as `{given, family}` when the caller has them apart |
| `phones`, `emails`, `addresses`, `tax_codes`, `ibans` | no | lists of texts |
| `others` | no | any other value, searched as it is, with a label in capital letters that the model will see: it must not be personal data |

An unknown field is refused, with an error that names it: if it were ignored, the caller would believe protected a value that is not.
Made precise by the design of sprint 16.2 (2026-12-23): the error names the place, the path of the object that holds the field (`people[0]`), and not the field, because a field name can itself be a value (an object keyed by the names of people).

- **Before or after the messages.** Words already seen keep their tokens; the missing ones are created.
- **`register` works person by person**: it creates or replaces those in the call and leaves the others alone. Repeating it changes nothing.
- **`remove`** ends the declaration: the tokens still restore, the person is no longer written.
- **`erase`** deletes the words and values that no other declared person has, and retires the number of the person. A word shared with
  somebody never declared goes too: in doubt, erasing wins.
- **Two people with the same full name** are never told apart, and "Rossi" belongs to both without conflict.
- A name alone ("Mario") is that person only if the caller has declared it among the names: the assumption "same first name, same
  person" is still possible, but it is the caller's.

**Does the person help the model?** For "Mario Rossi" little: equal tokens already say it. It counts for "Betta", which no word links to
Elisabetta. X-4 confirms it: 44 of 44 with the person, 0 of 44 without.

### 4.2 Rules checked by an executable model

[vault_model.py](../../experiments/pseudonymization/vault_model.py) runs random sequences of protect, register, remove and erase and checks that:
an issued token always restores the same text; a number never changes meaning; nobody's name replaces another's; the same text gives the same tokens; the order of the calls does
not change which words share a token; an erased person leaves no word of their own; a token typed by a user never returns a value. The option for similar words changes at random during a sequence. 4,000 sequences break none,
and removing any of its eight rules breaks at least one. These become property tests of the product. Concurrency, retired scopes and texts already protected are not in the model.

**Two calls at once.** New entries are created in one transaction under a lock on the scope, after reading again. A unique constraint on (tenant, scope, kind, blind index) is the last defence.
Every declaration, similar word, removal and erasure is recorded with numbers and reason, never with values.

### Keys, erasure and backups

- **One key domain is enough.** A domain of today's `vault` already derives two subkeys, one for encryption
  and one for fingerprints, so (`pseudonymization`, `token-vault`) covers what PSN-04 describes as two.
- **Binding to the token.** Today the associated data takes a record UUID, not a token. The token is sealed
  together with the value and compared when opened; the kernel's format does not change.
- **Batches.** The present `Sealer` reads and unwraps the data key for each value. A request with twenty new
  names needs one unwrap: a batch operation is added to the kernel library.
- **The gateway role writes.** Creating tokens is the first tenant data that the gateway writes on the path of
  a call; it needs its own grants and an isolation test.
- **No data key per person.** The first integrator wanted one, so that destroying it would make a person
  unreadable in backups too. It would not: a backup holds the wrapped key as well, as
  [ADR 0068](../../docs/adr/0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md) found for
  tenants. Deleting the rows gives the same result with less machinery: immediate in the database, complete
  in backups when they expire or the old key is destroyed. The documentation says so.
- **Retention.** By default an entry lives until its scope is erased. A tenant can add a period of disuse;
  "last used" is written at most once a day, so that reading a token is not a write.

## 5. Finding personal data

### 5.1 Targets

Measured as **coverage**: a value counts as found only if all of it is replaced. "Rossi" left behind after
"Mario" is a miss.

| | Target | Notes |
|---|---|---|
| Structured kinds (e-mail, phone, tax code, IBAN, card) | recall ≥ 99% | first integrator's threshold |
| Names and addresses, first time seen | recall ≥ 95% | idem; reported apart for lower case, nicknames, names that are common words, foreign names |
| False positives | reported, not a threshold | they spoil the answer, not privacy; they decide between models that pass |

The threshold applies to the **lower end** of the 95% confidence interval, not to the measured value. With 500
cases a measured 95% means "between 93% and 97%", so each class needs about 1,000 cases.

**Hardware.** The reference server has **2 vCPU and 4 GB** of memory; the comfortable one 4 vCPU and 8 GB.
Pandokos, PostgreSQL and often the application live there too. Budget of the recognizer on the reference
server: at most **600 MB** of memory, **100 ms** at the 95th percentile for a chat message, **1 s** for 1,500
characters not seen before.

### S-6 — Four stages, the certain ones first

1. **Known values** of the scope: those already in the vault and those the caller registered (S-12). Search on
   whole words, ignoring case and accents, and with typing errors if the scope allows them (S-5). After the first time,
   a name no longer depends on the model. **A known word that is also an ordinary word needs a second sign**: a capital inside a
   sentence, another name beside it, a word that announces a name, or a low score of the recognizer. Otherwise, once Mrs Costa is known, "quanto costa?" would be
   hidden for ever. Words left for this reason are counted in the answer; a policy can ask to replace them always.
2. **Checked patterns**: e-mail, phone, Italian tax code, IBAN, cards, VAT number, with the checksum where it
   exists, and the tenant's custom patterns.
3. **Term lists** of the tenant.
4. **The recognizer**, for names and addresses only, corrected by rules and lists of names (S-11).

On overlap the earlier stage wins, and what remains uncovered of the later one is still replaced. Spans are
extended to whole words. The allow list is applied last, on exact whole values: PasteGuard matches parts of a
value and can uncover more than intended. A token already present in the text is not analysed again.

Made precise by the design of sprint 16.2 (2026-12-23): a finding that contains a known value takes it whole (an address found around a known word is one address), and the reverse; only when two overlap and neither contains the other does the earlier stage win, and what remains of the later one is replaced in that text and never searched for in later texts.

Made precise by the design of sprint 16.3 (2026-12-24): containment holds between any two stages; and "exact whole values" of the allow list means that a value wholly inside an allowed occurrence is left in clear, and that an allow value never uncovers a part of a value.

The size of stage 1 is bounded because it works inside a scope. Stages 1 to 3 are Go code in the binary and
work without the recognizer: an installation with one container and PostgreSQL stays complete.

### S-13 — Texts with JSON inside

What a model receives is full of JSON: results of tools, arguments, records inside a sentence. Measured on 400 invented documents and on
real calls of the first integrator:

- **The whole text is analysed, structure included.** It works better than each value alone, because keys give context.
- **Dates and times are not names.** They were the real damage: a word with a digit is no name, and the labels of the model for
  dates, times and ages do not count.
- **Escapes are decoded first**, in any text, because JSON is often cut or inside a sentence. In `"Ciao\nMario"` the service would otherwise read "nMario" and break the document
  by replacing it; `"Nicol\u00f2"` would not be read at all.
- **Only strings change**, keys included (children listed by name). A number to be replaced becomes a string, and is restored as a number.
- **A valid document stays valid**, with keys still distinct in each object, or the call is refused.
- **Restoring**: arguments of tools and answers declared as JSON are held until complete and rewritten as JSON; prose is not. Many serialisers, Go's included,
  write `<` as `\u003c`: it is decoded before looking for tokens.

**Open: dates of birth.** They are personal data and stay in clear, because they look like any other date and a token is useless to a model that must compute an age.
The first integrator will test sending the age in their place; for those written in a message, a pattern after words such as "nato il" is possible. Until then it is a documented limit.

Not guaranteed: XML, HTML, YAML and Markdown tables stay readable but not necessarily valid. A name inside an identifier or a file name
("rossi_mario.pdf") is not found. A schema that admits only fixed values or a format can refuse a token.

### S-14 — Where to intervene

**Two operations, and nothing else** (maintainer, 2026-12-23). A request going to the model is pseudonymized; the answer coming back is restored. A request holds everything:
instructions, context, memory, earlier turns, calls to tools and their results, the last message. No part has rules of its own.

The policy decides on what the first operation works, for the service accounts it is bound to (S-2):

| `analyse` | What is pseudonymized |
|---|---|
| `all` (default) | the whole request |
| `marked` | only the parts the application marks; the rest passes as it is, neither changed nor checked |

```text
<<pandokos:CODE:protect>> ... <<pandokos:CODE:end>>
```

- **Every text is marked in the same way**, earlier answers of the model and arguments of tools included: they come back restored, and the application marks them if they are to be protected.
- **What to protect is always the responsibility of the caller**: Pandokos offers a service and is an intermediary. What is public, such as the name and the phone of the practice, is left unmarked.
- **In `marked`, a call that marks nothing** and does not say so is refused, because it is more likely a mistake. In `all` no mark is expected and none is missing.
- **`CODE`** is random and declared in a field or a header. A marker without it is ordinary text, so a user cannot write one: it is the principle of the boundary in a MIME message. It may
  last as long as a conversation, because an application that keeps its history keeps the markers in it.
- Markers are removed before the text leaves. They are not nested; a pair opens and closes inside one text, and one not closed refuses the call.

An earlier version had exclusions by role and by tool, a marker to skip, a check of what was not marked and a separate treatment of what the model wrote. They are removed: each was an
exception without a need.

### S-7 — The recognizer is a separate, optional, stateless process

**Alternatives.** *Inside the binary, with a native inference library*: fast, but it needs cgo or a shared
library, and today's image is static and minimal. *Inside the binary, in pure Go*: tried, see below. *Beside
it*: a second container.

**Decision: beside it.** It receives texts and returns positions, kinds and scores. It has no database, no
keys and no tenant, and writes nothing. It is not a module and never calls the kernel, so the workload
identity of K-7 is not needed; Pandokos calls it on the loopback address or a private container network, and
over mutual TLS when it is on another host.

- **The contract** is small and versioned: a list of texts in, for each text a list of (start, end, kind,
  score) out, plus the name and digest of the model. Positions count Unicode characters; emoji are a test
  case, because PasteGuard and LiteLLM both had offset bugs there.
- **A different engine** is another container with the same contract: this is the pluggability asked for in
  section 3.
- **Published by us**: a second signed image that contains the model, with ONNX Runtime and no PyTorch.
- **Not on every call from scratch.** Applications resend the whole history each time. Results are cached in
  memory per piece of text, under a keyed hash with a random key of the process: positions only, never text.

### 5.2 Measurements

The corpus, the scripts and all the results are in
[experiments/pseudonymization](../../experiments/pseudonymization/README.md). Everything in it is invented and
made to be difficult: 42% of the messages in lower case, surnames alone or before the name, names that are
common words, typing errors. The figures below come from a part written before the rules and used only to
measure: 2,767 messages, 1,282 names, 999 addresses. A value counts only if fully covered.

| Recognizer | Names, alone | Names, with rules and lists | Addresses, with rules and lists | Memory |
|---|---|---|---|---|
| **Rizzo-PII, 8 bits, vocabulary cut** (chosen) | 87.4% | **95.7%** (at least 94.5%) | **98.4%** (at least 97.4%) | **352 MB** |
| `osiria/deberta-base-italian-uncased-ner`, 8 bits | 75.5% | 90.7% | 100% | 597 MB |
| `DeepMount00/Italian_NER_XXL_v2`, int8 | 78.3% | 87.4% | 98.9% | 263 MB |
| `OpenMed-PII-Italian-mSuperClinical-Large-279M` | 78.8% | 87.7% | 87.6% | not measured |

The spaCy model in use today was measured on another part of the corpus: 68% of names and 3% of addresses, in
1.2 GB.

- **Models trained for personal data in Italian lose names written in lower case**: most of them learnt from
  well written synthetic sentences. Rizzo-PII loses fewer than the others.
- **Lists of names give more than rules**: with Rizzo-PII, rules add one point and lists seven.
- **Compression costs nothing if only the weights are compressed.** The usual dynamic int8 conversion had made
  the DeBERTa lose 15 points.
- **Pure Go is too slow.** With `hugot` 0.9.1 an int8 model of the same family took 480 ms per message and 14 s
  for 1,500 characters, against 10 ms and 0.15 s for ONNX Runtime, on 2 vCPU.

**What they do not say.** The same person wrote the rules and the sentences used to measure them, and the lists
contain most of the names of the corpus. The share of difficult cases is not that of real traffic, so the
figures compare solutions and do not predict the coverage of an installation. Names in other alphabets were
not measured.

### S-11 — Rizzo-PII, reduced, with rules and lists of names

**Decision of the maintainer.** The recognizer is
[`rizzoaiacademy/rizzo-pii-0.3B`](https://huggingface.co/rizzoaiacademy/rizzo-pii-0.3B), a ModernBERT with 22 kinds
of personal data, used as published except for two conversions: weights in 8 bits, and a vocabulary cut from
256,000 to about 59,000 entries, those that Italian uses. No training of our own.

- **All its labels count as a hint of personal data** where a name is expected: a surname taken for a company is
  still covered.
- **Rules**: particles and apostrophes of surnames ("De Santis", "Dell'Olio"), words that announce a name
  ("sig.ra", "a nome di"), the parts of an address.
- **Lists**: 7,800 names and 76,300 surnames from open data of Italian municipalities and Wikidata. A name that
  is not also a common word is enough by itself; an ambiguous one ("Rosa", "Porta") needs a second sign: a weak
  score of the model, a capital, a surname beside it. Street directories are not needed: rules cover addresses.
- **Rules and lists are Go code and data in the module**, after the answer of the recognizer, which therefore
  also returns low scores. They stay the same if the engine changes, and work, with less, without one.
- **Long texts are divided** by the recognizer, in parts of about 400 characters with some overlap. A whole text
  of 1,500 characters makes memory rise to about 900 MB for a moment; divided, it stays at 352 MB.

**Licences.** The model is MIT, which allows commercial use, hosted or distributed, provided the copyright
notice goes with every copy. A service that only runs it gives no copy to anyone; the public image of S-7 does,
so it carries the notice. The authors trained it also on AI4Privacy and DeepMount data, which have their own
terms: these concern first of all who redistributes the data, which we do not. Municipal lists are CC BY 4.0,
one IODL 2.0, and must be credited in the product.

**Alternative, if a check of section 9 fails**: the DeBERTa above, MIT, with the same rules and lists.

## 6. Inside the gateway

### S-8 — What is analysed in a request

**Every text of the body is analysed unless it is known to be structure.** Listing the fields to analyse would
let through every new block type a provider adds.

| Part | Treatment |
|---|---|
| System and developer text, user text, **earlier answers of the assistant** | pseudonymized (in `marked`, where marked: S-14) |
| Tool results, and tool arguments in the history | idem (S-13) |
| Reasoning blocks, their signatures and encrypted content | never changed, in either direction: a signature must match |
| Names, identifiers, roles, types, tool definitions and schemas | not changed; documented |
| Images, audio, files | cannot be read: the call is **refused** unless the policy says otherwise |
| `previous_response_id`, `conversation` | refused for a protected account: the text is at the provider and its tokens are not in this call |
| `count_tokens` | protected like the others |
| `/v1/embeddings` | protected with a scope; refused without (S-4) |
| Batches and background answers | refused without a scope (S-4) |

Earlier answers matter most. The application received them restored, so they come back in clear; PasteGuard
sends them on in clear for two of its three formats.

Protection comes after authorization, limits and the credential, and before the body is prepared. Because
the same value has the same token, the beginning of the history stays identical from call to call and the
provider's prompt cache still works. One exception is accepted: a name recognised only at the fifth message
also changes the first four, once.

### S-9 — Restoring the answer

- **Streaming.** Restored event by event; only the end of a text that may be the start of a token is held, at
  most the length of the longest token, and it is released when its block ends, not when the stream does.
- **Tool arguments** arrive as pieces of JSON: values are restored with JSON escaping, so that a name with a
  quote or a new line does not break them. The sprint design chooses between restoring piece by piece and
  holding the whole argument, which is short.
- **State** is kept per block and per choice, because a stream can interleave several.
- **Altered or invented tokens** stay as they are, and the caller is told: an answer that is not a stream says in a header which tokens were not
  restored. Looking for their shape is not enough, because a user may have typed one. For a stream the sprint design settles where to say it.
- **What the model writes by itself is not analysed**: a value it invents was never in the vault.
- **Positions** that a provider reports in the text (citations, annotations) refer to the text with tokens:
  a documented limit.

Today the gateway forwards a stream while it only reads it. Changing its text is new work in every provider
family, and with S-8 the largest part of the epic's code.

### S-15 — Exporting the text of protected calls

**The question.** An application that sees only real values can no longer keep traces without them. The gateway is the one place that has
the text exactly as the model saw it.

**Decision of the maintainer**: Pandokos can export the text of a call over OTLP, **only if the service account is protected**. An account that is
not protected never exports text.

- **The condition is the protection given, not the setting alone**: a call exempted by its model exports no text. What the caller left unmarked is exported as the model saw it, in clear.
- **What is exported** is the request as sent to the provider and the answer *before* it is restored. Images, files and reasoning blocks are left out.
- **Off by default**, enabled explicitly and audited, towards a destination of its own: this is data of the tenant and does not go to the telemetry of who
  operates Pandokos. The destination follows the same address checks as the other outgoing calls.
- **One trace.** The spans join the trace of the caller (`traceparent`), which keeps its own steps without text.
- **It never delays or stops a call**: if the destination is down, the text is lost.
- **Limit**: a name the recognizer missed is in clear in the trace too, as it is at the provider. Retention and access remain a duty of the destination.

This changes [ADR 0015](../../docs/adr/0015-observability.md) ("no content, and no setting enables it") and
[ADR 0055](../../docs/adr/0055-operational-telemetry-holds-no-tenant-data.md): both stay as they are for operational telemetry, and a new ADR adds this second channel.

## 7. The direct API

### S-10 — Operations

| Operation | What it does | Permission |
|---|---|---|
| protect | texts and scope in; texts with tokens out, same number and order, with counts and similar words applied | protect |
| restore | texts with tokens and scope in; real values out, with the list of what was not restored. On request it refuses instead of restoring in part | restore |
| check | says which tokens are unknown, incomplete or nearly right, without revealing any value | protect |
| register, remove | declare people and end a declaration (S-12); optional | protect |
| erase, retire | erase a scope, a person or a value; retire a scope into another | manage |

**A text is restored once.** A value may itself look like a token, if a user typed it; restoring the result again would replace it.

Restoring is audited once per call, with the tokens. The audit log of a tenant is written under a lock (ADR
0065) and an agent restores several times per turn, so the load is measured in 16.2 before the rule is
confirmed. Protecting is counted, not audited.

### Which path for the first integrator

**The gateway** (maintainer, 2026-12-23; an earlier version of this document proposed the direct API). It already calls its models through Pandokos.

| | Gateway | Direct API |
|---|---|---|
| A text that the application forgets to protect | protected all the same in `all`; in clear in `marked` | leaves in clear |
| Work in the application | names the scope and, in `marked`, marks | protects, restores and corrects at each step |
| Traces | with tokens, exported by Pandokos (S-15) | with tokens, by itself |
| Stored history of the agent | real values | tokens |

The history is the price. It is accepted because the messages and the memory it comes from are already in clear in the same application.

What it still uses of the direct API: `register` for the people it knows, `retire` and `erase` when its contacts are merged or deleted. **These need permissions apart from
restoring**, which it does not need.

**The direct API is built all the same**: it serves agents that must never hold real values, data stored outside a call to a model, and other uses not known today.

## 8. What others do

Read on 2026-12-22; nothing was run. "Docs" means not verified in code.

| | Detection | Tokens | Restores | If detection fails | What to take or avoid |
|---|---|---|---|---|---|
| [PasteGuard](https://github.com/sgasser/pasteguard) 0.12, Apache-2.0 | patterns with checksums, then GLiNER in a separate service; Presidio was dropped in June 2026 | `[[PERSON_1]]`, numbered per request | yes, streaming and tool arguments | refuses | **Take** the two layers, the small detector contract, the refusal, the layout of its accuracy tests. **Avoid** skipping assistant text, exact-string identity, one model behind a lock |
| LiteLLM 1.116, MIT for this part | external Presidio; a generic HTTP contract in beta | `<PERSON_1>`, per request, in memory | yes, with open defects on Anthropic streams and tool arguments | mostly refuses, some paths continue | **Take** the generic contract as a model for ours. **Avoid** numbers that change between calls |
| Bifrost 2.9 | enterprise only: patterns, Presidio, cloud services (docs) | `[EMAIL-1]` (docs) | only in its logs, not to the caller (docs) | continues by default (docs) | rules by key and team |
| Kong AI Gateway | enterprise only: separate service, Italian available (docs) | placeholder or synthetic (docs) | optional (docs) | not verified | confirms the separate process |

In what was read, none keeps the same token across calls in an encrypted, erasable vault. None is a good base
for this module: PasteGuard, the closest, is a TypeScript proxy whose tokens live for one request, with no tenants, 12 Italian test
cases and no Italian tax code. Its licence lets us reuse test cases with attribution.

## 9. Experiments

They need nothing from epic 15 and can start now. The code and the generated corpus live in a nested module
or directory of their own, outside the product.

| # | Question | How | Done when | Needed by |
|---|---|---|---|---|
| X-1 | Do we have a corpus that resembles real messages? | **Mostly done**: 8,310 invented messages and 480 dialogues. Left: long texts, texts with medicines and diseases in quantity, names in other alphabets | a sample has been checked apart from the rules (amended on 2026-12-23: no second person is available) | 16.1 |
| X-2 | Which recognizer? | **Done**: S-11 | names reach 95% at the lower end of the interval too, on messages written apart from the rules (amended as X-1) | 16.1 |
| X-3 | Does it fit the small server? | **Partly done**: memory and time of the model alone, on 2 vCPU. Left: in its container beside PostgreSQL and Pandokos; histories of 1, 10 and 50 messages; 1, 4 and 8 calls at once; whether dividing long texts loses names | within the budget, with the maximum useful load written down | 16.1 |
| X-4 | Do models understand and copy the tokens? | **Done on two models** (S-5). Tool calls, long histories, gender and the new count too. Left: the count on the product (16.5) | altered tokens under 0.5% in at least 600 answers for the chosen shape; people understood no worse than with one token per form | 16.2 |
| X-5 | Can streams be rewritten? | A prototype on recorded streams of both families, cut at every byte, with interleaved blocks and tool arguments | the restored stream equals the restored whole answer at every cut | 16.4 |
| X-6 | How many errors can `similar_words` recover, and at what price? | **Done** on invented scopes: S-5. Left: foreign names | the share of names exchanged by mistake is known for foreign names too | 16.2 |

### 9.1 The extract from the current service

An extract is very useful, **above all of the cases that went wrong**: they give the kinds of errors that a
generator does not imagine. 100 to 200 chosen messages are worth more than thousands taken at random. For each:
the text with every real value replaced by an invented one *of the same form* (lower case stays lower case, a
nickname stays a nickname, the same typing errors), the expected values, what the service had marked, and the
kind of error.

Two cautions. The replacement cannot rely on the current service, because the values it missed are exactly
those that would stay in clear: a person must read each message. And removing names does not make a health
story anonymous: details that identify someone are changed too. The extract is prepared where the data is, and
does not enter this public repository; from it we write new sentences, which do. The first integrator's own
design makes the use of its logs subject to a legal check, which comes first.

## 10. Plan

The recognizer moves from third to first: the project puts the riskiest sprint first, and what it needs
changes the installation.

| Sprint | Content | Before |
|---|---|---|
| **16.1 The recognizer** | X-1, X-2 and X-3; the contract, the image, the rules and lists of S-11, its limits and its canary tests | part of 16.3 |
| **16.2 Vault and direct API** | X-4 and X-6; vault by scope, tokens per word, `restore`, `similar_words`; register, remove, erase, retire; protect, restore, check, with JSON (S-13); batch sealing in the kernel | 16.1 |
| **16.3 Detection and policies** | the four stages, checked patterns, the tenant's terms; policies and their binding to accounts; refusal rules | 16.2 and 16.3 |
| **16.4 Inside the gateway** | X-5; the port, the analysis of requests and the restoration of answers for both families; the report of tokens not restored; the cache of results; the export of S-15 | 16.4 |
| **16.5 Lifecycle and proof** | export, deletion and move; provider SDK tests; documentation of measured limits | 16.5 |

**The first integrator needs 16.4**, which can no longer be moved to a later release. If the epic proves too large, tokens for one call can wait, because this
integrator always names a scope. **Markers inside a text and `similar_words` cannot**: it needs both from the start (maintainer, 2026-12-23). `similar_words` is part of 16.2, with the vault,
after X-6 is completed on foreign names. Markers, and with them the mode `marked`, come with 16.4: in the direct API a caller sends only the
texts it wants protected. Router mode, after 1.0, reuses the port and the module; only the search for text in a body is
rewritten.

## 11. Changes to the requirements, once accepted

| ID | Change |
|---|---|
| PSN-02 | Policies with an allow list; bound to service accounts, with a tenant default and exemptions for accounts and models; the caller cannot weaken one |
| PSN-04 | The vault belongs to a scope; tokens are numbers, unique in the scope and never reused; without a scope tokens live for one call and nothing is stored |
| PSN-05 | Restoration limited to the scope; what is not restored is listed; `check`, `register`, `remove`, `retire`; `normalized` or `exact` |
| PSN-06 | One query to the vault only when there is a scope |
| PSN-10, PSN-11 | Export and stated limits follow PSN-04: without a scope the provider sees no stable token |
| PSN-07 | The gateway restores only the tokens issued for the call; tool arguments included |
| PSN-08 | A person is erased by erasing a scope, or one declared person in it |
| PSN-12 | The thresholds and the hardware budget of 5.1; the recognizer is optional and separate |
| PSN-13 (new) | A call that needs protection and cannot have it is refused; nothing is forwarded |
| PSN-14 (new) | Values already known to a scope are found without the recognizer |
| PSN-15 (new) | Content that cannot be analysed is refused unless the policy allows it |
| PSN-16 (new) | Valid JSON stays valid after protection and after restoration |
| PSN-17 (new) | The policy of a service account says whether everything is analysed or only what the application marks; what is not analysed passes unchanged and unchecked |
| PSN-18 (new) | The text of a call is exported only for protected accounts, with tokens, when enabled, to a destination of the tenant or its organization |

## 12. Risks

- **The thresholds are not met on real messages.** Seen in 16.1, before anything else is built; known values
  reduce the damage; more rules and, last, further training of the chosen model are the way out.
- **False positives change the meaning.** A disease or a medicine taken for a name spoils the answer: "Coombs",
  in "test di Coombs", was marked in the first trial. The corpus has a class for them.
- **Cost on long histories.** The cache covers repetition, not the first call of a long conversation. The
  chosen model takes 0.8 s for 1,500 characters on 2 vCPU, so about 8 s for 15,000, extrapolated: too much for a
  chat, unless each message is analysed when it arrives. X-3 measures it.
- **What stays unsafe by nature**: names the recognizer misses, in lower case above all; names inside identifiers; a similar word exchanged,
  whose old text keeps the wrong name; a signed reasoning block when an application without a scope rewrites its history.
- **The vault is a collection of personal data.** Encryption, scopes, erasure and canary tests answer it; the
  threat model is extended in epic 10.
- **Health and other sensitive content still reaches the provider.** The module hides who, not what. Whether
  that is enough is a legal question for each tenant.

## 13. For the maintainer to confirm

1. **S-4**, no vault without a scope: **accepted on 2026-12-22**. It reopens K-12 (P-9 in KM), to be amended there.
2. **S-3 and S-8**, refusal as the only behaviour, attachments included: **accepted on 2026-12-23**, only for accounts with protection enabled.
3. **The first integrator uses the gateway**, and the direct API is built all the same: **accepted on 2026-12-23**. So is **S-15**, for protected accounts only.
4. **S-7**, a second container, needed only for names and addresses: **accepted on 2026-12-23**.
5. **The new order of the sprints**, with 16.4 needed in the first release: **accepted on 2026-12-23**.
6. **The budget of 5.1**: 600 MB, 100 ms for a chat message and 1 s for 1,500 new characters, on 2 vCPU / 4 GB: **accepted on 2026-12-23**.
7. **S-5**: the defaults (`normalized`, similar words off): **accepted on 2026-12-23**. Similar words are in the first release, because the first integrator turns
   them on from the start.
8. **S-14**: in `marked`, a call that marks nothing is refused, and what is not marked is not checked: **accepted on 2026-12-23**. The first integrator uses `marked`, with markers inside its texts, so they are in the first
   release.
9. **S-5 and S-12**: the person appears in the text, **accepted on 2026-12-23** after X-4. Spaces next to the brackets are accepted; `<PERSON_n>` alone is not restored and is reported, like every other altered token.
   People, first names and surnames share one counter: **accepted on 2026-12-23** after the second part of X-4.
