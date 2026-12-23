---
title: Kernel and modules — high-level design and roadmap proposal
status: accepted
date: 2026-12-10
---

# Kernel and modules: high-level design and roadmap proposal

## 0. How to read this document

This document proposes how to reorganize the code of Pandokos so that, besides the language-model
gateway it is today, it hosts two more products — "verticals" — that share the same security
foundation: a **credential broker** and a **pseudonymization service**. It starts from an earlier
draft (kept outside the repository, dated 2026-12-04), compares it with the code as it is now and
with the accepted [organizations design](organizations-high-level-design.md), and proposes what to
keep, what to drop and how the roadmap to 1.0 changes.

It is written for a reader who knows software engineering but not every technical term of
cryptography and Go packaging. Section 1 is a glossary: every term used later is explained there in
plain words. Sections 2 to 4 describe the situation today and the goal. Sections 5 to 10 explain the
proposal one topic at a time; each decision says what it means, gives an example, names the
alternatives and says why one was chosen. Section 11 is the roadmap. Section 12 records the
maintainer's answers to the open points raised while this document was written.

The proposal is accepted; it is not a frozen design. Sprint designs follow the usual lifecycle.

## 1. Glossary

### 1.1 Code and running programs

**Binary.** The single executable file produced by compiling the Go source code: `pandokos`.
Everything Pandokos does is inside this one file. The same file is started with different
arguments to play different roles (gateway, admin, worker).

**Process.** A running copy of a program, with its own memory, managed by the operating system.
When Kubernetes starts three gateway pods, there are three processes, each running the same binary.

**In the same process / in-process.** Two pieces of code are "in the same process" when they are
compiled into the same binary and run in the same memory. They call each other with ordinary
function calls, which take nanoseconds and cannot be intercepted from outside. Today all of
Pandokos is in-process.

**In a separate process / out-of-process.** Two pieces of code are "in separate processes" when
they are different programs (or different copies) that talk to each other over a network
connection or a socket. Every call becomes a network request, which can fail, be slow, or be
intercepted, and therefore must be authenticated and encrypted.

**Package (Go).** A directory of Go source files compiled together, for example `internal/authn`.
A package uses another one by **importing** it. The set of who-imports-whom is the **import
graph**. Go asks package names to be short, lower case, one word, without hyphens or underscores
(`llmgateway`, not `llm-gateway` or `llm_gateway`).

**`internal/`.** A Go rule: code under a directory named `internal` can be imported only by code
inside the same repository. It is how Go marks code as "not a public library": we can change it at
any time without breaking anybody outside.

**Kebab case.** Names written in lower case with hyphens, such as `llm-gateway`. It is the
convention of Kubernetes, Helm and URLs, and the one Pandokos already uses for names that users and
operators see.

**Monolith.** An application built and deployed as a single binary. Pandokos is a monolith.

**Microservices.** An application split into many small programs, each deployed separately and
talking to the others over the network.

**Modular monolith.** A monolith whose inside is divided into modules with strict rules about who
may use what, so that it keeps the simplicity of one binary but has the clean borders of separate
services. A module can later be taken out and run as a separate service if there is a reason.

**Interface (Go).** A list of functions that some code promises to provide, without saying how.
Code that depends on an interface does not know, or care, which concrete code is behind it.

**Contract.** In this document, the set of interfaces through which a module and the kernel talk to
each other. If both sides respect the contract, either side can change inside without breaking the
other.

### 1.2 Kernel and modules

**Vertical.** A product with its own business purpose: "gateway to language models", "credential
broker", "pseudonymization service". Each vertical serves a different need of the same customers.

**Kernel.** The part of the code that every vertical needs and that is about security and tenancy:
who the tenants and organizations are, who is calling, what they may do, how secrets are encrypted,
what is written in the audit log, how events are published, which external addresses may be
called, how a tenant is exported, deleted or moved. In an operating system, the kernel is the
trusted core that applications use; the word is used here with the same meaning.

**Module.** The code of one vertical. It uses the kernel's services and owns its own data, but does
not reimplement security. Three modules are planned:

| Module name (kebab case) | Go package | What it does |
|---|---|---|
| `llm-gateway` | `internal/modules/llmgateway` | Today's product: the gateway between the tenant's applications and the language-model providers |
| `credential-broker` | `internal/modules/credentialbroker` | Calls to external APIs with credentials that Pandokos injects |
| `pseudonymization` | `internal/modules/pseudonymization` | Replaces personal data with tokens and restores it |

**Runtime shell.** The code that is neither kernel nor module: starting the binary, reading the
configuration, opening the listeners, metrics and logs, the command-line tool. It assembles kernel
and modules into a running program.

**Boundary.** The line between the kernel and the modules. "Enforcing the boundary" means making it
impossible, by an automatic check, for module code to use kernel code it is not supposed to use.

**Composition root.** The one place in the program (here `cmd/pandokos`) where the kernel is built
and the modules are listed, connected to each other and plugged in. Reading it tells you exactly
which modules the binary contains and which module uses which.

**Port and adapter.** A design pattern (also called "hexagonal architecture"). A module declares
the interfaces it needs — the **ports**, for example "give me the credential of this provider".
Separate code — the **adapter** — implements the port using the kernel, the database or another
module. The module depends only on its ports, so it can be tested with fakes and does not know who
is behind them. The gateway already works this way: `internal/gateway` declares its ports and
`internal/resolver` implements them.

**Dependency inversion.** The principle behind ports: the module that *uses* a service defines the
interface it needs, and the module that *provides* the service adapts to it — not the other way
round. The user of the service never imports the provider.

**Optional dependency.** A port that may have nothing real behind it. When the providing module is
absent or not configured, the composition root plugs in an implementation that does nothing (a
"null object"), and the using module works as before.

**Anti-corruption layer.** The adapter layer seen from another angle: it translates between the
vocabulary of one side and that of the other, so that a change in one does not spill into the
other.

**Fitness function.** An automated test that checks a property of the architecture, not a
behaviour: for example "no package under `modules/` imports a package under `kernel/internal`".
The repository already has such tests (`test/repo/imports_test.go`).

**Strangler fig / branch by abstraction.** A way to restructure software without stopping it: put
an interface in front of the old code, move the implementation behind the interface step by step,
and keep the product releasable after every step. Named after a plant that grows around a tree.

### 1.3 Security boundary, credentials and personal data

**Security boundary.** The line that separates what the tenant controls and trusts (its
applications, its data) from the outside world (public model providers, external APIs). Pandokos is
placed on that line: every call that leaves the tenant's world passes through it, and Pandokos
decides what crosses, adds what is needed and removes what must not leave.

**Egress.** Traffic that leaves Pandokos towards the outside world. The **egress guard** is the
kernel code that decides which external addresses Pandokos may call (ADR 0038).

**Credential injection.** The application calls Pandokos without the secret; Pandokos adds the
secret (an API key, a password, a token) to the outgoing request. The secret never reaches the
application. The `llm-gateway` already does it with the provider keys; the `credential-broker`
does it for any external API.

**Personal data.** Any information about an identified or identifiable person: name, e-mail
address, phone number, tax code, IBAN, and so on (GDPR, article 4).

**Pseudonymization.** Replacing personal data with a substitute — a **token** — so that the data
can no longer be attributed to a person without additional information kept separately and
protected. Here the additional information is in Pandokos, encrypted. Under the GDPR (article 4(5))
pseudonymized data is still personal data, because it can be turned back; it lowers the risk, it
does not remove the obligations.

**Anonymization.** Removing the link to the person for good, so that nobody can turn it back. It is
**not** what this service does: the point of the service is that authorized code can restore the
data.

**Token (in pseudonymization).** The substitute of one personal value, for example
`[EMAIL_K7Q2]` in place of `mario.rossi@example.com`. Not to be confused with an access token.

**Detection.** Finding personal data inside free text (a prompt, a document). It is done with rules
the tenant chooses: patterns for well-formed data (e-mail, phone, IBAN, tax code, card numbers),
lists of terms, and later statistical models for names and addresses. Detection can miss something
(a false negative) or flag something harmless (a false positive).

**Restoration.** Replacing the tokens in a text with the original values, for example in the answer
of a model before it goes back to the application.

### 1.4 Identity

**Identity.** The answer to "who is making this request?". For people it is a user; for programs it
is a service account, proven by an API key or a token.

**Module identity.** An identity given to a module itself (not to a person or a customer program),
so that the kernel can check "this request really comes from the pseudonymization module and not
from someone pretending to be it". The draft proposed one.

**Trusted code.** Code that we compiled ourselves into our binary, from our reviewed repository. It
runs with all the privileges of the process; nothing inside the process can stop it from calling
any function. Checking its identity at run time adds nothing: if it were malicious, it could skip
the check.

**Workload identity.** The identity of a running program (a "workload"), proven to another program
over the network — typically with a certificate (see mutual TLS) or with a short-lived signed token
issued by the platform (as Kubernetes service account tokens or SPIFFE do).

**Mutual TLS (mTLS).** A TLS connection in which both sides present a certificate, so both sides
know who the other is. Pandokos already uses it between cells (ADR 0086).

### 1.5 Keys and encryption

**Encryption key.** A secret random value (here 32 bytes) used to encrypt and decrypt data.

**Plaintext / ciphertext.** Plaintext is the readable value (for example an OpenAI API key);
ciphertext is the same value after encryption, unreadable without the key.

**Envelope encryption.** Encrypting data with a **data key**, and then encrypting the data key
itself with another key, the **key-encryption key (KEK)**. The data is stored with the encrypted
("wrapped") data key next to it. To read the data you first unwrap the data key with the KEK, then
decrypt the data. The point: the KEK never touches the database, so a copy of the database contains
nothing usable. Pandokos does this since ADR 0008.

**KEK (key-encryption key).** The key that encrypts other keys. In Pandokos it lives outside the
database: in a file of the installation, or inside an external key service (the **transit
provider**: OpenBao or HashiCorp Vault, which encrypt on our behalf and never reveal the key, ADR
0073).

**Data key (DEK).** The key that encrypts the data itself. Pandokos has one data key per tenant,
stored wrapped by the KEK.

**Wrap / unwrap.** Encrypt / decrypt a key with another key.

**AEAD.** "Authenticated encryption with associated data": the kind of encryption Pandokos uses
(AES-GCM). It does two things at once: it hides the data, and it detects any change to the
ciphertext — a modified ciphertext fails to decrypt instead of producing garbage.

**AAD (associated data).** Extra information that is not encrypted but is **bound** to the
ciphertext: decryption succeeds only if exactly the same information is given again. Pandokos uses
it to tie a ciphertext to its owner. Example: the OpenAI credential of tenant A is encrypted with
AAD = "credential, tenant A, record 42, key version 3". If somebody copies that ciphertext into the
row of tenant B, decryption with AAD "tenant B" fails. AAD prevents moving encrypted data around.

**Encryption context.** The name cloud key services (AWS KMS, Google Cloud KMS) give to the same
idea as AAD.

**Subkey.** A key computed from another key in a fixed, one-way way. From one data key you can
compute many subkeys, one for each use; knowing a subkey does not reveal the data key or the other
subkeys.

**HKDF.** "HMAC-based key derivation function" (RFC 5869): the standard recipe for computing
subkeys. You give it the parent key and a text label (for example
`"pandokos/vault/v1/credential-encryption"`); it returns a subkey. Same key and same label give the
same subkey; a different label gives an unrelated subkey. Pandokos already uses it: from each
tenant's data key it derives one subkey to encrypt credentials and another to compute their
fingerprints.

**HMAC.** A keyed fingerprint: from a key and a value it computes a fixed-length code. The same key
and value always give the same code; without the key nobody can compute it or go back to the value.

**Token vault.** A table that links each pseudonymization token to the personal value it replaces,
so that the value can be found again later. It is the classic pattern of payment-card tokenization
and of the privacy vaults built for language models.

**Vaultless tokenization.** The alternative to a token vault: the token is the value itself,
encrypted in a deterministic way, so nothing needs storing and the key turns it back.

**Blind index.** A keyed fingerprint (HMAC) of a value stored next to its encrypted copy, so that
the value can be searched for ("is this e-mail address already in the vault?") without being stored
in plaintext. Without the key the fingerprint reveals nothing.

**Key domain.** A term introduced by this document: one **separate use** of a tenant's keys. It is
named by two words, the module that uses it and the purpose: (`llm-gateway`, provider credentials),
(`credential-broker`, connection credentials), (`pseudonymization`, tokens). Each key domain gets
its own subkey (by HKDF, with a label built from the two words) and its own AAD label. The effect:
data encrypted for one domain cannot be decrypted in another domain, even inside the same tenant,
and a bug in one module cannot read the secrets of another.

**Crypto-shredding.** Deleting data by destroying the key that encrypts it, instead of finding and
erasing every copy (including backups). Pandokos erases a tenant this way (ADR 0067, 0068).

**Mode A — encryption as a service.** The module gives the kernel a plaintext and receives a
ciphertext, and the other way round. The keys never leave the kernel.

**Mode B — data key generation.** The kernel gives the module a fresh data key in plaintext (plus
its wrapped copy to store); the module encrypts the data itself, then forgets the key. It is how
cloud key services handle large files: you do not send a gigabyte to the key service. The cost is
that a plaintext key is in the module's hands.

### 1.6 Data, events and versions

**Migration.** A numbered SQL file that changes the database structure (`0001_init.sql` …
`0020_certificate_bound_tokens.sql`). An installation records which migrations it has applied and
refuses to start if the files and the record disagree.

**Table owner.** The single part of the code (kernel or one module) allowed to write a table and to
decide its structure.

**Outbox and events.** When something happens (a tenant is created, a limit is exceeded), Pandokos
writes an event into an `outbox` table in the same transaction, and a worker delivers it later
(ADR 0070, 0072). Other parts of the system, and external webhooks, react to events instead of
reading someone else's tables.

**Semantic versioning, major version.** In a version number such as 1.4.2, the first number is the
major version. A "compatibility promise within the major version" means: every 1.x release keeps
working with what worked on 1.0; breaking changes wait for 2.0.

## 2. Where we are today

Pandokos today is one product: a multi-tenant gateway towards language-model providers. Since the
organizations design it has three levels — platform, organization, tenant — although the
organization level will only be built in v0.5.

The code is one Go binary with 42 packages under `internal/`. Looking at who imports whom, there is
already an order: the packages that do security (tenants, authentication, authorization, keys,
audit, events) do not import the packages that do the gateway (gateway, catalogue, prices, usage,
limits). The gateway code uses the security code, not the reverse. So the kernel already exists in
practice. What it lacks is:

- **a name and a place**: the security packages sit next to the gateway packages, in the same flat
  directory; a new developer cannot tell which is which;
- **a rule**: nothing prevents gateway code from reaching into the internals of the security code;
- **a seam for a second vertical**: the administration handlers, the declarative export, the tenant
  export, deletion and move all know the gateway's tables by name. A second vertical would have to
  edit them.

Two existing pieces already follow the target design and will serve as examples:

- **The gateway uses ports and adapters.** `internal/gateway` declares what it needs (an
  authenticator, the credentials of a provider, the catalogue, the limits, a recorder of usage), and
  `internal/resolver` implements those needs on top of the vault, the catalogue and the database.
- **The vault already separates keys by purpose and binds ciphertexts to their owner.** From each
  tenant's data key it derives, with HKDF, one subkey for encrypting credentials and one for their
  fingerprints. Every encrypted credential is bound by AAD to its tenant, its record and the key
  version. And a linter rule makes `vault` the only package allowed to use the encryption
  libraries.

## 3. Where we want to go

### 3.1 Pandokos as the security boundary

The three verticals share one idea. A tenant's applications live inside a perimeter the tenant
trusts. The services they need — public language models, external APIs — are outside. Pandokos sits
on the line between the two, and every call that crosses it passes through Pandokos:

```text
   inside the tenant's perimeter            Pandokos                       outside world
 ┌──────────────────────────────┐   ┌──────────────────────────────┐   ┌──────────────────┐
 │ application                  │──▶│ who is calling? may it?       │──▶│ public model     │
 │ (holds only its own          │   │ add the secret credential     │   │ provider         │
 │  Pandokos key or token;      │   │ replace personal data         │   │                  │
 │  never a provider key,       │   │ count, limit, audit           │   │ external API     │
 │  never sends personal data   │◀──│ restore personal data         │◀──│ (CRM, SaaS ...)  │
 │  outside)                    │   │ in the answer                 │   │                  │
 └──────────────────────────────┘   └──────────────────────────────┘   └──────────────────┘
```

- **`llm-gateway`** (today): the application calls a model through Pandokos; Pandokos adds the
  provider key, applies limits, counts tokens and cost.
- **`credential-broker`** (new): the application calls any external API through Pandokos; Pandokos
  adds the credential of that API. Its base function is only that: injection. Counters, limits, and
  credentials supplied by the organization or the platform instead of the tenant are later
  extensions.
- **`pseudonymization`** (new): before a request leaves the perimeter, the personal data the tenant
  has chosen to protect is replaced with tokens; when the answer comes back, the tokens are replaced
  with the original values. It also offers a direct interface for other uses (section 9.2).

### 3.2 What they share

All three need exactly what the gateway needs today: tenants inside organizations, service accounts
and their tokens, permissions, encrypted secrets, an audit log, events, the egress guard, export and
deletion of a tenant's data. The goal is that they get all of this from the kernel, without copying
it.

```text
             ┌──────────────────────────────────────────────────────────────┐
 runtime     │ cmd/pandokos (composition root) · server · config · cli ...  │
 shell       └──────────────────────────────────────────────────────────────┘
                 │ builds the kernel, plugs in each module, connects their ports
             ┌───────────────┐       ┌───────────────────┐  ┌───────────────────┐
 modules     │ llm-gateway   │ port  │ pseudonymization  │  │ credential-broker │
             │               │······▶│                   │  │                   │
             │ (optional use │       │ (protect and      │  │ (credential       │
             │  of pseudo-   │       │  restore; also a  │  │  injection)       │
             │  nymization)  │       │  direct service)  │  │                   │
             └───────┬───────┘       └─────────┬─────────┘  └─────────┬─────────┘
                     │   only through the kernel contract             │
             ┌───────▼─────────────────────────▼──────────────────────▼────┐
 kernel      │ tenancy (platform, organization, tenant) · identity and      │
             │ authentication · authorization · keys and encryption ·       │
             │ audit · events · egress · export, deletion and move          │
             └──────────────────────────────────────────────────────────────┘
                                   one PostgreSQL database
```

The dotted arrow is the only link between modules: the `llm-gateway` uses the pseudonymization
service through a port of its own, connected by the composition root (section 9.4). Modules never
import each other and never read each other's tables.

## 4. The draft, point by point

The draft was written before several things were decided or built. This section says, for each of
its main ideas, what happened since and what this document proposes.

**A kernel with tenant context, identity, authentication, authorization, keys, crypto, audit and
policy.** Kept. These already exist as separate packages; the proposal gives them a common place
(`internal/kernel`) and a rule (section 5).

**Two levels, platform and tenant.** Changed. The accepted organizations design adds a middle level.
The kernel owns all three levels; a module always works on behalf of one tenant, and the kernel
tells it which tenant and which organization.

**Module identity: each module authenticates to the kernel.** Postponed (section 6). With all
modules in one binary it protects against nothing.

**Security domains and associated-data binding.** Kept, under the name "key domain", and largely
already done (section 7).

**Two crypto modes, A and B.** Only mode A for now (section 7).

**Key hierarchy installation → tenant.** Extended by the organizations design to installation →
organization → tenant; key domains sit below the tenant (section 7).

**Repository layout with `internal/kernel` and `internal/modules/…`.** Kept (section 5), with the
module names of section 1.2.

**A five-phase migration ending with a standalone kernel process and an external sample module.**
Shortened to three steps, all before the organizations work, all inside one binary (section 11).
Running the kernel as a separate process is not planned before 1.0.

**Verticals.** The credential broker and pseudonymization are kept and are part of 1.0 (section 9).
Health Data Vault and Document Vault are dropped: no real demand.

**Post-quantum cryptography.** Dropped for now. Every key format in Pandokos already carries a
version label (for example `pandokos/dek/v1`), so a future change of algorithm remains possible
without redesign.

## 5. The boundary: what goes where, and how it is enforced

### 5.1 Decision K-1 — what the kernel is

**What it means.** The kernel contains what every vertical needs and nothing else: tenancy at three
levels; identity and authentication of people and programs; authorization (permissions and roles);
keys and encryption; the audit log; events; the egress guard; and the lifecycle of a tenant's data
(export, deletion, move between cells).

**Example.** "Is this API key valid, and which service account of which tenant does it belong to?"
is a kernel question. "Which OpenAI model does this request go to, and how much does it cost?" is an
`llm-gateway` question. "Which header carries the CRM password?" is a `credential-broker` question.

**Why.** A vertical that had to answer the first question by itself would duplicate the most
security-sensitive code of the product.

### 5.2 Decision K-2 — a modular monolith, no microservices before 1.0

**What it means.** Kernel and modules stay in one binary and one database. Each module is compiled
in. Nothing is loaded at run time.

**Alternatives.**
- *Microservices now* (a kernel service and one service per vertical). Every call between them
  becomes a network call, which must be authenticated, encrypted, retried and monitored; deployment
  and upgrades get much harder; and we would freeze an interface before a second module has tested
  it. For the pseudonymization of prompts it would also add a network round trip to every model
  call.
- *Plugins loaded at run time* (Go plugins, WebAssembly). Go plugins are fragile (exact same
  compiler and library versions required) and a plugin is code we did not review inside our
  process.

**Why.** The common advice is to draw module borders inside one deployable first, where moving a
border costs an afternoon, and to split into services only when a concrete need appears (different
scaling, a different team, a separate security certification).

### 5.3 Decision K-3 — three areas in the source tree, and the names

**What it means.**

```text
internal/kernel/...                      tenancy, identity, authorization, keys, audit, events, lifecycle
internal/modules/llmgateway/...          gateway, catalogue, prices, usage, ledger, limits, reports
internal/modules/credentialbroker/...    (v0.6)
internal/modules/pseudonymization/...    (v0.7)
internal/...                             runtime shell: server, config, cli, telemetry, health, ...
cmd/pandokos                             the composition root
```

**Names.** Each module has two spellings, because Go and the outside world have different rules:

- the **module name**, in kebab case — `llm-gateway`, `credential-broker`, `pseudonymization` —
  used wherever a person or a tool sees it: configuration keys, Helm values, audit records, metric
  labels, key-domain labels, permission names, documentation;
- the **Go package**, in one lower-case word — `llmgateway`, `credentialbroker`,
  `pseudonymization` — because Go does not allow hyphens in package names and discourages
  underscores.

`llm-gateway` is preferred to `llm` because the module is not "the language models": it is the
gateway that stands between the applications and the models. It is preferred to `llm_gateway`
because Pandokos already writes user-visible names in kebab case.

**Today's packages, classified** (numbers are lines of Go without tests):

| Area | Packages |
|---|---|
| Kernel | `tenant` (119), `authn` (1778), `authz` (592), `jwks` (797), `oidc` (522), `certbundle` (67), `account` (1258), `password` (293), `session` (229), `secret` (85), `audit` (194), `auditchain` (302), `idem` (341), `outbox` (1266), `egress` (389), `lifecycle` (316), `tenantmove` (3245), `tenantexport` (364), the core of `store` (1026), the key part of `vault` |
| Module `llm-gateway` | `gateway` (2048), `family/*` (512), `pricing` (606), `catalog` (1532), `usage` (395), `ledger` (814), `limits` (7475), `reports` (433), `resolver` (778), the provider-credential part of `vault` |
| Runtime shell | `cmd/pandokos`, `server` (619), `config` (3599), `cli` (6472), `telemetry` (2602), `health`, `buildinfo`, `requestid`, `valkey`, `apigen`, `permdoc` |
| Mixed, to split | `admin` (13220), `adminapi` (17076, generated), `vault` (4257), `declare` (2748), `store/queries` and the migrations |

**The four mixed packages.**

- `vault` does two jobs. One is the key machinery: the KEK providers (file and transit), the KEK
  versions, the wrapped data keys, the envelope format, the self-test. That is kernel. The other is
  the gateway's provider credentials: storing an OpenAI or Anthropic key, opening it with a cache,
  checking it against the provider. The generic part of the second job — seal a value in a key
  domain, open it with a bounded cache — is exactly what the `credential-broker` and the
  pseudonymization vault need too, so it becomes a kernel **library** (code that every module calls).
  The **tables** stay with the modules: provider credentials in `llm-gateway` as today, connection
  credentials in `credential-broker`, the token vault in `pseudonymization`. What is specific to
  model providers (the validator, the provider catalogue) stays in `llm-gateway`. The rule "only one package may use the encryption libraries"
  moves with the key machinery.
- `admin` holds every administration handler. Tenants, organizations, accounts, roles, issuers,
  keys, audit, events and lifecycle are kernel; providers, models, prices, limits, credentials and
  usage reports are `llm-gateway`. Each side registers its own routes.
- `adminapi` is generated from one OpenAPI document. It stays **one document**, because the operator
  sees one administration API; each operation is labelled with the part of the code that owns it.
- `declare` (the declarative export and apply of ADR 0066) knows the kinds of both sides. It becomes
  a kernel mechanism; each owner declares its own kinds to it.

### 5.4 Decision K-4 — the import rule, checked automatically

**What it means.** A module may import the kernel's public packages and its own packages. It may
not import another module, nor a kernel package marked internal. The kernel never imports a module.
A repository test and the linter check this on every build.

**Example.** If someone writes, inside `llm-gateway`, code that reads the `tenant_data_key` table
directly instead of asking the kernel to decrypt, the build fails. If someone imports the
`pseudonymization` package from `llm-gateway` instead of going through the port, the build fails.

**How we get there.** The test is introduced first with the current violations written in a list
("known exceptions"). Each later step removes entries; the step that empties the list ends the
work. This way the rule protects the code from the first day, without requiring the whole
refactoring in one go.

### 5.5 Decision K-5 — data ownership

**What it means.** Each of the 59 tables has exactly one owner, written in an ownership map that a
test checks. Only the owner writes the table or changes its structure. Another part of the code
that needs the data asks the owner through its Go interface, or reacts to the owner's events.

| Owner | Tables |
|---|---|
| Kernel — tenancy and lifecycle | `tenant`, `tenant_closed`, `tenant_deletion`, `schema_migration` |
| Kernel — identity | `service_account`, `virtual_key`, `virtual_key_directory`, `platform_key`, `trusted_issuer`, `issuer_directory`, `platform_issuer`, `platform_issuer_tenant`, `subject_mapping`, `app_user`, `local_account`, `user_identity`, `user_session`, `oidc_login`, `signin_throttle`, `membership`, `membership_directory`, `membership_role`, `role_assignment`, `platform_role_assignment`, `tenant_role`, `support_action` |
| Kernel — keys | `kek_version`, `tenant_data_key` |
| Kernel — audit and events | `audit_event`, `audit_chain`, `platform_audit_event`, `platform_audit_chain`, `outbox_event`, `outbox_stream`, `outbox_dead_letter`, `platform_outbox_event`, `platform_outbox_stream`, `event_destination`, `event_destination_directory`, `idempotency_key`, `metadata_key_policy` |
| Module `llm-gateway` | `provider`, `provider_endpoint`, `provider_credential`, `model`, `model_tenant_grant`, `tenant_model_restriction`, `price_import`, `price_version`, `price_rate`, `tenant_price_version`, `tenant_price_rate`, `usage_record`, `usage_record_default`, `usage_rollup`, `usage_rollup_state`, `limit_rule`, `platform_limit_rule`, `limit_event` |

The organization tables of epic 13 will belong to the kernel; the tables of the two new modules to
their modules.

**Alternatives.** A separate PostgreSQL schema and a separate database role per module would let
the database itself refuse a forbidden read. It is the stronger form, but it means moving existing
tables and multiplying roles and grants (ADR 0081 already defines a role per process). It is kept
for the day a module is run separately; until then the test is enough.

**Migrations.** The existing migrations 0001 to 0020 have already been applied by every
installation; moving or renumbering them would make the installation refuse to start. They stay
where they are, as the shared history, even though some of them create `llm-gateway` tables. From
the boundary onwards each owner has its own migration directory: the kernel's are applied first,
then each module's in the order of the composition root.

### 5.6 Decision K-6 — how modules depend on each other

**What it means.** A module may need another module. When it does:

- it never imports the other module's packages and never reads its tables;
- it declares a **port** — an interface in its own code that says what it needs, in its own words;
- the composition root connects the port to the other module with a small adapter;
- the dependency is **optional**: if the other module is not in the binary or the tenant has not
  configured it, the composition root connects an implementation that does nothing, and the module
  works as before.

For things that need no answer ("a credential was revoked"), a module publishes an event and the
others react to it.

**Example.** `llm-gateway` declares a port `Pseudonymizer` with two operations: "protect this
request" and "restore this answer". The composition root connects it to the `pseudonymization`
module. In a binary built without pseudonymization, or for a tenant that has not enabled it, the
port does nothing.

**Why.** This is the dependency inversion principle. The module that uses a service decides the
shape of what it needs; the providing module does not know who uses it, so it can serve other users
too. It keeps each module free to change its tables, keeps the link visible in one place (the
composition root), and is what makes a later extraction to a separate process possible.

## 6. Module identity — Decision K-7

**The question.** The draft proposed that each module should prove its identity to the kernel, the
way a program proves its identity with an API key. Should we do it now?

**What "in the same process" changes.** Today, and for the foreseeable future, all modules are
compiled into the same binary. When `llm-gateway` asks the kernel to decrypt a credential, it does
so with an ordinary function call inside the same memory. There is no network, no message that
could be forged in transit, no other program in between.

**Why the check would protect nothing.** Code inside the binary is code we wrote, reviewed and
compiled. It has the same privileges as the kernel: it can read any memory of the process, open any
database connection the process has, call any function. If such code were malicious, it would not
need to pass the kernel's identity check — it could skip it. An identity check between two pieces
of the same program is like a lock on a door inside a room whose walls are made of paper.

What does protect us in-process are the things this document already proposes: the import rule
(section 5.4), so that a module cannot accidentally use kernel internals; key domains (section 7),
so that a bug in one module cannot decrypt another module's data even by mistake; code review; and
the name of the module in every audit record and key domain.

**When it becomes necessary.** The day a module runs as a separate process — for example, the
pseudonymization service deployed on its own servers — calls between it and the kernel go over the
network. From that day the kernel must know who is calling: the module gets a **workload identity**,
proven with a certificate over mutual TLS (the mechanism Pandokos already uses between cells, ADR
0086) or with a short-lived token signed by the platform.

**Decision proposed.** No module identity while modules are in-process. The module's name is used
as a label (in key domains, audit records and permission names), not as a credential. Workload
identity comes with the first out-of-process module, after 1.0.

## 7. Keys and encryption

### 7.1 What exists today

Today, when a tenant admin stores an OpenAI key in Pandokos:

1. Pandokos has, for that tenant, a 32-byte **data key**. It is stored in the table
   `tenant_data_key`, encrypted ("wrapped") by the **KEK**. The KEK is in a file of the installation
   or in an external key service; it is never in the database.
2. From the data key, Pandokos computes with **HKDF** a **subkey** with the label
   `pandokos/vault/v1/credential-encryption`.
3. It encrypts the OpenAI key with that subkey (AES-GCM, an **AEAD**), with **AAD** = "credential,
   this tenant, this credential's record id, key version". It stores the ciphertext in
   `provider_credential`.
4. When the gateway needs the OpenAI key, the vault unwraps the data key with the KEK, recomputes
   the subkey, and decrypts with the same AAD. If the ciphertext was copied to another tenant's row,
   the AAD does not match and decryption fails.

In v0.5 the organizations design adds one level: the tenant's data key will be wrapped by the
**organization's KEK**, which is itself wrapped by the installation's KEK.

```text
installation KEK (file or external key service)
  └─ organization KEK                   (v0.5)
       └─ tenant data key
            └─ subkey for one key domain (HKDF with the domain's label)
                 └─ the encrypted value, bound by AAD to domain, tenant, record and key version
```

### 7.2 Decision K-8 — key domains, one subkey each (accepted, P-3)

**What it means.** Today there is one use of the tenant's keys: provider credentials. With the new
modules there will be several: the broker's connection credentials, the personal values kept in
the pseudonymization vault, the blind index that finds them. A **key domain** is one of
those uses, named by the module and the purpose. The kernel gives each domain its own subkey (same
recipe as step 2 above, with a label such as `pandokos/credential-broker/v1/connection-credentials`)
and puts the domain's label in the AAD.

**Example.** The broker stores a CRM password for tenant A. It is encrypted with the subkey of
domain (`credential-broker`, connection credentials). If a bug in `llm-gateway` tried to decrypt it
as a provider credential, it would use another subkey and another AAD, and decryption would fail.
The modules share the tenant's data key but cannot read each other's secrets.

**Nothing changes for existing data.** The `llm-gateway` domain keeps exactly today's labels, so
every credential already stored decrypts as before. No migration, no re-encryption.

**Deletion still works the same way.** All domains of a tenant derive from the same data key.
Destroying the tenant's wrapped data key (crypto-shredding) makes every domain of every module
unreadable at once.

**Alternative not chosen.** One wrapped data key per module and tenant: it would allow erasing one
module's data of a tenant on its own, but multiplies stored keys, rotation work and deletion steps.

### 7.3 Decision K-9 — only mode A

**What it means.** A module asks the kernel "encrypt this value for domain X, record Y", "decrypt
this ciphertext", and, for pseudonymization, "compute the keyed fingerprint (HMAC) of this value in
domain X". It never receives a key.

**Why not mode B.** Mode B (the kernel hands the module a plaintext data key) is the right tool for
encrypting large files or streams. None of the three modules encrypts large data: credentials,
tokens and the values behind them are a few hundred bytes. Mode B would put plaintext keys in
module code for no benefit. It is added if a module ever needs it.

## 8. The module contract — Decision K-10

**What it means.** A module is plugged into the binary through one small Go interface. A sketch, to
be finalized in the sprint design:

```go
// Module is one vertical compiled into the binary.
type Module interface {
	Name() string                        // "llm-gateway": the label in key domains, audit, metrics
	Permissions() []authz.Permission     // the permissions it defines, e.g. "provider:write"
	Migrations() fs.FS                   // its own SQL migrations
	Tables() []string                    // the tables it owns
	EventTypes() []events.Type           // the events it publishes
	Register(k Kernel, r Registrar) error // its HTTP routes and its background jobs
	Lifecycle() Lifecycle                // how to export, delete and move one tenant's data
}
```

In words: a module says who it is, which permissions and tables it brings, which events it
publishes, which HTTP routes and background jobs it adds, and how its data of a tenant is exported,
deleted and moved. In return it receives `Kernel`: the identity of the caller and its tenant and
organization, the authorization check, encrypt, decrypt and keyed fingerprint per key domain, the
sealed-value library with its cache, the audit log, event publication, the egress guard, and
database transactions already scoped to the tenant.

The composition root lists the modules and connects their ports:

```go
pseudo := pseudonymization.New()
modules := []kernel.Module{
	llmgateway.New(llmgateway.WithPseudonymizer(pseudo.ForLLMGateway())),
	credentialbroker.New(),
	pseudo,
}
```

**Why a single contract.** Today adding a vertical would mean editing the administration handlers,
the declarative export, the tenant export, the deletion job and the move tool, each of which knows
the gateway's tables by name. With the contract, those kernel mechanisms walk the list of modules
and ask each one; a new module changes none of them.

## 9. The two new verticals

### 9.1 Credential broker (`credential-broker`, v0.6)

**What it does.** A program of tenant A wants to call a CRM. Instead of holding the CRM password, it
calls Pandokos with its own service-account token, naming a **connection** that the tenant admin has
defined (for example `crm-prod`: the base address of the CRM and how the credential is presented —
an API-key header, a bearer token, a user and password). Pandokos:

1. authenticates the program and checks that its account may use `crm-prod`;
2. opens the CRM credential from the broker's key domain;
3. adds it to the outgoing request (credential injection);
4. sends the request through the egress guard, which allows only the connection's address;
5. returns the answer to the program.

The password never leaves Pandokos. The program only knows the name of the connection.

**Base function for 1.0.** Only injection, with credentials owned by the tenant. That is the
minimum that makes the broker useful and that validates the module contract.

**Later extensions**, each a separate decision: counters and limits per connection (the
`llm-gateway` limits are about tokens and cost, so they will not be reused as they are); credentials
supplied by the organization or the platform and shared with tenants; credentials that renew
themselves (OAuth client credentials).

**Relation with `llm-gateway`.** The two modules do the same thing at the boundary — authenticate,
authorize, open a credential, inject, send through the egress guard — for different destinations.
What they share (the sealed-value library with its cache, the egress guard, the authenticated
caller) is kernel; each keeps its credentials in its own table;
what differs (provider families, model catalogue, token counting on one side; connections and
presentation schemes on the other) stays in each module. `llm-gateway` does not use the broker for
its provider keys: that would add a dependency for no benefit.

### 9.2 Pseudonymization (`pseudonymization`, v0.7)

**What it does.** It has two faces.

- **A direct service**, for any use: a tenant's program sends a personal value, or a text, and gets
  back tokens in place of the personal data; an authorized program can ask to restore them, even
  much later. The same value always gives the same token within the tenant (so data stays joinable
  across records and across calls) and a different token in another tenant. The link between token
  and value is kept in the module's token vault (section 9.3). Restoring needs a specific permission.
- **A service for `llm-gateway`**, through its port (section 9.4): pseudonymize a request before it
  leaves, restore the answer when it comes back.

**The rules belong to the tenant.** The tenant admin chooses which kinds of personal data are
protected (e-mail, phone, IBAN, tax code, card number, custom patterns and term lists; names and
addresses later, with statistical detection), and for which of its service accounts or models the
protection applies.

**The flow through `llm-gateway`:**

```text
application ──▶ "Write to mario.rossi@example.com about IBAN IT60X0542811101000000123456"
                     │  llm-gateway: authenticate, authorize, limits
                     │  Pseudonymizer.Protect: detect and replace with the tenant's rules
                     ▼
provider    ◀── "Write to [EMAIL_K7Q2] about IBAN [IBAN_M3X9]"
provider    ──▶ "Dear [EMAIL_K7Q2], about [IBAN_M3X9] ..."
                     │  Pseudonymizer.Restore: tokens back to values
                     ▼
application ◀── "Dear mario.rossi@example.com, about IT60X0542811101000000123456 ..."
```

**Points the sprint design must settle** (listed here so that they are not discovered late):

- **Streaming answers.** Models send the answer in small pieces; a token can be split between two
  pieces. Restoration must hold back the last few characters of each piece until it knows they are
  not the start of a token.
- **What the model does with tokens.** A model may change a token's format (spacing, case) or
  invent a token that was never issued. The token format must be easy for a model to copy exactly,
  and restoration must leave unknown tokens untouched.
- **Detection is not perfect.** Data that the rules do not recognise reaches the provider. The
  documentation must say so plainly; pseudonymization lowers the risk, it does not guarantee
  absence of personal data.
- **Usage and audit.** Counts of protected values per tenant; no personal value ever in logs,
  metrics or audit records.

### 9.3 Decision K-12 — the token vault (accepted, P-9)

**Amended on 2026-12-23 by the maintainer**, with the acceptance of the
[pseudonymization proposal](pseudonymization-high-level-design.md) (S-4, S-5). The vault stays, but belongs to a *scope* named by
the caller, not to the whole tenant; without a scope, tokens live for one call and nothing is stored. Tokens are numbers
unique in the scope (`<EMAIL_1>`), not random codes, and each word of a name has its own. The text below is kept as it was accepted.

**The question.** To restore personal data, something must remember which token stands for which
value. Where is that kept, and for how long?

**What the patterns offer.** Three families are in use:

| | 1. Only for the call | 2. Vaultless | 3. Token vault |
|---|---|---|---|
| How it works | the list "token → value" lives in memory during one request | the token is the value encrypted deterministically; the key turns it back | a persistent table links token and value |
| Where it is used | gateway plug-ins that keep the tokens in the state of the request | cloud de-identification services (deterministic and format-preserving encryption) | privacy vaults built for language models; payment-card tokenization |
| Same token across calls | no | yes | yes |
| Erasing one person | nothing is stored | impossible without changing the key, which breaks everybody's tokens | delete that person's rows |
| Token length | short | long, or format-preserving | short, any format |

**Why the token vault.** The first family breaks as soon as a conversation spans several calls and
the application changes its history between them — for example when an agent compacts its context
and drops old messages or old tool results: the same value can get another token, and the
provider's prompt cache is lost. The second family cannot erase one person (a right the GDPR gives
every person) and produces long tokens, which models tend to alter. The token vault gives the same
short token to the same value in every call of the tenant, survives compaction and multi-agent
work, keeps the prompt cache effective, and erases a person by deleting rows.

**What is in the vault.** One table, owned by the `pseudonymization` module (rule K-5):

| Column | Content |
|---|---|
| tenant | the tenant (row-level security, as every tenant table) |
| token | random and short, for example `[EMAIL_K7Q2]`; unique within the tenant; **not** computed from the value |
| kind | the kind of personal data (e-mail, IBAN, …) |
| blind index | the keyed fingerprint (HMAC) of the value in the domain (`pseudonymization`, index), to find a value already in the vault |
| value | the original value, **encrypted** in the domain (`pseudonymization`, values), bound by AAD to tenant, token and key version |
| key version, created, last used | for rotation and retention |

**Why the value is encrypted, not in plaintext.** Pandokos erases a tenant by destroying its data
key (crypto-shredding, ADR 0067 and 0068): its data becomes unreadable everywhere, backups
included, without hunting for copies. Personal values stored in plaintext would survive that: they
would stay readable in every backup of the database. And Pandokos keeps the rule of ADR 0008 — a copy
of the database holds nothing usable. Encryption costs little: it is the same kernel library used
for credentials (P-8), in another key domain.

**Why the token is random and the lookup uses a blind index.** To give the same token to the same
value, Pandokos must ask the vault "is this value already there?". An encrypted value cannot be
searched, so the vault keeps beside it a keyed fingerprint of the value (the blind index) and
searches that. The token itself is drawn at random: it says nothing about the value, even to
someone holding the key. When a person's rows are deleted, the link is gone for good — nobody can
find out which value a token stood for.

**The flow through `llm-gateway`.** For each request, the module detects the personal values,
computes their blind indexes, and in **one query** finds the tokens of the values already known and
creates those that are new. It sends the protected request and restores the answer with the list it
has just read. A few milliseconds, against the seconds of a model call.

**What the provider sees.** The same token for the same person in every call of the tenant. It does
not know who the person is, but it can tell it is the same one. That is the normal behaviour of a
vault; the data remains pseudonymized data in the sense of the GDPR.

**Retention and erasure.**
- A person: their rows are deleted on request; their tokens can no longer be restored.
- Unused entries: deleted by the worker after a period the tenant admin sets.
- A tenant: its data key is destroyed, and every value with it, backups included.

**Who can read.** Restoring a token through the direct service needs a dedicated permission, and
every restoration is in the audit log, with the token and never the value. Restoring an answer
inside `llm-gateway` is part of the call the caller was already allowed to make, and gives back
only values of its own tenant.

**Ownership.** The vault is a table of the `pseudonymization` module; the kernel lends only its
keys and its sealed-value library — the same rule as P-8. Any other module that needs
pseudonymization goes through the module's port, never to its table.

### 9.4 Decision K-11 — two modules, one optional dependency (accepted, P-6)

**The question.** Pseudonymization could be built *inside* `llm-gateway` (one larger module), or as
a **separate module** that `llm-gateway` uses.

**Option 1 — one larger module.** No dependency between modules. But pseudonymization would exist
only for model calls: the direct service, the broker, or any future use could not reach it without
going through the gateway. The gateway, already the largest module, would grow further and mix two
responsibilities (routing to models; protecting personal data).

**Option 2 — two modules, `llm-gateway` depends on `pseudonymization` through a port.** Each module
has one responsibility. Pseudonymization is reusable: its direct service exists from day one, and
the broker could later use it the same way. The link is one interface owned by `llm-gateway`,
connected in the composition root; the gateway works without it. The cost is that interface and a
small adapter.

**Decision proposed: option 2.** It is what the patterns recommend — high cohesion and single
responsibility per module, dependency inversion through a port owned by the consumer, optional
dependency with a null implementation. Because both modules are in the same process (K-2), the call
costs no network round trip.

## 10. What version 1.0 promises (accepted, P-2)

Version 1.0 is the point where Pandokos promises compatibility: every 1.x release must keep working
for whoever used 1.0. The promise covers what users and operators touch from outside:

- the APIs of the three modules — the inference API of `llm-gateway` (the endpoints compatible with
  the providers), the API of `credential-broker`, the API of `pseudonymization` — and the
  administration API, organizations included;
- the format of events and the published event types;
- the format of declarative documents;
- configuration keys and Helm chart values.

It does **not** cover the module contract of section 8. That contract stays under `internal/`, so
we can still change it after 1.0.

**Why.** When 1.0 ships, the contract will have three users, but all three written by us in the same
repository. Promising it as an API for third parties would freeze it before anyone outside has
tried to build on it. When a module runs out-of-process (section 6), its contract becomes a public,
versioned network API, and from then on it is promised.

## 11. Roadmap proposal

### 11.1 Releases

| Release | Theme | Epics | Sprints |
|---|---|---|---|
| v0.4.0 | Scale-out | 8 (done), ready to tag | — |
| v0.5.0 | Kernel and organizations | **14** Kernel boundary, then 13 Organizations | 3 + 4 |
| v0.6.0 | Credential broker | **15** Credential broker | 3 |
| v0.7.0 | Pseudonymization | **16** Pseudonymization | 4 |
| v1.0.0 | Hardening | 10, extended to the three modules | 3 or more |
| unscheduled | More providers | 9 | — |

Epic numbers 14, 15 and 16 are new.

### 11.2 Epic 14 — Kernel boundary (v0.5, before organizations)

Three sprints. After each one the product works and could be released; users see no difference.

| Sprint | What it does |
|---|---|
| 14.1 Inventory and rule | An ADR that records the decisions of this document. The ownership map of packages and tables. The import test and the linter rule, with today's violations listed as known exceptions. |
| 14.2 The move | Packages moved to `internal/kernel/…` and `internal/modules/llmgateway/…` (mechanical: Go tooling rewrites the imports). `vault` split into kernel keys and sealed-value library, and `llm-gateway` provider credentials (table, validator). `resolver` moved into `llm-gateway`. No behaviour change. Fewer known exceptions. |
| 14.3 The contract | The module interface and the composition root. `admin` split into kernel handlers and `llm-gateway` handlers. Declarative export, tenant export, deletion and move driven by the list of modules. Encrypt, decrypt and keyed fingerprint per key domain. Permissions declared by the module. Migrations per owner from here on. No known exceptions left. |

Then **epic 13 — Organizations** (13.1 to 13.4), unchanged in content, built inside the kernel:
the organization level, the organization KEK, the organization audit log and events are kernel
features from the start; limits and usage totals per organization are `llm-gateway` features that
use them.

**Why before organizations.** Epic 13 changes precisely the packages that epic 14 reorganizes:
authentication, authorization, administration, keys, limits, usage. Doing the boundary first means
organizations are written once, in the right place.

### 11.3 Epic 15 — Credential broker (v0.6)

| Sprint | What it does |
|---|---|
| 15.1 Connections | The module and its tables; connections (address, presentation scheme) and their credentials sealed in the broker's key domain; administration API, permissions, declarative kinds, audit. |
| 15.2 The brokered call | The call listener: authenticate, authorize the connection, inject, send through the egress guard, answer; errors and timeouts; metrics without secrets. |
| 15.3 Lifecycle and proof | Export, deletion and move of a tenant's connections; organization and cell behaviour; end-to-end tests against real HTTP services; operator and user documentation. |

### 11.4 Epic 16 — Pseudonymization (v0.7)

*Superseded by the plan of [epic 16](../epics/16-pseudonymization/epic.md) (2026-12-23): five sprints, the recognizer first.*

| Sprint | What it does |
|---|---|
| 16.1 The token vault | The module and its token vault: random tokens, blind index, values encrypted; the direct protect and restore API; the restore permission; retention and erasure of a person's entries; audit without personal values. |
| 16.2 Detection and rules | The tenant's rules: kinds of personal data, patterns, term lists, scope by service account and model; detection in free text. |
| 16.3 Inside the gateway | The `Pseudonymizer` port of `llm-gateway` and its adapter; protect requests and restore answers through the vault with one query per request, streaming included, for every provider family. |
| 16.4 Lifecycle and proof | Export, deletion and move; tests with provider SDKs and with streaming; documentation of what detection does and does not catch. |

### 11.5 v1.0 — Hardening

Epic 10 keeps its content and adds the two new modules to the independent security assessment, the
threat model, the fuzzing targets, the restore drill and the upgrade test. Its sprint count is
re-estimated when epic 16 is designed.

### 11.6 After 1.0, only when a concrete need appears

- Counters, limits and organization or platform credentials for the broker.
- Statistical detection of names and addresses for pseudonymization.
- A public, versioned kernel API and workload identity, for the first module run out-of-process.
- Mode B encryption, for a module that encrypts large data.
- A schema and a database role per module, if a module is run or audited separately.
- A KEK per organization held by the customer (already decided in the organizations design).

### 11.7 Impact on installations

Epic 14 changes no API, no configuration key, no Helm value, no stored data format and no migration
history: upgrading from v0.4 to a build after epic 14 is an ordinary minor upgrade. Epics 15 and 16
add new tables, APIs and configuration keys; nothing existing changes, and a tenant that does not
use the new modules sees no difference.

## 12. Decisions

### 12.1 Taken by the maintainer (2026-12-10)

| # | Question | Answer |
|---|---|---|
| P-1 | Which vertical comes first? | The credential broker (v0.6), then pseudonymization (v0.7). Both are part of 1.0. |
| P-2 | What does 1.0 promise? | The external surfaces only; the module contract stays internal (section 10). |
| P-3 | How are the keys of different modules separated? | One subkey per key domain, derived from the tenant's data key (section 7.2). |
| P-4 | Do the packages physically move? | Yes, with the module named `llm-gateway` (section 5.3). |
| P-5 | One release or two for the boundary and organizations? | One v0.5; then v0.6 with the broker and v0.7 with pseudonymization. |

The maintainer also set: the base function of the broker is credential injection only; the
pseudonymization of model calls protects the request and restores the answer, with rules set by the
tenant; the choice between one larger module and two modules was delegated to this document
(section 9.4).

Then, after the second and third versions of this document:

| # | Question | Answer |
|---|---|---|
| P-6 | Pseudonymization inside `llm-gateway`, or a separate module used through a port? | A separate module with an optional dependency (K-11, section 9.4) |
| P-7 | Module names | `llm-gateway`, `credential-broker`, `pseudonymization`; Go packages `llmgateway`, `credentialbroker`, `pseudonymization` (section 5.3) |
| P-8 | Where do the modules' secrets live? | The kernel holds the keys and offers a sealed-value library with its cache; each module keeps its own data in its own tables (sections 5.3, 9.1). Reopened once: a first answer placed a shared credential store in the kernel; the criterion "the kernel holds keys, modules hold data" replaced it |
| P-9 | Where are personal values and tokens kept? | In a token vault owned by the `pseudonymization` module: random short tokens, a blind index, values encrypted in the module's key domain; erasure per person, retention set by the tenant (K-12, section 9.3). Reopened twice: a first answer kept tokens only in memory for one call, which breaks when an application compacts its history between calls. Amended on 2026-12-23: the vault belongs to a scope (section 9.3) |
