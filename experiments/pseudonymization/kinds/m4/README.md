# Rules and model together, with and without Presidio

Measure 4, written on 2026-12-30. Nineteen kinds, six language-country pairs, two designs side by side, each counted three
times: rules alone, model alone, together. Existing pieces are assembled and counted; no recognition rule is written here.

| Design | Rules |
|---|---|
| **P** | presidio-analyzer 2.2.366: the shapes of `../../presidio/g/p1.py` for email, card and IBAN; `PhoneRecognizer` with the country of the pair; the classes shipped for url, IP, MAC, date, UK plates and postcodes, US bank numbers, German plates and postcodes. National codes: **P-a** Presidio's own classes, **P-b** the table of `../m2` |
| **N** | no Presidio: the v0.7 patterns ported in `../../presidio/g/v07.py`, `phonenumbers` outside Italy, the table of `../m2`. It has no rule for url, network address, date and vehicle |

The model is the 8-bit `horizon-base` of `../../languages`, the same in both. For it-IT there is one more row, P-b with the
Italian names of `../../presidio/c/modules`.

## Run

```sh
python3 ../build.py /tmp/pandokos-kinds          # the texts, outside the repository
export MODEL=folder-of-the-8-bit-model OMP_NUM_THREADS=1
# ../m3 first: infer.py and thresholds.py, for the `choose` halves
mkdir -p /tmp/pandokos-kinds/m4-out
for i in 0 1 2; do python3 -B infer.py $i 3 250 & done; wait        # `measure` halves, again until no shard is left
for h in choose measure; do for p in it-IT en-GB en-US fr-FR de-DE es-ES; do
  python3 -B templates.py $p $h; python3 -B find.py $p $h; done; done
out=/tmp/pandokos-kinds/m4-out
python3 -B choose.py > $out/choose.md; python3 -B union.py 0.6 > $out/union.md      # `choose` only; decisions.json by hand
for p in it-IT en-GB en-US fr-FR de-DE es-ES; do python3 -B measure.py $p measure; done
python3 -B report.py measure > $out/tables.md
python3 -B stacks.py                             # the two runnable designs give what the count uses
python3 -B cost.py                               # on an idle machine
python3 -B lines.py
```

`KINDS_DATA`, `KINDS_OUT` and `M4_OUT` move the folders. `templates.py` needs what `../build.py` needs, the rest needs
presidio-analyzer, python-stdnum, phonenumbers, regex, numpy, onnxruntime, tokenizers.

## How it is counted

- On words (runs of letters and digits). A word is marked when a finding touches it. A value is found whole when every word
  is marked. Harmless words are all words outside the values. Values marked `optional` are left out; `also` is accepted.
- **covered**: whole, under anything. **right**: whole under its kind or under the shared group of the model: `code` for
  tax_code, vat and identity_document, `date` for date and birth_date. **strict**: under its own kind only. The model never
  says tax_code, vat, identity_document or birth_date, so strict is what the rules alone can name.
- A kind passes with 90 right values in 100 and at most 3 harmless words in 100 of its own findings, pair by pair.
- Uncertainty: 2000 draws of sentences, not of values, and a Wilson lower bound with one observation a sentence. Many values
  share a sentence (17 to 50 sentences a kind and pair), so 250 values are far fewer than 250 independent cases.

## The union

1. A rule finding strictly inside another is dropped; equal ones stay.
2. A model span that shares no word with a rule finding stays with its kind.
3. A model span that shares a word with rule findings goes away, and those findings take its words that no rule holds. The
   kind is that of the rule, the extent is that of both.

## What was chosen, on the `choose` halves, before the first count on `measure`

Criterion: most values right with rules and model together; within half a point, the fewer harmless words. `decisions.json`.

- Minimum score 0.35 for Presidio. It drops German plates and the bare shapes of US and Italian documents.
- `phonenumbers` leniency 1. Together with the model 1 and 2 are equal; alone 1 finds 96% of the phones against 90%.
- **Reading A** (one threshold a group, those of `../m3`, a word may have several kinds) against **reading B** (one threshold,
  0.60, the group with the highest sum wins). At equal harmless words A covered 92% and B 84%.

## Results on `measure`

Right and harmless, rules and model together. Bold passes.

| Kind | P-b: lowest and highest pair | P-b passes | N: lowest and highest pair | N passes |
|---|---|---|---|---|
| **person** | 94.3 - 99.4 | 6 of 6 | 94.3 - 99.2 | 6 of 6 |
| **place** | 91.2 - 97.2 | 6 of 6 | 91.2 - 97.2 | 6 of 6 |
| **email** | 100 | 6 of 6 | 100 | 6 of 6 |
| **phone** | 98.0 - 100 | 6 of 6 | 98.0 - 100 | 6 of 6 |
| **card** | 99.2 - 100 | 6 of 6 | 99.2 - 100 | 6 of 6 |
| **tax_code** (or `code`) | 93.1 - 99.6 | 6 of 6 | 93.1 - 100 | 6 of 6 |
| **vat** (or `code`) | 93.1 - 98.8 | 5 of 5 | 93.5 - 98.8 | 5 of 5 |
| **birth_date** (as `date`) | 91.8 - 100 | 6 of 6 | 82.7 - 98.8 | 5 of 6 |
| **url** | 100 | 6 of 6 | 88.3 - 98.4 | 4 of 6 |
| network_address | 90.0 - 92.1 | 5 of 6 | 87.6 - 93.8 | 2 of 6 |
| bank_account | 83.2 - 97.1 | 4 of 6 | 83.6 - 98.4 | 4 of 6 |
| identity_document (or `code`) | 84.4 - 95.1 | 3 of 6 | 83.5 - 95.1 | 3 of 6 |
| secret | 78.9 - 92.2 | 2 of 6 | 79.3 - 93.7 | 2 of 6 |
| address | 62.7 - 92.2 | 1 of 6 | 62.7 - 91.8 | 1 of 6 |
| vehicle | 44.0 - 100 | 1 of 6 | 44.4 - 65.1 | 0 of 6 |
| coordinates | 71.7 - 83.1 | 0 of 6 | 65.4 - 83.9 | 0 of 6 |
| account | 60.8 - 75.0 | 0 of 6 | 73.8 - 87.7 | 0 of 6 |
| date | 63.8 - 82.3 | 0 of 6 | 44.8 - 74.1 | 0 of 6 |
| organization | 41.6 - 84.0 | 0 of 6 | 50.6 - 84.0 | 0 of 6 |

All kinds together: P-a 86.2 right, 94.4 covered, 7.3 harmless words in 100; P-b 87.2, 94.6, 7.3; N 85.9, 93.2, 7.1; the model
alone 85.0, 92.8, 7.1. In structured texts 22 harmless words in 100 are marked by some kind, in conversations 5.

Cost in process, 300 texts, 2 threads, median of 3 runs in turns, nothing else running: P 45 ms (p95 194) and 806 MB, N 40 ms
(p95 173) and 738 MB, the model alone 41 ms (p95 181) and 738 MB. The first round was 40% slower for all three, so the
difference between designs (2 to 11 ms) is near the noise. Lines of ours without blanks and comments: P 279, N 819.

## Limits

- The texts are invented, by one hand, with few sentences a kind. They compare designs; they do not foretell real traffic.
- The harmless limit is for each kind alone. All kinds together mark 7 words in 100.
- The thresholds were set on `choose` to give 1 harmless word in 100 a group. On `measure` some groups give up to 1.8.
- Presidio's context words do nothing here (no language engine), so classes with a weak score stay below the minimum.
- Known and left as they are: the table takes the Spanish verb "es" before a CIF for a VAT prefix; Presidio's url class takes
  user names with a dot; numbers with a valid Luhn digit such as an IMEI become cards; version numbers become dates.
- The Italian names were tried with P only. No HTTP service was run.
