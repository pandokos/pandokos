# Protected model calls: a guide for integrators

For whoever writes a program whose model calls hold personal data. It goes in the order of the work. The full rules are
in [protected model calls](protected-calls.md) and [pseudonymization](pseudonymization.md). Pseudonymized data is still
personal data, and not everything is found: read [what the provider sees](pseudonymization.md#16-what-the-provider-sees)
first. All data here is invented.

**Calls are protected only under a policy.** The tenant's administrator [turns it on](protected-calls.md#1-turn-it-on) for your
service account. Without one a call works, and its text goes to the provider in clear, with or without a scope.

## 1. Choose a scope

A scope keeps the same token for the same value from call to call. Use one for each conversation, contact or case, and
send it in the header `X-Pandokos-Scope` with every call:

```text
X-Pandokos-Scope: contact-2041
```

It is 1 to 128 letters, digits, `.`, `_`, `:` and `-`, starting with a letter or a digit. **Put no personal data in
it**: no name, phone or e-mail address. It is kept in clear. The same holds for the identifier of a declared person.
Declare the people you know with [`register`](pseudonymization.md#6-declared-people): a declared value is found without
the recognizer.

### How to declare a person

A name is declared **in pieces** or **whole**:

```json
{"scope": "contact-2041",
 "people": [
   {"id": "42", "names": [{"given": "Paolo", "family": "De Luca"}], "phones": ["+39 395 123 4567"]},
   {"id": "43", "names": [{"text": "Mamma di Leo"}]},
   {"id": "44", "names": [{"text": "Betta"}, {"text": "sofi_85"}]}
 ]}
```

- **In pieces**, `given` and `family`: "Paolo" and "De Luca" are each found alone, and together in either order. Use it
  whenever your records keep the two apart.
- **Whole**, `text`: for nicknames and handles such as the three above. Each is found as one thing: "Mamma di Leo",
  "Betta", "sofi_85" (also written `sofi 85` or `SOFI-85`, since it holds a digit). With a recognizer it is
  judged where it stands, like any word of a name; without one every occurrence is replaced.

**Without a recognizer, a single word of a name declared as one text stays in clear.** "Paolo De Luca" given as `text`
does not protect "Paolo" alone.

**With a recognizer, a declared name that is also an ordinary word can stay in clear.** A nickname such as "capo",
written in lower case where it is the person, can be judged not a name (`ordinary_left` counts it; 5 of 256 in a
measure on invented sentences). To have a value replaced with no judgement, give it as a term of the policy, or declare
it in `others` instead of as a name ([names the scope knows](pseudonymization.md#names-the-scope-already-knows)).

The other values are looked for whole, capitals and accents apart; in a value with a digit, spaces and punctuation
do not count, except in `addresses`, `emails` and `others`:

- declare a phone with its prefix: without it, the same number found with the prefix is a second value, which erasing
  the person does not erase;
- declare the value alone, not "Casa 395 123 4567": the word becomes part of what is looked for;
- an address, an e-mail address and a value of `others` are compared with every sign of them: `AB-123` declared is not
  found in `AB 123`, nor "Via Roma, 12" in "Via Roma 12", so declare both writings when texts hold both;
- a phone is found without its prefix only as far as its digits go: `395 123 4567` is not found as the declared
  `+39 395 123 4567` unless the recognizer and the country of the text give it its prefix;
- **where a sign tells two values apart** and they hold a digit (a term, a name such as `sofi_85`), use a scope with
  `restore: exact`: the names `sofi_85` and `sofi.85` are otherwise one value
  ([the comparison](pseudonymization.md#what-is-found-without-the-recognizer)).

Say the language and the country of your texts, unless the tenant's settings already do, with
`X-Pandokos-Language: it` and `X-Pandokos-Country: IT`. They choose how the recognizer reads the text and which words
the tokens use ([language and country](pseudonymization.md#language-and-country)).

## 2. Tell the model how to write tokens

The model sees tokens such as `<NAME_1>`, and sometimes writes them differently. Add one of these sentences to your
system prompt or instructions, in the language of your texts. The words of the tokens are those of the language of the call: the Italian sentence
is for calls whose language is `it`, the English one for `en` or none.

> Alcuni dati del testo sono sostituiti da riferimenti fra i segni < e >, della forma <NOME_N> o <TELEFONO_N>, dove al posto di N c'è un numero. Il nome completo di una persona ha la forma <PERSONA_N:NOME_N COGNOME_N>: copialo tutto intero. Se ti serve solo una parte, scrivi <NOME_N> o <COGNOME_N>, sempre con i segni < e >. Quando nomini una persona o scrivi un suo dato usa i riferimenti, copiati esattamente, anche negli argomenti degli strumenti. I segni < e > fanno parte del riferimento: scrivili sempre, anche negli argomenti degli strumenti, e mai come &lt; e &gt;.

> Some data in the text is replaced by references between the signs < and >, of the form <NAME_N> or <PHONE_N>, with a number in the place of N. The full name of a person has the form <PERSON_N:NAME_N SURNAME_N>: copy it whole. If you need only a part, write <NAME_N> or <SURNAME_N>, always with the signs < and >. When you name a person or write their data, use the references, copied exactly, in the arguments of tools too. The signs < and > are part of a reference: always write them, in the arguments of tools too, and never as &lt; and &gt;.

Measured with the Italian sentence, on 602 answers of prose and 600 with tools for each model: `claude-haiku-5-5` altered
one, a token it did not finish; `gpt-6-luna` altered none. A token that a model writes without its signs (`COGNOME_3`) is
[restored too](protected-calls.md). The English sentence and other models are not measured.

## 3. Mark a text, if your policy looks at marked parts only

With `analyse: marked`, only marked parts are protected. Make a code at random for each call, send it in
`X-Pandokos-Marker` and write it around the parts:

```text
X-Pandokos-Marker: k7f3q9
"content": "Riassumi: <<pandokos:k7f3q9:protect>>Anna, anna@example.com<<pandokos:k7f3q9:end>>"
```

**What you forget to mark leaves in clear**, to the provider and to the tenant's collector when the
[export of the text](protected-calls.md#10-the-export-of-the-text) is on, and a value marked in one place is clear
where it is not marked. A call
with no marked part, no header, or a marker without its other one is refused (422)
([details](protected-calls.md#8-protecting-only-what-you-mark)).

A marker in readable reasoning, in the name of a participant or in a metadata header refuses the call too, because nothing is
replaced there. In the description of a tool and in identifiers it has no effect.

Inside the JSON of a tool, write `<` and `>` as they are and not as `\u003c` and `\u003e`: a call with a marker of your
code written with escapes there is refused (422). In Go, use an encoder with `SetEscapeHTML(false)` for that JSON and for the
body; Python's `json.dumps` and JavaScript's `JSON.stringify` need nothing.

## 4. Read what was not restored

The answer comes back with the values. A token that the model changed or invented is left as it is, and reported:

- in a whole answer, the header `X-Pandokos-Tokens-Not-Restored: <NAME_7>, <PERSON_2>` (at most 16);
- in a stream, the member `"pandokos": {"tokens_not_restored": [...]}`, only when some were left.

Do not send a person a text that still holds a token. Reasoning is never restored, and neither are the positions of
citations and annotations.

## 5. Handle the refusals

| Code | Status | What to do |
|---|---|---|
| `scope_required` | 400 | send the scope |
| `content_not_protectable` | 422 | change the request; retrying does not help |
| `protection_limit` | 413 | send less text; retrying does not help |
| `protection_unavailable` | 503 | retry after `Retry-After` |
| `restoration_failed` | 502 | retry; the provider was called |

`invalid_request` (400) is a wrong scope name or a header given twice. An Anthropic error has no code in its body: read
the header `X-Pandokos-Error`.

## 6. What is slow

The time goes into the recognizer, for text that the gateway has not seen before: on 2 CPUs, about 400 ms for 1,500
characters of prose and about 7 s for 20,000, more with more kinds and far more for text full of codes. A long first
document can end in `503`; the retry goes on from where it was, so raise `max_retries` of the SDK
([figures](protected-calls.md#6-long-texts-the-time-limit-and-retries)).

## 7. What is never restored or protected

- The definitions of tools, `mcp_servers`, the keys of `metadata`, ids such as `tool_call_id`, and the names of tools,
  of functions and of their members go to the provider as written, unread: a term does not help ([what leaves in clear](pseudonymization.md#16-what-the-provider-sees)).
- A participant's `name` that holds a value or a name the scope knows, a term of the policy, a verified value or, under
  a policy with `person`, a person, refuses the call. One that the recognizer does not find **goes to the provider**:
  put no person's name there
  ([what cannot be replaced](pseudonymization.md#participant-names-metadata-and-parts-that-are-never-changed)).
- A whole number that holds a known or a verified value, in a member that it does not know (`chat_template_kwargs`, one of
  your own), refuses the call: write such a value as a string, which gets a token. The parameters of the provider that
  are numbers, such as `seed`, are not searched ([numbers](protected-calls.md#numbers)).
- Images, audio, files and conversations kept at the provider are refused, unless the policy allows the unreadable
  ([what does not work](protected-calls.md#7-what-does-not-work)).
