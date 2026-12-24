# Pseudonymization

The `pseudonymization` module replaces personal values in texts with tokens, such as `<NAME_1>` or `<PHONE_1>`, and puts
the values back later, for a caller that may see them. A program sends its texts to the administration API, gets them
back with tokens, sends those wherever it needs, and restores the answer. From release v0.7
([ADR 0103](../adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md)).

**Pseudonymized data is still personal data** (GDPR, article 4(5)). The module lowers the risk. It does not remove any
obligation.

## 1. What it does, and what it does not protect from

It does:

- keep a **vault**: the link between each token and its value, sealed with the tenant's data key;
- give a value the same token in every call of one [scope](#2-scopes);
- restore tokens, only for a caller with the permission to restore;
- erase a person, a value or a whole scope.

It does **not**:

- **find everything.** In this release it finds values the scope already knows, values you declare
  ([people](#6-declared-people)) and, through the [recognizer](recognizer.md), names of people and addresses in Italian
  text. It does not find e-mail addresses, phones, tax codes, IBANs or cards that nobody declared. A name the
  recognizer misses stays in clear: see its [coverage](recognizer.md#coverage-and-resources); names written in other
  alphabets are mostly missed. Dates of birth stay in clear. Also not found: a value written percent-encoded (in a
  web address, for example), a value with its label glued to it with no space or punctuation, and a name written
  together with an Arabic or Hebrew prefix;
- **act on model calls.** The gateway does not pseudonymize. Your program calls the module before and after its own
  call;
- **hide anything from the installation.** The administration process reads and opens the vault and sends your texts
  to the recognizer. Whoever runs Pandokos, its database and its key can read the values;
- **separate your programs from one another.** A scope is not an access control. Every account of the tenant with the
  permission can name any scope;
- **keep a text safe on its way.** Requests and answers hold the texts in clear: use TLS;
- **recognise a value inside an identifier**, such as a name in a file name ("rossi_mario.pdf").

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

- **The administration role does the work.** The twelve operations are part of the administration API, under
  `/v1/tenants/{tenant}/pseudonymization`. The gateway role has no access to the vault.
- **The recognizer** must be configured for the administration process to find names and addresses
  (`pseudonymization.recognizer.address`, [recognizer guide](recognizer.md)). With the Helm chart,
  `recognizer.enabled` adds the sidecar to the gateway and administration pods (never the worker), so the direct API has
  it with `topology: split` too. Each `admin` pod then needs 600 MiB more memory and, by default, requests 1 CPU more.
- **Without a recognizer** the module still works with `detect: known`: only values the scope already knows or you
  declared are replaced. **A name nobody declared stays in clear.** With the default, `detect: all`, a recognizer that
  is not configured, does not answer or answers wrongly refuses the whole call: no text comes back and nothing is
  written. There is no setting that continues in clear.
- **After an upgrade** from an earlier release every operation answers `409 upgrade_pending` until you run
  `pandokos upgrade complete` ([upgrade guide](upgrade.md)).
- **A suspended tenant** is refused with `403 tenant_suspended`, as everywhere.

### Permissions

| Permission | Allows | Built-in roles that hold it |
|---|---|---|
| `pseudonymization:protect` | protect, check, register, remove | `pseudonymization-user`, `owner`, `tenant-admin` |
| `pseudonymization:restore` | restore | `owner`, `tenant-admin` |
| `pseudonymization:manage` | erase, retire, scopes, settings | `owner`, `tenant-admin` |

Give a program `pseudonymization-user` to protect texts. To let it restore or erase, make a
[custom role](roles.md#2-custom-roles): that is a decision you take knowingly.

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

```json
{"scope": "contact-2041",
 "texts": [{"text": "Sono Mario Rossi, richiamatemi al 395 123 4567. Con me c'è Anna."}]}
```

```json
{"scope": "contact-2041",
 "texts": [{"text": "Sono <PERSON_1:NAME_2 SURNAME_3>, richiamatemi al <PHONE_1>. Con me c'è <NAME_4>."}],
 "counts": [{"kind": "name", "known": 2, "created": 1},
            {"kind": "phone", "known": 1, "created": 0}],
 "similar_words": [],
 "unknown_tokens": [],
 "ordinary_left": 0,
 "allowed": 0}
```

The answer has the same number of texts in the same order. `Anna` was found by the recognizer and got a new token.
`ordinary_left` counts known names that are also ordinary words and were left, because nothing showed that they are
names (a capital inside a sentence, a name beside them, a title before them).
`allowed` counts what the allow list of a policy left in clear; under a policy the answer also has its name in
`policy`.

- `detect`: `all` (default) or `known`.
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
{"default_restore": "normalized", "default_similar_words": false}
```

`PATCH /settings` changes only the members you send.

```json
{"unused_retention_days": 365}
```

```json
{"default_restore": "normalized", "default_similar_words": false, "unused_retention_days": 365}
```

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
| Name | with capitals: "De Luca", "D'Angelo" ("McDonald" comes back "Mcdonald") | the characters as first written |
| Other values | the form first stored | the characters as first written |
| Found again when written differently | yes: a phone with dots, an IBAN in groups, an address with other punctuation | no: the same characters only |

Accents count: "Nicolò" and "Nicolo" are two values.

## 6. Declared people

A caller with records can declare the people of a scope (`register`). A declared name is then written as one token,
`<PERSON_1:NAME_2 SURNAME_3>`, and a declared value is replaced without any recognizer.

- A person has an `id` of your system, never personal data and never reused for another person. Its `names` are
  `{"text": "…"}` or `{"given": "…", "family": "…"}`, and it can have `phones`, `emails`, `addresses`, `tax_codes`,
  `ibans` and `others` (each `{"label": "PLATE", "value": "AB123CD"}`). A label is 2 to 16 capital letters that are not
  a reserved one (`NAME`, `PHONE`, `TEXT` and the like, in English and Italian).
- A member that is not part of the body refuses the call. The error gives the place (`people[0]`), never the member's
  name, because a member name can itself be a person's name.
- `register` works person by person: it replaces those in the call and leaves the others.
- A declared name is written as a person when its words are one space apart, in any order for two words, as declared
  for three or more. One word alone is the person only if you declared it alone ("Betta").
- Two people with the same full name are never told apart.
- A declared phone needs at least 6 digits.

A word is a first name or a surname (`NAME` or `SURNAME`) by its position and by lists of Italian names. The label can
be wrong for a rare word. The number is what counts: it never changes what is restored.

## 7. Similar words

Off by default, on for a scope (`configure`) or for new scopes (settings). It never works with `restore: exact`.

With it on, a new name word that is one typing slip from a declared or listed name of the scope gets **that name's
token**. "Giovani" after "Giovanni" is read as the same person.

The risk, in plain words: **the word of another person can be taken for a slip.** The answer you restore then holds the
wrong name. The rule is narrow (five letters or more, not a listed name, not an ordinary word, one candidate only), and
in our measures on invented scopes another person's word took a token in at most 0.06% of the cases for Italian names,
and in about 0.03% for foreign ones. A slip is recovered in about 8 cases of 10, and in about half for Chinese names,
which are short. Two slips in a word are never recovered.

`protect` lists each token given this way in `similar_words`: `given` is the number the new word has for itself,
`taken_for` the token written in the text. Declaring the word (`register`) ends it. Turning the option off stops new
ones and leaves those that exist. A text already sent keeps the other name.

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

`unmatched` gives the positions, from 0, of selectors that matched nothing anywhere. After an erasure the tokens no
longer restore. Numbers are never issued again. A scope erased whole loses its clear name; a keyed fingerprint of the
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

## 11. What is audited

Protecting is counted and not audited, apart from a similar word. `restore`, `register`, `remove`, `erase`, `retire`
and the changes of configuration and settings write a row in the tenant's audit log, in the transaction of the change,
with numbers and counts and never a value or a name of a scope. A restoration that cannot be recorded returns nothing.
The retention job writes no audit row.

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

The limits are fixed. Other codes:

| Code | Meaning | What to do |
|---|---|---|
| `scope_retired` (409) | The scope was retired | Use the name in `successor` |
| `tokens_not_restored` (409) | `strict` and something not restored; the positions are in `errors` | Read the list without `strict` |
| `invalid_state` (409) | Similar words with `exact`; `restore` changed on a scope with entries | Choose another option or scope |
| `not_found` (404) | No such scope (or another tenant's) | |
| `recognizer_not_configured` (409) | `detect: all` and no recognizer address | [Set it up](#3-setting-it-up) or send `detect: known` |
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

The database growth is in the [database guide](database.md#33-migrations-0039-and-0040-the-vault-of-pseudonymization).
