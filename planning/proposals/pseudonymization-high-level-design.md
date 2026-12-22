---
title: Pseudonymization — requirements, high-level design and experiments
status: proposed
date: 2026-12-22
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
identifier (`S-1`, `S-2`, …). They are proposals until the maintainer accepts them. **The
model that recognises names and addresses has been chosen by the maintainer** after the measurements of
section 5.2: Rizzo-PII, reduced (S-11). Section 9 lists what is still to be measured.

Words used throughout: a **token** is the substitute of a value (`[EMAIL_K7Q2]`); a **scope** is the
person or matter inside a tenant that a set of tokens belongs to (S-4); the **recognizer** is the
statistical component that finds names and addresses; to **protect** is to replace values with tokens
and to **restore** is the reverse. The module pseudonymizes; it does not anonymize (GDPR, article 4(5)).

## 1. Summary

1. **The dependency.** `llm-gateway` keeps a port of its own, `Pseudonymizer`, connected in process. No
   configurable "anonymization endpoint" (S-1). The part that must be replaceable is the recognizer, and
   that is where the network contract goes (S-7).
2. **The switch.** A tenant's policy says which service accounts are protected. The gateway asks for
   every call and refuses the call when protection is required and cannot be given (S-2, S-3).
3. **The vault** of KM stays, with one addition: an optional scope (S-4). Without it a person cannot be
   erased, and a guessed token could give back another person's value.
4. **Finding personal data** is the largest risk. Four stages, from the most certain to the least: values
   already known, checked patterns, term lists, the recognizer (S-6).
5. **The recognizer runs beside Pandokos**, as an optional, stateless process. In pure Go the same model
   was about 45 times slower (section 5.2).
6. **The recognizer is Rizzo-PII with a reduced vocabulary, with rules and lists of Italian names around it**
   (S-11). On an invented and difficult corpus it covers 95.7% of names and 98.4% of addresses in 352 MB of
   memory. The target for names is missed by half a point at the lower end of the interval.
7. **Each word of a name has its token**, and the service never joins two people (S-5). Tolerance to typing errors is
   an option; a register of known people is optional too (S-12).
8. **The first integrator uses the direct API**, not the protection inside the gateway (section 7).
9. **The order of the sprints changes**: the recognizer comes first, because it can stop the epic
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
| Unknown tokens are only "left untouched" | A program that talks to people must know, so as not to send `[NAME_X]` to a customer | S-10 |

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
configured. The null implementation of the port is only for a binary without the module, and such a binary
refuses to start if policies exist in the database.

This follows OPS-11 for credentials. LiteLLM and Bifrost both have paths that continue in clear (section 8).

## 4. The token vault

KM, section 9.3 stands: random tokens, a blind index, encrypted values. The additions follow.

### S-4 — An optional scope

**The disagreement.** KM gives a value one token in the whole tenant. The first integrator needs one set of
tokens per contact. Both are right for their use, so the vault key becomes (tenant, **scope**, kind, blind
index), where the scope is an opaque identifier chosen by the caller and may be absent.

| | Tenant-wide (no scope) | With a scope |
|---|---|---|
| Same token across calls | yes, for the whole tenant | yes, for that person |
| What the provider can link | the same "Marco" across all customers | nothing across customers |
| Erase one person | only value by value; a value shared by two people goes for both | delete the scope |
| Similar words and known people (S-5, S-12) | no: too many values, too many namesakes | yes: a few values |
| Token of another person written by a user | see the rule below | not restored |

The caller gives the scope in a field of the direct API or, through the gateway, in a dedicated header that
is not forwarded, logged or put in the usage record. It must not be personal data: a record identifier,
never a phone number. A policy can require it.

**Tokens stay unique in the whole tenant**, whatever the scope. Merging two people is then moving rows:
nothing is renumbered, tokens already in a history remain valid, and when both scopes hold the same value the
older token is the one given from then on while the other still restores. The first integrator had planned a
renumbering and a temporary table for messages in flight; neither is needed.

**What may be restored.** A short token can be guessed or copied by a user of the application. So the gateway
restores **only the tokens it issued for that call**, never one that was already in the input, and the direct
API restores only tokens of the scope named in the request.

### S-5 — One token for each word of a name

**The service never decides that two names are the same person.** Each word of a name has its token, so the
model sees what a reader of the conversation would see and draws its own conclusions:

| Written | The model receives |
|---|---|
| Sono Mario Rossi | Sono `[NAME_K7Q2]` `[NAME_M4T9]` |
| Mario arriva alle 5 | `[NAME_K7Q2]` arriva alle 5 |
| Viene anche Mario Bianchi | Viene anche `[NAME_K7Q2]` `[NAME_X3B8]` |

The current service assumed that the same first name is the same person, and later messages changed what an
earlier token restored: "Mario Rossi" came back as "Mario Bianchi". Here a surname cannot move to another person.
A particle or an apostrophe belongs to the word that follows ("De Santis", "D'Angelo"). Other kinds keep one
token for the whole value, normalised (`333 123 4567` and `+39 3331234567` are one).

The price: the provider sees that two people share a name or a surname, without knowing which.

**Two options**, set when a scope is created and fixed for its life, because tokens already issued depend on them:

| Option | Values | Meaning |
|---|---|---|
| `restore` | `normalized` (default) | names come back well written: "mario rossi" as "Mario Rossi", "d'angelo" as "D'Angelo" |
| | `exact` | names come back as they were written, for programs that store data and restore it (use case E) |
| `similar_words` | `off` (default), `on` | whether a word similar to a known one is related to it |

`similar_words: on` with `restore: exact` is refused: the first gives one token to several spellings, the second
must return each of them. Without a scope `similar_words` is always off: among all the names of a tenant nearly every word has a
similar one.

**Similar words**, with the option on:

- **A typing error gets the token of the right word.** A word is an error if it is in no list of names, is not an
  ordinary word, and exactly one word of the scope is one slip away (a letter changed, missing, added, or two
  exchanged). It works in both orders: if "Enrcio" comes first and "Enrico" later, they share the token.
- **A short form gets a linked token.** "Betta" is another word, not a wrong "Elisabetta", and may be another
  person: it receives `[NAME_P5W3.2]` beside `[NAME_P5W3]` and always restores "Betta". The pairs come from a list
  in the module; if two known names fit, there is no link.
- **In doubt, a new token.** "Maria" is never an error for "Mario".

Measured on 20,000 invented scopes: 91% of one-letter errors recovered; the word of another person taken for
an error never, if it is in the lists, and in 0.06% of cases if it is not. In that case a wrong name is
restored, which is why the option is off by default.

**The text that a token restores** is, in `normalized`, the best spelling known: the one registered (S-12), else
the one in the lists, else the first seen. **A token never changes; the spelling it restores can only be corrected.** In
`exact`, spellings that differ only in capitals or accents are linked tokens, `.2`, `.3`, each with its text.

In the vault a token can therefore have several blind indexes, one for each spelling. Comparing similar words
needs the values of the scope in clear, in memory, for the time of the call; a scope holds few.

Realistic fake names in place of tokens are excluded: a reader cannot tell them from real data.

**What is known about models and tokens.** The first integrator has measured it with one model, 30 runs for each of
two shapes, on conversations with a name, two e-mail addresses and a phone. **No token was altered or exchanged in either.** In the case where the
answer had to repeat phone and address, the model did so 10 times out of 10 with a numbered token
(`<EMAIL_1>`) and 5 out of 10 with a code of eight characters (`<EMAIL_1a2b3c4d>`), where it wrote "the address
you gave us". A small sample, but it speaks for short tokens, and the random codes of this design must be
compared with numbers.

**Not yet verified**: one token per word, the suffix `.2`, other models. X-4 measures them before 16.2 freezes the
shape; if the suffix confuses the models, a short form becomes a word like any other.

### S-12 — An optional register of known people

A caller that has records can declare them; one that has none loses nothing but certainty. The service cannot
know which of the two it is talking to, so nothing depends on the register.

```json
{
  "scope": "c-42",
  "people": [
    {"id": "42", "names": ["Mario Rossi"], "phones": ["+39 333 1234567"],
     "others": [{"label": "PLATE", "value": "AB123CD"}]},
    {"id": "57", "names": ["Elisabetta Rossi", "Betta"]}
  ]
}
```

**The schema is part of the OpenAPI document of Pandokos**, which is the source of truth of its API (API-02) and is
published with every release. A caller reads it there or generates its client from it.

| Field of a person | Required | Content |
|---|---|---|
| `id` | yes | identifier in the caller's system; never a name, a phone or an address |
| `names` | no | full names, and short forms if known |
| `phones`, `emails`, `addresses`, `tax_codes`, `ibans` | no | lists of texts |
| `others` | no | any other value, with a label chosen by the caller |

The name of the field says what the value is, so the service has nothing to recognise. The fixed fields are the
kinds it treats in a way of their own (words of a name, forms of a phone number). `others` is for all the rest:
the value is searched as it is, ignoring case, and its token carries the label, `[PLATE_K7Q2]`. The label is
visible to the model, so it must not be personal data: capital letters, digits and underscores, never the label
of a fixed kind. A plate that nobody declared is found only by a custom pattern of the tenant (S-6). **An unknown field is refused**, with
an error that names it: if it were ignored, the caller would believe protected a value that is not. New
fields can be added without breaking who does not use them.

An **entity**, here a person, is a set of tokens with an identifier of the caller. **Tokens belong to words, not to entities**:
"Rossi" is one token, part of both. This is what makes the order irrelevant:

- **Records first.** The tokens are created at once. In the messages that follow, known words are found by
  search and the recognizer looks for the rest.
- **Messages first.** Words already have tokens, without an entity. The registration finds them by blind index,
  creates only those that are missing, and corrects the spelling if needed. No token changes.

Sending an entity again with the same `id` replaces it. An entity serves to find values without the recognizer,
to fix their spelling, to tell the caller whose a token may be, and to erase a person: a word goes only if no
other entity uses it.

**To be decided by X-4: whether the model sees the person.** If it does not, the entity serves little and the
register can become a plain list of known values. The candidate shape keeps the words and adds the person,
`<PERSON_1:NAME_1 NAME_2>`, only when the text is exactly a name declared for one person. The words are the tokens
already issued before the registration, `<NAME_1> <NAME_2>`, so old messages stay readable and restorable. A bare
"Mario" stays `<NAME_1>`, unless the caller has declared it among the names of one person.

The caller translates its records into this document. The service knows no format of its callers and holds no
mapping.
Relations between people ("daughter of") are not stored for now: they are personal data that nothing in the
service would read.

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
   a name no longer depends on the model.
2. **Checked patterns**: e-mail, phone, Italian tax code, IBAN, cards, VAT number, with the checksum where it
   exists, and the tenant's custom patterns.
3. **Term lists** of the tenant.
4. **The recognizer**, for names and addresses only, corrected by rules and lists of names (S-11).

On overlap the earlier stage wins, and what remains uncovered of the later one is still replaced. Spans are
extended to whole words. The allow list is applied last, on exact whole values: PasteGuard matches parts of a
value and can uncover more than intended. A token already present in the text is not analysed again.

The size of stage 1 is bounded because it works inside a scope. Stages 1 to 3 are Go code in the binary and
work without the recognizer: an installation with one container and PostgreSQL stays complete.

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
terms: these concern first of all who redistributes the data, which we do not. Municipal lists are CC BY 4.0
and must be credited in the product.

**Alternative, if a check of section 9 fails**: the DeBERTa above, MIT, with the same rules and lists.

## 6. Inside the gateway

### S-8 — What is analysed in a request

**Every text of the body is analysed unless it is known to be structure.** Listing the fields to analyse would
let through every new block type a provider adds.

| Part | Treatment |
|---|---|
| System and developer text, user text, **earlier answers of the assistant** | protected |
| Tool results, and tool arguments in the history | protected; JSON is parsed and its string values protected, keys kept |
| Reasoning blocks, their signatures and encrypted content | never changed, in either direction: a signature must match |
| Names, identifiers, roles, types, tool definitions and schemas | not changed; documented |
| Images, audio, files | cannot be read: the call is **refused** unless the policy says otherwise |
| `previous_response_id`, `conversation` | refused for a protected account: the text is at the provider and its tokens are not in this call |
| `/v1/embeddings`, `count_tokens` | protected like the others; an embedding has nothing to restore |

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
- **Altered tokens** stay as they are. The gateway counts them, and an application that must not show them
  uses the direct API.
- **What the model writes by itself is not analysed**: a value it invents was never in the vault.
- **Positions** that a provider reports in the text (citations, annotations) refer to the text with tokens:
  a documented limit.

Today the gateway forwards a stream while it only reads it. Changing its text is new work in every provider
family, and with S-8 the largest part of the epic's code.

## 7. The direct API

### S-10 — Operations

| Operation | What it does | Permission |
|---|---|---|
| protect | texts and scope in; texts with tokens out, same number and order, in one call | protect |
| restore | texts with tokens and scope in; real values out, with the list of unknown tokens. On request it refuses instead of restoring in part | restore |
| check | says which tokens of a text are unknown, without revealing any value | protect |
| register | declares the known people of a scope, before or after their messages (S-12); optional | protect |
| merge, erase | joins two scopes; erases a scope or a single value | manage |

Restoring is audited once per call, with the tokens. The audit log of a tenant is written under a lock (ADR
0065) and an agent restores several times per turn, so the load is measured in 16.2 before the rule is
confirmed. Protecting is counted, not audited.

### Which path for the first integrator

**The direct API**, for four reasons read in its design. Its agent must never hold real values, because its
history and traces are stored with tokens. It protects only what concerns the contact, not the tenant's
instructions and public information. It must correct a token the model got wrong *before* anything is
restored, hence `check`. And it analyses only the new texts of a turn, not the whole history. If it also calls
models through `llm-gateway`, its service account is exempted from the policy.

What it gains: no vault, keys, rotation or recognizer of its own. What it accepts: the token shape is the
product's, and the module becomes a dependency of every turn, which its design already foresees.

The gateway path (use case A) serves the other applications and stays in the epic. It is the path that makes
pseudonymization usable by a program that cannot be changed.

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
| X-1 | Do we have a corpus that resembles real messages? | **Mostly done**: 8,310 invented messages and 480 dialogues. Left: long texts, texts with medicines and diseases in quantity, names in other alphabets | a second person has checked a sample | 16.1 |
| X-2 | Which recognizer? | **Done**: S-11 | names reach 95% at the lower end of the interval too, on messages not written by the author of the rules | 16.1 |
| X-3 | Does it fit the small server? | **Partly done**: memory and time of the model alone, on 2 vCPU. Left: in its container beside PostgreSQL and Pandokos; histories of 1, 10 and 50 messages; 1, 4 and 8 calls at once; whether dividing long texts loses names | within the budget, with the maximum useful load written down | 16.1 |
| X-4 | Do models understand and copy the tokens? | **Partly done** by the first integrator, for whole values and one model (S-5). Left (`models.py`): real names, words only, words with the person (S-12), and names told apart from surnames; then random codes against numbers; one token per word against one per whole name; with and without `.2`; two lengths; on the providers in use: who is who in the dialogues of X-1, answers, tool arguments, long conversations, Italian agreement of gender | altered tokens under 0.5% for the chosen shape, or a short instruction that gets there; people understood no worse than with one token per whole name | 16.2 |
| X-5 | Can streams be rewritten? | A prototype on recorded streams of both families, cut at every byte, with interleaved blocks and tool arguments | the restored stream equals the restored whole answer at every cut | 16.4 |
| X-6 | How many errors can `similar_words` recover? | **Done** on invented scopes: S-5. Left: foreign names, and short forms missing from the list | the share of names exchanged by mistake is known for foreign names too | 16.2 |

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
| **16.1 The recognizer** | X-1, X-2 and X-3; the contract, the image, its limits and its canary tests | part of 16.3 |
| **16.2 Vault and direct API** | X-4 and X-6; vault with scope, tokens per word, the two options, register, merge, erase; protect, restore, check; batch sealing in the kernel | 16.1 |
| **16.3 Detection and policies** | the four stages, checked patterns, lists; policies and their binding to accounts; refusal rules | 16.2 and 16.3 |
| **16.4 Inside the gateway** | X-5; the port, the analysis of requests and the restoration of answers for both families; the cache of results | 16.4 |
| **16.5 Lifecycle and proof** | export, deletion and move; provider SDK tests; documentation of measured limits | 16.5 |

After 16.3 the first integrator has all it needs; 16.4 can be moved to a later release if the epic proves too
large. Router mode, after 1.0, reuses the port and the module; only the search for text in a body is
rewritten.

## 11. Changes to the requirements, once accepted

| ID | Change |
|---|---|
| PSN-02 | Policies with an allow list; bound to service accounts, with a tenant default and exemptions for accounts and models; the caller cannot weaken one |
| PSN-04 | An optional scope in the key of the vault; tokens unique in the tenant; one key domain |
| PSN-05 | Restoration limited to the scope; unknown tokens listed; `check`, `register`, `merge`; `normalized` or `exact` |
| PSN-07 | The gateway restores only the tokens issued for the call; tool arguments included |
| PSN-08 | A person is erased by erasing a scope, or one entity in it |
| PSN-12 | The thresholds and the hardware budget of 5.1; the recognizer is optional and separate |
| PSN-13 (new) | A call that needs protection and cannot have it is refused; nothing is forwarded |
| PSN-14 (new) | Values already known to a scope are found without the recognizer |
| PSN-15 (new) | Content that cannot be analysed is refused unless the policy allows it |

## 12. Risks

- **The thresholds are not met on real messages.** Seen in 16.1, before anything else is built; known values
  reduce the damage; more rules and, last, further training of the chosen model are the way out.
- **False positives change the meaning.** A disease or a medicine taken for a name spoils the answer: "Coombs",
  in "test di Coombs", was marked in the first trial. The corpus has a class for them.
- **Cost on long histories.** The cache covers repetition, not the first call of a long conversation. The
  chosen model takes 0.8 s for 1,500 characters on 2 vCPU, so about 8 s for 15,000, extrapolated: too much for a
  chat, unless each message is analysed when it arrives. X-3 measures it.
- **The vault is a collection of personal data.** Encryption, scopes, erasure and canary tests answer it; the
  threat model is extended in epic 10.
- **Health and other sensitive content still reaches the provider.** The module hides who, not what. Whether
  that is enough is a legal question for each tenant.

## 13. For the maintainer to confirm

1. **S-4**, the optional scope: it changes a decision accepted in KM (K-12).
2. **S-3 and S-8**, refusal as the only behaviour, attachments included.
3. **The first integrator uses the direct API** (section 7), and Pandokos replaces the service it had planned
   to build.
4. **S-7**, a second container, needed only for names and addresses.
5. **The new order of the sprints**, and 16.4 as the first item to move if the release is too large.
6. **The budget of 5.1**: 600 MB and 100 ms on 2 vCPU / 4 GB.
7. **S-5**, the defaults (`normalized`, similar words off) and a linked token for short forms; **S-12**, no relations
   between people.
