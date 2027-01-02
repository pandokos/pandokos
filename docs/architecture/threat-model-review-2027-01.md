# Review of the recognition of personal data, January 2027, before release v1.0.0

- Date: 2027-01-01
- Reviewed commit: `084458d9e97b21432ec8b6650203c2c5fd2598ee`
- Closing commit: the commit that merges sprint 17.4 into `main`
- Continues: [the security assessment before release v1.0.0](threat-model-review-2026-12e.md)
- Reviewed by: an automated reviewer that wrote none of the code, for the maintainers. It worked as three reviewers, each with one part and nothing of the others, and a second reader.
- Risk: medium. One finding of high severity and four of medium were found and corrected, all in code that no release had. The tests of the image of the recognizer were not run by this review.

## Limitation

> This assessment was made by an automated reviewer that wrote none of the code. It is not an independent
> assessment: no person and no firm outside the project has assessed Pandokos. The assessor was given the code and
> what the project promises in public, and not the authors' conclusions. The reviews of the earlier records were
> made with the same kind of tool; this one differs in what the assessor was given and in having written nothing of
> what it read, not in kind. What such a reviewer tends to miss, it missed here too. Read "Not assessed" before you
> rely on this record.

**Identity and sessions are not part of this review, and stay not assessed.** The maintainer decided it on 2026-12-26 and confirmed it on
2027-01-01.

This record covers pseudonymization, the recognizer and the upgrade from v0.7. The [assessment of December 2026](threat-model-review-2026-12e.md)
read that part as it was before release 1.0 changed it, and it stays the record of everything else.

## Outcome

- **Fifteen findings, F-128 to F-142: one high, four medium, ten low.** None is critical.
- **The five above low are corrected.** In short: a token could come back as another value (F-128, F-129, F-131), and a name could leave in
  clear, in part (F-130) or whole (F-132). None was in a release.
- **The ten low ones are limits, or sentences that were wrong.** The documents now state them. The maintainer accepted them together, not one by one, on 2027-01-02.
- **The stop of the upgrade holds**: no way was found for a policy or a stored value of 0.x to enter 1.0. The numbers of old tokens did get through (F-128).
- **No way was found from one tenant to the data of another, and no personal value in a log or an error**, in what was tried. Part of both was
  checked by reading only.
- What the assessment of December said of this module was [read again, row by row](#what-the-assessment-of-december-said-of-this-module). Nothing in it is open again.

## Method

**Scope.** What changed between the tag `v0.7.0` and the reviewed commit in the module of pseudonymization, the recognizer, the protection path of
the gateway, migrations `0056` and `0057`, the keys of the configuration, and the deployment files and workflows of the recognizer.

**Three reviewers**, for the module, the recognizer and the upgrade. None wrote or designed any of the code. Each worked in a context of its own.

**What a reviewer was given:** a copy of the reviewed commit without the authors' conclusions (the decision records, the plans, the history, the
review records and the tables of the security model), and the questions of its part. From the security model it had only what is protected, the
trust boundaries and what Pandokos does not protect against. The texts that measure the recognizer were left out too.

**Two passes.** The first was blind. A finding is a claim with a proof that runs, and for each question the reviewer says what it tried and what it
did not try. Then a second reader, with the whole tree and the first corrections (commit `079a8e7ea6751a7033656d8db65bcb5c7b27921b`), tried to refute the claims.

**What the second reader did not cover.** Its verdicts are on the claims about the module and the upgrade. They include F-129 and F-131, which
the reviewer of the recognizer had found too. For F-130, F-132 and F-139 to F-142 its report gives no verdict: they rest on the proofs of the first pass.

**What came after the second reader, in the same pull request:** the corrections of F-130, F-131 and F-132 in the recognizer, and a narrower
statement in migration `0057`, which now moves only the numbers that need it. The reviewer of the recognizer, who had found the three and wrote none
of the corrections, read them and attacked them on the new image: about 900 texts under eight sets of kinds, and 33 hostile patterns at 20,000
characters, none over 0.2 s. The three hold, and F-142 is what is left of F-130. Nobody but its author read the narrower statement of `0057`; the tests of the
migrations and of the upgrade were run again after it.

**The commits** are of a branch that is merged as one commit, so they are not in the history of `main`.

**Severity** follows the table of impact and position of the assessment of December 2026. A finding of critical, high or medium severity is corrected
before the tag, or accepted by the maintainer by name.

**One departure from the rule on released versions.** A finding that is also in v0.7.0 is normally withheld until an advisory. F-135 and F-136 are in
v0.7.0 too, and are described here: they are low, and the guides of 1.0 state them as limits.

## Coverage by question

"Held" means that no way was found in what was tried. It does not mean that there is none.

| Question | Part | Result | What was tried | What was not tried |
|---|---|---|---|---|
| 1. Can a token restore to another value? | all three | **Broken**: F-128, F-129, F-131 | A recognizer that chooses the form of a name or gives two phones one form, through the gateway; a caller that writes tokens of its scope; two phones with different extensions on the real recognizer; a token of 0.x in a scope emptied before the upgrade | Restoring a stream in pieces; the exact mode of restoring; sequences of declaring and erasing; the direct API and the real recognizer end to end; two national codes asked as one kind |
| 2. Can a covered value leave in clear? | module, recognizer | **Broken**: F-130, F-132. Limits: F-135, F-136, F-137, F-141 | About 25 texts made to escape, with every kind; the probabilities of the model inside the image; a long value where a text is cut; a policy made after the gateway had read that there was none | The real recognizer behind the gateway; markers written with escapes; the tables of Anthropic; names across two parts of the model; what the provider itself answers. **A hostile recognizer that says it found nothing lets everything pass, and no check can see it** |
| 3. Can one tenant reach another? | module, recognizer | Held, in part by reading | Two tenants in one database and one process, with the same names; the memory of answers; 120 mixed requests on 10 threads at the recognizer | The administrator of an organization; the settings; the command line; each role of the database; the queue and the memory under load; what time reveals |
| 4. Is a personal value in an output? | all three | Held. **For the module by reading only** | 13 requests made to fail and 9 odd texts at the recognizer, and its log; tenant names made to forge a line of the stop | Logs of the module while it runs; traces; a crash; the audit rows of the administration; a forced internal error of the recognizer; the log of PostgreSQL |
| 5. Can the recognizer be made slow or large, and what can it reach? | recognizer | Held, but for F-139 | 40 hostile patterns in seven settings of the country against every rule; texts that are slow for the model, the slowest of which are refused for lack of time; the queue; 100 connections with large bodies, which brought it to 948 of 1,000 MiB; a read-only container with no privileges | Random input to the rules; longer runs; many slow connections; TLS with certificates; building the image again |
| 6. Can data of 0.x pass the upgrade? | upgrade | Held for policies and stored values. **Broken for the numbers of tokens**: F-128. Limits: F-133, F-134 | Tenants in each of the five states; a second run after a stop; a stored value of 0.x read by 1.0, which is refused | A vault written by the v0.7 program, a real move or import, a v0.7 process left running: none was run by the reviewers. Large databases |
| 7. Do the documents state the limits at their real size? | all three | **No, in several places**: F-140 and the limits above. Corrected | The bounds of the module and of the contract against the code | The integration guide line by line; the figures of speed and of coverage |

The reviewers of the module and of the recognizer say that no tool stopped them. The report of the upgrade names no such stop.

## Findings

"Released" says whether the finding is in v0.7.0. "Wording" means that no code changed: the documents now state the limit, or a sentence was corrected.

| Finding | Decision | Severity | Released | Shown by | Deferred to | Accepted by | What was found |
|---|---|---|---|---|---|---|---|
| F-128 | fixed | medium | no | `psstore.TestNoNumberOf0xIsIssuedAgain`, `migrations.TestUpgrade0057`, `upgrade.TestUpgradeOfAVault` | - | - | After the upgrade, a number of 0.x could be issued again. Some labels changed meaning between the versions (`DATE` and `IBAN` among them) and their count started again at 1, so a token kept in an old text came back as a new value, in the same tenant and scope. Migration `0057` now moves those counts on |
| F-129 | fixed | medium | no | `recognizer.TestAskInvalid` | - | - | The form that the recognizer gives for a word of a name is what its token restores to, and any text was accepted. A faulty or replaced recognizer could write words of its choice into an answer. Now that form must be the same word in other capitals, or the whole answer is refused |
| F-130 | fixed | high | no | `recognizer.TestT2728Findings` | - | - | With the kind `url` asked, a word with a dot was cut inside: of `giulia.romano` the recognizer took `giulia.ro` as a web address, and `mano` was left in clear. No attacker was needed. Now a value never ends inside a word |
| F-131 | fixed | medium | no | `recognizer.TestT2728Findings` | - | - | Two phones that differ only in the extension got one form, so one token, and the second came back as the first. Now a phone with an extension has no such form. The first pass called it low for a faulty recognizer; the second reader raised it, because the recognizer of the release did it on ordinary text |
| F-132 | fixed | medium | no | `recognizer.TestT2728Findings` | - | - | A person whose words have one character each, as many Chinese names do, was found by the model and then dropped as if the words were initials. Now an initial is a letter that has capitals |
| F-133 | wording | low | no | The [upgrade guide](../operations/upgrade.md#pseudonymization-data-of-0x) | - | - | The upgrade stops on data of 0.x only after other migrations ran, at schema 56, where neither v0.7 nor 1.0 starts. The way back is a restore of the backup. The guide has a query that tells before the upgrade whether it will stop. Claimed as low to medium |
| F-134 | wording | low | no | The [upgrade guide](../operations/upgrade.md) | - | - | A v0.7 process left running after the upgrade refuses model calls and `protect`, but could still store declared people, in a form that 1.0 refuses to read. By reading only: no v0.7 process was run. The guide says to stop every process |
| F-135 | wording | low | yes | The [recognizer guide](../operations/recognizer.md#limits-and-what-the-caller-sees) | - | - | In a text over 3,000 characters, a single value longer than 200 characters can stand where the text is cut. The recognizer then reads it in pieces and may not find it. Shown with a stand-in for the recognizer. The code of v0.7 has the same sizes; it was not run. Claimed as medium; the second reader called it a stated limit, and it is recorded as low |
| F-136 | wording | low | yes | The [pseudonymization guide](../operations/pseudonymization.md#14-policies) | - | - | A new policy waits for `cache.principal_ttl` (30 s, at most 60) where the gateway does not get the notifications of the database. Calls made meanwhile leave in clear. The code of v0.7 has the same wait; it was not run |
| F-137 | wording | low | no | The [pseudonymization guide](../operations/pseudonymization.md#language-and-country) | - | - | The language and the country change what is found. A caller can name a country where a kind does not exist. Whoever holds `pseudonymization:manage` can change those of the tenant, without the permission to weaken a policy. By reading only |
| F-138 | wording | low | no | The row TM-116 of the [security model](security-model.md#threats-and-controls) | - | - | The other half of F-129: for a value that is no name, the form that the recognizer gives is not compared with the text. A faulty recognizer that gives two values one form gives them one token |
| F-139 | wording | low | not checked | The [recognizer guide](../operations/recognizer.md#limits-and-what-the-caller-sees) | - | - | Requests that were sent and abandoned keep their places in the queue until their own time has passed, up to 120 s. Seventeen of them kept the recognizer refusing for more than 40 s. It takes someone on the recognizer's network; it was not tried through the gateway |
| F-140 | wording | low | no | The [contract](../reference/recognizer-contract.md) and the [guide](../operations/recognizer.md#the-digest-pinning-the-recognizer) of the recognizer | - | - | Sentences that promised too much: that a form covers exactly one value, that nothing found goes back in clear, what an initial is, and that the setting `digest` protects against a hostile image. It stops a mix-up only, because it is what the recognizer says of itself |
| F-141 | wording | low | not compared | The [recognizer guide](../operations/recognizer.md) | - | - | A card or a bank account written with two separators between the groups, with a slash, or with zero-width or full-width characters is found in part or not at all |
| F-142 | wording | low | no | The [contract](../reference/recognizer-contract.md) of the recognizer | - | - | What is left of F-130: a word that changes alphabet after a dot, such as a Latin `ivan.ro` that goes on in Cyrillic, is still cut there. It takes a word written on purpose to escape |

**Without a number:** the first pass found that the upgrade guide and the release page did not yet describe the stop of `0057`. They were written
in the same sprint. The second reader also compared the work with its design and made eight points, on documents, on tests that were missing
and on how many rows `0057` writes. All are corrected.

## What the assessment of December said of this module

Every row and every described finding of the assessment of December 2026, and of the
[short record](threat-model-review-2026-12f.md) after it, that names this module was read against commit
`079a8e7ea6751a7033656d8db65bcb5c7b27921b`. Those two records are not changed.

| What | Rows | Still proved | True in other words, or by another test | The code is gone | Open again |
|---|---|---|---|---|---|
| Rows of the security model | 41 | 27 | 14 | 0 | 0 |
| Gaps in the tests, of F-70 | 7 | 6 | 1 | 0 | 0 |
| Corrections made with the assessment or after it | 12 | 9 | 2 | 1 | 0 |

- **In 22 of the 41 rows a control was removed in a scratch copy and a test failed.** In the other 19 the tests were only run as they are, or could
  not be run there.
- **The gaps of F-70** are those of TM-115 (two), TM-118, TM-135, TM-139, TM-144 and TM-149. The one that changed is the address of the
  recognizer in the chart; its test was not run, because Helm was missing.
- **One correction was replaced on purpose.** Since [#260](https://github.com/pandokos/pandokos/pull/260) a phone declared with other words beside the digits was
  refused. 1.0 accepts it and compares it whole, so the digits alone do not find it, and who writes them gets no other word of the
  declaration. `pseudonymization.TestGatewayDeclaredPhone` now states this; no test did before.
- **The 56 withheld findings could not be read again**: their text was not available. The corrections were taken from the code, and cannot
  be matched with a finding. The list of the twelve is not given here, because it would say where the withheld findings are.
- **Two sentences of the assessment are no longer true**: that the memory of the recognizer's answers never holds characters (TM-150; it is now
  encrypted instead), and that there are 58 fuzz targets (57 now; none was run as a fuzzer).

### Status of the identifiers read again

"Proved" means that the control is in the code and the tests that the row names exist. The third column says how far that was checked, and
"now" whether the row stands as it was. TM-159 is new.

| ID | Status | Proof checked | Now | Note |
|---|---|---|---|---|
| TB-16 | proved; residual accepted | run without a control | changed | What is sent changed: the kinds, the language, the country and the places of known name words. The connection itself did not. The tests of the chart and of Compose were not run |
| TB-17 | proved | run without a control | as it was | The bound on the tokens of an audit row |
| TB-18 | proved; residual accepted | run without a control | changed | The refusal after a failure, and the protected body as the only one sent. Two headers are new, for the language and the country, and are kept from the provider. A name that nobody declared, in the name of a tool or of a function, is not looked for |
| TB-19 | proved; residual accepted | run as it is | as it was | The code did not change since the assessment |
| TM-115 | proved; residual accepted | run as it is, in part | changed | The server of the recognizer was written again. Its TLS is proved by a test of the image, which was not run |
| TM-116 | fixed; residual accepted | run without a control | changed | Seven checks of an answer, the other version of the contract and the pinned digest, each removed and noticed. The check on the form of a name word is new (F-129); F-138 stays |
| TM-117 | proved | run as it is, in part | changed | The server was written again. The telemetry that is off was tested. That no text is kept is for the tests of the image, which were not run; the reviewer of the recognizer found none in its log |
| TM-118 | proved | run as it is, in part | changed | A new model, new packages and the lists of names. The test of the built image was not run |
| TM-119 | proved; residual accepted | run without a control | changed | The bound of a request, and the refusal without a recognizer. New: long calls take turns by tenant. The test of the queue was not run; see F-139 |
| TM-120 | proved; residual accepted | run as it is, in part | as it was | The test on the backups was not run |
| TM-121 | proved | run without a control | as it was | An opened value is compared with the token of its row |
| TM-122 | proved | run as it is | as it was | Migration `0057` lifts the separation of tenants on three tables inside its transaction: see TM-159 |
| TM-123 | proved | run as it is, in part | as it was | The permissions did not change |
| TM-124 | proved; residual accepted | run without a control | as it was | A token typed by a caller is not one of the scope |
| TM-125 | proved | run without a control | as it was | As TB-17 |
| TM-126 | proved | run as it is, in part | as it was | The tests with the real recognizer and across versions were not run |
| TM-127 | proved | run without a control | as it was | The lock of the scope |
| TM-128 | proved | run as it is | as it was | - |
| TM-129 | proved; residual accepted | run without a control | changed | Whether a word is similar to an erased one is now judged by the recognizer |
| TM-130 | proved; residual accepted | run as it is, in part | as it was | The tests of a whole installation were not run |
| TM-131 | proved; residual accepted | run as it is, in part | as it was | The test of a whole installation was not run |
| TM-132 | proved | run without a control | changed | The check of an entry against its row. A move written by v0.7 is refused |
| TM-133 | proved; residual accepted | run as it is, in part | as it was | The tests of the drill were not run |
| TM-134 | proved (wording corrected) | run as it is, in part | changed | The row said that what v0.7 protected is restored. 1.0 reads none of it: see TM-159. The new row said that `0057` writes no row; it moves numbers, and the words are corrected. The tests across versions were not run |
| TM-135 | proved; residual accepted | run as it is | as it was | The code did not change, but for one message |
| TM-136 | proved | run without a control | as it was | The refusal after a failure, a crash while the row is written, and a row of exempt traffic that cannot be written |
| TM-137 | proved; residual accepted | run without a control | changed | State kept at the provider, readable reasoning, and a value where nothing may be changed. What counts as a value there is now decided by a rule of the recognizer, not by a pattern of Pandokos |
| TM-138 | proved | run without a control | changed | An exempt model in a call that lets others answer. A caller can choose the language and the country: F-137 |
| TM-139 | proved (wording corrected) | run without a control | changed | The comparison of the kinds and of what is analysed. The row now says that the language and the country of the tenant are not compared (F-137) |
| TM-140 | proved; residual accepted | run without a control | as it was | The bound of each text. The expressions are now the tenant's only |
| TM-141 | proved | run without a control | as it was | A token that the call did not issue gets no value |
| TM-142 | proved | run without a control | as it was | A token that the request writes without its brackets |
| TM-143 | proved | run without a control | as it was | The bound of the documents held |
| TM-144 | proved; residual accepted | run without a control | as it was | The count of the tokens restored without brackets |
| TM-145 | proved | run without a control | as it was | The bound of what is remembered. The test holds that there is one, not its number |
| TM-146 | proved; residual accepted | run as it is | as it was | The code did not change |
| TM-147 | proved; residual accepted | run as it is | as it was | The code did not change |
| TM-148 | proved | run as it is | as it was | The code did not change |
| TM-149 | proved; residual accepted | run as it is | as it was | The code did not change |
| TM-150 | proved; residual accepted | run without a control | changed | The tenant in the key of the memory. The memory was written again and is encrypted |
| TM-151 | proved | run as it is | as it was | The code did not change |
| TM-159 | proved | run as it is, in part | new | The second reader ran the tests on the rows and on the command, on the first form of the correction; `upgrade.TestUpgradeOfAVault` was not run by this review. No control was removed |

## Residual exposures

Those of the [assessment](threat-model-review-2026-12e.md#residual-exposures) stay, with their dates. This review adds the ones below. **The
maintainer accepted those that carry a finding number on 2027-01-02, with the other low findings.**

- **What the recognizer misses leaves in clear**, and a recognizer that lies by leaving values out cannot be noticed. Run it by the digest of its image.
- A faulty recognizer can give two values one token (F-138).
- Long values at a cut (F-135) and unusual writings of cards, bank accounts and words (F-141, F-142) can be missed.
- A caller, or who manages the settings of the tenant, chooses the language and the country, and with them what is found (F-137).
- A new policy can take up to 60 s to hold, and calls leave in clear meanwhile (F-136).
- Someone on the recognizer's network can fill its queue (F-139).
- A stop of the upgrade costs a restore of the backup (F-133). Between the removal of the policies on v0.7 and the new ones on 1.0, nothing is protected.

## Supply chain

| What | What was done | Result |
|---|---|---|
| What the image of the recognizer is built from | Read: base images and actions by digest or commit, the model and the lists of names by checksum, the packages by hash | pinned throughout. The image was not built again |
| What is run | Read: the Compose files and the chart name the image by tag unless you set its digest | as the guides say: run by digest |
| New in 1.0 | A new model, three Python packages (`python-stdnum`, `phonenumbers`, `regex`) and the lists of names | pinned with the rest |
| Known vulnerabilities | **Not checked by this review.** The scan that the [short record](threat-model-review-2026-12f.md#supply-chain) counts was made before the new model and packages | no record counts them. The CI scans the image it builds and stops at one of high or critical severity that has a correction |

## Not assessed

- **Identity and sessions.** See [Limitation](#limitation).
- **No person outside the project** has read any of this.
- **The last change of migration `0057`**, by a separate reader.
- **The image of the recognizer, in part.** Its reviewer ran it with texts of its own. The tests of the image, those of the Compose files, of the
  upgrade, of the restore drill and of whole installations, and the test of the chart, were not run by this review. So the rows TM-115 (TLS), TM-117
  and TM-118 rest in part on tests that the CI runs.
- **The gateway with the real recognizer behind it.** The two were tried apart.
- **The upgrade with the v0.7 program**, and a v0.7 process left running on the new schema. The rows of v0.7 were written by hand in the tests of the reviewers.
- **How well the recognizer finds**, and how fast: the texts that measure it were kept from the reviewers.
- **Load, long runs, random input and timing.**
- The 56 withheld findings, as said above, and whatever the column "What was not tried" lists.
