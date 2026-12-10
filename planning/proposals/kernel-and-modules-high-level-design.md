---
title: Kernel and modules — high-level design and roadmap proposal
status: proposal
date: 2026-12-10
---

# Kernel and modules: high-level design and roadmap proposal

## 0. How to read this document

This document proposes how to reorganize the code of Pandokos so that, besides the language-model
proxy it is today, it can later host other products — "verticals" — that share the same security
foundation. It starts from an earlier draft (kept outside the repository, dated 2026-12-04),
compares it with the code as it is now and with the accepted
[organizations design](organizations-high-level-design.md), and proposes what to keep, what to drop
and where the work fits in the roadmap.

It is written for a reader who knows software engineering but not every technical term of
cryptography and Go packaging. Section 1 is a glossary: every term used later is explained there in
plain words. Sections 2 to 4 describe the situation today and the goal. Sections 5 to 10 explain the
proposal one topic at a time; each decision says what it means, gives an example, names the
alternatives and says why one was chosen. Section 11 is the roadmap and section 12 lists the
decisions the maintainer is asked to take, each with its options.

This is a proposal, not a frozen design. Sprint designs follow the usual lifecycle once it is
accepted.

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
graph**.

**`internal/`.** A Go rule: code under a directory named `internal` can be imported only by code
inside the same repository. It is how Go marks code as "not a public library": we can change it at
any time without breaking anybody outside.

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

**Vertical.** A product with its own business purpose: "proxy for language models", "credential
broker", "pseudonymization service". Each vertical serves a different need of the same customers.

**Kernel.** The part of the code that every vertical needs and that is about security and tenancy:
who the tenants and organizations are, who is calling, what they may do, how secrets are encrypted,
what is written in the audit log, how events are published, how a tenant is exported, deleted or
moved. In an operating system, the kernel is the trusted core that applications use; the word is
used here with the same meaning.

**Module.** The code of one vertical. It uses the kernel's services and owns its own data, but does
not reimplement security. The language-model proxy becomes the first module, named `llm`.

**Runtime shell.** The code that is neither kernel nor module: starting the binary, reading the
configuration, opening the listeners, metrics and logs, the command-line tool. It assembles kernel
and modules into a running program.

**Boundary.** The line between the kernel and the modules. "Enforcing the boundary" means making it
impossible, by an automatic check, for module code to use kernel code it is not supposed to use.

**Composition root.** The one place in the program (here `cmd/pandokos`) where the kernel is built
and the modules are listed and plugged in. Reading it tells you exactly which modules the binary
contains.

**Port and adapter.** A design pattern (also called "hexagonal architecture"). A module declares
the interfaces it needs — the **ports**, for example "give me the credential of this provider".
Separate code — the **adapter** — implements the port using the kernel or the database. The module
depends only on its ports, so it can be tested with fakes and does not know the kernel's internals.
The gateway already works this way: `internal/gateway` declares its ports and `internal/resolver`
implements them.

**Anti-corruption layer.** The adapter layer seen from another angle: it translates between the
kernel's vocabulary and the module's vocabulary, so that a change in one does not spill into the
other.

**Fitness function.** An automated test that checks a property of the architecture, not a
behaviour: for example "no package under `modules/` imports a package under `kernel/internal`".
The repository already has such tests (`test/repo/imports_test.go`).

**Strangler fig / branch by abstraction.** A way to restructure software without stopping it: put
an interface in front of the old code, move the implementation behind the interface step by step,
and keep the product releasable after every step. Named after a plant that grows around a tree.

### 1.3 Identity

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

### 1.4 Keys and encryption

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

**Key domain.** A term introduced by this document: one **separate use** of a tenant's keys. It is
named by two words, the module that uses it and the purpose: ("llm", "provider credentials"),
("broker", "connection credentials"), ("pseudonymization", "tokens"). Each key domain gets its own
subkey (by HKDF, with a label built from the two words) and its own AAD label. The effect: data
encrypted for one domain cannot be decrypted in another domain, even inside the same tenant, and
a bug in one module cannot read the secrets of another.

**Crypto-shredding.** Deleting data by destroying the key that encrypts it, instead of finding and
erasing every copy (including backups). Pandokos erases a tenant this way (ADR 0067, 0068).

**Mode A — encryption as a service.** The module gives the kernel a plaintext and receives a
ciphertext, and the other way round. The keys never leave the kernel.

**Mode B — data key generation.** The kernel gives the module a fresh data key in plaintext (plus
its wrapped copy to store); the module encrypts the data itself, then forgets the key. It is how
cloud key services handle large files: you do not send a gigabyte to the key service. The cost is
that a plaintext key is in the module's hands.

### 1.5 Data and events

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

Pandokos today is one product: a multi-tenant proxy for language-model providers. Since the
organizations design it has three levels — platform, organization, tenant — although the
organization level will only be built in v0.5.

The code is one Go binary with 42 packages under `internal/`. Looking at who imports whom, there is
already an order: the packages that do security (tenants, authentication, authorization, keys,
audit, events) do not import the packages that do the proxy (gateway, catalogue, prices, usage,
limits). The proxy code uses the security code, not the reverse. So the kernel already exists in
practice. What it lacks is:

- **a name and a place**: the security packages sit next to the proxy packages, in the same flat
  directory; a new developer cannot tell which is which;
- **a rule**: nothing prevents proxy code from reaching into the internals of the security code;
- **a seam for a second vertical**: the administration handlers, the declarative export, the tenant
  export, deletion and move all know the proxy's tables by name. A second vertical would have to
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

Two new verticals are expected:

- a **credential broker**: a tenant's programs call an external system (a CRM, a database, a SaaS
  API) through Pandokos; Pandokos holds the credential and adds it to the outgoing request, so the
  program never sees the secret;
- a **pseudonymization service**: a tenant sends personal data (a name, a tax code) and receives a
  token in its place; only an authorized caller can turn the token back into the original value.

Both need exactly what the proxy needs: tenants inside organizations, service accounts and their
tokens, permissions, encrypted secrets, an audit log, events, export and deletion of a tenant's
data. The goal is that they get all of this from the kernel, without copying it and without
changing the proxy.

A picture of the target:

```text
             ┌──────────────────────────────────────────────────────────────┐
 runtime     │ cmd/pandokos (composition root) · server · config · cli ...  │
 shell       └──────────────────────────────────────────────────────────────┘
                 │ builds the kernel, then plugs in each module
             ┌───────────────┐  ┌───────────────────┐  ┌───────────────────┐
 modules     │ llm (today)   │  │ broker (after 1.0)│  │ pseudonymization  │
             │ gateway,      │  │                   │  │ (after 1.0)       │
             │ catalogue,    │  │                   │  │                   │
             │ prices, usage,│  │                   │  │                   │
             │ limits        │  │                   │  │                   │
             └───────┬───────┘  └─────────┬─────────┘  └─────────┬─────────┘
                     │   only through the kernel contract        │
             ┌───────▼────────────────────▼──────────────────────▼─────────┐
 kernel      │ tenancy (platform, organization, tenant) · identity and      │
             │ authentication · authorization · keys and encryption ·       │
             │ audit · events · egress · export, deletion and move          │
             └──────────────────────────────────────────────────────────────┘
                                   one PostgreSQL database
```

Modules never talk to each other directly and never read each other's tables.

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

**Repository layout with `internal/kernel` and `internal/modules/llm`.** Kept (section 5).

**A five-phase migration ending with a standalone kernel process and an external sample module.**
Shortened to three steps, all before the organizations work, all inside one binary (section 11).
Running the kernel as a separate process is not planned before 1.0.

**Health Data Vault, Document Vault.** Dropped: no real demand.

**Post-quantum cryptography.** Dropped for now. Every key format in Pandokos already carries a
version label (for example `pandokos/dek/v1`), so a future change of algorithm remains possible
without redesign.

## 5. The boundary: what goes where, and how it is enforced

### 5.1 Decision K-1 — what the kernel is

**What it means.** The kernel contains what every vertical needs and nothing else: tenancy at three
levels; identity and authentication of people and programs; authorization (permissions and roles);
keys and encryption; the audit log; events; the egress guard (the rules on which external addresses
Pandokos may call); and the lifecycle of a tenant's data (export, deletion, move between cells).

**Example.** "Is this API key valid, and which service account of which tenant does it belong to?"
is a kernel question. "Which OpenAI model does this request go to, and how much does it cost?" is an
`llm` module question.

**Why.** A vertical that had to answer the first question by itself would duplicate the most
security-sensitive code of the product.

### 5.2 Decision K-2 — a modular monolith, no microservices before 1.0

**What it means.** Kernel and modules stay in one binary and one database. Each module is compiled
in. Nothing is loaded at run time.

**Alternatives.**
- *Microservices now* (a kernel service and one service per vertical). Every call between them
  becomes a network call, which must be authenticated, encrypted, retried and monitored; deployment
  and upgrades get much harder; and we would freeze an interface before a second module has tested
  it.
- *Plugins loaded at run time* (Go plugins, WebAssembly). Go plugins are fragile (exact same
  compiler and library versions required) and a plugin is code we did not review inside our
  process.

**Why.** The common advice is to draw module borders inside one deployable first, where moving a
border costs an afternoon, and to split into services only when a concrete need appears (different
scaling, a different team, a separate security certification).

### 5.3 Decision K-3 — three areas in the source tree

**What it means.**

```text
internal/kernel/...        tenancy, identity, authorization, keys, audit, events, lifecycle
internal/modules/llm/...   gateway, catalogue, prices, usage, ledger, limits, reports
internal/...               runtime shell: server, config, cli, telemetry, health, ...
cmd/pandokos               the composition root
```

**Today's packages, classified** (numbers are lines of Go without tests):

| Area | Packages |
|---|---|
| Kernel | `tenant` (119), `authn` (1778), `authz` (592), `jwks` (797), `oidc` (522), `certbundle` (67), `account` (1258), `password` (293), `session` (229), `secret` (85), `audit` (194), `auditchain` (302), `idem` (341), `outbox` (1266), `egress` (389), `lifecycle` (316), `tenantmove` (3245), `tenantexport` (364), the core of `store` (1026), the key part of `vault` |
| Module `llm` | `gateway` (2048), `family/*` (512), `pricing` (606), `catalog` (1532), `usage` (395), `ledger` (814), `limits` (7475), `reports` (433), `resolver` (778), the provider-credential part of `vault` |
| Runtime shell | `cmd/pandokos`, `server` (619), `config` (3599), `cli` (6472), `telemetry` (2602), `health`, `buildinfo`, `requestid`, `valkey`, `apigen`, `permdoc` |
| Mixed, to split | `admin` (13220), `adminapi` (17076, generated), `vault` (4257), `declare` (2748), `store/queries` and the migrations |

**The four mixed packages.**

- `vault` does two jobs. One is the key machinery: the KEK providers (file and transit), the KEK
  versions, the wrapped data keys, the envelope format, the self-test. That is kernel. The other is
  the proxy's provider credentials: storing an OpenAI or Anthropic key, opening it for the gateway
  with a cache, checking it against the provider. That is the `llm` module. The rule "only one
  package may use the encryption libraries" moves with the key machinery.
- `admin` holds every administration handler. Tenants, organizations, accounts, roles, issuers,
  keys, audit, events and lifecycle are kernel; providers, models, prices, limits, credentials and
  usage reports are `llm`. Each side registers its own routes.
- `adminapi` is generated from one OpenAPI document. It stays **one document**, because the operator
  sees one administration API; each operation is labelled with the part of the code that owns it.
- `declare` (the declarative export and apply of ADR 0066) knows the kinds of both sides. It becomes
  a kernel mechanism; each owner declares its own kinds to it.

### 5.4 Decision K-4 — the import rule, checked automatically

**What it means.** A module may import the kernel's public packages and its own packages. It may
not import another module, nor a kernel package marked internal. The kernel never imports a module.
A repository test and the linter check this on every build.

**Example.** If someone writes, inside the `llm` module, code that reads the `tenant_data_key`
table directly instead of asking the kernel to decrypt, the build fails.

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
| Module `llm` | `provider`, `provider_endpoint`, `provider_credential`, `model`, `model_tenant_grant`, `tenant_model_restriction`, `price_import`, `price_version`, `price_rate`, `tenant_price_version`, `tenant_price_rate`, `usage_record`, `usage_record_default`, `usage_rollup`, `usage_rollup_state`, `limit_rule`, `platform_limit_rule`, `limit_event` |

The organization tables of epic 13 will belong to the kernel.

**Alternatives.** A separate PostgreSQL schema and a separate database role per module would let
the database itself refuse a forbidden read. It is the stronger form, but it means moving existing
tables and multiplying roles and grants (ADR 0081 already defines a role per process). It is kept
for the day a module is run separately; until then the test is enough.

**Migrations.** The existing migrations 0001 to 0020 have already been applied by every
installation; moving or renumbering them would make the installation refuse to start. They stay
where they are, as the shared history, even though some of them create `llm` tables. From the
boundary onwards each owner has its own migration directory: the kernel's are applied first, then
each module's in the order of the composition root.

### 5.6 Decision K-6 — modules talk through events or through ports

**What it means.** If one module needs something from another, either it reacts to the other's
events (for example: the broker publishes "credential revoked"), or it declares a port that an
adapter implements by calling the other module's Go interface. It never reads the other's tables.

**Why.** It keeps each module free to change its tables, and it is what makes a later extraction to
a separate process possible.

## 6. Module identity — Decision K-7

**The question.** The draft proposed that each module should prove its identity to the kernel, the
way a program proves its identity with an API key. Should we do it now?

**What "in the same process" changes.** Today, and for the foreseeable future, all modules are
compiled into the same binary. When the `llm` module asks the kernel to decrypt a credential, it
does so with an ordinary function call inside the same memory. There is no network, no message that
could be forged in transit, no other program in between.

**Why the check would protect nothing.** Code inside the binary is code we wrote, reviewed and
compiled. It has the same privileges as the kernel: it can read any memory of the process, open any
database connection the process has, call any function. If such code were malicious, it would not
need to pass the kernel's identity check — it could skip it. An identity check between two pieces
of the same program is like a lock on a door inside a room whose walls are made of paper.

What does protect us in-process are the things this document already proposes: the import rule
(section 5.4), so that a module cannot accidentally use kernel internals; key domains (section 7),
so that a bug in one module cannot decrypt another module's data even by mistake; code review; and
the label of the module in every audit record and key domain.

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

### 7.2 Decision K-8 — key domains

**What it means.** Today there is one use of the tenant's keys: provider credentials. With more
modules there will be several: the broker's connection credentials, the pseudonymization tokens. A
**key domain** is one of those uses, named by the module and the purpose. The kernel gives each
domain its own subkey (same recipe as step 2 above, with a label such as
`pandokos/broker/v1/connection-credentials`) and puts the domain's label in the AAD.

**Example.** The broker stores a CRM password for tenant A. It is encrypted with the subkey of
domain ("broker", "connection credentials"). If a bug in the `llm` module tried to decrypt it as a
provider credential, it would use another subkey and another AAD, and decryption would fail. The
two modules share the tenant's data key but cannot read each other's secrets.

**Nothing changes for existing data.** The `llm` module's domain keeps exactly today's labels, so
every credential already stored decrypts as before. No migration, no re-encryption.

**Deletion still works the same way.** All domains of a tenant derive from the same data key.
Destroying the tenant's wrapped data key (crypto-shredding) makes every domain of every module
unreadable at once.

**Alternative.** Give each module its own wrapped data key per tenant. It would allow erasing one
module's data of a tenant without touching the others, but it multiplies the stored keys, the
rotation work and the deletion steps. Nobody has asked for per-module erasure. (Decision P-3.)

### 7.3 Decision K-9 — only mode A

**What it means.** A module asks the kernel "encrypt this value for domain X, record Y" and "decrypt
this ciphertext". It never receives a key.

**Why not mode B.** Mode B (the kernel hands the module a plaintext data key) is the right tool for
encrypting large files or streams, where sending everything through the kernel would be slow. None
of the planned verticals encrypts large data: credentials and pseudonymization mappings are a few
hundred bytes. Mode B would put plaintext keys in module code for no benefit. It is added if a module
ever needs it.

## 8. The module contract — Decision K-10

**What it means.** A module is plugged into the binary through one small Go interface. A sketch, to
be finalized in the sprint design:

```go
// Module is one vertical compiled into the binary.
type Module interface {
	Name() string                        // "llm": also the label in key domains and audit records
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
organization, the authorization check, encrypt and decrypt per key domain, the audit log, event
publication, the egress guard, and database transactions already scoped to the tenant.

The composition root lists the modules:

```go
modules := []kernel.Module{llm.New()} // later: broker.New(), pseudonymization.New()
```

**Why a single contract.** Today adding a vertical would mean editing the administration handlers,
the declarative export, the tenant export, the deletion job and the move tool, each of which knows
the proxy's tables by name. With the contract, those kernel mechanisms walk the list of modules and
ask each one; a new module changes none of them.

## 9. The two future verticals

### 9.1 Credential broker

A program of tenant A wants to call a CRM. Instead of holding the CRM password, it calls Pandokos
with its own service-account token; Pandokos checks the permission, decrypts the CRM password from
its key domain, adds it to the outgoing request, sends the request through the egress guard, and
returns the response. The password never leaves Pandokos. This pattern is called **credential
injection**.

It is very close to what the proxy already does with provider keys: encrypted credentials, an
opener with a cache, egress rules, a validator. Making the broker the second module would turn that
code into a shared piece before a third module copies it.

### 9.2 Pseudonymization

Tenant A sends "Mario Rossi" and receives a token such as `psn_7f3a…`. The same name always gives
the same token within tenant A (so data stays joinable), and a different token in tenant B. Only a
service account with a specific permission can ask "what is behind `psn_7f3a…`?". It needs a key
domain to compute the tokens, a table of reversible mappings, and strict permissions. Values are
small, so mode A is enough. Later it could be combined with the proxy, so that prompts reach a
model provider with personal data already replaced.

**Order.** Which comes first is decision P-1. The broker reuses more existing code and changes the
proxy less; pseudonymization may be more requested by customers with personal data.

## 10. What version 1.0 promises

**The question.** Version 1.0 is the point where Pandokos promises compatibility: every 1.x release
must keep working for whoever used 1.0. What exactly falls under that promise?

**Proposal (decision P-2).** The promise covers what users and operators touch from outside:

- the inference API (the endpoints compatible with the providers) and the administration API,
  organizations included;
- the format of events and the published event types;
- the format of declarative documents;
- configuration keys and Helm chart values.

It does **not** cover the module contract of section 8. That contract stays under `internal/`, so
we can still change it after 1.0.

**Why.** At 1.0 the contract will have exactly one user, the `llm` module. An interface designed
with only one user almost always turns out to be wrong in some detail when the second user arrives.
Promising stability before the broker or the pseudonymization service has used it would freeze our
first guess. When a module runs out-of-process (section 6), its contract becomes a public,
versioned network API, and from then on it is promised.

## 11. Roadmap proposal

### 11.1 A new epic before organizations

**Epic 14 — Kernel boundary**, in **v0.5**, before epic 13 (organizations). Three sprints. After
each one the product works and could be released; users see no difference.

| Sprint | What it does |
|---|---|
| 14.1 Inventory and rule | An ADR that records the decisions of this document. The ownership map of packages and tables. The import test and the linter rule, with today's violations listed as known exceptions. |
| 14.2 The move | Packages moved to `internal/kernel/…` and `internal/modules/llm/…` (mechanical: Go tooling rewrites the imports). `vault` split into kernel keys and `llm` credentials. `resolver` moved into the `llm` module. No behaviour change. Fewer known exceptions. |
| 14.3 The contract | The module interface and the composition root. `admin` split into kernel handlers and `llm` handlers. Declarative export, tenant export, deletion and move driven by the list of modules. Encrypt and decrypt per key domain. Permissions declared by the module. Migrations per owner from here on. No known exceptions left. |

Then **epic 13 — Organizations** (13.1 to 13.4), unchanged in content, built inside the kernel:
the organization level, the organization KEK, the organization audit log and events are kernel
features from the start; limits and usage totals per organization are `llm` features that use them.

**Why before organizations.** Epic 13 changes precisely the packages that epic 14 reorganizes:
authentication, authorization, administration, keys, limits, usage. Doing the boundary first means
organizations are written once, in the right place. Doing it after would mean writing them and then
moving them.

**Cost.** v0.5 grows from four sprints to seven.

### 11.2 Releases

| Release | Theme | Epics |
|---|---|---|
| v0.4.0 | Scale-out | 8 (done), ready to tag |
| v0.5.0 | Kernel and organizations | 14, then 13 |
| v1.0.0 | Hardening | 10 |
| after 1.0 | Second module | credential broker and pseudonymization, order to decide (P-1) |
| unscheduled | More providers | 9 |

### 11.3 After 1.0, only when a concrete need appears

- A public, versioned kernel API and workload identity, for the first module run out-of-process.
- Mode B encryption, for a module that encrypts large data.
- A schema and a database role per module, if a module is run or audited separately.
- A KEK per organization held by the customer (already decided in the organizations design).

### 11.4 Impact on installations

None. Epic 14 changes no API, no configuration key, no Helm value, no stored data format and no
migration history. Upgrading from v0.4 to a build after epic 14 is an ordinary minor upgrade.

## 12. Decisions requested from the maintainer

**P-1 — Which vertical comes first after 1.0?**
- *Credential broker first.* Reuses the provider-credential code that exists; removes the risk of a
  third copy of credential logic; changes the proxy very little.
- *Pseudonymization first.* New code almost entirely; possibly more demanded by customers handling
  personal data; could be combined with the proxy for prompt redaction.
- Proposal: broker first.

**P-2 — What does 1.0 promise?**
- *Only the external surfaces* (APIs, events, declarative documents, configuration, Helm values);
  the module contract stays internal.
- *Also the module contract*, as a Go API that third parties could build modules against.
- Proposal: only the external surfaces (section 10).

**P-3 — How are the keys of different modules separated?**
- *One subkey per key domain*, derived from the tenant's one data key (section 7.2). No new stored
  keys, same deletion, today's scheme.
- *One wrapped data key per module and tenant.* Allows erasing one module's data of a tenant on its
  own; more keys to store, rotate and delete.
- Proposal: one subkey per key domain.

**P-4 — Do the packages physically move?**
- *Move them* to `internal/kernel` and `internal/modules/llm`. The directory tells every reader
  which side a package is on; the linter rule is one pattern per area. Costs one mechanical sprint
  and touches many import lines.
- *Leave them where they are* and enforce the rule with a list of package names. Cheaper now; the
  list must be kept up to date forever and the layout does not show the design.
- Proposal: move them.

**P-5 — One release or two?**
- *One v0.5* with epic 14 then epic 13.
- *Two releases*: v0.5 with only the boundary, v0.6 with organizations. A release with no visible
  feature gives adopters nothing to try, and costs a full release cycle.
- Proposal: one v0.5.
