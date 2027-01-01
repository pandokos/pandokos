# Recognition design

**Status: accepted. The seven steps are confirmed by the maintainer.** 2026-12-31. Two steps were corrected by later steps, and the text says so where it happens: step 2 by step 6 (the server and the contract stay ours) and by step 7 (**the recognizer does not use Presidio**: it keeps its division of tasks and its patterns, not the package).

This document was written step by step with the maintainer, and each step keeps the record of what was proposed, measured and decided.

**Built in [epic 17](../../docs/history/epic-17-recognition-boundary/README.md), closed on 2027-01-01.** The text below is the one
confirmed; where the sprints departed from it, this is what was built.

| Step | The design says | Built |
|---|---|---|
| **7, the largest** | The values, policies and tokens of v0.7 are kept: read as Italian, translated, still restored, with a command to run before the upgrade | **Nothing of 0.x is converted or read.** 1.0 is a breaking change for pseudonymization: a migration stops on a policy or a stored value of 0.x, which are removed with v0.7 first. No command; no old token is restored |
| 7 | The check of the names of tools and members moves to the recognizer, and the call is rejected | They are not read, as v0.7 did not read them. The name of a participant is asked about |
| 7 | A kind the installation cannot find is rejected when the policy is written | Also when the policy is used |
| 1, 5 | One comparison for every known value, where spaces and punctuation do not count | Only a declared or given value with a digit loses them. E-mail addresses, addresses and values of `others` are compared with their signs |
| 1 | The recognizer also runs with rules only, without the model | Not built; the contract allows it |
| 4 | Open: a tenant without a country that lists a national kind | Refused |

The other corrections are in the "As built" section of each sprint.

This document rebuilds, one step at a time, the design of how Pandokos finds personal data. It replaces the
earlier draft on the recognition boundary; the earlier draft is in the history of the repository. Each step is confirmed
by the maintainer before the next one is written.

## Why we start again

The earlier draft divided the work by **kind of knowledge**: what is certain and international in Pandokos, what belongs to a language or
a country in the recognizer. The maintainer saw where this leads. The search for data ended up in two places: the phone in Pandokos and the Italian
tax code in the recognizer, although both are found with a rule. And Pandokos was about to rewrite, in Go, what recognizers of personal
data normally do.

The established pattern divides by **function**. One component finds the data, the other replaces it. Microsoft Presidio, the best known
open tool in the field (MIT licence), is built like this: an *analyzer* that joins a language model and verified patterns, per language and per
country, and an *anonymizer*. The MVP of this project used it. It was dropped when the idea was a recognizer inside Pandokos, with only
a model outside; now that the whole search moves outside, that reason is gone.

Presidio is taken as **scaffolding**. The model is ours: the one chosen and measured in the earlier draft. spaCy, which the MVP used, is not
used: the maintainer found its results poor.

What was tried ([scripts](../../experiments/pseudonymization/presidio/README.md)):

- our model runs inside Presidio as one recognizer among the others, without loading any spaCy model, or torch, or transformers;
- the rules of Presidio alone find phones in every writing, the Italian tax code and VAT number, e-mail, IBAN and card, in
  0.4 ms per text and 131 MB;
- Presidio has 83 recognizers of national codes for 18 countries, each marked with its country.

What was **not** tried: the quality of its rules on our corpora, the image of the product, and the 100 ms with everything together.

## The steps

| # | Step | Status |
|---|---|---|
| 1 | The boundary: what Pandokos does, what the recognizer does | confirmed on 2026-12-29 |
| 2 | Inside the recognizer: Presidio, our model, and where the rules of a language go | confirmed "for now" on 2026-12-29; corrected by steps 6 and 7 |
| 3 | The kinds of data: the open list, their international names, which ones 1.0 offers and with what guarantee | confirmed on 2026-12-30 |
| 4 | Language and country: what they mean and where they are given | confirmed on 2026-12-30 |
| 5 | One value, one token: the same value written in two ways, declared values, the parts of a name | closed on 2026-12-31 |
| 6 | The contract between the two, and how the system grows | approved and closed on 2026-12-31 |
| 7 | Who comes from v0.7, the engine, and the sprint plan | confirmed on 2026-12-31 |

## Step 1. The boundary

**Confirmed on 2026-12-29.**

### The rule

> **The recognizer finds. Pandokos replaces.**

- **The recognizer** answers one question: *where is there personal data in this text, and of what kind?* Every way of finding it is
  inside it: the language model, the patterns with their check digits, the rules of a language, the codes of a country.
- **Pandokos** does everything else: it decides what to ask (the policy), gives every value its token, keeps the vault, restores the
  answers, records what happened.

No kind of data is searched for in two places.

### What Pandokos replaces by itself

Without asking anyone, Pandokos replaces **what it already knows**. Knowing a value is not finding it: it is searching for an exact text that
someone gave.

| What | Who gave it |
|---|---|
| The declared values: the people of a scope, with names, phones, addresses, codes | the application, with `register` |
| The values already in the vault of the scope | an earlier call, in which they were found |
| The expressions and terms of the tenant | the tenant, in its policy |

To search for a known value Pandokos uses a single comparison, the same for every kind: upper and lower case are equal, spaces and
punctuation do not count. It does not need to know what a phone or an IBAN is.

### What requires the recognizer

Everything that nobody declared.

**The list of kinds of data is open, and the recognizer decides it.** Pandokos has no list of its own: it asks the recognizer which kinds it can
find, and a policy can list those. v0.7 knows eight (names, addresses, e-mail, phone, IBAN, card, Italian tax code, VAT
number), and there is no reason for them to stay eight: the chosen model knows 29 labels, among them passport, driving licence, identity document, date of
birth, IP address, number plate, user name, organization; Presidio adds its own recognizers. The maintainer has already set three criteria, which step 3 will develop:

- **The recognizer declares groupings, not the labels of the model.** Where the model sees well that there is a piece of data but gets its name wrong
  (an Italian tax code called "driving licence" or "account"), the labels are grouped into one kind, whose meaning is that of what
  it groups. The MVP already did this for some kinds.
- **A finite list of defined and measured kinds.** These are the ones whose performance Pandokos states.
- **Everything else is offered without a measure.** Whoever writes a policy can turn on an unmeasured kind, one by one, or ask for "all
  the kinds", that is every protection the recognizer can give. They do it knowingly: the documentation and the answer say which kinds are
  measured and which are not.

**This changes what had been confirmed in the earlier draft**, where Pandokos found e-mail, IBAN, card and phone by itself. The Go code that
finds them is deleted, together with the Italian lists and rules that already had to leave.

### Why the anonymizer of Presidio is not used

Presidio has two parts: the *analyzer*, which finds, and the *anonymizer*, which replaces. Here only the first is used. The maintainer asked whether
this is not giving up solid software, and pointed out three ways: let the anonymizer do the replacing; leave the logic in Pandokos and
have the anonymizer call it; give up the anonymizer.

**The anonymizer is given up, and nothing is lost.** The anonymizer does one thing only: given a text and a list of positions, it puts in
place of each span the result of an operation (a fixed word, a mask, a hash, an encryption, or a function written by whoever
uses it). It has no memory: it cannot give the same token to the same value in two calls, it has no vault, it does not restore tokens in an
answer. That is what Pandokos does, and it is the heart of the product:

| Pandokos needs | Does the anonymizer do it? |
|---|---|
| The same token for the same value, in all the calls of a scope | no |
| The encrypted vault, per tenant, with expiry and deletion | no |
| Restoring the tokens in the answer, also in streaming and in tool arguments | no |
| The known values, which do not go through the recognizer | no |
| Putting a text in place of a span | yes |

The MVP confirms it: it used the anonymizer only by passing it a function of its own, which talked to its own vault, and it restored the tokens
with its own code. Of the anonymizer it used the last row of the table.

The other two ways cost more. With the first, the vault, the tokens and the known values would have to be moved into Python, or divided between two
components. With the second, the recognizer would call Pandokos back while Pandokos waits for its answer: two components that depend
on each other.

It is also the intended use: Presidio publishes analyzer and anonymizer as two separate packages, and documents the use of the analyzer alone. And it is the
pattern of token systems: a single component keeps the vault of the tokens, and the one that finds the data is a service that has no state.
So the recognizer stays **stateless**: it receives a text, answers, remembers nothing. It can be stopped, duplicated and replaced without
touching a single piece of data.

### The recognizer is optional, and so is its model

The image of the recognizer runs in two ways:

| | Finds | Memory | Time per text |
|---|---|---|---|
| **Rules only** | the kinds that have a format: e-mail, IBAN, card, phone, national codes, IP addresses… | about 130 MB | less than 1 ms |
| **Rules and model** | the same, plus the kinds that are understood only from context: names, addresses and the others of the model | about 830 MB | about 90 ms |

So an installation chooses among three:

| Installation | What is protected |
|---|---|
| No recognizer | what Pandokos knows: declared values, values already seen, expressions and terms of the tenant |
| Recognizer, rules only | the same, plus every value that has a format |
| Recognizer with the model | the same, plus what is understood only from context, such as names and addresses |

The heavy part is the model, and it is the model that becomes optional. Whoever uses v0.7 today without a recognizer and protects e-mail or phones
adds the small one.

### No protection only promised

This rule of the earlier draft stays. A policy lists the kinds of data to search for. A kind that the installation cannot find is rejected
when the policy is written. If the recognizer does not answer, the calls that need it are rejected: nothing leaves in clear
because a component was missing.

### What it costs

- **More things depend on the recognizer.** Today a call that protects only e-mail does not touch it. Afterwards it does: one more network hop, and
  one more component that must be running.
- **Whoever uses v0.7 without a recognizer must install one** to go on finding e-mail, IBAN, card and phone.
- **spaCy stays installed as a library**, because Presidio requires it. It loads no models and recognizes nothing.
- **Three chapters of the earlier draft fall**: the module alone (3 and 4), the modules inside the recognizer (11), the phones in Pandokos (13.2). The
  choice of the model and its measures (12) stay.

### Deferred to a later step

One question concerns the boundary and has no answer here: **when are two writings the same value?** `+39 342 000 1234` and
`342 000 1234` are the same phone, and only someone who knows the numbering plans can say so. It is step 5.

## Step 2. Inside the recognizer

**Confirmed "for now" by the maintainer on 2026-12-29, then corrected: by step 6 (the server and the contract stay ours) and by step 7 (without Presidio). The text below is the one confirmed then.** The first version was rejected by the maintainer, rightly: it put only the rules in Presidio,
ran the model with code of ours and added at the end a "synthesis" of ours. It was reinventing what exists.

### The principle

> **The recognizer is Presidio, configured. Our code is the exception, and every exception must be justified with a measure.**

### Everything that is needed already exists

Verified on the code of Presidio 2.2.366 and on the page of the model.

| Needed | Already exists | Where |
|---|---|---|
| Running the model inside Presidio, without spaCy | `HuggingFaceNerRecognizer`, with the "empty" language engine | Presidio; turned on from the configuration |
| The same, written by the authors of the model | `redact.presidio_recognizer(...)` | the repository of the model, which is declared "for Presidio" |
| Long texts, in overlapping windows | the parameter of the Presidio recognizer; `stride` in the one of the authors | both |
| Joining the pieces of a word | `aggregation_strategy` | both |
| **Grouping the labels of the model** | `label_mapping`: a table from model label to kind | Presidio; the authors of the model publish one |
| The threshold, also per kind | `threshold`, `score_thresholds` | Presidio |
| E-mail, IBAN, card, phone, IP, codes of 18 countries | the predefined recognizers | Presidio |
| Choosing the recognizers by language and by country | the registry | Presidio |
| Words to leave in clear, per request | `allow_list` | Presidio |
| Which kinds it can find, per language | `supportedentities` | Presidio |
| Removing duplicates of the same kind | the analyzer does it | Presidio |
| Choosing between spans of different kind that overlap | the rule that **Pandokos already has** to join what it finds | Pandokos v0.7 |

The last row removes the "synthesis": the recognizer returns what Presidio gives, and Pandokos applies the rule it has.

The second way pointed out by the maintainer, `TransformersNlpEngine`, works but requires a spaCy model to split the text into words.
`HuggingFaceNerRecognizer` was born in Presidio exactly to avoid it, so it is the one proposed.

### What is left to write

| What | How much | Why it does not exist |
|---|---|---|
| The configuration file of Presidio | one YAML file | it is the configuration |
| The table of the groupings | a piece of that file | it is the choice of step 3 |
| The image | a Dockerfile | with Presidio, the model and the configuration inside |

Python code of ours in the recognizer: **none, in the starting proposal.** *The tests disproved this point: see "The outcome of the tests".*

### Three open questions, to decide with a measure

The maintainer approved the approach of the step and answered the three questions like this.

**1. Are the local rules written by us still needed?** *To be measured and decided case by case. In any case, how a local module
plugs into Presidio must be designed from the start:* the maintainer is not convinced that modules are no longer needed, and wants them as localization
packages released and maintained by the Pandokos organization, plugged into the extension points of Presidio.

On the new model, in Italian:

| | Names | Addresses |
|---|---|---|
| Model alone | 91.0% | 91.5% |
| Model with Italian rules and lists | 94.0% | 99.1% |
| v0.7 | 95.2% | 97.9% |

There are four extension points of Presidio that a module can plug into. Test C says which one is needed for which rule.

| Extension point | What it allows | Example |
|---|---|---|
| A pattern recognizer, per language or per country | finding a piece of data from its form, with verification and context words | a national code that Presidio does not have |
| A list recognizer | marking the words of a list | the municipalities of a country |
| Context enhancement | seeing **all** the spans found, with their score, and raising it where the context justifies it; the threshold is applied afterwards | "dott." ("Dr.") before a name the model is unsure about |
| A recognizer derived from the one of the model | changing, for a language, how the results of the model are read | joining "De" and "Luca" into one family name |

*Tests F and C disproved the sentence that follows: context enhancement brings nothing.* The third is the most promising: it is the pattern Presidio intends (the recognizers propose with a score, the context enhances, the
threshold decides), and by construction it **does not take away**: it can only raise a score.

**2. Which engine runs the model?** *To be measured, and decided with the numbers.* The measures of the earlier draft were made with ONNX and a model
reduced to 8 bits by us (307 MB). The direct way of Presidio uses `transformers` and `torch` with the full model (1.2 GB). The authors
publish their own ONNX version in 8 bits (641 MB).

**3. Is a server of our own needed?** *A clean Presidio service is better. We move to a service of ours that wraps Presidio only if it is
shown to be necessary.*

### The tests

Six tests. Each one answers one question, and the criterion for reading the result is written before measuring. None touches the code
of the product: they work in `experiments/pseudonymization/presidio/`, on invented texts.

| | Question |
|---|---|
| **A** | Does Presidio configured, with our model and no code of ours, give the numbers of the earlier draft? With which engine does it stay within the limits? |
| **B** | Are the rules of Presidio as good as those of v0.7? |
| **C** | How does a local module plug in, and how much does it yield? |
| **D** | Is the Presidio service as it is enough for Pandokos? |
| **E** | Was spaCy poor because of its model, or for other reasons? |
| **F** | Does a minimal spaCy model, next to ours, make the context work? |

**Test A. The model inside Presidio.**
Presidio is configured with the "empty" engine, `HuggingFaceNerRecognizer` and the table of the labels, without a line of Python of ours. It is
measured on the five languages (names and addresses found, harmless words marked) and compared with the earlier draft: 93.0% and 87.8% on average. Then
time and memory with three engines: `torch` and full model; the 8-bit ONNX of the authors; our 8-bit ONNX.
*Criterion.* The quality is confirmed if it is within one point of the earlier draft; if not, the cause is looked for before going on. The engine chosen is the first
engine, in that order, that stays within 100 ms at the 95th percentile and within 1,000 MB without losing more than half a point.

**Test B. The rules of Presidio.**
On e-mail, IBAN, card, phone, Italian tax code and VAT number the recognizers of Presidio are compared with the Go code of v0.7,
on the same texts: how many they find, and how many harmless words or numbers they mark. Then the harmless words marked in the five languages, with the
national recognizers turned on all together and turned on by country. The two protective behaviours that v0.7 has on the Italian tax
code are checked.
*Criterion.* A recognizer of Presidio is adopted as it is if it finds no less than v0.7 minus one point and marks no more harmless ones. Where it does not,
the test says which one and why: it is a candidate for a fix of ours, to be proposed to Presidio too.

**Test C. The local modules.**
It is the design test. The Italian rules are taken and, family by family (titles, particles, street
words, lists, thresholds), the simplest extension point of Presidio that implements them is looked for. A trial Italian
module is built and measured. Whoever writes the module works only on the half of the texts made for writing rules; the measure is made on the other half.
It is checked that the module never takes anything away from the model, also on texts in other languages.
*Expected result.* For each family: how much it yields, how much code it costs, which extension point it plugs into. And how a module
becomes a package that is installed and declared in the configuration. The decision on which rules to keep stays with the maintainer, case
by case.

**Test D. The Presidio service.**
The HTTP service of Presidio is started with the configuration only and, one by one, what Pandokos needs is verified: loading the model
and a local module from the configuration; choosing language, country and kinds per request; listing the available kinds; telling its own
version, for what Pandokos remembers of the answers; bearing a request with many texts, since it accepts one per call.
*Criterion.* The clean service is enough if every item is covered by the configuration. For every uncovered item the test says what is missing and
how small our wrapper would be.

**Test E. spaCy alone.** *Added by the maintainer after the first results.*
In the MVP the results of spaCy were poor. Was it the fault of its model, or of limits we would have with any model? Presidio is run
as it was in the MVP, with the large spaCy model of the language, on the same texts and with the same counting as test A.
*Criterion.* If spaCy is more than three points below our model, the cause was the model and the choice is confirmed. If it is close, it must be
understood why before going on.

**Test F. A minimal spaCy package, for the context.** *Added by the maintainer.*
Test D showed that without a language engine the context words have no effect. It is the second way pointed out by the
maintainer: `TransformersNlpEngine`, that is a small spaCy model that splits the text into words and reduces them to their base form, and our
model for the recognition. What is measured is what is gained (the weak rules enhanced by the context, and the unsure names) and what it
costs: time, memory, a spaCy model for every language, and the languages for which spaCy has none.
*Criterion.* It is adopted if the gain is measurable and the cost stays within the limits. The result serves test C, which decides where
the local modules plug in.

**Order.** B and D start together: they do not use the model, or use it little. A runs alone, because it measures times and the machine is shared.
E and F come after A. C comes last, because it starts from the configuration of A and the result of F. The parts of a name and the known words are not tested here: they are step 5.

### The outcome of the tests

The six tests were run. The details and the commands are in the folders `experiments/pseudonymization/presidio/a` … `f`.

| Test | Outcome in one line |
|---|---|
| **A** | The standard recognizer of Presidio reads the model worse than we do: names from 93.0% to 86.7%, addresses from 87.8% to 76.9% (average of five languages). It also requires `torch`, and memory goes from 1,190 to 1,570 MB depending on the engine. |
| **B** | On our texts the rules of Presidio are worse than those of v0.7 for five kinds out of six (card 61.6% against 99.5%; IBAN 88.7% against 100%; Italian tax code and VAT number 83% against 100%; phone 95.8% against 100%, with more dates taken for phones). The texts favour v0.7, whose rules were fixed on earlier extractions of the same ones. |
| **C** | A local module is a folder of data. It makes a clear gain in only one family of rules (the form of the address: from 91.5% to 99.4%) and a narrow one in one (the name lists: from 91.0% to 93.2%). A module that can only add never takes anything away, in any language. |
| **D** | The Presidio service can be used without modifying it, but the configuration is not enough: it needs an image of ours and about 40 lines of Python. |
| **E** | Presidio with the large spaCy models finds 72.8% of the names and 7.5% of the whole addresses. The cause of the poor performance was the model. |
| **F** | A small spaCy model makes the context words work, but changes none of the values found by the model, and on the rules it gains a few points while introducing new errors. |

**Why Presidio reads the model worse.** For every word the model gives a probability to each of its labels and to "nothing".
We add up the probabilities of the labels of the same kind; Presidio, like the code of the authors, keeps only the most
probable label. Out of 335 lost values, 327 have a word in which "nothing" wins by little. No threshold and no configurable aggregation
strategy recovers them.

**Why the context does not help.** The recognizer of the model has no context words, so it takes no part. On the rules the
comparison is by pieces of a word ("cancellato", meaning "cancelled", contains "cell"), it looks only at the five words before the value, it does not recognize
expressions of two words, and the lists are almost all in English. It also requires a spaCy model per language, which exists for 22
languages.

**How a module never takes away.** In Presidio a recognizer does not see what the others have found: it can only add. The
collapse measured in the earlier draft (English addresses from 97% to 6.1%) came from two Italian rules that **re-read** what the model
had found. A module made only of its own recognizers cannot do that, by construction.

### Closing of step 2

*Confirmed "for now" by the maintainer on 2026-12-30, with the reservation written in "The alternative without Presidio".*

The principle stays: **the recognizer is Presidio, configured; our code is the exception, and every exception is justified by a
measure.** The measures justify these exceptions, all in a single Python package of ours, installed in the image and declared
in the configuration of Presidio:

| Exception | How much | The measure that justifies it |
|---|---|---|
| The recognizer of the model: a class registered in Presidio, which reads the model by adding up the probabilities and runs on ONNX without `torch` | about 30 lines | test A: 6 points on names, 11 on addresses, and about 400 MB |
| The list recognizer: a generic class, the data is in the module | about 40 lines | test C: the list as configuration costs 63 ms and 262 MB; the class 0.2 ms and 18 MB |
| The patterns of v0.7 passed to the standard classes of Presidio, which keep their verification (check digit) | one line per kind | test B: the patterns of Presidio are worse for five kinds out of six. Verified on four texts that the classes accept them; the whole measure is the first test of step 3. The YAML configuration does not allow it: Presidio rejects patterns on a standard recognizer |
| The start of the service: version, limit on the size of the request, explicit error if the model does not answer | about 40 lines | test D: the standard service answers "no data found" when the model fails |

In all about 110 lines of Python. The rest belongs to Presidio: the service, the registry of the recognizers, the configuration, the choice
per language, the phone library, the national recognizers with their verifications.

**What is not built:** spaCy, context enhancement, a server of ours, a package for every module, a plugin
registry.

**A local module** is a folder of data inside that package: a piece of configuration (patterns) and its lists. A second
language does not require Python. A module contains only its own recognizers: it does not re-read and does not correct what the model finds.

**What step 2 leaves open, and at which step:**

- **The rules for data with a fixed form** (step 3). Test B says that those of Presidio, as they are, are not as good as those
  of v0.7 on our texts. The boundary of step 1 does not change: these rules stay in the recognizer. But a kind enters the list
  of the "measured" ones only if it passes the measure, and where the Presidio rule is not enough it must be replaced with one of ours at the same
  plug-in point. The union of rules and model must be measured too, since the model alone already marks phones and Italian tax codes.
- **How language and country choose the recognizers** (step 4). Test C proposes to carry the pair in the `language` field of
  Presidio (for example `en-IT`). It works, but every recognizer must list all the pairs it serves, and a pair that is not listed
  gives an error: it must be weighed against alternatives.
- **The overlaps between spans** (steps 5 and 6). Presidio returns overlapping spans of different kinds; Pandokos resolves them. Test
  C points out three fixes to the rule that Pandokos already has.
- **The times.** On the test machine the model alone gave a median of 127 ms, against the 87 of an earlier measure: the
  machine is not stable, and the limit must be verified on the reference server.

### The alternative without Presidio

The maintainer asked to carry forward, with the same tests, also the hypothesis of a recognizer **without Presidio**, and to decide
at the end whether it is worth carrying it along. The doubt is well founded: of the things that make the quality, the recognizer of the model and the
patterns are ours in both solutions.

The two solutions have the same boundary (step 1) and the same model, read in the same way. What changes is what stands around it.

| | With Presidio | Without Presidio |
|---|---|---|
| HTTP service, registry, configuration, choice per language | from Presidio | to write and maintain |
| Verifications of the fixed-form data, phone library, 83 national recognizers | from Presidio | to write, or to give up |
| Recognizer of the model, patterns, lists | ours | ours |
| Memory, time, image size | to measure | to measure |
| Dependencies and their oddities (keys silently dropped, error on a language that is not listed) | to handle | none |

Every test of the following steps measures both. The decision is taken at step 7, with this table filled with numbers: lines of
code of ours, quality per kind, memory, time.

**A reservation about the measures.** All the texts used so far were generated in this project, and the rules of v0.7 were
fixed on extractions of the same texts. That a product born for this task turns out worse may depend in part on this.
A measure on texts that are not ours is the only way to know.

### What falls from the earlier draft

- The "modules" as they were conceived in the earlier draft. The country ones are the national recognizers of Presidio; the language ones become
  packages plugged into the extension points of Presidio (question 1).
- The "synthesis" outside Presidio. The recognizer of the model written by us stays, as a class registered in Presidio (see the closing proposal).
- Contract version 2 with final answers: it is discussed again at step 6, starting from the Presidio service.

---

## Step 3. The kinds

*Confirmed by the maintainer on 2026-12-30, with the decisions and the measures reported below.*

### The rule

**A kind is a meaning, not a source.** "Phone" is a kind; that a rule finds it, or the model, or both is a detail of the
recognizer, which whoever writes a policy does not see. The recognizer declares, for every kind, from which sources it gets it and whether it is measured.

It follows from the three criteria set by the maintainer at step 1: the recognizer declares the groupings; the defined and measured kinds are
a finite list; everything else is unmeasured and is chosen one by one, or with "all the kinds", at the risk of whoever chooses.

### The first measure: fixed-form data (test G)

Test G compared, on the texts of test B, three ways of finding e-mail, IBAN, card, phone, Italian tax code and VAT number.
The details are in `experiments/pseudonymization/presidio/g`.

| Values found, % | Presidio as it is | Presidio with the patterns of v0.7 | Without Presidio (v0.7) |
|---|---|---|---|
| E-mail, structured texts | 100 | 100 | 100 |
| E-mail, conversations | 74.0 | 74.0 | 100 |
| IBAN | 88.7 | 100 | 100 |
| Card | 61.6 | 100 | 99.5 |
| Phone | 95.8 | 95.8 | 100 |
| Italian tax code | 0 | 100 | 100 |
| VAT number | 83.0 | 100 | 100 |
| IBAN with the wrong check digit | 0 | 0.6 | 100 |
| Card and VAT number with the wrong check digit | 0 | 0 | 0 |
| Harmless data taken as personal, out of 2,400 lines | 122 | 123 | 67 |
| Lines of code of ours | 0 | 45 | 626 |

Four facts from this test.

- **With the patterns of v0.7, the Presidio classes reach v0.7 on the valid values.** They stay behind on two points: the
  phone (95.8%) and e-mail addresses with a domain that does not exist on the Internet, such as `.example` or `.local`, which Presidio discards on
  purpose.
- **v0.7 uses almost no regular expressions: it judges the forms with code.** The expressions passed to Presidio are therefore a
  translation made for the test, not a copy. The checks that look around the value (is it a date? an amount? is there a word
  that announces a phone?) cannot be done in the Presidio classes: this is why it marks more harmless data.
- **The Presidio phone recognizer has a standard setting that removes dates and times** without losing phones (from 118 to 82 harmless pieces of data).
- **The model already has its own labels for these kinds, and today we do not read them.** Reading them, it closes almost everything that the rules
  leave: phones at 100%, e-mail in conversations at 99.6%, values with the wrong check digit between 97 and 100%.
  The price is in texts made only of numbers and codes, where the harmless words marked go up from 7 to 15 in 100. Alone it is weak
  on the Italian tax code (between 46 and 71%).

### What follows

**Rule and model together, for every fixed-form kind.** The rule finds what can be verified, with its check digit.
The model finds what looks like it but the rule cannot guarantee: a mistyped value, a writing that was not foreseen. It is the
same division of tasks as for names and addresses, and it removes the need to loosen the verifications of the rules.

**With this, the two solutions are equal in quality on fixed-form data.** The difference that remains is the cost: 45 lines and the
verifications of Presidio, against 626 lines of ours that also do the checks on the context and mark about half of the harmless data.

### The three levels

| Level | What it contains | What it promises |
|---|---|---|
| **Measured** | a finite list of kinds, each with the published numbers and with the languages and countries on which it was measured | the published numbers |
| **Declared** | the other groupings of model labels, and the national recognizers of Presidio that are not measured | that the recognizer searches for them; no number |
| **All the kinds** | measured and declared together, including those added by a future version | nothing beyond the two above |

"Measured" holds for a pair: the kind and the language or the country. The Italian tax code is measured for Italy; for another country it is
declared until someone measures it. A kind enters the measured ones with a threshold set before the measure, the same for all.

### The groupings

*Table realigned to the decisions taken after the measures: `place` is measured, `birth_date` went into `date`, there is `id_code`, and the rules that came from Presidio are our own patterns (step 7).*

The model has 29 labels. On the labels of codes it gets confused: it marks all the Italian tax codes, but never with the right label.
So they must be grouped by meaning, and where a rule recognizes the precise kind, the rule wins.

| Kind | Rule | Model labels | Proposed level |
|---|---|---|---|
| `person` | lists of the local module | PERSON | measured |
| `address` | form of the address of the local module | STREET_ADDRESS, POSTCODE, and LOCATION when it is attached to one of these | measured |
| `place` | no | LOCATION alone | measured |
| `email` | yes | EMAIL | measured |
| `phone` | yes | PHONE | measured |
| `card` | yes | CREDIT_CARD, CREDIT_CARD_CVV | measured |
| `bank_account` | IBAN | BANK_ACCOUNT | measured |
| `tax_code` | per country | TAX_ID | measured per country |
| `vat` | per country | none of its own | measured per country |
| `identity_document` | per country | NATIONAL_ID, PASSPORT, DRIVER_LICENSE, MEDICAL_ID, LICENSE_NUMBER | declared |
| `id_code` | no: it is the generic kind of codes, which includes the three above and what only the model marks as a code | all the labels of the three kinds above | measured together with `tax_code` and `vat` |
| `date` | numeric forms | DATE, DATE_OF_BIRTH, AGE | declared |
| `organization` | no | ORGANIZATION | declared |
| `account` | no | USERNAME, ACCOUNT_ID | declared |
| `secret` | no | PASSWORD, SECRET | declared |
| `network_address` | yes, for IP and MAC | IP_ADDRESS, MAC_ADDRESS, DEVICE_ID | declared |
| `url` | yes | URL | declared |
| `coordinates` | no | COORDINATE | declared |
| `vehicle` | per country, where there is a form | VEHICLE_ID | declared |

**An address is a single tag.** The words marked as address that touch each other, separated only by spaces and punctuation, form
a single span and receive a single tag: "via Roma 3, 20100 Milano" is one `address`. A city named alone, far from a street,
is not an address: it is a `place`, which a policy can choose not to cover. The measure made so far counts like this: it requires
the whole address and counts neither for nor against isolated cities.

**The label written in the tag**, per kind and per language. The rules of v0.7 stay: only capital letters without accents, from 2 to
16, and the same word can hold in several languages only if it means the same kind. v0.7 has the English and Italian columns for the first
kinds; the rest is proposed.

| Kind | en | it | fr | de | es |
|---|---|---|---|---|---|
| `person` | PERSON | PERSONA | PERSONNE | PERSON | PERSONA |
| given name | NAME | NOME | PRENOM | VORNAME | NOMBRE |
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

The labels in French, German and Spanish must be reviewed by someone who speaks the language. The German `NAME` is avoided on purpose:
in German it also means the family name.

### What is measured today, and in which languages

| Kind | Where it is measured today | What is missing |
|---|---|---|
| `person`, `address` | Italian, English, French, German, Spanish | nothing for the five languages |
| `email`, `card`, `bank_account` | Italian texts only | texts in the other four languages; IBAN of the other countries |
| `phone` | Italian numbers only | numbers of the other countries |
| `tax_code`, `vat` | Italy only | the other countries. Presidio has national recognizers for Germany, Spain, United Kingdom and United States; **for France it has none** |

The declared languages are five. The countries must be decided: a kind with a national syntax can be called measured only country by country.

This table is a hypothesis. Before confirming it, a measure is needed that we do not have: **how many times the model swaps one label
for another**, label by label. It is what says which groups are right.

### Decisions of the maintainer on step 3 (2026-12-30)

- The `iban` kind of v0.7 becomes `bank_account`. Whoever upgrades from v0.7 rewrites the policy: the product is not widespread, and no
  conversion is built.
- **All the kinds** are measured in **five languages** (Italian, English, French, German, Spanish) and **six countries** (Italy, France,
  Germany, Spain, United Kingdom, United States). For English both countries are measured.
- We write the recognizers for France, starting from what the community already has.

- **There is a generic kind `id_code`** ("identification code"), for the codes of a person that the model finds but cannot
  name: the model does not distinguish Italian tax code, VAT number and identity document (measure in `kinds/m3`). `tax_code` and `vat`
  are named only by a rule. Proposed labels: `IDCODE`, `CODICE`, `CODE`, `KENNZAHL`, `CODIGO`.
- **`birth_date` merges into `date`**: the model does not distinguish a date of birth from the others.

### Where we start from for France, and for national codes in general

The latest published version of Presidio (2.2.366, the one of the tests) has no French recognizers. There is however a mature
library that **verifies** the national codes of about ninety countries, `python-stdnum`: for France it has the tax number (`nif`),
the VAT number (`tva`), the social security number (`nir`), `siren` and `siret`; for the other five countries it has the tax codes and the
VAT numbers. It verifies a candidate value, it does not search for it in the text: a recognizer lacks only the form to search for. It serves
both solutions, with and without Presidio.

Two things to verify before adopting it: the licence (LGPL 2.1 or later, different from those already in the image) and whether the community
of Presidio already has French recognizers outside the official package.

### The plan of the measures

*To be confirmed before the start.*

| | What |
|---|---|
| **1. The texts** | Invented texts for every language and country, with values of all the kinds and harmless lines (dates, amounts, order numbers), divided into one half to choose and one to measure. The fixed-form values are produced by an existing library of fake data, not by code of ours. Whoever generates the texts writes no rules. |
| **2. The French recognizers** | Research of what exists; then form to search for plus the verification of the library, for tax number, VAT number and social security number. Written only on the half for choosing. |
| **3. The swaps between labels** | For every label of the model and for every language: how many times it marks the value, and with which label. It decides the groupings. |
| **4. All the kinds, two solutions** | For every kind, language and country: values found whole and harmless words marked, with Presidio and without. Same model, same reading. It is also verified that an address comes out as a single span. |
| **5. Texts that are not ours** | The same two solutions on a public collection, to know how much the numbers depend on our texts. |

The first comes before all. 2, 3 and 5 can go together; 4 last.

**The threshold to call a kind "measured", set before measuring:** at least 90 whole values found out of 100 in every declared language and
country, and no more than 3 harmless words marked out of 100. A kind that does not pass it stays "declared", with its numbers published.

### Open questions of step 3

1. **The threshold proposed above.**
2. **The licence of `python-stdnum`.**

### The outcome of the measures of step 3

The measures are in `experiments/pseudonymization/kinds` (texts, `m2`, `m3`, `m4`) and `experiments/pseudonymization/public`. The numbers
that follow come from the half of the texts kept for measuring; thresholds and choices were set before, on the other half.

**The two solutions are on a par in quality.** Rules and model together, all the kinds, six language-country pairs:

| | Value found with the right kind | Value covered by any tag | Harmless words marked, all kinds together | Lines of Python of ours |
|---|---|---|---|---|
| With Presidio and the table of national codes | 87.2% | 94.6% | 7.3 in 100 | 279 |
| With Presidio and its national recognizers | 86.2% | 94.4% | 7.3 in 100 | |
| Without Presidio | 85.9% | 93.2% | 7.1 in 100 | 819 |
| Model only | 85.0% | 92.8% | 7.1 in 100 | |

Time and memory: median 45 ms and 806 MB with Presidio, 40 ms and 738 MB without. The difference in time is within the noise.

**Which kinds pass the threshold in all pairs** (90 values out of 100 and no more than 3 harmless words out of 100, rules and model together):

| Kind | With Presidio | Without Presidio | Who carries it |
|---|---|---|---|
| `person`, `place`, `email`, `card` | yes | yes | the model (for e-mail also the rule) |
| `phone` | yes | yes | rule and model, both are needed |
| `tax_code`, `vat` | yes, counting `id_code` too | yes, counting `id_code` too | rule and model, both are needed |
| `url` | yes | no (4 pairs out of 6) | the Presidio rule |
| `network_address` | 5 out of 6 | 2 out of 6 | the model |
| `bank_account` | 4 out of 6 | 4 out of 6 | the model; it falls on United Kingdom and United States, where there is no IBAN |
| `identity_document` | 3 out of 6 | 3 out of 6 | the model |
| `secret` | 2 out of 6 | 2 out of 6 | the model |
| `address` | 1 out of 6 | 1 out of 6 | the model |
| `vehicle`, `coordinates`, `account`, `date`, `organization` | 0 or 1 out of 6 | 0 out of 6 | the model |

Five facts from this measure.

- **The address does not pass the threshold.** It comes out as a single tag in 77.7% of the cases (63% in Italian and Spanish, 71% in French, 92% in the
  United Kingdom). It is never lost entirely: it is cut, or divided into several tags. The threshold of the model for the address was raised so as
  not to mark measurements and quantities; on the half for choosing, a lower threshold gave 88.5% with 3 harmless words in 100.
- **Most failures are a wrong tag, not data left in clear.** Covered by any tag: account 99.9%,
  bank account 99.5%, document 99.2%, secret 97.9%. The data really lost is dates (74.9%), coordinates (77.7%),
  organizations (83.7%) and addresses (84.7%).
- **All the kinds together mark 7.3 harmless words in 100**: about 5 in conversations and 22.7 in structured texts. The limit of 3
  holds per kind, and no kind alone exceeds it.
- **The national recognizers of Presidio are not enough**, except the German VAT number. The table of national codes serves
  both solutions.
- **The reading "one threshold per kind" stays.** The alternative with a single threshold and the most probable kind is worse almost everywhere.

**On public texts that are not ours** the model does not turn out to be favoured by our texts: names and addresses at 98.4% on synthetic financial
documents, names at 88.2% on encyclopedia sentences written by people. There it leaves in clear mostly the names of famous people. The
rules of v0.7 instead were favoured outside Italy: phones at 51% in English and at 81% in Spanish. With the model reading
all the kinds, the two solutions stay within one point also on these texts.

**What it means for the choice on Presidio:** quality does not decide. What decides is the weight of a dependency (68 MB, its oddities)
against the code to own (279 lines against 819, and the solution without Presidio still lacks the rules for web address,
network address and date).

### Closing of step 3

*Confirmed by the maintainer on 2026-12-30, with the address still open.*

- **Measured kinds:** `person`, `place`, `email`, `phone`, `card`, `tax_code`, `vat`. The last two counting `id_code` too.
- **Declared kinds:** all the others, with the numbers published.
- **`address`:** stays declared until a targeted measure brings it above the threshold (`experiments/pseudonymization/kinds/address`).
- **"All the kinds" on structured texts** marks many harmless words (22.7 in 100): it is a declared limit, taken up again at step 6.

### The address, after the targeted measure

The measure is in `experiments/pseudonymization/kinds/address`. Two mechanisms together bring the address above the threshold in six pairs
out of six, with Presidio and without.

| | Address as a single tag, average | Worst pair | Harmless words marked, at most |
|---|---|---|---|
| Before | 77.6% | Italy 62.7% | 1.5 in 100 |
| With two thresholds in the reading of the model | 91.8% | Italy 85.5% | 1.8 in 100 |
| With two thresholds and the form of the address per country | 97.9% | Italy 96.4% | 1.9 in 100 |

- **Two thresholds.** An address begins only from a word the model is very sure of (0.65), and extends to the nearby words
  even when it is only slightly sure (0.01). It holds for every country and costs one more number in the reading.
- **The form of the address per country**, as data of the local module: it serves Italy, Spain, Germany and France (from 3 to 11 points).
  For United Kingdom and United States it does not earn its place.
- **On the public texts** the two thresholds alone bring the addresses from 90-96% to 96-99.7%; the forms add almost nothing there.

Three limits. `place` in the United Kingdom drops from 91.2% to 89.2%, just below the threshold: in tables the city of the next cell
joins the address. One address tag in five now covers something beyond the address too (before, one in twelve). And the Italian
form of test C had a serious defect, now fixed: on a very long word it took seconds.

`address` enters the measured kinds; `place` stays measured with this reservation, to be resolved by measuring the rule "do not join words
across the cells of a table".

---

## Step 4. Language and country

*Confirmed by the maintainer on 2026-12-30, with the two proposals on the open questions: `id_code` includes `tax_code`, `vat` and
`identity_document`, and whoever lists only `tax_code` gets only the verified values; a policy with a national kind is rejected if the
tenant has no country.*

### The rule

**The language chooses the words. The country chooses the forms.**

The meanings are those set by the maintainer: `language` is the language the person writes in, `country` is the country they talk about.
One value each.

| | What it chooses | Example |
|---|---|---|
| `language` | the labels written in the tags, and the word lists of the module of that language | `<TELEFONO_1>` instead of `<PHONE_1>`; the list of Italian names |
| `country` | the national forms: the prefix and the writings of the phone, the national codes with their verifications, the form of the address | the Italian tax code, `06 1234 5678` read as an Italian number, "via … 3, 20100 Milano" |
| neither of the two | the model, which is multilingual, and the international rules: e-mail, card, IBAN, web address | |

The measures confirm it: the form of the address goes by country and not by language (United Kingdom and United States write different
addresses in the same language), and national codes belong to the country by definition. Today the language, in recognition, chooses little: the only
list that exists is that of the Italian names.

It follows that **a local module belongs to a country or to a language**, not to a pair: `it` carries the lists, `IT` carries the Italian tax code,
VAT number, form of the address and phone.

### Where the two values come from

From the most general to the most specific; the most specific wins: the setting of the tenant, the request, the marker on a part of the
text. A part marked with a different country is a text of its own, sent to the recognizer separately.

### When the country is missing

Only the model and the international rules run. The model finds the national codes anyway, as `id_code`. No national
rule runs "for all countries together": test B showed that doing so marks harmless data.

### How the choice reaches the recognizers

Every recognizer declares what it finds with a name that carries the country, when it is national: "tax code, Italy". The request
to the recognizer lists what it wants. Pandokos composes the list from the kinds of the policy, the language and the country, reading the catalogue
that the recognizer publishes.

- With Presidio it is the standard mechanism: the request carries the list of types (`entities`), and the language field of Presidio stays fixed.
  Verified: asking for e-mail and Italian tax code, only the Italian rule runs.
- Without Presidio it is the same list, filtered by the same table.
- A new country is one more row, not one more combination. The proposal of test C to write the pair in the language
  field (`en-IT`), which forced every recognizer to list all the pairs, falls.

A defect to cover: Presidio silently ignores a type it does not know. Pandokos compares the list with the catalogue before
calling, as it already has to do for the rule "no protection only promised".

### Open questions of step 4

1. **What a policy that lists only `tax_code` gets.** Only the codes that the rule verified (84% with the exact name), or
   also those that the model finds as `id_code`? The proposal: `id_code` includes `tax_code`, `vat` and `identity_document`; whoever wants
   full protection lists `id_code`, whoever lists only `tax_code` gets only the verified ones.
2. **A tenant without a country that lists a national kind:** is the policy rejected, or accepted with the model only?

---

## Step 5. One value, one token

*Closed by the maintainer on 2026-12-31, with the decisions reported in the last sections of the step. Second version: the first had left out the decisions already taken in chapters 4, 5 and 10 of the
earlier draft. The maintainer asked to take them up again and adapt them: they were good
as logic, and only where they live changes.*

### The rule

**The recognizer says what a value is. Pandokos compares.**

Inside a scope the same value always has the same token. Knowing when two writings are the same value is knowledge, and it sits
in the recognizer. Pandokos stays the one of step 1, with a single comparison the same for every kind.

### What is taken up from the earlier draft

| Decision of the earlier draft | Chapter | In the new design |
|---|---|---|
| What the application declares is searched for whole; the application decides the pieces (name as a single text, or given name and family name) | 4.2 | **stays as it is** |
| Three degrees of comparison: exact, normalized (default), similar | 4.2 | **stays as it is** |
| Names are compared without accents: "Nicolo" finds "Nicolò"; the name is returned as it was | 4.2 | **stays as it is** |
| A known word that is also a common word ("Rosa", also "rosa" the flower): by itself, Pandokos replaces every occurrence; the finer behaviour is a choice of the tenant and requires the recognizer | 4.3 | **stays as it is** |
| The phone has a certain form, the international one; the country says how to read a number without a prefix; "similar" does not exist for phones | 4.4 | the logic stays; **who runs it changes**: the phone library is in the recognizer (step 1), which returns the canonical form |
| Typing errors in names: function off unless requested; the character algorithm is in Pandokos, the judgement in the recognizer | 4.5 | **stays as it is**; the two Italian lists leave Pandokos |
| Terms, expressions and values to leave in clear of the tenant | 4.6 | **stays as it is** |
| `NAME` and `SURNAME`: Pandokos never decides the label; the application or the recognizer says it | 5 | **stays as it is** |
| A person found has its parts, each with a role; titles, suffixes and initials stay in clear | 10.3 | **stays as it is** |
| The library for names is `nameparser`, inside the recognizer | 10.4 | **stays**, to be measured again in the five languages |
| "Pandokos points, the recognizer decides", for known words and for similar ones, with the two rules on which side to err on | 10.5 | the logic stays; **the transport must be redesigned** (see below) |
| Pandokos never infers who is who; a person exists only if the application declares it | 10.7 | **stays as it is** |

### The canonical form

For every value found the recognizer can return, besides position and kind, its **canonical form**. Pandokos uses it as the
key of the value in the vault; when there is none it uses its generic comparison.

| Kind | Canonical form | Who computes it |
|---|---|---|
| phone | the international one: `+393420001234` | the phone library, with the country |
| bank account, card, national codes | without spaces or signs, in capitals | the same library that verifies them |
| e-mail | in lower case | one line |
| person | **its parts**, one per word, each with its role; capitals are corrected only in words that are all lower case or all upper case | rules and lists of the module of the language (`nameparser` was measured and not adopted: see "What changes in the proposal of step 5") |
| address | none | |
| what only the model finds | none | |

**For people the canonical form is the parts, not a string.** The identity stays that of the single word (one token for every part),
because it is what allows not inferring who is who. The library gives three things: where a part begins and ends ("De Luca" is one part
only, and so "de" alone never enters the vault), the role, and the writing with the right capitals, which is what is
stored and returned.

**Typing errors are not corrected in the canonical form.** Correcting "Giovani" into "Giovanni" without the scope knowing a
Giovanni is guessing: "Giovani" can be a family name. The error is corrected only towards a name the scope already knows, and it is the
function of similar words (chapter 4.5), which exists.

**Addresses stay without a canonical form.** The libraries that normalize them are heavy (gigabytes of data) and would stiffen the
recognizer. The same address written in two ways stays two values. To be reconsidered later.

### Known words: how the question travels

The decision of chapter 10.5 was: Pandokos signals to the recognizer the words it found by itself, the recognizer answers for
each one "here it is a name" or "it is not". It holds only for the two options the tenant turns on. The maintainer asked to weigh three
ways of making the question travel, and on 2026-12-31 **confirmed way A, without the token**.

| Way | What crosses the network | Where the logic of the comparison is | The recognizer stays stateless and without dependencies | Judgement |
|---|---|---|---|---|
| **A. Pandokos sends the text and the positions it found; the recognizer answers with a verdict per position** | nothing that is not already in the text | in Pandokos, only once | yes | **proposed** |
| B. Pandokos sends the text and the vault of the known values of the scope; all the logic is in the recognizer | all the personal data of the scope, in clear, at every call | in two places: Pandokos must be able to compare also without a recognizer (step 1) | yes, but it receives the vault | rejected |
| C. Pandokos sends only the text and exposes an API of the known values, which the recognizer calls | the same data as B, on request | in the recognizer, and in Pandokos for step 1 | no: it depends on Pandokos, with credentials and a call back | rejected |

**Why A.** It is the classic pattern "candidates, then verification": whoever knows the values proposes, whoever knows the language judges. The
recognizer stays a pure function: text in, answer out. The values of the vault, which Pandokos keeps encrypted with the
key of the tenant, never leave: the positions point to words that the recognizer reads in the text anyway.

**What travels, precisely.** For every word: the position and a mark, "known" or "similar". **Not the token**: the verdict does not
need it, the recognizer replaces nothing (step 1), and the identifiers of the vault stay inside Pandokos. The recognizer
answers, per position: "it is a name", "it is a misspelled name", "it is not a name here". Pandokos applies.

**Why not B and not C.** Both take the whole vault of a scope out of Pandokos, towards an optional component; B does it at
every call, with a load that grows with the scope. Both duplicate the comparison, because Pandokos must be able to do it also without a
recognizer. C in addition creates a circular dependency and an API that exposes personal values.

**What it means for Presidio.** The standard request of the Presidio service has no field for the positions. With way A an
entry point of ours is therefore needed. It adds to three gaps already measured in the standard service (the silent error of the
model, the unknown type silently ignored, no catalogue): at step 6 it must be weighed whether to use Presidio **as a library inside
a thin service of ours**, instead of its HTTP service. The maintainer had set the condition "a service of ours only if it is
shown to be necessary": these four are the demonstration to discuss.

### The overlaps

*Superseded by step 6: the recognizer resolves the overlaps, and returns spans that do not overlap; Pandokos keeps the rule of "Who decides in a contested point". The text below is the first version.*

Pandokos resolves them, with a single rule, to be written at step 6. The measures have said what it must do: join the spans of the
same kind that overlap; between different kinds make the longest win; between a rule and the model on the same span make
the kind of the rule win; a known value wins over what the model finds inside it.

### The tests of step 5

| | What is measured | Criterion |
|---|---|---|
| **1. Canonical forms of the numbers** | The same value written in several ways, per kind and country: how often the writings reach the same form; how often two different values reach the same one | the second must be zero |
| **2. `nameparser` in the five languages** | On the people of the texts: are the parts right (particles, double family names, "Family Given", titles, initials)? The roles? The capitals? Alone and with the lists of the module | for v0.7, in Italian, alone it was not enough |
| **3. Known words always replaced** | The parts of the names found in one text, searched in the other texts of the same language: how many harmless words are replaced. It says how much the default behaviour costs | a number, per language |
| **4. The verdict on known and similar words** | The score the model gives to a known word in a context where it is a name and where it is not; the same for a word with a typing error | was already missing in the earlier draft |
| **5. Typing errors without the lists** | How often a real word or another person's name takes the token of a known name, in the five languages | decides whether the function stays |
| **6. The canonical form in the Presidio service** | That the field arrives intact through the standard HTTP service | yes or no |

### The outcome of the tests of step 5

The six tests are in `experiments/pseudonymization/kinds/{canonical,names,known}`, each with its README and its limits.

**1. Canonical forms of the numbers: they hold, with three fixes.**

- Two different values never reach the same form: zero cases for every code and country.
- The library alone leaves dots, slashes and dashes (US tax codes: 27% of the writings joined). Removing every sign first, one
  reaches 100% for every code. **The canonical form is: remove the signs, capitals, then the library.**
- Phone with the right country: 100%. Without a country a national number has no form. **With the wrong country 21-34% of the national
  numbers become another valid number** (up to 82% for certain pairs of countries). Numbers written with `+` stay right.
- A value with one wrong character receives a form from the library anyway, unverified. **The canonical form is used only for
  the values verified by the rule.**
- Cases to document: different codes with the same form and the same kind (the three US tax codes); one real number with two kinds (tax
  code and VAT number of an Italian company); phone extensions are lost.

**6. The standard Presidio service deletes the field intended for it** (`recognition_metadata`) from every answer. One more attribute
arrives intact, but through an undocumented internal detail. If a standard recognizer finds the same value as ours, its
result may survive and the form is silently lost.

**2. `nameparser`: not adopted.**

- The roles come from the lists, not from the library: without lists 73-80% right, like a position rule; a family name alone 0-3%.
- On the boundaries, word by word, a rule of a few lines (spaces, plus a list of about 40 particles joined to the word that
  follows) equals it in four languages out of five: 99-100% on the texts.
- The library leaves a person in clear when the span contains more than one (11-17% of those spans; few cases, rough
  number); the simple rule never does.
- The library is better on titles (taken for a name in 0-4% of the cases, against 13-19% of the rule without a list of titles) and in
  English.
- Capitals: never touch a word already in mixed case; correct only words that are all lower case or all upper case.

**3. Replacing every occurrence of a known word: acceptable for small scopes.** Encyclopedia texts with at least one
wrong replacement: 0.04-0.25% with 5 known people, 0.2-0.9% with 20, 0.7-3.9% with 100, up to 14.5% with 500. The culprits are
common words of 4-7 letters ("dalla", "auch", "long", "más"). No simple protection is worth it: the minimum length removes little and
loses real names (up to 27%); "only with a capital" loses every name in lower-case texts. The average hides the unlucky scope:
a single family name ("Auch") does 85% of the damage in German.

One discovery: **"spaces do not count" creates errors of its own on names** ("per la", meaning "for the", becomes Perla, "P. IVA", meaning "VAT number", becomes Piva): almost half
of the wrong replacements in one of the measures. v0.7 respects the spaces in names.

**4. The verdict on known words: it can be computed from the model, with a modest yield.** Keeping 99.7% of the names, the recognizer
releases 47% of the common uses (71% if in lower case). To release 90% of them one must accept leaving in clear one name in
ten. The threshold that keeps 99.7% is very close to zero, and it is not verified that it holds with another model.

**5. Similar words without the lists: no.** Without name lists, with 20 known people 1-2% of the time the name of another person
takes the wrong token (0.01% with the Italian lists), and 1-2 common words in every 1,000 are replaced. The recognizer solves the
common words (zero), **not** the other person: the model does not distinguish a typing error from another real name. And the model,
alone, already marks 99.6% of the misspelled names: the function adds the right token, almost no protection.

### What changes in the proposal of step 5

*Decisions of the maintainer of 2026-12-31. Points 1, 2, 3 confirmed as proposed; 4 reversed; 5 confirmed and widened.*

1. **Canonical form:** signs removed, then the library; only for the values verified by the rule; for the phone only with a country or
   with the `+`. The declared country is a piece of data that is trusted, and the documentation says so.
2. **Names:** no `nameparser`. One token per word; particles and titles are data of the module of the language; roles only where the
   module has lists, elsewhere `NOME`. Two Spanish family names are two tokens.
3. **Comparison:** a known word is searched for as a whole word; spaces and punctuation are ignored only in values that contain
   digits.
4. **Known words: the finer behaviour is the default**, when there is a recognizer. The proposal was to postpone it; the
   maintainer decided the opposite. Pandokos points out the known words it found, the recognizer says for each one whether there it is a name
   (way A). The threshold is chosen **per language**, with one constraint: at least 99% of the real names kept; within the constraint, the maximum
   of common words left in clear. Without a recognizer it stays "every occurrence".
5. **Similar words:** offered only where the module of the language has the name lists. **The lists are built also for French,
   German, Spanish and English**, from public sources.

Consequence of point 4 for step 6: the contract needs, from the start, a place for the positions pointed out by Pandokos. The
standard HTTP service of Presidio does not have it.

### The name lists in the other languages

*Measure in `experiments/pseudonymization/kinds/lists`. The maintainer decided on 2026-12-31: the lists of names and of common words
are built for all the declared languages. The numeric gain is small, but they give the best balance among the parameters.*

| Language | Source | Licence read | Status |
|---|---|---|---|
| French | INSEE: 49,000 given names, 219,000 family names | Licence Ouverte 2.0 | usable, citing source and date |
| Spanish | INE: 56,000 given names, 87,000 family names | INE conditions, commercial use allowed | usable, citing INE and date |
| English | ONS (born in England and Wales): 39,000 given names, 74,000 family names | Open Government Licence 3.0 | usable, citing the source |
| English | US census 2020: 54,000 given names, 157,000 family names | not found on the data page | **to be confirmed** |
| German | Swiss statistical office (German-speaking region) and Wikidata (German citizens) | free use with source; CC0 | usable; no official German count found |
| all | common words: Tatoeba, as already for Italian | CC BY 2.0 FR | usable |

Rejected `names-dataset`: it declares that it derives from a data leak.

With the lists, another person takes the token of a known person in 0.00-0.03% of the cases with 20 known people (without lists
1.2-3.6%), and in 0.01-0.15% with 100. The test people come from Wikidata, which the lists have not seen. German has the smallest
margin (0.15% with 20 people taken from another source).

- The common words are needed too: with the names only, 0.2-0.6 common words are replaced in every 1,000; with the common words zero.
- The lists must be long: 1,000 entries are not enough, the minimum is 30,000 per type. Weight: at most 1.5 MB compressed per language.
- The typing errors recovered drop from 93-95% to 80-90%: more names in the list, more mistakes coincide with a real name.
- Roles: a family name alone is recognized in 86-95% of the cases. Titles must be removed first ("Herr" and "Frau" are family names too).
- The official sources often have no accents: the search in the lists ignores accents and separators.

**Later decisions (2026-12-31).**

- **English uses only the British source** (ONS). On similar words it is at the level of Italian: another person taken in 0.02%
  of the cases with 20 known people, 0.14% with 100; typing errors recovered 87%. On roles it is weaker for Americans: a
  family name alone is recognized in 88% of the cases for the British and in 73% for the Americans, and the names of older generations
  (Bill, Donald, Keith) weigh little in a list of people born from 1996. The opinion of the community on the US sources is asked in issue
  pandokos/pandokos#265.
- **Minimum limit of bearers: 3, counted by a source that covers the whole country.** A name that no office has counted enters only
  if it is in Wikidata. It is the threshold that ONS and the Swiss office already apply; INSEE and INE start higher. For the four new
  languages the rule removes nothing: it puts in writing what the sources already do. The measure also says that a minimum is not useful to
  remove entries that are not names: among 980 entries read just below the cuts, none was clearly a non-name.
- **The Italian lists stay as they are.** They come from a few municipalities, about one Italian in a hundred: one resident there is worth about a hundred in the
  country, and the same limit would remove 42,000 family names out of 75,000 and 8.5 points on the family name alone. One question remains for the
  maintainer: 32,000 Italian family names have a single resident in the tables, and a third of these have two or three words, often the
  double family name of a single person. The municipalities published them; whether to keep them in the product is his choice.
- **Review by native speakers** asked in issues pandokos/pandokos#266 (English), #267 (French), #268 (German), #269 (Spanish).

### The threshold of the verdict on known words

*Measure in `experiments/pseudonymization/kinds/known` (section on thresholds). Confirmed by the maintainer on 2026-12-31: see the end of the section.*

The maintainer had asked for one threshold per language, with at least 99% of the real names kept. The measure says something else, and it must be said clearly:

- **One threshold per language gains nothing over a single threshold**, and in German it breaks the constraint (98.3% of the names kept: a single
  family name, "Auch", makes 41 of the 50 lost names, and in the choosing half it was not there). With a few dozen words per language the five thresholds
  chase chance. The single threshold keeps 99.5% in the worst language.
- **The single threshold, chosen with margin:** 1.8 in 100,000. It releases 67% of the common uses as they are found in the texts (the figure
  of 47% given before included writings built on purpose: capitals, word moved to the start of the text).
- **Between 99.7% and 99.0% of names kept one gains 8-9 points of release in all**, one or two per tenth. A tenth cannot be
  aimed at: the two halves of the texts differ by more.
- **No variant of the rule is worth it:** separate thresholds for upper and lower case give 4-6 points with five more numbers; the
  window on the neighbours, the known word next to it and the list of common words make it worse or change nothing.
- **The threshold close to zero is stable:** with three other copies of the model at most 3 verdicts out of 7,500 names change.

Effect on the encyclopedia texts, wrong replacements in every 1,000 words, with 100 known people:

| | it | en | fr | de | es |
|---|---|---|---|---|---|
| every occurrence | 1.4 | 0.58 | 0.37 | 2.4 | 1.9 |
| with the verdict, single threshold | 0.19 | 0.14 | 0.20 | 0.23 | 0.80 |

Real mentions lost in the texts: 3 out of 8,520.

**The question that decides more than the threshold: to which names the 99% refers.** Here it is asked of the hardest names: those that are
also common words, written a third of the time in lower case. Asking it of any name, the threshold goes up a hundred times, the
wrong replacements drop to a third or less (with 100 people: it 0.09, en 0.01, fr 0.07, de 0.03, es 0.40), but of the names that
are also common words 96% are kept, and 74-93% of those written alone in lower case; the real mentions lost become 40 out of
8,520.

**Decided by the maintainer on 2026-12-31:** a single threshold for all languages, with the 99% asked of the hard names. On the same date:
the Italian lists stay as they are, family names with a single resident included. **Step 5 is closed.**

---

## Step 6. The contract, and how the system grows

*Approved by the maintainer on 2026-12-31. The test is done and the decisions it opened are taken: they are in "The outcome of the test of step 6". Step 6 is closed.*

### The rule

**The contract is ours, and it is version 2 of the one that exists. The engine sits behind, and it can be changed.**

### A correction to step 2

Step 2 said: the recognizer is the standard HTTP service of Presidio, in our image. The measures made since then say that
this service is not enough, in six points:

| | What the standard Presidio service lacks | Where it was measured |
|---|---|---|
| 1 | When the model fails it answers "no data found" | test D |
| 2 | An unknown kind in the request is silently ignored | step 4 |
| 3 | It does not publish a catalogue of what it finds | step 4 |
| 4 | It deletes the canonical form field from the answer | step 5, test 6 |
| 5 | It has no place for the words pointed out by Pandokos | step 5 |
| 6 | The country of the phone is fixed at startup, not in the request | step 5, test 6 |

And there is a fact I had overlooked at step 2: **a service of ours already exists.** v0.7 has its own server (531 lines, with its
tests) and its published contract (`docs/reference/recognizer-contract.md`): limits on every dimension of the request, mutual
TLS, maximum time declared by the caller, bounded queue, fixed-text errors, no piece of the request in the logs. The Presidio
service has none of these things. Replacing ours with theirs meant losing them and then rewriting them around it.

So: **the server and the contract stay ours; Presidio, if it stays, is a library inside the recognizer.** It is not writing a
server: it is not throwing away the one there is. The condition of the maintainer, "a service of ours only if it is shown to be necessary", is met
by the six points.

Consequence: the two competing solutions (with Presidio, without Presidio) have **the same contract and the same server**. They differ
only in the engine. The choice of step 7 becomes an internal detail of the recognizer, which can also be reversed later without
touching Pandokos.

### What changes from version 1 to 2

Everything not named here stays: ports, health, limits, errors, TLS, positions counted in Unicode characters, the model
declared in every answer.

**The request says what it wants.**

```json
{"texts": ["Sono il dott. Mario De Luca, tel. 342 000 1234"],
 "language": "it", "country": "IT",
 "kinds": ["person", "phone"],
 "candidates": [[{"start": 14, "end": 19, "mark": "known"}]],
 "timeout_ms": 8000}
```

- `kinds` is mandatory and comes from the policy. A kind, a language or a country that the recognizer does not know is an error that
  names it, never silence.
- `language` and `country` are optional, with the meaning of step 4.
- `candidates` is optional: the known or similar words that Pandokos found by itself, per text, with the mark `known` or `similar`.
  Never a value of the vault, never a token.

**The answer is final.**

```json
{"model": {"name": "...", "digest": "sha256:..."},
 "results": [{
   "findings": [
     {"start": 8, "end": 27, "kind": "person", "parts": [
        {"start": 8, "end": 13, "role": "title"},
        {"start": 14, "end": 19, "role": "given"},
        {"start": 20, "end": 27, "role": "family"}]},
     {"start": 34, "end": 46, "kind": "phone", "canonical": "+393420001234"}],
   "verdicts": ["name"]}]}
```

- **No scores.** How sure the model must be is an internal choice of the recognizer.
- **The findings do not overlap**, as in version 1. Who wins when two things fall on the same point is said below, in
  "Who decides in a contested point".
- `canonical` is there only for the values verified by a rule.
- `parts` is there only for people. There are four roles: `given`, `family`, `name` (role not known), `title`. Pandokos writes one
  token for every part, except titles, which stay in clear.
- `verdicts` has one verdict for every candidate, in the same order: `name`, `misspelled`, `not_a_name`.

**Who decides in a contested point.** *Rewritten after an objection of the maintainer: the first version said at the same time "the recognizer decides"
and "the value known to Pandokos wins", and it was a contradiction.* At every point of the text only one decides, and who it is
depends on one thing: whether Pandokos asked or not.

| What Pandokos found | Does it ask? | Who decides | What happens |
|---|---|---|---|
| A known value that is not a word of a name: a phone, an e-mail, a code, a term of the tenant | no: nothing is in doubt | Pandokos | it replaces it; what the recognizer finds overlapping that span is discarded |
| A known word of a name ("Rosa", "Di Molfetta") | yes: it points it out as a candidate | the recognizer | Pandokos applies the verdict, without exceptions |

For a candidate the verdicts have this effect. *Corrected after the test: the first version spoke only of known words, and
applied to similar words it would have joined "Giovanna" to "Giovanni".*

| Verdict | On a **known** word | On a word **similar** to a known one |
|---|---|---|
| "it is a name" | Pandokos writes the token that the scope already has for that word | it is the name of another person: it receives a token of its own, new |
| "it is a misspelled name" | not used | it is the known word with an error: Pandokos writes the token of the known word |
| "it is not a name here" | the known value is **not** applied | nothing is applied |

When the verdict is "it is not a name here", what the recognizer found at that point holds: another kind (the place "Molfetta")
or nothing (the "rosa" flower stays in clear).

When the verdict is "it is a name", the recognizer guarantees not to return at that point a finding **of another kind**: if there the
model also saw a place, it has already discarded it. A `person` finding that contains the candidate is instead normal: the candidate is
one of its parts, like "Mario" in the example above. *Corrected after the test: the first version said "no other finding", and
the example itself contradicted it.*

Pandokos never asks and then decides differently. Without a recognizer there is nobody to ask: every occurrence is replaced.

**The description is the catalogue.** `GET /v2/info` lists the languages, the countries, and for every kind the level (measured or declared) and where
it holds; it says in which languages it can judge similar words. From here Pandokos knows which kinds to accept in a policy, and with which
warning.

**Incompatible with version 1.** Pandokos 1.0 speaks only 2; the two images are released together, as today.

### What is taken up from the earlier draft

| Decision | Chapter | In the new design |
|---|---|---|
| A policy always lists its kinds; a kind that the installation cannot find is rejected when the policy is written | 6 | **stays as it is**; the catalogue comes from the description of the recognizer |
| Without a policy, the direct API replaces only what the scope knows | 6 | **stays as it is** |
| The recognizer gives final answers; the scores leave the contract | 10.1 | **stays as it is** |
| A recognizer is: engine, one model, language modules, country modules | 14.1 | **stays**; a module is a folder of data (step 2) |
| Three ways to grow: country module, language module, another model that is another recognizer | 14.2 | **stays as it is** |
| Several recognizers together: designed, not built in 1.0 | 14.3, 14.5 | **stays as it is** |
| The levels `module`, `measured`, `declared` per language | 14.4 | **replaced** by the levels per kind of step 3: measured (with languages and countries) or declared |

### The limit of "all the kinds"

With all the kinds turned on, the recognizer marks 7.3 harmless words in 100 (about 5 in conversations, 23 in structured texts).
I do not propose a new mechanism. The rule already decided is enough: a policy lists its kinds, and there is no "all" shortcut. The
guide publishes the number and advises, for structured texts, the measured kinds.

### What happens when the recognizer does not answer

As today: a call whose policy asks for a kind of the recognizer, if the recognizer does not answer, is rejected. No protection
only promised. Without an installed recognizer, a policy with those kinds cannot be written.

### The test of step 6

Only one, and it is also the one that step 7 needs: **contract version 2 built twice behind the server of v0.7**, one
with Presidio as a library and one without, with the same set of contract tests. What is counted: our lines, the dependencies, the
time, the memory, and what each one cannot do. The recognition results must be equal to those already measured.

### The outcome of the test of step 6

Scripts, the contract written in full and the data of the modules are in
[`experiments/pseudonymization/contract/`](../../experiments/pseudonymization/contract/README.md). The code of the product was not
touched.

**What was built.** A single server (the copy of the one of v0.7, brought to version 2), a single contract, a single
set of 59 tests that queries the recognizer from outside. Behind it, three engines:

| Engine | What it is |
|---|---|
| **P** | Presidio used as a library, in the configuration already measured at step 3 |
| **N as measured** | without Presidio, with the rules of v0.7 rewritten in Python (the one of the earlier measures) |
| **N short** | without Presidio, with **the same patterns as P** written as data and read by a regular expression library |

The third engine was not planned, and without it the comparison would have been unfair to the solution without Presidio: the 639
lines of "N as measured" are the cost of having copied v0.7, not the cost of giving up Presidio.

**All three pass the same 59 tests.** The contract really hides the engine.

#### The comparison

| | P | N as measured | N short |
|---|---|---|---|
| Lines of the engine | 80 | 657 | 18 |
| Lines of patterns copied from the Presidio classes (MIT licence) | 0 | 0 | about 85 |
| Packages loaded in memory | 42 | 6 | 6 |
| Space of the loaded packages, MB | 278 | 172 | 172 |
| Memory after startup, MB | 752 | 683 | 684 |
| Ready in, seconds | 6.3 | 5.9 | 6.3 |
| Short text, all the kinds, typical time in ms | 49 | 46 | 52 |
| Short text, only `tax_code`, ms | 1.1 | 1.1 | 1.0 |
| Value with the right kind, all the kinds, % | 82.7 | 80.9 | 82.7 |
| Value covered by something, % | 95.4 | 94.0 | 95.4 |
| Harmless words marked, % | 7.5 | 7.3 | 7.5 |

Common to all three: 1,051 lines of code, 293 of data, 314 of tests. The differences in time between the engines are smaller than the
difference between two runs of the same engine: the time is almost all the model's. When only `tax_code` is asked the model is not
run at all (verified by breaking the model: the answer arrives anyway).

**N short reproduces P.** On 16,087 texts, 78 differ (0.5%), and only at the edges: 76 web addresses and 2 bank accounts. The numbers
per kind and per country coincide to the decimal. "N as measured" differs in 1,409 texts (8.8%) because it has no rules for web
addresses, network addresses, numeric dates and British number plate.

#### What Presidio does, used as a library

- **Used:** the registry of the recognizers, the "expression plus verification" class, the threshold; the phone class (which calls the
  same library that N uses); and five of its classes as they are: web address, network address (IP and MAC), date, British number plate.
  These five are the only recognition that really comes from Presidio.
- **Not used or bypassed:** the language, the language engine, spaCy (which is imported anyway), the context words, the
  YAML configuration, the HTTP service.
- **Four defects to cover, each with a line of ours:** at the first e-mail it downloads a list of domains from two sites; a pattern
  that is too slow or an unknown entity produce only a warning (a silent hole, which engine P turns into an error); a
  message of the IBAN class can write the value in the log; the removal of duplicates discards a span of the model that lies inside
  the one of a rule.
- **A dependency conflict:** Presidio wants `numpy` below 2.5; the v0.7 image has 2.5.5.
- **What is lost by leaving it:** its 81 classes for 18 countries (46 with a real verification), the fixes made by others, a name
  that contributors know. For our six countries its national classes were better than our rules only in three cases
  (German VAT number, German document, Spanish document), already measured at step 3.
- **What stays even without it:** `python-stdnum`, which verifies the codes of 90 countries and is already the basis of our rules.

**Growing costs the same in the three engines.** Adding Portugal (tax code, VAT number, phone) is a data file of 9
lines; a new kind found by an expression is 4 lines of data. In no case is code needed. The real work of a new country
is the texts to measure it, and it does not depend on the engine.

**Recommendation for step 7: leave Presidio and take "N short".** It gives the same results with less code of ours (18 lines
against 80), 36 fewer packages, about 105 MB less, none of the four defects to cover and no conflict. In this design
Presidio has become an adapter around rules that are ours. **The strongest argument against:** the about 85 lines of
copied patterns are maintained by others today; and a future country that Presidio already covers (Poland, Sweden, Korea) would have to be copied and followed
by us. If coverage of many countries maintained by others is a priority, keeping P is defensible and its cost is modest. The
contract hides the choice: it can be reversed later without touching Pandokos.

#### One kind per word: the number that changes

In the earlier measures a word could have several kinds, and a value counted as right if one of them was its own. The contract gives
every word a single span. **What is found does not change; the label does.**

| | Right kind, before → with the contract | Covered | Harmless marked |
|---|---|---|---|
| P | 88.2 → **82.7** | 95.44 → 95.42 | 7.48 → 7.47 |
| N as measured | 86.9 → **80.9** | 94.02 → 94.00 | 7.29 → 7.28 |

Almost nothing goes back to clear (5 values in all). But an organization is called a person, a number plate is called a code, a
password is called an account. The biggest losses are in the declared kinds: bank account in the United States from 83.2 to 42.8,
organization in Italy from 57.4 to 27.0, vehicle in Italy from 48.4 to 12.9. Four rules for choosing between two
competing kinds were tried: "the longest, then the most probable", which is the one of the design, is the one that loses least.

Among the measured kinds, asked together, all stay above 90 except one: **`place` drops to 85.5 in Italy and to 87.6 in the United
Kingdom.** In Italy, out of 249 places: 213 are called place, 18 person, 12 address, 6 stay in clear. So the place is
replaced in 97.6% of the cases, but with the right label only in 85.5%.

#### Other things that emerged

- **Known words inside a longer finding.** With only `person` asked, all the 3,927 known words are kept. With all the kinds
  asked they drop to 96.2–98.6%: the others lie inside a longer finding of another kind, almost always an address ("via Rosa
  3"), and are replaced together with it. They do not stay in clear; they receive the token of the address and not that of the person.
- **The Presidio pattern for web addresses is slow on hostile texts:** 2.7 seconds for 5,000 characters built on purpose; at 20,000
  it exceeds the limit and the request fails. "N short" copies it and has the same defect. It must be rewritten or bounded, whichever engine is
  chosen.
- **The limits of v0.7 no longer add up with this model:** 20,000 characters need about 24 seconds with 2 threads, and the default
  time is 30. The limit of 60,000 characters cannot be served in that time. It must be measured again when building.
- **Not measured in this test:** mutual TLS, queue, slow connections (they are copied from v0.7, without new tests); the
  correctness of parts, roles and capitals of names; titles in languages other than Italian, written for the test. No
  image was built: the weight of the image is estimated from the packages.

#### The points the design did not say

Where the design was silent about something observable, the test chose the simplest option and marked it. The numbers are those
of the trial contract.

**Accepted as they are** (technical details, consistent with the steps already confirmed):

| No. | Choice |
|---|---|
| 1 | `kinds` can be empty: only the verdicts come back |
| 2 | The candidates of a text are in order, do not overlap, lie in the text and contain a letter; they can be of several words ("De Luca"); at most 4,096 per request |
| 4 | `phone` without a country: the rules find only the numbers with `+`; the model finds the others, without canonical form |
| 5 | Only the kinds asked are searched. So what is found of one kind can depend on the others asked: with only `place` the city of an address is a place, with both it is inside the address |
| 6 | The returned kind is always one of those asked. With `id_code` and `tax_code` together, the verified codes are `tax_code`, the others `id_code` |
| 7 | `canonical` is there for phone, bank account, card, national codes, e-mail. A code without a check digit receives it on the form alone |
| 8 | A finding with `canonical` covers exactly that value |
| 9 | On a tie: first the verified value, then a fixed order of the kinds for the rules, the most probable kind for the model |
| 10, 11 | The parts do not cover the whole span: initials, signs and words without letters stay in clear. A person made only of a title or of initials is not returned. A name is broken at the end of a line and at the signs `; : | ! ?`, quotes, brackets |
| 12 | A part can carry `canonical`: its usual capitals |
| 13 | Without a language, or in a language without lists, every role is `name` |
| 14, 15 | The two corrections already reported in "Who decides in a contested point" |
| 17 | The candidates are judged even if `person` is not among the kinds asked |
| 18 | `similar` in a language without lists is an error that says so |
| 19 | Long texts are read by the model in pieces of 512 tokens with 64 in common; rules and findings hold on the whole text |
| 20 | The form of the `/v2/info` catalogue |
| 21 | An error names the unknown element, truncated and never written in the logs |
| 22 | A rules-only recognizer, without a model, is not described and is not built |

**Decided by the maintainer on 2026-12-31** (they change what the user of the product sees). The three proposals are confirmed:

| | Question | Decision |
|---|---|---|
| A | Does the threshold of the measured kinds (90 out of 100) count the value **replaced** or the value **with the right label**? With one kind per word the two numbers separate | The replaced value counts, which is what the product promises. The right label is a second number, published in the guide. So `place` stays measured, with 97.6% replaced and 85.5% with the right label in Italy |
| B | Point 3. A national kind asked without a country; a kind that does not exist in that country (the VAT number in the United States) | Without a country: error, as already decided at step 4. A kind the country does not have: **not** an error, there is simply nothing to find, and the catalogue says so. The test had chosen the error, which forces Pandokos to filter the kinds by country at every request |
| C | Point 16. A known word inside a longer finding of another kind ("via Rosa 3") | Verdict "it is not a name here"; the address stays whole and is replaced as an address |

---

## Step 7. Who comes from v0.7, the engine, the plan

*Confirmed by the maintainer on 2026-12-31. The design is complete.*

> **Superseded in part on 2027-01-01.** The maintainer decided that 1.0 is a breaking change with no backward compatibility
> with 0.x for pseudonymization. What this step says about stored values, policies and tokens of v0.7 was not built: nothing
> is converted, translated or read as Italian, `it` and `IT` are not written for old tenants, no old token is restored, and
> there is no command to run before the upgrade. Instead a migration stops while the database holds a policy or a stored
> value of 0.x, which are removed with v0.7 first ([upgrade guide](../../docs/operations/upgrade.md#pseudonymization-data-of-0x),
> [sprint 17.4](../epics/17-recognition-boundary/17.4-upgrade-and-proof/sprint.md)). The text below is the one confirmed.

### The rule

**Nobody loses protection without knowing it. What the upgrade cannot give by itself, it says first.**

### The engine: without Presidio

The proposal is the recommendation that came out of the test of step 6: **the recognizer does not use Presidio.** It uses its own server, its
own contract, the reading of the model already measured, and rules written as data: the patterns (including the about 85 lines taken from the Presidio
classes, with its MIT licence notice), `python-stdnum` for the national codes, `phonenumbers` for the phones.

What stays from Presidio is what counted: the division "one finds, the other replaces", the idea of a recognizer as "pattern plus verification",
the patterns themselves. What does not stay is the package, which in this design was an adapter.

What is accepted with this choice: we maintain the copied patterns; a new country is added by writing its data file,
even when Presidio would already have it. The contract hides the engine, so the choice can be reversed without touching Pandokos.

### What is taken up from the earlier draft

| Decision | Chapter | In the new design |
|---|---|---|
| The values stored by v0.7 are not converted: at every call Pandokos opens the values of the scope and recomputes in memory their comparison form, with the new rule | 8 | **stays as it is** |
| Two old values that become one: new texts receive the token with the lowest number, and both tokens go on being restored | 8 | **stays as it is** |
| A phone stored by v0.7 without a prefix is read as Italian, whatever the country of the request | 8 | **stays as it is** |
| The upgrade writes language `it` and country `IT` in the tenants that already use pseudonymization; new tenants start without | 13.6 | **stays as it is** |
| A command, to be run **before** the upgrade, lists the policies that ask for a kind the installation will not be able to find | 9.1 | **stays, and counts more**: see below |
| The identity of the recognizer is a single digest that covers model, rules and lists; Pandokos uses it for the memory of the answers and to pin the trusted recognizer | 11.6 | **stays as it is** |
| The names of things in a call to the model (name of a tool, name of a field) that contain a person's name make the call rejected; the check moves to the recognizer | 11.6 | **stays**: those words travel as one more text of the same request, with `person` among the kinds |
| The Go packages that find data are deleted, not kept alongside; a test of the repository fails if a list or a rule of a language comes back | 11.6, 9.2 | **stays, wider**: everything that finds leaves Pandokos, also e-mail, phone, card and account |
| "The same answers, to the letter" between Go rules and recognizer | 11.5 | **falls**: the model is another, the answers cannot be identical. The comparison of the numbers stays |
| Italian within one point of v0.7, or the maintainer accepts the difference | 9.2 | **stays as it is**, measured on the corpus published with v0.7 |

### What changes for whoever uses v0.7

| Who | What changes | What to do |
|---|---|---|
| Everyone | The v0.7 recognizer does not work with 1.0 | Upgrade the two images together, as always |
| Whoever has the recognizer | It uses about 700 MB instead of 350 | Raise the memory limit to 1,000 MB |
| Whoever protects Italian texts | Nothing: the upgrade writes `it` and `IT` | Check them |
| Whoever has stored policies | The renamed kinds (`iban` becomes `bank_account`, `birth_date` goes into `date`) are translated by the upgrade | Nothing |
| Whoever writes policies from a file or from a program | A policy without `kinds`, or with an old name, is rejected | List the kinds with the new names |
| Whoever calls the direct API without a policy | Only the already known values are replaced | Write a policy |
| Whoever declares names that are also common words | With the recognizer, it is the one that says whether at that point it is a name. Without, they are replaced everywhere | Nothing |
| **Whoever protects any kind without a recognizer** | **In v0.7 Pandokos found by itself e-mail, phones, cards, accounts, Italian tax code and VAT number. In 1.0 only the recognizer finds: the calls under those policies are rejected** | **Install the recognizer before the upgrade** |

The last row is the only one that can stop a service, and it is wider than in the earlier draft: there it concerned only Italian tax code and
VAT number, here it concerns every kind. It is the direct consequence of step 1. Letting the call through without searching would be worse:
it is what Pandokos promises never to do. This is why the command that lists the affected policies is the first item of the upgrade
list.

### The plan

A new epic 17, of four sprints, in place of the five of the earlier draft. **v1.0.0 is signed when it is finished.**

| Sprint | What it delivers | Before going on |
|---|---|---|
| 17.1 The new recognizer | Server and contract version 2, engine without Presidio, data modules for six countries and five languages, name lists with their attributions. It grows **beside** the one of v0.7 | Measured kinds above the threshold in every language and country; Italian within one point of v0.7; time and memory; limits measured again; form of web addresses no longer slow |
| 17.2 Pandokos uses it | The new contract, language and country, policies that list the kinds, candidates and verdicts, canonical form in the comparison. Everything that finds leaves the binary | A test of the repository fails if a rule or a list comes back |
| 17.3 Pandokos alone | Known and declared values without a recognizer, similar words, terms of the tenant | |
| 17.4 Upgrade, proof and 1.0 | Upgrade from v0.7 with the preventive command, numbers and load repeated, security review, documents, translation of this design | |

**Why this order.** First what can fail: if the new recognizer were too slow, or Italian got too much worse, we would
know before touching Pandokos. In the first sprint Pandokos goes on using the old recognizer; the second makes the switch. So
`main` works after every sprint. The Italian module is no longer a sprint of its own, because now a module is a folder of data.

**What of epic 10 must be redone.** Only what these changes touch: the upgrade test, the load of the protected
calls, the security review of the module and of the recognizer, the documents.

**Small things left open, which enter the design of the sprints:**

- `python-stdnum` has an LGPL licence. It is used as an unmodified dependency inside the recognizer image, which already carries the
  licence notices. Pandokos is Apache 2.0 and does not incorporate it.
- The public set MultiNERD (non-commercial licence) served only to measure and does not enter the product.
- The same value with two possible kinds (Spanish code DNI or NIE, US codes): a fixed order in the module of the country.
- The reservation about `place` in tables (the city of the next cell): it is measured in sprint 17.1.
- The answers to the requests for opinion open in the project (265–269) are collected until sprint 17.1.
