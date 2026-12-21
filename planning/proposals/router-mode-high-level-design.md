---
title: Router mode and the Pandokos inference contract — high-level design and roadmap proposal
status: proposed
date: 2026-12-20
---

# Router mode and the Pandokos inference contract: high-level design and roadmap proposal

## 0. How to read this document

Today the `llm-gateway` module is a transparent proxy: a caller speaks a provider's own API, and
Pandokos forwards the request unchanged with the tenant's credential. This document proposes a
second way of using the same module, the **router mode**, in which the caller no longer knows which
provider or model answers. The caller holds a virtual key, sends a conversation in one format that
belongs to Pandokos, and states what it needs in business terms. Which provider, which model, with
which reasoning level, with which fallback: all of that is configuration of the service account,
changed on a running system without touching the caller.

Section 1 is a glossary. Section 2 says where the product is today. Section 3 states the goal.
Section 4 is the proposal, one topic at a time; each decision has an identifier (`R-1`, `R-2`, …),
says what it means, and names the alternative it was chosen over. Section 5 says what changes in
what the product promises. Section 6 lists the alternatives that were considered as a whole.
Section 7 is the roadmap proposal. Section 8 lists the points that are still open. Section 9 lists
the sources. Section 10 records the maintainer's decisions.

**Where this stands (2026-12-21).** The roadmap to version 1.0 does not change. The steps of
section 7 belong to a roadmap that will be opened after 1.0; until then this document is the
material that roadmap starts from, and nothing in it is scheduled.

This is a proposal, not a frozen design. Nothing in it was built or run: what is said about
providers and client frameworks comes from their documentation and source code, read on the dates
given in section 9.

## 1. Glossary

**Passthrough mode.** What the gateway does today. The caller sends a request in a provider's own
format; Pandokos authenticates, checks the model, applies limits, replaces the credential, forwards
the body as received and records the usage.

**Router mode.** What this document proposes. The caller sends a request in the Pandokos inference
contract; Pandokos decides the provider and the model from the configuration of the service
account, builds the provider's request itself, and translates the answer back.

**Inference contract.** The request and response format that belongs to Pandokos, used between a
caller and the gateway in router mode. It is also the **hub format**: the one format every provider
format is translated to and from.

**Translator.** The code that turns a request in the hub format into a request in one provider
format, and that provider's response (streamed or not) back into the hub format. There is one
translator per provider format, not one per pair of formats.

**Target.** One concrete destination of a call: a provider, a model of the catalogue, and the
technical values the call is made with (reasoning level, sampling, service tier, and so on).

**Target configuration.** The document attached to a service account that names its targets and
the rules to choose among them. It has versions.

**Technical parameter.** Anything that says *how* a model is called: the model name, the provider,
the reasoning level, the temperature, the tool-choice mode, the service tier.

**Business constraint.** Anything that says *what the caller needs* from the call, without naming
how it is obtained: for example, by when the answer is needed, or whether it may arrive later.

**Turn.** One unit of work of an agent: it starts with an input (a user's message, an event) and
ends with the agent's answer. Inside a turn the agent usually calls the model several times,
because the model asks for tools and the agent sends back their results. A turn is a concept of
the caller; the gateway learns about it only if the caller says so.

**Reasoning block.** What a model returns of its own reasoning before the answer. Providers sign
or encrypt it, and require it to be sent back unchanged in the following calls of the same turn
when tools are used. Only the provider that produced a block can verify it.

**Opaque envelope.** A value the gateway gives the caller and the caller sends back unchanged,
without reading it. Here it carries a provider's reasoning block, and what the gateway needs to
know about where it came from.

**Certified model.** A model of the catalogue that router mode may use: its provider format has a
translator, the facts the gateway needs about the model are recorded, and the conformance tests of
the contract pass against it.

**Fallback.** What the gateway does when a call to a target fails: it tries the next target of the
configuration.

**Routing.** How the gateway chooses a target for a call that has not failed, when the
configuration names more than one.

## 2. Where we are today

Read from the [gateway guide](../../docs/operations/gateway.md), the
[catalogue guide](../../docs/operations/catalogue.md) and the [usage guide](../../docs/operations/usage.md)
at v0.5.0.

- The inference listener serves `POST /{provider}/v1/...`: the first path segment names a provider
  of the catalogue, the rest is the provider's own path. Two API families have an adapter, `openai`
  (chat completions, responses, embeddings) and `anthropic` (messages, token counting).
- A caller authenticates with a virtual key of a service account, or a token of a trusted issuer,
  in the header the provider's SDK uses for the provider's own key.
- The body is forwarded as received. Two changes are documented: the usage option added to some
  streams, and the public model name replaced by the upstream identifier.
- Before forwarding, the gateway checks that the tenant may use the model, reserves the request
  against the limits, quotas and budgets that apply, and opens the tenant's credential for the
  provider. Every outbound connection goes through the egress guard.
- Every authenticated request leaves one usage record, with cost, readable by the tenant only.
  Caller metadata (`X-Pandokos-Metadata-*`) is stored in that record and never forwarded.
- The README states the position: fallbacks, load balancing and routing are "not planned: a
  transparent proxy by design".

What a caller of passthrough mode has to know is therefore everything about the model: its name,
its provider, its API, and every parameter the provider accepts. A client framework that hides
those differences does so on the caller's side, by translating the caller's conversation into each
provider's format.

## 3. Where we want to go

An operator opens the configuration of a service account and changes the provider, the model
family, the reasoning level or the fallback chain. The next turn of the application that uses that
account's virtual key runs with the new configuration. The application was not changed, not
restarted and not told.

For that to be true, three things must hold:

1. **The application chooses nothing technical.** It does not send a model name and it has no way
   to write a reasoning level or a temperature. It sends the conversation, the tools it offers,
   the output it expects, and business constraints.
2. **The gateway holds the whole technical configuration**, per service account, and guarantees
   that every configuration it accepts satisfies the contract.
3. **The gateway translates.** The application speaks one format; the provider behind it changes.

Passthrough mode stays, unchanged, for callers that want everything a single provider offers and
accept to know its API.

## 4. The proposal

### 4.1 Two modes, chosen per service account — Decision R-1

A service account is in **passthrough** mode or in **router** mode. Passthrough is the default and
is what exists today. A service account in router mode has a target configuration and is served on
the routes of the inference contract; the provider-native routes refuse its keys.

*Why per service account.* The mode decides who owns the technical parameters. Mixing the two under
one credential would make the answer depend on the route the caller happened to use.

*Alternative: per request, by route alone.* Rejected: an application meant to be governed by its
configuration could step around it by calling a native route with the same key.

### 4.2 The inference contract is a format of our own — Decision R-2

The contract is not the format of a provider. It is a new format, designed so that a technical
parameter cannot be written in it.

A request holds:

- the **conversation**, as a list of messages made of typed parts: text, a call to a tool, the
  result of a tool, a reasoning part (4.6), and the instructions;
- the **tools** the caller offers, each with a name, a description and a JSON Schema of its
  arguments; the caller executes them, the gateway never does;
- the **output** the caller expects: free text, or a structure described by a JSON Schema;
- the **business constraints** (4.3);
- the **turn identifier** (4.7).

A response holds the next step of the conversation in the same typed parts, the reason the model
stopped, and the Pandokos request identifier. A streamed response is a sequence of events of the
contract, not of a provider.

The contract has no member for the model, the provider, the reasoning level, the sampling values,
the tool-choice mode or the service tier.

*Why not a provider's format as the hub.* This is what the gateways that translate do today: the
caller speaks the OpenAI format and names a logical model, and the gateway routes. It is cheaper,
because client frameworks already speak that format. It was rejected for router mode because that
format carries the whole technical surface with it: the caller can still write a model name and
every parameter, and the gateway must then ignore or refuse them. A caller that configures
something and gets a different behaviour is the opposite of the goal. That form is kept as a
separate, later feature for callers that cannot be changed (4.11).

*What a format of our own costs.* A client framework does not speak it: each framework needs an
adapter (4.10). And the design of the contract is the hardest single piece of this proposal: rich
enough not to lose what matters (tools, structured output, prompt caching, reasoning), narrow
enough that a model can be certified against it. What only one provider offers either enters as an
opaque value or stays out, available in passthrough mode only.

### 4.3 The caller states business constraints — Decision R-3

The caller says what it needs; the gateway decides how. The list of constraints is part of the
contract design and is not fixed here. Two examples set the level:

- **by when the answer is needed.** The gateway uses it to choose between a fast and a cheap
  target, or between a provider's flexible tier and its standard one;
- **whether the answer may arrive later.** "Synchronous" and "asynchronous" are facts of the
  caller's business; whether an asynchronous answer is obtained through a provider's batch API is
  the gateway's concern.

A constraint is a typed member of the request body, validated like any other. It is not a header
and not free-form metadata.

### 4.4 The target configuration belongs to the service account — Decision R-4

Each router-mode service account has a target configuration: one or more targets, and for more
than one, the rule to choose among them (4.8). A target names a provider, a certified model of the
catalogue that the tenant has been granted, and the technical values of the call.

- **Versioned.** Every change creates a new version; the audit log records who changed what.
- **Validated when written.** A configuration is accepted only if each target is a certified
  model, granted to the tenant, and the technical values are ones that model admits (4.5). A
  configuration that a provider would silently repair or ignore is refused at the write, not found
  out in production.
- **Applied to running systems.** A new version takes effect at the next turn (4.7), with no
  restart of the gateway or of the caller.
- **Managed like the rest.** Administration API, CLI and declarative documents, with their own
  permissions.

*Alternative: the gateway stores the configuration and the caller reads and applies it.* Rejected:
the caller would still contain the code that understands every technical value, and the gateway
could guarantee nothing about what is actually sent.

### 4.5 Certified models — Decision R-5

Router mode uses only certified models. Certification is a property of a catalogue model and means
three things together:

1. the model's provider format has a translator;
2. the catalogue holds the facts the gateway needs to validate a configuration for that model:
   whether it reasons and at which levels, whether reasoning can be turned off, which sampling
   values it admits, which service tiers, its context window;
3. the conformance tests of the contract pass against the model.

The conformance tests are a product artefact: a suite that exercises the contract (a tool loop, a
structured output, a reasoning turn, a stream, the documented errors) against a real provider.
Adding a provider to router mode means writing its translator and passing the suite.

*Why.* It is what lets the gateway keep the second promise of section 3: a configuration that was accepted
works. It also sets a clear rule for "more providers": a provider is in passthrough when its API
family has an adapter, and in router mode when it also has a translator and certified models.

### 4.6 Reasoning: an opaque envelope and, when there is one, readable text — Decision R-6

A reasoning block cannot be translated from one provider to another: it is signed or encrypted by
the provider that produced it, and no other provider accepts it. The contract therefore carries
reasoning as a part with two members:

- an **opaque envelope**, built by the gateway, that holds the provider's block as received and
  what the gateway needs to route it back (the provider family that produced it, and the version
  of the target configuration in force). The envelope is authenticated by the gateway, so a caller
  cannot alter it, and it does not reveal the provider;
- the **readable text** of the reasoning, when the provider returns one.

The caller sends the part back unchanged in the following calls of the same turn, and may drop it
when the turn ends. When the gateway receives it:

- if the target is of the same provider family, it opens the envelope and sends the provider's
  block through the provider's own channel;
- otherwise it cannot use the envelope. What it does then is decided with fallback (4.8): the
  known practice is to write the readable text into the conversation as text, so the reasoning is
  not lost, or to leave it out.

Other values tied to a provider exist and get the same treatment, case by case: identifiers of
tool calls, whose formats differ and are rewritten by the translator; prompt caching, which is lost
at a change of provider and is a cost, not an error. Results of tools that a provider executes
itself, provider-side stored conversations and uploaded files are out of the first version of the
contract.

### 4.7 A configuration is fixed for a whole turn — Decision R-7

The target of a turn is chosen at its first call and kept until the turn ends. A new version of
the configuration, or a routing rule that would choose differently, takes effect at the next turn.

*Why.* Inside a turn the conversation carries reasoning blocks that only one provider accepts.
Between turns it does not, when the caller drops them at the end of the turn. Changing provider
only between turns removes the hardest case of translation from the normal path and leaves it to
fallback alone.

*What it requires.* The gateway does not know what a turn is: every request is independent. The
caller declares it, with a turn identifier in the request. The same identifier links the caller's
own records to the usage records of the gateway.

*How the gateway remembers the choice* is an open point (section 8): in the shared counter store,
or inside a value returned to the caller and sent back with the next call of the turn, which needs
no state in the gateway.

### 4.8 Fallback and routing — Decision R-8

Both come from a configuration with more than one target.

**Fallback** acts when a call fails. The configuration lists its targets in order; on a failure
that another target could answer (a timeout, a provider error, a limit of the provider) the gateway
tries the next. A request the provider refused as invalid is not retried elsewhere. Three examples:
another provider after an outage; the standard service tier after the flexible one did not answer
in time; a second credential of the same provider.

**Routing** acts on a call that has not failed, and chooses among targets that are all valid: by
weight (a share of the turns goes to a new model), by business constraint (a turn that needs its
answer soon goes to the fast target), by load across credentials or endpoints.

Three rules follow from the rest of the design:

- routing chooses once per turn (R-7);
- a fallback inside a turn that changes provider family meets a reasoning block it cannot send
  (4.6); the configuration says whether such a fallback is allowed, and if it is, whether the
  reasoning is carried as text or left out;
- a stream that has started towards the caller is not replayed: fallback happens before the first
  byte of the answer is sent.

Fallback is needed first. Routing by weight and by load can come after.

### 4.9 Limits, usage and attribution — Decision R-9

In router mode one request of the caller can be several calls to providers. Each attempt is treated
as a call of its own by the parts of the gateway that exist today:

- the model grant, the credential and the egress guard apply to the attempt's target;
- the reservation against limits, quotas and budgets is made per attempt, with the attempt's
  provider and model;
- each attempt leaves a usage record, with the real provider and model, the version of the target
  configuration, the turn identifier and the request identifier of the caller's request.

The caller is not told which model answered. What was used is read from the usage records, by
whoever has the permission, and joined to the caller's own records through the request identifier
and the turn identifier.

### 4.10 Client adapters are packages of the Pandokos project — Decision R-10

A client framework reaches the contract through an adapter: a thin package that turns the
framework's own types into the contract and back. The contract is the product; an adapter is a
convenience.

- For PydanticAI the adapter is a model class and a provider. The documented way to support an
  API the library does not speak is to derive its `Model` base class; the project's contribution
  rules send such integrations to a separate package (`pydantic-ai-…`) that depends on the library.
- For LangChain the adapter is a chat model derived from `BaseChatModel`; new integrations are
  published only as independent packages (`langchain-…`).

Adapters are released and versioned by the Pandokos project, one per framework. Their settings are
the business constraints of the contract and nothing else. The first adapter is written together
with the contract, because the contract is tested through it.

The contract must not depend on the types of any framework: that is what allows a second adapter.

### 4.11 A compatibility ingress for existing applications — Decision R-11

Later, and separately: a router-mode service account may also be called in a provider's format, so
that an application already written against a provider's API can be routed without changing its
code. This needs the translation in the opposite direction (a provider-format request into the hub,
and another provider's answer written back in that format), which is the direction that loses most.

On this ingress the technical parameters of the request are **refused**, not dropped: a caller that
sends a value that would have no effect gets an error that says so.

It is not part of the core of router mode and has no effect on its design.

## 5. What changes in what the product promises

- **The position.** "A transparent proxy by design" becomes "a transparent proxy, and a router for
  the service accounts that ask for one". The README, its comparison table and its *What it is not*
  section change, and the change needs a decision record.
- **The body is no longer always forwarded as received.** In router mode the gateway parses the
  caller's request and writes the provider's request itself. The parser of the contract is a new
  network parser, to be fuzzed like the existing ones, with the same rules on duplicate and
  case-variant members.
- **What the provider sees** in router mode is a request built by Pandokos. What it never sees
  stays the same: the virtual key, the caller's headers and metadata, the tenant's identity.
- **Maintenance.** A translator follows a provider's API for as long as the provider is supported.
  The narrow contract bounds that work; it does not remove it.
- **Behaviour is not decoupled as code is.** Instructions are tuned on a model. Changing the model
  of an account changes what the application does, even though no code changed. A configuration
  change is a release of the application's behaviour and should be measured as one; the version of
  the configuration in every usage record is what makes that measurable.

## 6. Alternatives considered as a whole

**A. The hub is the OpenAI format; clients use their existing classes.** The market's way. Lowest
cost on the client side. Rejected as the main road for the reason given in R-2; kept as the
compatibility ingress of R-11.

**B. Active only inside one API family.** The gateway rewrites the model and the parameters but
never changes provider format, so it never translates. It keeps today's lossless forwarding and
costs little. It does not reach the goal of section 3: the caller still has to know which family it
speaks. It is, however, exactly the first step of the roadmap.

**C. Translation done by a client framework running beside the gateway.** A Python process with an
agent framework translates; the Go gateway keeps credentials, limits and usage. It reuses mature
translation code. Rejected as the form of the product: a second language and a second process on
the path of every request, in a product that is one Go binary on a security kernel, and a contract
that would become the internal format of a library. It can serve as a tool for the first proof.

**D. The gateway stores the configuration, the caller applies it.** See R-4.

## 7. Roadmap proposal

Five steps. Each ends with something that runs. Epic numbers are assigned if the proposal is
accepted.

| Step | Content | Outcome |
|---|---|---|
| **1. The contract** | Design of the inference contract and of the business constraints. A proof on real providers: a turn with tools and reasoning through a translator, then the next turn on another provider with the history of the first. Choice of the translation engine | A decision record, the specification of the contract, the engine chosen. Design and proof only, no release |
| **2. Router mode, one provider** | The routes of the contract; the mode of a service account; the target configuration, versioned and applied at the next turn; the translator for the `openai` family; certified models in the catalogue and the conformance suite; usage records with target and configuration version. First version of the PydanticAI adapter | A model and a reasoning level changed on a running system, inside one provider |
| **3. A second provider** | The translator for the `anthropic` family; the reasoning envelope across provider families; the conformance suite on both | A provider changed on a running system |
| **4. Fallback and routing** | Ordered targets and the failures that move to the next; the flexible tier with fallback to the standard one; limits and usage per attempt; then routing by weight and by constraint | An active gateway |
| **5. Asynchronous answers** | "Synchronous or asynchronous" as a business constraint; providers' batch APIs behind it | Calls that can wait cost less |
| Later | The compatibility ingress (R-11); a web interface for the configuration; a LangChain adapter; more providers, each as a translator and a certification | |

Passthrough mode is untouched by every step.

**The translation engine** is chosen in step 1. The candidates found so far, none of them tried:
the `core` module of Bifrost (Apache-2.0), which can be imported as a Go package and has its own
hub schema and conversions for both families, streams and reasoning included, at the price of a
heavy dependency tree and a fast release cadence; the translators of Envoy AI Gateway (Apache-2.0),
built on the official Go SDK types but under `internal/`, so to be adapted rather than imported;
code of our own on the official Go SDK types, with the others as a reference.

**Relation to the roadmap of 2026-12-10** (decided on 2026-12-21, section 10).

- The roadmap to 1.0 is unchanged: the credential broker (v0.6.0), pseudonymization (v0.7.0) and
  hardening (v1.0.0) come first, as planned. Version 1.0 ships the transparent proxy.
- The five steps above are the content of a roadmap to be opened after 1.0.
- One consequence is accepted with that order. The pseudonymization module (epic 16) protects the
  text of requests and restores the text of responses inside the gateway, "for every provider
  family" (sprint 16.4). It is therefore written against the provider formats. When router mode
  arrives, the same protection has to act on the hub format as well: step 2 must say how, and
  whether the per-family work is reused or replaced.

## 8. Open points

1. **Router mode and version 1.0.** *Decided: after 1.0 (section 10).*
2. **The order of step 1 and epics 15 and 16.** *Decided: epics 15 and 16 first (section 10).*
3. **The list of business constraints**, and whether "the output must be a call to a tool" is one
   of them or a technical parameter.
4. **Whether a response carries a measure of size.** A caller that compacts its history needs to
   know how large a conversation is against the context ceiling the contract declares; a token
   count of the real model would bring a technical fact back through the response.
5. **How the gateway remembers the target of a turn** (R-7): the shared counter store, or a value
   carried by the caller.
6. **The context ceiling of the contract**: one declared value, or a value per service account
   that a configuration must respect.
7. **The routes of the contract.** Today the first path segment names a provider; the contract
   needs a segment that is not one.
8. **A web interface.** Configuring an account "on a running system" is, today, the administration
   API and the CLI; the README lists a web interface as not planned.
9. **Whether a provider accepts to continue a tool loop when the previous reasoning is missing.**
   It decides what a fallback across provider families can do (4.8) and must be tried in step 1.

## 9. Sources

- Pandokos at v0.5.0: the gateway, catalogue and usage guides, the README, the roadmap of
  2026-12-10.
- PydanticAI 2.71.0, documentation and source, read on 2026-12-20: models and providers, custom
  models and their caution on private methods, the rules for contributing models, thinking in
  message history and sending history to another provider (where reasoning that cannot be sent
  back through a provider's own channel is written out as text).
- LangChain documentation, read on 2026-12-20: implementing and publishing an integration.
- Documentation of LiteLLM, Bifrost, Portkey, OpenRouter and the Pydantic AI Gateway, read on
  2026-12-19, for the patterns in use: the logical model name, the configuration bound to the
  credential, native forwarding with governance. The Go translation libraries named in section 7
  were read on the same day in their documentation and source; none was run.

## 10. Decisions

Taken by the maintainer on 2026-12-21, after reading this proposal.

- **D-1. The direction is shared.** A format of our own as the contract and as the hub (R-2), the
  caller that states only business constraints (R-3), the configuration on the service account
  (R-4), the two modes (R-1), the configuration fixed for a whole turn (R-7), and the compatibility
  ingress as a separate, later feature that refuses technical parameters (R-11).
- **D-2. The roadmap to 1.0 does not change.** No epic of this proposal enters it, and no epic
  already in it is reordered.
- **D-3. The steps of section 7 go into a roadmap to be opened after 1.0.** They are listed under
  *After 1.0* in the [roadmap](../roadmap.md) with a link to this document. The proposal stays
  `proposed` until that roadmap is written; its design is not frozen and its open points (section
  8, from the third on) are settled then.
