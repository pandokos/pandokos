# Pseudonymization

The `pseudonymization` module replaces personal values in texts with tokens, such as `<NAME_1>` or `<PHONE_1>`, and puts
the values back later, for a caller that may see them. A program sends its texts to the administration API, gets them
back with tokens, sends those wherever it needs, and restores the answer. The gateway does the same by itself for the
model calls of an account with a [policy](#14-policies): see [protected model calls](protected-calls.md). Who writes an
application starts from the [integration guide](pseudonymization-integration.md). From release v0.7
([ADR 0103](../adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md)). **Release 1.0 reads no
policy, stored value or token of release 0.x**: they are removed before the upgrade ([upgrade guide](upgrade.md#pseudonymization-data-of-0x)).

**Pseudonymized data is still personal data** (GDPR, article 4(5)). The module lowers the risk. It does not guarantee
that no personal data is sent, and it does not remove any obligation.

## 1. What it does, and what it does not protect from

It does:

- keep a **vault**: the link between each token and its value, sealed with the tenant's data key;
- give a value the same token in every call of one [scope](#2-scopes);
- restore tokens, only for a caller with the permission to restore;
- erase a person, a value or a whole scope.

It does **not**:

- **find everything.** It finds values the scope already knows and values you declare ([people](#6-declared-people)),
  what your own expressions and terms describe, and, through the [recognizer](recognizer.md), the kinds that a
  [policy](#14-policies) lists. **Pandokos itself holds no list, rule or format that finds personal data.** Without a
  recognizer nothing new is found, also no e-mail address and no card number. Without a policy nothing new is found
  either. A value the recognizer misses stays in clear: see its [coverage](recognizer.md#coverage-and-resources). A
  kind the policy does not list is not looked for, so a date of birth stays in clear unless `date` is listed;
- **act on model calls without a policy.** The gateway protects the calls of an account that has one
  ([protected model calls](protected-calls.md)); the others pass as they are;
- **hide anything from the installation.** The administration and gateway processes read and open the vault and send
  your texts to the recognizer. Whoever runs Pandokos, its database and its key can read the values;
- **separate your programs from one another.** A scope is not an access control. Every account of the tenant with the
  permission can name any scope;
- **hide from an account that may protect whether a scope holds a value it can guess.** A value keeps its token, so a
  caller with `pseudonymization:protect` that sends guesses under no policy learns which of them the scope already
  holds, and that call writes no audit row;
- **keep a text safe on its way.** Requests and answers hold the texts in clear: use TLS;
- **recognise a value inside an identifier**, such as a name in a file name ("rossi_mario.pdf");
- **find a word of a name that you declared as one text.** "Paolo De Luca" given as `text` is found whole: without a
  recognizer "Paolo" alone stays in clear. Declare `given` and `family` ([declared people](#6-declared-people));
- **find a misspelled name without a recognizer** and a language with lists of names ([similar words](#7-similar-words));
- **replace a declared name wherever it stands**, when a recognizer is configured: a nickname that is also an ordinary
  word can be judged not a name and stay in clear ([names the scope knows](#names-the-scope-already-knows));
- **check the form of what you declare.** A note declared as a phone is looked for with the note.

## 2. Scopes

A **scope** is a name that you choose, for example one for each contact or each case. Inside it a value keeps its token
from one call to the next. The same value has unrelated tokens in two scopes.

A scope name is 1 to 128 characters: letters, digits, `.`, `_`, `:` and `-`, starting with a letter or a digit.

**Put no personal data in a scope name**, nor in the identifier of a person or in a label. While in use they are kept in
clear in the database. Use an identifier of your own system (`contact-2041`), never a name, a phone or an e-mail
address. The allowed characters are a guard, not a proof.

A scope is created by the first call that writes something in it: `protect` that finds a new value, `register` or
`configure`. A call that is refused creates nothing. `restore` and `check` on a scope that does not exist answer as for
an empty one: every token is unknown. `describe`, `remove`, `erase` and `retire` answer `404 not_found`.

## 3. Setting it up

- **The administration role does the work of the direct API.** The twenty-three operations are part of the administration
  API, under `/v1/tenants/{tenant}/pseudonymization`. The gateway role reads and writes the vault only to protect model
  calls.
- **For protected model calls** the gateway process needs the recognizer too, when a policy lists a kind.
- **The recognizer** must be configured for a process to find anything new
  (`pseudonymization.recognizer.address`, [recognizer guide](recognizer.md)). With the Helm chart,
  `recognizer.enabled` adds the sidecar to the gateway and administration pods (never the worker), so the direct API has
  it with `topology: split` too. Each `admin` pod then needs 1,000 MiB more memory and, by default, requests 1 CPU more.
- **Without a recognizer** the module still works: values the scope already knows or you declared are replaced, and so
  is what your expressions and terms describe. **A value nobody declared stays in clear.** A policy that lists a kind
  cannot be written or used without one. When a recognizer is configured and does not answer, or answers wrongly, a
  call that needs it is refused: no text comes back and nothing is written. There is no setting that continues in clear.
- **Say the language and the country** of your tenant ([settings](#settings-of-the-tenant)). Without them the recognizer
  uses the model and the international rules only: no word is told to be a surname, no title is known, a phone number
  is verified only when it starts with `+`, no national code has its own kind, and a policy cannot list a national kind.
- **After an upgrade** from an earlier release every operation answers `409 upgrade_pending` until you run
  `pandokos upgrade complete` ([upgrade guide](upgrade.md)).
- **A suspended tenant** is refused with `403 tenant_suspended`, as everywhere.

### What is found without the recognizer

What a scope already knows is looked for by Pandokos itself, with one comparison for every kind of value:

- Capitals and accents do not count, and a run of white space counts as one space. The typographic apostrophe is the
  plain one: "D’Amico" and "D'Amico" are the same.
- A value is found as whole words and numbers: "Rosa" is not found in "Rosario", nor `3420001234` in `13420001234`.
- A value **without** a digit keeps its spaces and signs: a declared "per la" is not "Perla", and "P. IVA" is not
  "Piva".
- In a value **with** a digit that was given, spaces and punctuation do not count: a phone declared as
  `+39 342 000 1234` is found as `+39.342.000.1234`, `+39 (342) 000-1234` and `+393420001234`, and a handle
  `sofi_85` as `sofi 85` and `SOFI-85`. Between two groups of the value there can be at most three such characters,
  and no line break.
- Nothing is known about prefixes. A phone declared as `342 000 1234` is found in `+39 342 000 1234`, which then
  reads `+39 <PHONE_1>`, but not in `+393420001234`, written as one group. A phone declared as `+39 342 000 1234` is not
  found as `342 000 1234`. With a recognizer and the country of the text, a number it finds is put in one form, with
  its prefix, and so takes the token of the declared phone that has it. A phone that the scope learnt as `342 000 1234`
  is looked for as it was written, also when it is declared later with its prefix: `+393420001234` then stays in
  clear where the recognizer does not find it. Declare the phones you know before the first text, with their prefix.
- The signs inside a value are those first stored: with no finding, `(342) 000 1234` under a phone declared as
  `342 000 1234` comes back as `(342 000 1234`. A scope with `restore: exact` gives back what was there.
- A value with a percent escape of a URL, such as `A%20B1`, is found with every sign it has.

**Given values and values as written.** A value is *given* when the application declared it (in any member but
`addresses`, `emails` and `others`), when it is a term of a policy, or when the recognizer found it and gave one written form with no sign
between its letters and digits. Every other value is kept **as written**: a value of `addresses`, of `emails` or of `others`,
a match of an expression, and what the recognizer found with no such form, such as a date, a network address, a web address or an
organization. A value as written is found with every sign it has, capitals, accents and white space apart:
"Via Roma 1/2" and "Via Roma 12" are two addresses, `j.doe1@example.com` and `jdoe1@example.com` two more, and
`1.12.2026` and `11.2.2026` two dates. So a value of `others` declared as `AB-123` is not found in `AB 123`, nor a
declared "Via Roma, 12" in "Via Roma 12": declare both writings when texts hold both.

**When two writings are one value.** "Nicolò" and "Nicolo" are two values with two tokens, though either finds the
other. A place found by the comparison is replaced with the token of the known value when it is the same value, and
with a new one when it is not; with a recognizer, a [word of a name](#names-the-scope-already-knows) is first judged.
A policy's term keeps its own rule: every occurrence is the term as the policy writes it.

**Two declared values can be one.** A value that was given and holds a digit loses its signs, so two declared values
of one kind whose letters and numbers are equal are one: the names `sofi_85` and `sofi.85`, for one. One of the two is
then restored as the other. Where it matters, use a scope with `restore: exact`, which compares every character as
written. Values of `addresses`, of `emails` and of `others` are never made one by their signs.

### What a long call costs the recognizer

The recognizer answers one request of at most 20,000 characters at a time. Pandokos cuts long texts and asks in
smaller requests, so the limits of a call are those of [section 12](#12-limits-and-errors). The time is what a long
call costs. On the reference machine, with the recognizer on 2 CPUs, a chat message of 85 characters took 34 to 50 ms at the 95th percentile,
1,500 characters of prose 0.3 to 0.4 s, and 20,000 characters of prose 5.1 to 6.7 s with the measured kinds; with
every kind, 16 to 28.5 s on another machine. On the slower machine of CI the measured kinds took more than twice their times. Text full of codes, emoji or Chinese is several times slower
([figures and machine](recognizer.md#coverage-and-resources)).

A call that takes too long gets `504 recognizer_timeout` from the direct API, or `503 protection_unavailable` for a
model call: no text comes back and nothing is written. What to change:

- **Send less text in a call.** It is the one change that needs nothing else.
- **List fewer kinds** in the policy.
- **Give the recognizer more cores** (`RECOGNIZER_THREADS`, in the chart `recognizer.env`, with the CPU of the pod).
- **Raise `pseudonymization.recognizer.request_timeout`** (`PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_REQUEST_TIMEOUT`), the
  time of one request; for model calls also `pseudonymization.gateway.protect_timeout`. An operation of the direct API
  ends after 30 s whatever these say (`503 unavailable`).
- **More replicas** of the recognizer serve more callers at once. They do not make one call faster.

### Permissions

| Permission | Allows | Built-in roles that hold it |
|---|---|---|
| `pseudonymization:protect` | protect, check, register, remove | `pseudonymization-user`, `owner`, `tenant-admin` |
| `pseudonymization:restore` | restore | `owner`, `tenant-admin` |
| `pseudonymization:manage` | erase, retire, scopes, settings, the list of kinds | `owner`, `tenant-admin` |
| `pseudonymization:export` | export every value of the vault | `owner`, `tenant-admin` |

The permissions of [policies](#14-policies) are apart.

Give a program `pseudonymization-user` to protect texts. It restores nothing, but it can learn whether a value it
already guesses is in a scope
([what the module does not protect from](#1-what-it-does-and-what-it-does-not-protect-from)). To let it restore or
erase, make a [custom role](roles.md#2-custom-roles): that is a decision you take knowingly.

## 4. The operations

| Operation | Method and path | Command (`pandokos pseudonymization …`) |
|---|---|---|
| Protect texts | `POST /protect` | `protect` |
| Restore texts | `POST /restore` | `restore` |
| Check the tokens of texts | `POST /check` | `check` |
| Declare people | `POST /people/register` | `register` |
| End declarations | `POST /people/remove` | `remove` |
| Erase | `POST /erase` | `erase` |
| Retire a scope | `POST /scopes/retire` | `retire` |
| Configure a scope | `POST /scopes/configure` | `scope configure` |
| Describe a scope | `POST /scopes/describe` | `scope describe` |
| List scopes | `GET /scopes` | `scope list` |
| Read the settings | `GET /settings` | `settings get` |
| Change the settings | `PATCH /settings` | `settings update` |
| List the kinds the installation finds | `GET /kinds` | `kinds` |
| Export the values | `POST /values/export` | none: `pandokos tenant-export --with vault` |

- `exportVaultValues` (`POST .../pseudonymization/values/export`, permission `pseudonymization:export`, `owner` and
  `tenant-admin` only) returns every token of the chosen scopes, or of all, with its value in clear, for the export of
  a tenant ([export guide](tenant-export.md#the-vault-on-request)). It is audited before the values leave
  (`pseudonymization.export`, tokens and counts), is not a use of an entry, and has no command of its own.

The nine operations of policies and bindings are in [policies](#permissions-and-operations-of-policies).

The scope is always a member of the body, never part of the address, so that it is not logged with the address. No
operation takes an `Idempotency-Key`; `protect` and `register` are safe to repeat.

The commands take `--tenant`. Every command of an operation with a request body reads it, as JSON, from `--file`, or
from the standard input without it or with `-`. Scope names, texts and people are never given as flags: every process
of the host can see an argument. `scope list` takes `--limit`, `--cursor` and `--all`. A command refused with
`scope_retired` prints `successor:` and the name on the standard output.

```sh
pandokos pseudonymization protect --tenant acme --file request.json
```

The examples below follow one contact. All names and numbers are invented.

### What the comparison does not find

- A value written on to letters: a declared phone `3420001234` is not found in `tel3420001234`.
- A value without a digit with a sign added or dropped: `Acme S.p.A.` is not found in "Acme S.p.A", and a family
  name declared as `D' Amico`, with the space, is not found in "d'amico".
- An address written with other signs, with or without digits: a comma added or dropped is enough. The same holds for
  a value of `others` and an e-mail address: they are found only with the signs they were declared with. In a web
  address, "via+roma" is not the address "via roma".

**And it can find what nobody declared.** A given value that holds a digit does not count signs and spaces, so a
declared `12` is also found in "1, 2", and a term `1.12.2026` in `11.2.2026`, which then comes back as `1.12.2026`.
Write dates with their zeros, or use a scope with `restore: exact`.

### Register

Declare the people you know. It can be done before or after the messages.

```json
{"scope": "contact-2041",
 "people": [{"id": "42",
             "names": [{"given": "Mario", "family": "Rossi"}],
             "phones": ["+39 395 123 4567"]}]}
```

```json
{"scope": "contact-2041",
 "people": [{"id": "42", "person": 1, "created": true}],
 "entries_created": 3}
```

The person took the number 1, then each word of the name took its own (2 and 3), and the phone is the first phone.

### Protect

With the scope above, and a [policy](#14-policies) that lists `person` and `phone` for the caller. The body can also
name the `language` and the `country` of its texts, which win over those of the tenant.

```json
{"scope": "contact-2041",
 "texts": [{"text": "Sono Mario Rossi, richiamatemi al +39 395.123.4567. Con me c'è Anna."}]}
```

```json
{"scope": "contact-2041",
 "texts": [{"text": "Sono <PERSON_1:NAME_2 SURNAME_3>, richiamatemi al <PHONE_1>. Con me c'è <NAME_4>."}],
 "counts": [{"kind": "name", "known": 2, "created": 1},
            {"kind": "phone", "known": 1, "created": 0}],
 "similar_words": [],
 "unknown_tokens": [],
 "ordinary_left": 0,
 "allowed": 0,
 "policy": "standard"}
```

The answer has the same number of texts in the same order. `Anna` was found by the recognizer and got a new token.
The language of the call chooses the words of the labels (`<NOME_4>` in Italian); here the tenant has none, so they are
English. `ordinary_left` counts the known name words that were left because the recognizer judged them not to be names.
`similar_words` lists the words taken for a known one ([similar words](#7-similar-words)).
`allowed` counts what the allow list of the policy left in clear. Without a policy only what the scope knows is
replaced, and `Anna` would stay in clear.

- `language` (two lower-case letters) and `country` (two capitals): optional. One that the recognizer does not list is
  refused with `400 invalid_request` naming the member.
- `protected: true` on a text says that it already holds tokens of this scope. A known token stays. An unknown or
  altered one becomes a `<TEXT_n>` token and is listed in `unknown_tokens`.
- In a text **not** marked so, anything with the shape of a token, typed by a user for example, becomes `<TEXT_n>` and
  comes back as it was typed. A typed token never returns a value.
- A value of a kind with a label of your own (`PLATE`, say) is declared under `others` and gets `<PLATE_1>`.

### Restore

```json
{"scope": "contact-2041",
 "texts": ["Gentile <NAME_2> <SURNAME_3>, la richiamiamo al <PHONE_1>. Un saluto per <NAME_4>."]}
```

```json
{"texts": ["Gentile Mario Rossi, la richiamiamo al +39 395 123 4567. Un saluto per Anna."],
 "restored": 4,
 "unknown": [], "incomplete": [], "near": [], "nested": []}
```

The phone comes back in the form first stored, not as the message wrote it. What is not restored stays as it was and is
listed: `unknown` (not a token of this scope), `incomplete` (`<PERSON_1>` without words), `near` (a token that was
altered) and `nested` (inside documents deeper than four levels). A list holds each token once, at most 200. With
`"strict": true`, anything not restored refuses the call with `409 tokens_not_restored` and nothing is restored.

**Restore a text once.** A value can itself look like a token, if a user typed it.

**The forms that are read.** A token may have spaces next to its brackets (`< NAME_2 >`). Name words may also stand
together without their person (`<NAME_2 SURNAME_3>`, `<NOME_2 COGNOME_3>`), up to eight of them: some models write a
person's token so. It is restored when every word is one of the tokens that can be restored, and listed as `unknown`
otherwise. The words need not be of one person, and the label of a word is not checked against what was declared or
found: the same is so of the tokens written apart. Pandokos never writes this form. A pair of brackets that holds a name word with anything else
(`<NAME_2 PHONE_1>`) is no token: it stays as written and is listed as `near` (in a protected call, with the tokens
left).

### Check

The same lists, without any value.

```json
{"scope": "contact-2041", "texts": ["<NAME_2> arriva con <NAME_9>, dice <name 4>."]}
```

```json
{"known": 1, "unknown": ["<NAME_9>"], "incomplete": [], "near": ["<name 4>"], "nested": []}
```

### Remove

Ends a declaration. The tokens still restore, and the person is no longer written as `<PERSON_1:…>`.

```json
{"scope": "contact-2041", "people": ["42"]}
```

```json
{"removed": 1}
```

### Configure a scope

Creates the scope if it does not exist. `restore` can be changed only while the scope has no entry and no person.

```json
{"scope": "case-77", "restore": "exact"}
```

```json
{"id": "01939f2a-7c3e-7a10-9b52-3c1d8e4f6a20", "name": "case-77", "restore": "exact", "similar_words": false,
 "entries": 0, "people": 0, "created_at": "2026-12-23T10:00:00Z"}
```

### Describe a scope

```json
{"scope": "contact-2041"}
```

```json
{"id": "01939f28-11d4-7b02-8a6f-52e0c9b17d44", "name": "contact-2041", "restore": "normalized",
 "similar_words": false, "entries": 4, "people": 1, "created_at": "2026-12-23T09:55:00Z"}
```

A scope answer never holds a value. A retired scope has `retired_into`; an erased one has `erased_at` and no name.

### List scopes

`GET /scopes?limit=1` lists the scopes in the order of their creation.

```json
{"items": [{"id": "01939f28-11d4-7b02-8a6f-52e0c9b17d44", "name": "contact-2041", "restore": "normalized",
            "similar_words": false, "entries": 4, "people": 1, "created_at": "2026-12-23T09:55:00Z"}],
 "next_cursor": "01939f28-11d4-7b02-8a6f-52e0c9b17d44"}
```

### Settings of the tenant

`GET /settings`:

```json
{"default_restore": "normalized", "default_similar_words": false, "export_enabled": false, "export_headers_set": false}
```

`PATCH /settings` changes only the members you send.

```json
{"language": "it", "country": "IT", "unused_retention_days": 365}
```

```json
{"default_restore": "normalized", "default_similar_words": false, "export_enabled": false, "export_headers_set": false, "language": "it", "country": "IT", "unused_retention_days": 365}
```

`language` is the language of the texts of the tenant, `country` the country whose codes, phone numbers and addresses
are meant. Each is optional and `null` clears it. A request or a model call can say others
([language and country](#language-and-country)). A value that the recognizer does not list is refused with
`400 invalid_request`; with a recognizer configured that has not answered since the process started, with
`503 recognizer_unavailable`. Without a recognizer only the form is checked, and the values choose the labels. They are
not part of the [declarative document](declarative.md).

The settings also hold the [export of the text of protected calls](protected-calls.md#10-the-export-of-the-text) over
OTLP/HTTP. It is off until written on:

```text
{"export_enabled": true, "export_endpoint": "https://collector.example.com",
 "export_headers": {"Authorization": "..."}}
```

`export_endpoint` is the base address of the collector (`/v1/traces` is appended, unless the path already ends with
it): `https` on a public address, or a host of `events.webhook.private_hosts`, for which `http` is allowed too; with
no user info, query or fragment; a name that is not ASCII is written in its punycode form. The headers are secrets: sealed
under the tenant's key, never returned (`export_headers_set` says whether some are stored), never in a log, an audit
row or a declarative document. A stored header never follows to another address: give the headers again with the new
address, or `{}` for none. An empty address removes the destination and its headers. An organization can set one
destination for its tenants (`pandokos organization pseudonymization-export set`, permission
`organization_pseudonymization:manage`): a tenant with no address of its own uses it, with its headers, and each
tenant still turns the export on.

A new scope takes the defaults; an existing one keeps its own. `unused_retention_days` (1 to 3650) makes the worker
delete, once an hour and in batches of 1,000 entries of a scope, for up to 30 seconds of a tenant at a pass, the values that no call used for that long,
declared ones too. While it is not set (`null`), nothing is ever deleted. The retention also runs for a suspended
tenant.

### Retire and erase

See [retired scopes](#8-retired-scopes) and [erasure](#9-erasure).

## 5. Restoring `normalized` or `exact`

The scope's `restore` says what comes back.

| | `normalized` (default) | `exact` |
|---|---|---|
| Two forms of one value ("ROSSI", "Rossi") | one token | two tokens |
| What comes back, names included | the writing first stored, each run of white space as one space; a part of a name that the recognizer found has the capitals it gave | the characters as first written |
| Found again when written differently | yes, as [the comparison](#what-is-found-without-the-recognizer) says: a declared phone with dots, a bank account in groups | no: the same characters only |

A declared name comes back as it was declared: no capitals are added. Accents count: "Nicolò" and "Nicolo" are two
values.

When the recognizer gives a value one written form (a phone number with its country prefix, an IBAN without spaces),
the value is known by that form too, so two writings have one token. A form with a sign between its letters and digits,
such as an e-mail address, is compared with that sign. An address is always compared as it is written.

A model call with no scope has no setting of its own to read: it restores as `normalized`, with similar words off.

## 6. Declared people

A caller with records can declare the people of a scope (`register`). A declared name is then written as one token,
`<PERSON_1:NAME_2 SURNAME_3>`, and a declared value is found without any recognizer.

- A person has an `id` of your system, never personal data and never reused for another person. Its `names` are
  `{"text": "…"}` or `{"given": "…", "family": "…"}`, and it can have `phones`, `emails`, `addresses`, `tax_codes`,
  `ibans` and `others` (each `{"label": "PLATE", "value": "AB123CD"}`). `others` is for the words that are not a person's
  name, such as a pet, a project or a ward: they are never judged. A label is 2 to 16 capital letters that are not
  a reserved one (`NAME`, `PHONE`, `TEXT` and every other label of [the kinds](#the-kinds), in every language).
- A member that is not part of the body refuses the call. The error gives the place (`people[0]`), never the member's
  name, because a member name can itself be a person's name.
- `register` works person by person: it replaces those in the call and leaves the others.
- A declared name is written as a person when its words are one space apart, in either order for the two words of
  `given` and `family`. One of them alone is the person only if you declared it alone.
- Two people with the same full name are never told apart.
- **No declared value is refused for its form**, only when it is empty or too long. A phone declared as
  "Casa 342 000 1234" is looked for with its word: declare the value alone. A declared value of three digits is replaced
  wherever those digits stand alone.
- A value of `ibans` is a bank account, `<BANKACCOUNT_n>`.

**You say which words are looked for.** `given` and `family` are each one word, whole: "De Luca" as `family` is one
word, `SURNAME`. Each is found alone, and the two together in either order. A name given as `text` is **one** word,
`NAME`, whole: "Paolo De Luca", "Mamma di Leo", "Betta", "sofi_85" are each found as a whole, with any white space
between their words, and **nothing inside them is found alone**. Without a recognizer "Paolo" alone then stays in
clear; with one it is found as a person and gets a token of its own, not tied to the declared person. Use `given` and
`family` where you can, and `text` for a nickname or a handle. The number of a token is what counts: a label never
changes what is restored.

Names the recognizer finds are made of the parts it gives: `family` is written `SURNAME`, `given` and an unknown role
`NAME`. A title stays in clear. A word keeps the role of the first time.

**What is found is replaced exactly where the recognizer put it**, and is not widened to the whole word. What of it
stays in clear is listed [under what the provider sees](#16-what-the-provider-sees).

### Names the scope already knows

A word of a name can also be an ordinary word ("Rosa", "Mark"): a name given as `text` ("Mamma di Leo", "Rosa", one
word, whole), a `given` or a `family`, or a word learnt from a text. With a recognizer configured, Pandokos points out
each place where such a word stands, the recognizer decides, and Pandokos **obeys the answer**, also for a declared
name: a name is replaced, what is not a name is left, and counted in `ordinary_left`. Without a recognizer every
occurrence is replaced.

**The cost.** A declared nickname that is an ordinary word, written in lower case where it is the person, can be judged
not a name and stay in clear: 5 of 256 in a measure on invented sentences. In ordinary use such a word was rightly left
in 14 cases of 24 in lower case, and replaced anyway in 24 of 24 with a capital. If a value must be replaced wherever
it stands, with no judgement, give it as a term of the policy, or declare it in `others` instead of as a name.

The verdicts are counted by the metric `pandokos.pseudonymization.verdicts`, by the mark of the question (`known`,
`similar`) and the verdict (`name`, `misspelled`, `not_a_name`), with no tenant and no value.

Where the recognizer has already found a value at that place, that finding holds and nothing more is asked.

The recognizer gets two questions: the first says what the texts hold of the kinds of the policy, and the second is
about the known words where the first found nothing. The answer to the first depends on the text alone, so a call made
again, or the history of a conversation sent again, is answered from memory also when the scope has learnt names since.

## 7. Similar words

With the setting `similar_words` on, a word that is one slip from a name word of the scope (a letter changed, added or
missing, or two neighbours exchanged) is put to the recognizer. The setting needs `restore: normalized`, and it acts
only when **a recognizer is configured and it has lists of names for the language of the text**
(`similar_languages` in [what the installation finds](#what-the-installation-finds)). Otherwise it is accepted and does
nothing, and says nothing.

A word is asked about when it is 5 to 39 letters, is not a known value nor inside one or inside what a term or an
expression found, and is one slip from exactly one stored name word (a misspelling already linked to a name counts as
that name). A text with a backslash escape before a letter, such as `c:\tmp`, has no word asked about. The recognizer is told the place of the word,
never the known word.

| Verdict | What happens |
|---|---|
| `misspelled` | the word is written with the **token of the known word** and stored as a link to it; the answer of `protect` lists it in `similar_words` and the audit log records it with the two tokens (a model call stores the link and writes no audit row) |
| `name` | it is another person's name: a new token, at every place of the call, also where the same word was judged `misspelled` |
| `not_a_name` | nothing; what the recognizer found there holds |

A link is a known word from then on: found again it is judged like one, and `name` writes the token of the word it is
taken for. Without a recognizer it is replaced with that token every time. Declaring the word ends the link.

A slip that is itself another name ("Giovani" for "Giovanni", "Andersen" for "Anderson") is judged `name` and gets a
token of its own, not that of the known word. A word with an apostrophe or a hyphen, such as "D'Angelo", is not asked
about when it is written wrong.

Some ordinary words one slip from a name, written with a capital, can be judged `name` and get a token they did not
need; it restores to what was written.

## 8. Retired scopes

When two contacts turn out to be one, retire one scope into the other. Both must exist.

```json
{"scope": "contact-1998", "into": "contact-2041"}
```

The answer is the retired scope:

```json
{"id": "01937a10-5b6e-7c31-bf0a-91d4e6a2c758", "name": "contact-1998", "restore": "normalized",
 "similar_words": false, "retired_into": "contact-2041", "entries": 2, "people": 0,
 "created_at": "2026-12-01T08:00:00Z"}
```

Nothing is moved or renumbered. **A text is restored under the scope whose tokens it holds.** Under the retired name:

| Operation | What happens |
|---|---|
| `restore`, `check` | read the retired scope's own tokens only, never the other's |
| `protect`, `register`, `remove`, `configure` | refused with `409 scope_retired` |
| `describe` | the scope, with `retired_into` |
| `erase` | see [erasure](#9-erasure) |

The error names the scope to use:

```json
{"type": "urn:pandokos:problem:scope_retired", "title": "Scope retired", "status": 409, "code": "scope_retired",
 "detail": "The scope was retired into another. Use the scope named in successor.",
 "request_id": "084c5ea26b87e98fe367273ca988e8b0", "successor": "contact-2041"}
```

So a program must change the name it sends. **To carry a kept history** (protected texts you stored) to the successor:
restore each text under the retired name, then protect the result under the successor. Do it once. A chain is never
longer than one: retiring the successor moves those retired into it to the new one. A group, the successor and those
retired into it, holds at most 1,000 scopes: a `retire` that would pass that is refused with `409 scope_limit_reached`.

## 9. Erasure

`erase` needs one selector. It works on the whole **group**: the scope and those retired into it.

```json
{"scope": "contact-2041", "people": ["42"]}
```

```json
{"scopes": [{"scope": "contact-2041", "entries": 3, "people": 1}], "unmatched": []}
```

| Selector | What goes |
|---|---|
| `people` (identifiers) | the person in every scope of the group that has that `id`, declared or removed, and the words and values that no other declared person has. A word shared with somebody never declared goes too |
| `values` (`{"text": "…", "kind": "…"}`, `kind` optional) | the entries with those values in every scope of the group |
| `tokens` (with their brackets) | read in the named scope only, then erased by value in the whole group |
| `all: true` | under the live name, everything of the group; under a retired name, that scope only |

**Your identifiers must mean the same person in every scope of a group.** If `contact-1998` and `contact-2041` both have
a person `42` who are two different people, erasing `42` erases both.

**Texts typed in the shape of a token.** A `<TEXT_n>` entry whose text holds what is erased (`<TELEFONO:3951234567>`) goes
with it, whichever of the selectors names it, and is counted in `entries`; the whole text goes, and no longer comes back. In
our measures the search of 1,000,000 of them, in 1,000 scopes, took 2 to 3.5 seconds on a busy machine, after 14 to 17 seconds
to read them. An erasure that does not end in its [30 seconds](#12-limits-and-errors) answers `503 unavailable` and erases
nothing: repeat it.

**A value inside another value stays**, such as a name in a stored address (`Via Verdi 3, presso Anna Bianchi`): that address
still comes back whole. Erase the address or its token too, or the scope with `all`.

**Another accent is another value.** Erasing a person declared as "Nicolò" leaves an entry made later for "Nicolo",
of any kind or label. Erase it by its value or its token.

**A phone without its prefix is another value.** A phone declared as `342 000 1234` and later found by the recognizer as
`+39 342 000 1234` is a second entry, which erasing the person does not erase. Declare phones with their prefix.

`unmatched` gives the positions, from 0, of selectors that matched nothing anywhere. After an erasure the tokens of what was
erased no longer restore. Numbers are never issued again. A scope erased whole loses its clear name; a keyed fingerprint of the
name stays, so that using the name again continues its numbers. A group erased whole is taken apart, and each name can
be used on its own.

### What erasure does, and does not

- It deletes rows. It is immediate in the database.
- It is **not** cryptographic erasure. The tenant's data key still exists, so a backup or an archived log of the
  database still opens the values to whoever holds that copy and the key-encryption key, until the copy expires.
  Deleting the tenant destroys its data key, and is complete when the backups expire or the key-encryption key version
  is destroyed ([deletion guide](tenant-deletion.md#6-erasure-and-backups-the-operators-rule)).
- A process that keeps the tenant's keys in memory drops them at once when it has the gateway role. A process with the
  administration role alone can keep the derived keys of a deleted tenant until its cache lifetime ends:
  `cache.data_key_ttl`, 5 minutes by default and 15 at most.
- The name of a scope and the identifier of a person are never sealed: they are in clear until the scope is erased
  whole or the person is erased, and in backups until those expire.
- **The vault is in the tenant export only on request.** Without `--with vault`, texts that hold tokens can be read
  only while the tenant exists: restore them with `restoreTexts` before a deletion, or take the export with the vault
  ([export guide](tenant-export.md#the-vault-on-request)). An export with the vault is a copy in clear that no erasure
  reaches.
- **A restored backup undoes the erasures made after it.** Erase again, from the list that your application keeps of
  the erasures it asked for: the audit rows say when and in which scope, not who or what
  ([backup and restore guide](backup-and-restore.md#5-after-a-restore)).
- The key-encryption key version protects the values as it protects the credentials: a backup opens no value of the
  vault once the version that wrapped its data key is destroyed.
- After the loss of a key-encryption key, the recovery script also deletes the scopes erased whole, with their
  counters ([vault guide](vault.md#5-what-its-loss-means)).
- A **policy** whose terms, allow values or expressions were sealed under the lost key is not deleted: its content is
  removed and it is marked as lost, with its counts and its bindings. Calls under it are refused until it is written
  again, which needs the permission to weaken, since nobody can say what it protected.

## 10. Texts with JSON inside

A valid JSON document stays valid: only its values change, keys included, and a number that is replaced comes back a
number. A JSON document inside a string is handled too, to four levels. Escapes such as `\n` and `\u00f2` are read in
any text. A call that cannot keep a document valid is refused with `422 json_not_preserved`. XML, HTML, YAML and a
document cut in half are not guaranteed.

That is for the JSON of a tool. A number elsewhere in a request is never replaced: it is searched or left
([numbers](protected-calls.md#numbers)).

The markers of `analyse: marked` are the exception: inside a JSON document they are written with their own characters, `<` and
`>`. A call that holds one of its markers written with escapes there is refused
([how to write them](protected-calls.md#8-protecting-only-what-you-mark)).

## 11. What is audited

Protecting is counted and not audited. `restore`, `register`, `remove`, `erase`, `retire`
and the changes of configuration and settings write a row in the tenant's audit log, in the transaction of the change,
with numbers and counts and never a value or a name of a scope. A restoration that cannot be recorded returns nothing.

A model call that restored tokens writes one row the same way (one for each 200 different tokens), with the request,
the account, the scope, the operation and the tokens; a whole answer is not delivered without it, and a stream writes it
at its end. The rows of one call have 5 seconds to be written, and half a second more for each row after the first, at
most 30 seconds. When an answer holds more than 10,000 different tokens, those past that number are named by their words alone
(`<PERSON_7:NAME_2 SURNAME_3>` as `<NAME_2>` and `<SURNAME_3>`), so what the gateway keeps of an answer to count its
tokens has a bound. In our measures a stream of 34 MB with 1,500,000 different tokens took about 70 MB more memory than the
gateway had before it, as one with 200,000 did.

A model call to an exempt model writes one row a day for each account and model, and is refused if it
cannot. Protecting writes none. The actions are `pseudonymization.restore_gateway` (the restoration of a model call)
and `pseudonymization.exempt_traffic` (the row of the day for an exempt model). The retention job writes no audit
row.

A restoration writes one audit row (several above 200 different tokens), and the rows of one tenant are written one
after the other. In our measures a tenant that sustains 100 restorations a second is served in about 10 ms; the most
for one tenant is about 300 to 500 a second, and less on a busy server.

## 12. Limits and errors

| What | Limit | Over it |
|---|---|---|
| The body of a request | 1,048,576 bytes | `413 request_too_large` |
| Texts of a call | 256 | `400 invalid_request` |
| Characters of one text, of all texts | 20,000 and 60,000 | `400 invalid_request` |
| A value or a word; a value of your own label | 512 and 256 bytes | `400 invalid_request` |
| People of a call; names of a person; values of one kind of a person, and `others` | 100; 16; 16 and 32 | `400 invalid_request` |
| Documents inside strings | 4 levels | `422 json_not_preserved` |
| Entries of a scope (without `TEXT`); people of a scope | 10,000; 1,000 | `409 scope_limit_reached` |
| Scopes of a group: a scope and those retired into it | 1,000 | `409 scope_limit_reached` on `retire` |
| `TEXT` entries of a scope | 1,000: the oldest give way, never one of the call | none |
| Different token-shaped parts of a call that become `TEXT` | 500 | `400 invalid_request` |
| A number | 999,999 | `409 scope_limit_reached` |
| Scopes of a tenant, erased ones included | 1,000,000 | `409 tenant_scope_limit_reached` |
| Wait for another write of the same scope | 2 seconds | `503 scope_busy`, with `Retry-After` |
| Time of an operation | 30 seconds | `503 unavailable` |

**The scopes of a tenant can be used up.** An account with `pseudonymization:protect` can reach the limit, one new scope
after another. From then on no account of the tenant can make a new scope (`409 tenant_scope_limit_reached`). Erasing or
retiring a scope that has issued a token does not give its place back, and no other operation does. Pandokos sets no
limit on the rate of these calls. Give the permission to few accounts (`pseudonymization-user`, `owner`, `tenant-admin`
and a custom role that holds it have it), disable an account that makes scopes it should not, and if a proxy stands in
front of the administration API, you can limit the requests there.

The limits are fixed. Other codes:

| Code | Meaning | What to do |
|---|---|---|
| `scope_retired` (409) | The scope was retired | Use the name in `successor` |
| `tokens_not_restored` (409) | `strict` and something not restored; the positions are in `errors` | Read the list without `strict` |
| `invalid_state` (409) | Similar words with `exact`; `restore` changed on a scope with entries | Choose another option or scope |
| `not_found` (404) | No such scope (or another tenant's) | |
| `recognizer_not_configured` (409) | The policy lists a kind and there is no recognizer address | [Set it up](#3-setting-it-up), or write the policy with no kinds |
| `policy_unusable` (409) | The policy that applies cannot be used | [Why](#refusals-and-limits) |
| `invalid_request` (400), field `language` or `country` | Not one the recognizer lists | [The list](#what-the-installation-finds) |
| `recognizer_unavailable` (503) | The recognizer is down, overloaded or answered wrongly | Repeat later; the log line has the cause |
| `recognizer_timeout` (504) | It was too slow | Repeat, or send less text |
| `recognizer_too_large` (413) | It refused the size | Send less text |
| `upgrade_pending` (409) | The upgrade is not complete | `pandokos upgrade complete` |
| `scope_busy` (503) | Another write holds the scope, or it kept changing | Repeat the call; nothing was written |

An error never holds a text or a value.

## 13. Logs and the database

The product's logs, metrics, traces and error messages hold no value, no scope name and no identifier.

**A log of PostgreSQL** can show the name of a scope and the identifier of a person, never a value, when statements are
logged with their parameters, or in the detail of an error. On an installation that uses the module set
`log_parameter_max_length = 0` and `log_parameter_max_length_on_error = 0`. Once more: a scope name must not be personal
data.

The database growth is in the [database guide](database.md#33-migrations-0039-and-0041-the-vault-of-pseudonymization).

## 14. Policies

A **policy** says what is personal data for your tenant: the kinds to look for, your own expressions and terms, the
values never to replace, and settings. It applies to calls of `protect` and to calls to models.

The policy of a call is, in this order: the policy the calling service account is **bound** to; none, if the account is
**exempt**; the tenant's **default** policy; none. A change holds for the next call where the gateway gets the notifications
of the database, and within `cache.principal_ttl` (30 s, at most 60) where it does not. A user with a session has no binding. Nothing in a request chooses a
policy. Without a policy the direct API replaces only what the scope knows, and a model call is not protected. A value
that a scope already knows is replaced whatever the policy lists. The answer of `protect` names the policy applied in
`policy` and counts in `allowed` the values the allow list left.

### An example

```yaml
name: standard
default: true
kinds: [person, address, email, phone, bank_account, card, tax_code, vat]
patterns:
  - {label: PRACTICE, expression: 'PR-[0-9]{6}'}
terms:
  - {label: PROJECT, values: [Aurora, Boreale]}
allow: ["Studio Esempio", "via Roma 1, 70121 Bari"]
```

The national kinds (`tax_code`, `vat`) need the tenant's [country](#settings-of-the-tenant).

```sh
pandokos pseudonymization policy apply --tenant acme --file standard.yaml
pandokos pseudonymization account bind --tenant acme --policy standard intake-agent
pandokos pseudonymization account exempt --tenant acme public-pages
```

`policy apply` reads one policy in YAML or JSON, from `--file` or from the standard input. No flag takes an expression,
a term or an allow value. A write replaces the whole policy: a member left out takes its default, except `kinds`, which
is required.

| Member | Values | Default |
|---|---|---|
| `name` | 1 to 63 lower-case letters, digits and hyphens; never changes | |
| `description` | at most 500 characters; put no personal data in it | empty |
| `default` | `true` or `false` | `false` |
| `kinds` | **required**: a list of [kinds](#the-kinds). An empty list means the known values and your expressions and terms only | none |
| `patterns`, `terms`, `allow` | below | none |
| `unreadable` | `refuse`, `allow`: what a model call does with an image, a file or a part it cannot read | `refuse` |
| `analyse` | `all`, `marked`: whether a model call is looked at whole or only in its [marked parts](protected-calls.md#8-protecting-only-what-you-mark); the direct API does not read it | `all` |
| `scope_required` | `true` or `false`: whether a model call must name a scope; `false` is for programs whose calls must store nothing, and needs `weaken` | `true` |
| `exempt_models` | models as `provider/name` | none |

A policy read back also says `usable`, whether it can be applied now, and `unusable_reason` when it cannot.

### The kinds

A policy lists the names of the [recognizer's contract](../reference/recognizer-contract.md#kinds). The recognizer
finds them; Pandokos only replaces. A **measured** kind replaced at least 90 values in 100, with at most 3 harmless
words in 100 marked, in the pairs of language and country that the [list of the installation](#what-the-installation-finds)
gives. A **declared** kind is searched for and nothing is promised.

| Kind | What it is | Level |
|---|---|---|
| `person` | the name of a person; each word gets a token | measured |
| `address`, `place` | a street address; a place named outside an address | measured |
| `email`, `phone`, `card` | e-mail address, phone number, payment card | measured |
| `tax_code`, `vat` | national codes of that name, in a form a rule of the country verified; need a country | measured |
| `identity_document` | a national identity document, verified the same way; needs a country | declared |
| `id_code` | any code of a person or a firm, what only looks like one included | measured |
| `bank_account`, `date`, `organization`, `account`, `secret`, `network_address`, `url`, `coordinates`, `vehicle` | | declared |

`id_code` is the wide kind: list it to replace every code, and `tax_code` alone to replace only verified tax codes.
Every kind you add marks more harmless words, most in structured texts. A national kind that a country does not have
(`vat` for `US`) is accepted in a policy of that country: nothing is found.

The label of a token is written in the language of the call. A language without labels of its own, or none, writes
English. Every label of every language is read back.

| Kind | en | it | fr | de | es |
|---|---|---|---|---|---|
| person | PERSON | PERSONA | PERSONNE | PERSON | PERSONA |
| given name, or unknown | NAME | NOME | PRENOM | VORNAME | NOMBRE |
| family name | SURNAME | COGNOME | NOM | NACHNAME | APELLIDO |
| `address` | ADDRESS | INDIRIZZO | ADRESSE | ADRESSE | DIRECCION |
| `place` | PLACE | LUOGO | LIEU | ORT | LUGAR |
| `email` | EMAIL | EMAIL | EMAIL | EMAIL | EMAIL |
| `phone` | PHONE | TELEFONO | TELEPHONE | TELEFON | TELEFONO |
| `card` | CARD | CARTA | CARTE | KARTE | TARJETA |
| `bank_account` | BANKACCOUNT | CONTO | COMPTE | KONTO | CUENTA |
| `tax_code` | TAXCODE | CODICEFISCALE | NUMEROFISCAL | STEUERNUMMER | NUMEROFISCAL |
| `vat` | VAT | PARTITAIVA | TVA | USTID | IVA |
| `identity_document` | DOCUMENT | DOCUMENTO | DOCUMENT | AUSWEIS | DOCUMENTO |
| `id_code` | IDCODE | CODICE | CODE | KENNZAHL | CODIGO |
| `date` | DATE | DATA | DATE | DATUM | FECHA |
| `organization` | ORGANIZATION | ORGANIZZAZIONE | ORGANISATION | ORGANISATION | ORGANIZACION |
| `account` | ACCOUNT | UTENZA | IDENTIFIANT | KENNUNG | USUARIO |
| `secret` | SECRET | SEGRETO | SECRET | GEHEIMNIS | SECRETO |
| `network_address` | NETADDRESS | INDIRIZZORETE | ADRESSERESEAU | NETZADRESSE | DIRECCIONRED |
| `url` | URL | URL | URL | URL | URL |
| `coordinates` | COORDINATES | COORDINATE | COORDONNEES | KOORDINATEN | COORDENADAS |
| `vehicle` | VEHICLE | VEICOLO | VEHICULE | FAHRZEUG | VEHICULO |

`TEXT` and `TESTO` are reserved and read too. The French, German and Spanish labels were not reviewed by native
speakers.

### What the installation finds

`GET /kinds` (`pandokos pseudonymization kinds --tenant acme`, permission `pseudonymization:manage`) lists what the
recognizer finds, and for each kind whether a policy of this tenant can list it now. A shortened answer:

```json
{"recognizer": "available", "digest": "sha256:<64 hex>",
 "languages": ["de", "en", "es", "fr", "it"], "similar_languages": ["en", "it"],
 "countries": ["DE", "ES", "FR", "GB", "IT", "US"],
 "kinds": [{"kind": "person", "level": "measured", "measured": ["it-IT", "en-GB"], "listable": true},
           {"kind": "vat", "level": "measured", "countries": ["DE", "ES", "FR", "GB", "IT"], "listable": false}]}
```

`recognizer` is `not_configured`, `unavailable` (configured, and nothing was read from it yet) or `available`. `vat` is
not listable here because the tenant has no country. `similar_languages` are the languages in which the setting
[`similar_words`](#7-similar-words) acts.

### Language and country

`language` is two lower-case letters, `country` two capitals. Each is optional at every level, and the one nearest to
the text wins.

| Level | Where | A wrong value |
|---|---|---|
| Tenant | `language`, `country` of the [settings](#settings-of-the-tenant) | `400 invalid_request` when written |
| Direct API | `language`, `country` of the request of `protect` | `400 invalid_request` naming the member |
| Model call | headers `X-Pandokos-Language`, `X-Pandokos-Country` | `400 invalid_request` naming the header; a header given twice is wrong |
| Part of a text | attributes of a [marker](protected-calls.md#8-protecting-only-what-you-mark): `language=it country=IT` | `422 content_not_protectable` |

A marked part with its own values is read with them. The labels follow the language of the call (tenant, then header or
member), never that of a marker: one call writes one vocabulary. `register`, `restore` and `check` take neither.

**The caller chooses, and the choice counts.** A national kind is looked for only as it is in the country of the call: a
program that names another country than the one of its texts gets the codes of that one, and those of yours can leave in clear.
The same holds for phone numbers written in national form and for addresses. The language and the country of the tenant count
in the same way: whoever holds `pseudonymization:manage` can change them, and needs no permission to weaken a policy.

### Your own expressions

An expression is in the syntax of Go's `regexp` (RE2), with a label of 2 to 16 capital letters that is not reserved.
The model sees the label, so put no personal data in it. The value gets a token such as `<PRACTICE_1>`. The bounds,
checked when the policy is written: at most 256 bytes; every repetition has an upper bound (no `*`, `+` or `{n,}`); it
matches at least 3 and at most 64 characters; at most 200 instructions when compiled and 400 instructions for all the
expressions of a policy; at most 20 patterns. A group named `value`, at most one and present in every match, narrows
what is replaced to that group.

An expression reads one value of a JSON document at a time, never the name of its member. The words that an expression
asks for before a value must be in the same value: in `{"birth_date": "1980-04-03"}` the date below is not found, in
the plain line `birth_date: 1980-04-03` it is. The kind `date` finds dates without announcing words, but it is a
declared kind and it finds every date.

What an expression matches is kept as written: two matches that differ by a sign are two values.

A practice code:

```yaml
- {label: PRACTICE, expression: 'PR-[0-9]{6}'}
```

A number after a label, keeping the words before it in clear:

```yaml
- {label: CASE, expression: '(?i)pratica n\. ?(?P<value>[0-9]{4,10})'}
```

A date of birth after the words that announce it:

```yaml
- label: BIRTHDATE
  expression: >-
    (?i)\b(?:nat[oa](?: a [a-zàèéìòù' ]{2,30}?)? il|data di nascita|data_nascita|birth_date|dob)[ :="']{0,4}(?P<value>\d{1,2}[/.-]\d{1,2}[/.-]\d{2,4}|\d{4}-\d\d-\d\d|\d{1,2} [a-z]{4,9} \d{4})
```

On an invented set it found 500 of 500 announced dates of birth (99.2% to 100%), 500 of 1000 of all dates of birth
(46.9% to 53.1%: a date nobody announces is not found), and it took 100 of 1000 other dates (8.3% to 12.0%). A model
that receives the token **can no longer compute an age**. If a model needs the age, send the age instead of the date.

### Terms and the allow list

A **term list** is a label and values of 2 to 128 bytes that hold a letter or a digit. A term is found as a declared
value is ([comparison](#what-is-found-without-the-recognizer)): capitals and accents do not count, on word boundaries,
and a term with a digit also with other spaces and punctuation ("ORD 2024" as "ORD-2024"). A term without a digit
keeps its signs: "C++" is not "c". It is stored as the policy writes it. A policy has at
most 20 lists and 2000 term values.

The **allow list** (at most 200 allow values of 2 to 256 bytes) is applied last. A value that lies wholly inside an
occurrence of an allow value is left in clear: with "Studio Legale Rossi" allowed, "Rossi" in that phrase stays; with
"Rossi" allowed, "Mario Rossi" is still replaced, since an allow value never uncovers a part of a value. An allow value
is compared as written, for every kind, capitals and white space apart: accents count, and a phone written with other
signs is another value. **An allow value that is a
person's name leaves that person in clear in every text.**

### The settings and the exemptions

`unreadable`, `analyse` and `scope_required` apply to model calls.

An **exempt account** gets what the direct API gives without a policy: known values only. Whoever can issue keys of an
exempt account, or of one bound to a weaker policy, gets that protection without the permission to weaken: this is
accepted, and the guard is on who may create keys. An **exempt model** (`provider/name`, at most 50 exempt models)
trusts the operator of the catalogue: a model on a private endpoint stays the same name if the operator changes where
the provider points.

### What weakens

A change that protects less needs `pseudonymization_policy:weaken` besides the permission of its operation. Without it
it answers `403 weakening_refused`, with the words below, and nothing is written. With it the audit row has them.

| Word | The new protection is less when |
|---|---|
| `removed` | there was a policy and there is none |
| `kinds` | a kind is no longer listed |
| `patterns` | a pair of label and expression is gone |
| `terms` | a pair of label and value is gone |
| `allow` | there is a new allow value |
| `unreadable` | `refuse` becomes `allow` |
| `analyse` | `all` becomes `marked` |
| `scope_required` | `true` becomes `false`, or a new policy is made with `false` |
| `exempt_models` | a new model is exempt |
| `content_unknown` | a content was lost or cannot be opened, so nothing can be compared |

Where one side is no policy (none, or an exemption), it counts as a policy with no kinds. So a **first** policy is not
weaker for the kinds it does not list; it is for an allow list. A change that only adds protection never needs the
permission.

### Permissions and operations of policies

| Permission | Allows | Built-in roles besides `owner` and `tenant-admin` |
|---|---|---|
| `pseudonymization_policy:read` | policies without their content, bindings | `auditor`, `read-only` |
| `pseudonymization_policy:write` | writing and deleting policies and bindings that weaken nothing; reading a content | none |
| `pseudonymization_policy:weaken` | with `write`, a change that weakens | none |

| Operation | Method and path | Command (`pandokos pseudonymization …`) |
|---|---|---|
| List policies | `GET /policies` | `policy list` |
| Read a policy (no content) | `GET /policies/{policy}` | `policy get` |
| Read its content | `GET /policies/{policy}/content` | `policy content` |
| Write a policy | `PUT /policies/{policy}` | `policy apply` |
| Delete a policy | `DELETE /policies/{policy}` | `policy delete` |
| List bindings | `GET /bindings` | `account list` |
| Read an account's policy | `GET /accounts/{service_account}` | `account get` |
| Bind or exempt | `PUT /accounts/{service_account}` | `account bind`, `account exempt` |
| Follow the default again | `DELETE /accounts/{service_account}` | `account clear` |

After an upgrade the four operations that write answer `409 upgrade_pending` until `pandokos upgrade complete`.
Deleting a policy to which accounts are bound answers `409 policy_in_use`. Every change writes a row in the tenant's
audit log (`pseudonymization_policy.create`, `.update`, `.delete`; `pseudonymization_binding.set`, `.clear`) with
names, words, labels and counts, never a term, an allow value or an expression.

### In a declarative document

A tenant's document can hold the member `pseudonymization` ([declarative guide](declarative.md)): the policies, each
with its `service_accounts`, and `exempt_service_accounts`. `kinds` is required in each policy. A document of version 0.7
may hold members that are gone ([upgrade guide](upgrade.md#removed-in-v100)). A policy that differs is replaced; one that is not in the
document is reported and left. **The member says every binding**: an account bound or exempt in the system and not in
it is cleared, through the same rules as a change by hand. A document without the member changes nothing.

The member can also say `export: {enabled, endpoint}`, never the headers; left out, the export stays as it is. A plan
refuses to move an address that has stored headers. Planning it needs `pseudonymization:manage`.

A document with terms holds them in clear: it is as sensitive as what it lists. An export includes the content only for
a caller that may read it, and otherwise leaves the member out and says so. A plan shows counts, labels and the words
of a weakening, never a value.

### Refusals and limits

A call under a policy returns its texts only if every stage it asks for ran. Otherwise it returns no text and writes
nothing.

A policy is checked when it is written **and again each time it is used**, so a policy that was right can stop being
usable: the recognizer was replaced, or the tenant's country was cleared. No kind is dropped in silence.

| `unusable_reason` | When | What to do | Model call | Direct API |
|---|---|---|---|---|
| `recognizer_not_configured` | kinds listed, no recognizer | set one up, or write the policy with `kinds: []` | `503 protection_unavailable` | `409 recognizer_not_configured` |
| `recognizer_unavailable` | kinds listed, and the recognizer has not answered since the process started | repair the recognizer | `503 protection_unavailable` | `503 recognizer_unavailable` |
| `kind_unknown` | a kind the recognizer does not list | write the policy again with the [kinds](#the-kinds) | `503 protection_unavailable` | `409 policy_unusable` |
| `country_required` | a national kind and no country | set the tenant's country | `503 protection_unavailable` | `409 policy_unusable` |
| `label_reserved` | a label of your own is now a reserved one | write the policy with another label | `503 protection_unavailable` | `409 policy_unusable` |

A language or a country **of the tenant** that the recognizer no longer lists refuses the call in the same way, before
anything is asked: `503 protection_unavailable` for a model call, with the reason `language` or `country`, and
`409 policy_unusable` in the direct API. Set the tenant's value again. This holds also for a call that would ask
nothing: one under a policy of no kinds, and in the direct API one under no policy. `policy_unusable` is then about the
tenant's value. A model call under no policy is not protected and is not refused.

When a policy is **written**, a kind the recognizer does not list, or a national kind for a tenant without a country, is
`400 invalid_request` naming `kinds[i]`; a missing list is `400 invalid_request` naming `kinds`; with no recognizer
configured and a kind listed, `409 recognizer_not_configured`; with none read yet, `503 recognizer_unavailable`.

**Many labels became reserved** with the five languages: `CODE`, `DATE`, `DATA`, `URL`, `ACCOUNT`, `SECRET`,
`DOCUMENT`, `PLACE`, `ORT`, `CONTO` and about sixty more, the whole table above. A stored policy that uses one refuses
its calls until it is written with another label.

A policy whose content cannot be opened, was lost with a key, or holds an expression this release does not accept is
`409 policy_unusable` with no reason (write the policy again, which needs the permission to weaken).

#### Participant names, metadata and parts that are never changed

Some things of a model call are read and **cannot be changed**: the name of a participant (`messages[].name` and
`input[].name`, but not that of a message of a tool or a function), the parts of a body that are searched and kept as
they are (a readable reasoning block, and a whole number in a member that Pandokos does not know), and the values of
`X-Pandokos-Metadata-*` headers. The call is refused (`422 content_not_protectable`, naming the member and never the
value) when one of them holds:

- a value or a name word that the scope knows (a name word in a kept part or a metadata value is judged first);
- what an expression or a term of the policy finds;
- a value the recognizer **verified** with a rule, such as a valid card number or an e-mail address;
- in the name of a participant only, what the recognizer finds as a person, when the policy lists `person`.

A known name word in a kept part or a metadata value is judged by the recognizer like any other: judged not a name, it
refuses nothing, and a scope that knows "Rosa" lets through a readable reasoning that speaks of the colour. With no
recognizer it refuses. In the name of a participant it refuses with no verdict asked: a known word there is the person.
Words that look like a known one are not judged there. A verified finding and a person are asked about only when the policy lists a kind, and a value of the allow list
passes. What only the statistical model says of another kind refuses nothing. A scope that knows a person called Mark
refuses a participant called `mark_bot`: change the name, or do not declare the word.

**The names of tools, of functions and of their members, and ids such as `tool_call_id`, are not read.** They go to
the provider as they are, as in version 0.7: **do not put personal data there**. A term or an expression does not
help, since it does not run on them, and neither does declaring the value in a scope.

| What | Limit | Over it |
|---|---|---|
| Policies of a tenant | 50 policies | `409 policy_limit_reached` |
| Patterns; compiled size together; an expression | 20 patterns; 400 instructions; 200 instructions, 64 characters of match | `400 invalid_request` |
| Term values, lists, a term | 2000 term values; 20 lists; 2 to 128 bytes | `400 invalid_request` |
| Allow values | 200 allow values; 2 to 256 bytes | `400 invalid_request` |
| Exempt models | 50 exempt models, `provider/name` | `400 invalid_request` |
| A label | 2 to 16 capital letters, not reserved | `400 invalid_request` |
| The body of a write | 1048576 bytes | `413 request_too_large` |
| Compiled size of the expressions times the characters of every reading of the texts of a call of the direct API; of each text in a protected model call | 36,000,000 | `400 invalid_request`, field `texts` |

**Texts full of backslashes.** A text with backslashes is read up to three times (decoded, once more decoded, as
written), and the expressions of the policy run over each reading. A call of the direct API whose compiled instructions times the
characters of all the readings pass 36,000,000 is refused: no text comes back, nothing is written and the recognizer is
not asked. Only a policy of more than 200 instructions can be refused so, and only for texts with backslashes (a
document inside a string, Windows paths); the three examples above are together over 200. Send less text in a call, or
make the expressions smaller.

**In a protected model call the bound is for each text, not for the call**, so that a conversation that passed once is
not refused for its history. A call of many large texts under a policy with many expressions can keep a CPU of the
gateway busy for some seconds: the other bounds are 1,000,000 characters and `protect_timeout` (20 s), and tenants take
no turns for the expressions.

**A caller can fill a scope.** Each invented e-mail address found becomes an entry, and a scope holds 10,000
entries, so a caller that may protect can close a scope of its own tenant to new values (`scope_limit_reached`). The way
out is to retire the scope, or to erase the values that were added ([erasure](#9-erasure)).

## 15. What is measured

Detection is not perfect. The figures of the recognizer, by kind, language and country, are in the
[recognizer guide](recognizer.md#coverage-and-resources): invented texts written by this project, so none says what an
installation will see. Kinds that are declared have no figure.

**Tokens altered by a real model**, through the product with the Italian sentence of the
[integration guide](pseudonymization-integration.md#2-tell-the-model-how-to-write-tokens): 1 of 1,202 answers with
`claude-haiku-5-5`, a token that the model did not finish, and none of 1,202 with `gpt-6-luna`.

**The time of Pandokos alone**, with a recognizer that answers at once, on the reference machine on 2027-01-01 (`TestCallBudget`, three runs).
Each call holds one short text. Milliseconds at the 95th percentile; beside them what the design had set itself, and **in bold** what is over it:

| Call | Design, 100 entries | Measured, one caller | 8 callers at once | Design, 10,000 entries | Measured, one caller | 8 callers at once |
|---|---|---|---|---|---|---|
| `protect`, nothing new | 10 | 9 to 10 | **26 to 44** | 60 | **103 to 119** | **393 to 440** |
| `protect`, three new values | 20 | 17 to 18 | **117 to 135** | 70 | **140 to 156** | **1,092 to 1,184** |
| `restore` | 15 | 7 | **21 to 23** | 15 | 7 to **17** | **38 to 41** |
| `check` | 8 | 5 to 7 | **14 to 18** | 8 | 6 to **16** | **16 to 40** |

A scope of some hundred entries costs little. One near its limit costs a tenth of a second or more for each `protect`, and with eight callers at once that add
values, more than a second: calls that add values to one scope wait for one another. Version 0.7, on this machine, took 75 to 93 ms for a `protect` with
nothing new, 10,000 entries and one caller, and 0.8 to 1.0 s with eight callers that add values.

Twenty expressions and 2,000 terms add 1 to 4 ms to a chat message (design: 3) and 13 to 20 ms to the largest call (500). The six kinds
add up to 1.3 ms to a chat message (1) and up to 2.3 ms to the largest call (30).

### For whoever runs the installation

`make budget` measures the times above on your machine. The result of `make live` is above.

```sh
read -rs ANTHROPIC_API_KEY && read -rs OPENAI_API_KEY && export ANTHROPIC_API_KEY OPENAI_API_KEY
make live PRICE_ANTHROPIC="IN OUT" PRICE_OPENAI="IN OUT" CAP_ANTHROPIC=5 CAP_OPENAI=3
```

Do not write a key on the command line: the shell keeps its history. Type each key at `read -rs`, or load them from a
file outside the tree with mode 600.

`make live` counts altered tokens with `claude-haiku-5-5` and `gpt-6-luna`, through the product. **It spends money.**
It needs `make db-up`. `PRICE_…` are the prices in dollars for a million tokens, in and out. The caps are 5 dollars for
Anthropic (`CAP_ANTHROPIC`) and 3 for OpenAI (`CAP_OPENAI`), and cannot be raised. The worst case of the full run is
2.81 dollars for each provider at 0.10 in and 0.50 out. At 0.10 in, the full run starts with output at up to 0.93
dollars a million for Anthropic and 0.53 for OpenAI: a run whose worst case is over a cap is refused before it starts,
and the refusal prints that price. Beyond it, make a small run, which decides nothing, or ask the maintainer. A run
that starts can still stop half way at a cap, since a call that is made again is reserved again. Each arm has 600
answers and passes with at most 2 altered; answers cut with no text are counted apart, and reasoning is not judged.
`LIVE_CASES=8` makes a small run, and `PANDOKOS_LIVE_PROVIDER=fake` spends nothing.

An answer is kept in `local/live/answers.jsonl` as it came; a run stops if one holds a key of the run. A provider
refusing what one case sends (400) is listed in the report and leaves its arm not complete; the third stops that
provider. `LIVE_REPLAY=1` judges the stored answers again, with no call and no key, into `report-replay.md`. A stored answer is
what the caller got from the product of that commit: a replay does not show what this build would restore.
`LIVE_CORPUS=2` measures a second corpus of the same size on other seeds, with the sentence of the
[integration guide](pseudonymization-integration.md#2-tell-the-model-how-to-write-tokens), in `local/live2/`, and
`LIVE_CORPUS=3` a third, in `local/live3/`. The caps hold over what all the runs spend, and one does not start without
the ledgers of those before it.

**Rate limits.** The run keeps each provider under a pace, and spreads its calls over each minute, so that no few
seconds take more than their part. Anthropic: four calls at a time at most, 1,000 requests, 500,000 tokens of input
and 100,000 of output a minute, a quarter of each limit of `claude-haiku-5-5` on "the limits page of the maintainer's
account, 2026-12-24", since other programs may use the same account. OpenAI, whose tier is not known: two calls at a
time, 60 requests and 100,000 tokens a minute. A call counts what is reserved for it before it starts, and then what
the answer says it used. The run keeps to a quarter of a limit that the provider's headers give, and waits when they
say that little is left. After an answer 429 or 529 the whole provider waits as long as it asks; each 429 halves the
pace, and after four in a row, or ten in one run, the provider stops and the run says why (those that answer calls
under way at one moment count as one), and the same command goes on later. The first lines print the pace and how long
it takes: about 1 hour 15 minutes for the full run, OpenAI being the slower one (not measured). The report counts the
429 seen. To go faster, give the variables `PARALLEL_…`, `RPM_…`, `ITPM_…`, `OTPM_…` (Anthropic) and `TPM_…` (OpenAI),
for example `RPM_ANTHROPIC=2000 ITPM_ANTHROPIC=1000000 OTPM_ANTHROPIC=200000 PARALLEL_OPENAI=8 RPM_OPENAI=1000
TPM_OPENAI=800000`, after reading the limits of the account.

```sh
make db-up && make image && make recognizer-image && make budget
```

`make budget` runs the budgets five times on a quiet machine and keeps the output in `local/budget/`. It stops when the
load of the last minute is over 0.3 (`BUDGET_FORCE=1` runs anyway, and the figures count for nothing). A budget passes
when at least four of the five runs are within it.

What protection adds to a model call is measured by `make load X=protected-call`
([performance guide](performance.md#3-what-a-call-costs)).

## 16. What the provider sees

For a protected account, the provider sees the text with tokens in place of the values that Pandokos finds.

| | With a scope | Without a scope |
|---|---|---|
| Where tokens live | in the vault, until erased | in memory, until the answer is restored |
| Same value in the next call | the same token | the same token only while the history only grows: numbers follow the order of appearance |
| What the provider can link | the calls about one scope | nothing that is stored |
| Erase one person | yes | nothing is stored |

The provider also sees how many different values a text has, from the numbers of the tokens, the kind of each, and the
length of the rest of the text. It can link the calls of one scope by their tokens. An
[exempt account or model](protected-calls.md#9-exempt-accounts-and-models) sends everything in clear, and so does what
an application does not [mark](protected-calls.md#8-protecting-only-what-you-mark) under `analyse: marked`.

**The collector of the tenant also sees the text, if the tenant turns the export of the text on.** It is off until then
([protected calls, section 10](protected-calls.md#10-the-export-of-the-text)). The collector gets, for each protected
call that reached the provider, the texts as the provider had them and as the model answered, with tokens. So **what
you did not mark under `analyse: marked` goes to the collector in clear too**, as does any value that was not found.
None of the places C-1 to C-8 below is in the export: names of participants, reasoning, definitions of tools,
`mcp_servers`, keys of `metadata`, metadata headers, identifiers and names of tools are not among its texts.

**Of what is found, these stay in clear:** in a name, a title, initials and the signs that belong to no part; the signs
beside a value the scope knows, such as the brackets around a known e-mail address; punctuation alone at the ends of
what is left of a finding beside another one; and a known name word inside a longer name of the scope that is judged not
a name where it stands. A finding is replaced exactly where the recognizer put it: what it did not take of a word stays.

**These leave in clear by design**, even for a protected account:

| | What leaves in clear | Where it is then found |
|---|---|---|
| C-1 | a participant's name that no known value, term or expression matches and in which the recognizer finds no person and no verified value | at the provider |
| C-2 | in a readable reasoning block, a name the scope does not know yet | at the provider |
| C-3 | anything in a signed or encrypted reasoning block | at the provider |
| C-4 | anything in the definition of a tool or a schema | at the provider |
| C-5 | anything in mcp_servers and connectors | at the provider |
| C-6 | a value used as a key | at the provider; in tokens-only outputs the key is unchanged |
| C-7 | in a metadata header, what only the model of the recognizer finds, such as a name nobody declared | the usage record, the usage export, the reports, the usage events |
| C-8 | a value written where the request holds an identifier or a name of a tool, a function or a server | at the provider |

To read the rows:

- **C-1.** A name that the recognizer misses, any name under a policy without `person`, and what only the statistical
  model says of another kind are not enough to refuse: see
  [what cannot be replaced](#participant-names-metadata-and-parts-that-are-never-changed).
- **C-2.** In the mode of the marked parts reasoning is not searched at all, so a known value leaves in clear too.
- **C-6.** A key of `metadata` is sent as written whatever its form, so a name or an e-mail address there is in clear.
  A key of a JSON document that a tool is given is different: it is searched like a value and gets a token (in the
  marked mode, only inside a marker).
- **C-8.** Identifiers such as `tool_call_id`, `call_id` or the `id` of a block, and the names of tools, functions and
  servers, are not read: nothing is searched or asked there, and a term or an expression does not run on them. Put no
  personal value there.
- **Numbers.** A whole JSON number in a member that Pandokos does not know is searched for known values, terms,
  expressions and verified findings by its digits, and refuses the call when one is found. These leave in clear: a parameter that the provider
  reads as a number (`max_tokens`, `seed`, an index, a score), which is not searched; a number with a fraction, which is
  not searched; and in the mode of the marked parts every number outside a marker
  ([details](protected-calls.md#numbers)).
- In the mode of the marked parts, `user`, identifiers of users and `metadata` values are clear outside a marker too.
  A marker has an effect only in a text: in readable reasoning, the name of a participant or a metadata header it refuses
  the call, and in the definition of a tool or an identifier it is sent as it is
  ([details](protected-calls.md#8-protecting-only-what-you-mark)).

## 17. Audit, core files and swap

- **A process that is killed in the middle of a stream has given restored values and written no audit row.** The row of
  a stream is written when it ends. A process that stops normally writes it.
- **Core files and swap are not proved.** A value that a process holds in memory can be in them. Turn core files off and
  encrypt swap.

## 18. How no leak is tested

The test suite plants invented values in every row of the table below, then searches everything the product wrote,
decoding it (JSON, percent, base64, gzip and others). Each output has a check that it was collected and a planted leak
that the search must find. The tables below are kept equal to `test/personal/tables.go` by a test.

**Places of a request** (K is a value that the scope or the policy knows, N a name that only the recognizer finds):

| # | Place | K | N |
|---|---|---|---|
| Q-1 | text: messages, system text, instructions, input and output of a tool, queries and results | token | token |
| Q-2 | user, metadata.user_id, safety_identifier, prompt_cache_key, the values of metadata in the body | token (mode marked: inside a marker only, else clear: P-5) | token (mode marked: inside a marker only, else clear: P-5) |
| Q-3 | the name of a participant | refused | refused; a name that nobody finds: clear: C-1 |
| Q-4 | a reasoning block that can be read | refused (mode marked: clear: C-2) | clear: C-2 |
| Q-5 | a reasoning block with a signature or encrypted | clear: C-3 | clear: C-3 |
| Q-6 | the definition of a tool and its schema, tool_choice, response_format, text.format | clear: C-4 | clear: C-4 |
| Q-7 | mcp_servers and the connectors of a tool | clear: C-5 | clear: C-5 |
| Q-8 | a key of metadata, of any form; a key of a JSON document that a tool is given | a key of metadata: clear: C-6; a key of a document: token (mode marked: inside a marker only, else clear) | a key of metadata: clear: C-6; a key of a document: token (mode marked: inside a marker only, else clear) |
| Q-9 | a member name of another form that no table chooses, of the body or of a turn (not a key of metadata or of a document) | refused | refused |
| Q-10 | a metadata header | refused | clear: C-7 |
| Q-11 | mode marked: inside a marker | token | token |
| Q-12 | mode marked: outside every marker | clear: P-5 | clear: P-5 |
| Q-13 | any place, from an exempt account or for an exempt model | clear: P-4 | clear: P-4 |
| Q-14 | a part that cannot be read | no value is planted | no value is planted |
| Q-15 | an identifier, or the name of a tool, a function or a server of a conversation | clear: C-8 | clear: C-8 |

**Other places where a value may be.** Everywhere else it is a defect.

| # | Place |
|---|---|
| P-1 | what a caller gets back for its own request, when the answer is a success, and the output of the commands that print it |
| P-2 | what exportVaultValues answers, and the file of values of an export made with the vault |
| P-3 | the request Pandokos sends to the recognizer |
| P-4 | what the provider receives from an exempt account or for an exempt model |
| P-5 | in mode marked, a value outside a marker: at the provider and in the text export |
| P-6 | a term, an allowed value or an expression of a policy: in getPolicyContent and in a declarative document |
| P-7 | the name of a scope and the identifier of a person: in their two columns, so in a dump, a backup, the write-ahead log and the statement log, and in the answers of describeScope and listScopes |

(P-2 is the file of values of an export with the vault.)

**The outputs searched**, how the search is checked, and the directory of the test:

| # | Output | Control | Leak | Test |
|---|---|---|---|---|
| 1 | standard output and error of every process and command | a request identifier | written | `test/topology` |
| 2 | spans and metrics over OTLP, and /metrics of every process | a metric of the module | written | `test/topology` |
| 3 | usage records: the ledger, the usage export, the reports, the usage events | a request identifier | sent | `test/topology` |
| 4 | audit rows of the tenant, the organization and the platform, and the audit export | a request identifier | sent | `test/topology` |
| 5 | events: the log, a delivery to a webhook, the event export | the type of an event | written | `test/topology` |
| 6 | the counter store: every key and value | the identifier of a tenant | written | `test/topology` |
| 7 | the tenant export | the identifier of the tenant | sent | `test/topology` |
| 8 | a declarative export by a caller that may not read a content, the output of apply and of a plan | the name of a service account | sent | `test/topology` |
| 9 | the export of the text, at a collector of the tenant, in mode all and in mode marked | a token | sent | `test/topology` |
| 10 | what the provider receives from a protected account, in both modes | a token | sent | `test/topology` |
| 11 | error answers of every listener | a request identifier | written | `test/topology` |
| 12 | every column of every table, as text and as bytes | a request identifier | sent | `test/topology` |
| 13 | the logical dump, the physical backup and the write-ahead log | a table of the module | sent | `test/drill` |
| 14 | the statement log of PostgreSQL and pg_stat_statements | a statement of the module | sent | `test/topology` |
| 15 | the recognizer: its log, /v1/info, the health routes and the 404 | a line of its log | written | `test/compose` |
| 16 | the bundle of a move and the outputs of the five commands | the identifier of a tenant | sent | `test/cells` |
| 17 | /healthz and /readyz | the word of the answer | written | `test/topology` |
| 18 | what the key service receives | the path of the key | written | `test/topology` |
| 19 | the goroutine dump of a process that gets SIGQUIT | a goroutine of the server | written | `test/topology` |
| 20 | an export with the vault but for its files of values and of scopes: the other files and both outputs of the command; a refusal of exportVaultValues | the identifier of the tenant | sent | `test/topology` |
