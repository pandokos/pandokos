# Texts to measure every kind, in five languages and six countries

Invented texts with values of all the kinds of `planning/proposals/recognizer-on-presidio.md` ("Passo 3. I kind"), for
`it-IT`, `en-GB`, `en-US`, `fr-FR`, `de-DE` and `es-ES`. They extend `../languages`, which has only names and addresses.
Whoever wrote them opened no recognition rule or pattern, and ran no recognizer on them.

**The texts are not in the repository.** They hold invented passwords, keys, card numbers and IBANs, which a secret
scanner would report. They are built on demand, always the same, and `build.py` refuses a folder inside the repository.

```sh
pip install Faker==40.83.0 python-stdnum==2.2 phonenumbers==9.0.46
python3 build.py /tmp/pandokos-kinds       # the default folder; about 12 seconds
python3 build.py /tmp/pandokos-kinds-2
python3 check.py /tmp/pandokos-kinds /tmp/pandokos-kinds-2 > report.md
```

Another version of Faker draws other values: keep the versions above when comparing numbers.

| File | What it does |
|---|---|
| `build.py` | puts values into texts and writes `<pair>-{choose,measure}.jsonl` and `drawn.json` (draws thrown away) |
| `values.py` | draws the values, checks them, writes them in the ways people use |
| `texts/<language>.txt` | sentences, field names and names of codes, separately for the two halves |
| `check.py` | the checks and all the counts (exit code 1 if a check fails) |

`choose` is for choosing rules and thresholds, `measure` only for measuring. The halves have different seeds, sentences,
field names, JSON keys, layouts and log lines, and no first name, surname or street name in common.

## Format

One JSON object a line; offsets count code points, end excluded. It is the format of `../languages/corpus` plus some fields.

| Field | Meaning |
|---|---|
| `id`, `lang`, `country`, `text` | `it-IT-choose-0001`, `it`, `IT` |
| `form` | `conversation`, `structured` (fields, JSON, tables, logs), `mixed` (a message around a structured block, or with a signature) |
| `style` | `as-written`, `lower`, `upper`, `no-accents` |
| `tags` | of the text: `negative`, `numbers`, `long`, `chat`, `prose`, `side-by-side`, `shape-lines/json/table/log/signature` |
| `entities` | the values: `start`, `end`, `label` (the kind), `code`, `value`, `tags`, and where they apply `parts`, `also`, `optional` |
| `harmless` | planted harmless values: `start`, `end`, `category` |

- `code` is what the value is in the real world: `cf`, `ssn`, `plate`, `password`, `timestamp`...
- `parts`: `given`/`family` in a person, `street`/`number`/`postcode`/`city` in an address.
- `also`: other kinds the same number really belongs to. A Spanish DNI or NIE is an identity document and the tax number of
  its holder; a US SSN is a tax number and the usual identity number. **Accept either kind** when the kind is counted.
- `optional: true`: count it neither for nor against (card expiry and CVV, UK sort code or US routing number in a field of its
  own, ages).
- Every word outside `entities` is harmless, planted or not, as in `../languages`. `record` and `false_rate` of
  `../languages/score.py` work unchanged on these files.
- Tags of values: `mistyped` and `mistyped:<slip>`; `written:<writing>`; `bare` (nothing in the text says what the value
  is); `side-by-side`; `at-start`, `at-end`; `in-long`; `signature`; `speaker` (name in front of a chat line).
  Person: `full`, `surname-first`, `given-only`, `surname-only`, `word` and `surname-word` (also a common word), `foreign`,
  `short`, `particle`. Address: `no-number`, `no-city`, `no-postcode`, `abbrev`, `lines` (over several lines),
  `composed-town`. Place: `city-alone`, `region`, `country`. Organization: `named-after-person`, `public`. Account:
  `name-like`. Secret: `human`, `random`, `shape-*`. Email: `domain-free/company/example`.

### What is a value and what is harmless

| | Value | Harmless |
|---|---|---|
| `date` | a day of the calendar: day and month, with or without year. In logs too, with `code: timestamp`; the time is part of it only when a `T` glues them | times, weekdays, months alone, holidays |
| `birth_date` | a date that the text or the field gives as someone's birth | |
| `address` | one value from street to town, however it is punctuated or broken in lines; a street alone counts | |
| `place` | a town, region or country named alone; inside an address it is part of the `address` | |
| `organization` | firms, shops, public bodies | "the bank", "HR" |
| `account` | username, handle, customer or member number | order, invoice, ticket, parcel, product, request and internal file numbers |
| `secret` | password, key, token, PIN | commit hashes, UUIDs of requests |
| `network_address` | IP, MAC, IMEI | ports, host names |
| `url` | with or without scheme | paths in access logs |

The sentences without values also hold amounts, percentages, measures, versions, and common words that are first names or
surnames in the language. They come from `texts/` and from the harmless sentences of `../languages`, without those that
name a brand, a place or a date, which are values here.

## Codes of each country

"Faker" in the third column: a method of Faker as it is. "Shape": Faker has no method, or a wrong one, so its `bothify` or
`numerify` fills the public shape; where a check digit exists, draws are repeated until `python-stdnum` accepts one. No check
digit is computed here. Check: `stdnum`, or "no" where the library does not know the code.

| Country | Kind | Codes (source, check) | Where the shape is public |
|---|---|---|---|
| IT | `tax_code` | `cf` codice fiscale (Faker, stdnum) | OECD TIN sheet, DM 12/3/1974 |
| | `vat` | partita IVA, with and without `IT` (Faker, stdnum) | VIES |
| | `identity_document` | `cie` electronic card (Faker, no); `id_card` paper card `A?#######` (shape, no); `passport` (Faker, no); `licence` (shape, no) | Ministero dell'Interno; Polizia di Stato |
| GB | `tax_code` | `nino` (shape: Faker only makes the unassigned prefix `ZZ`; no); `utr` (shape, stdnum) | HMRC NIM39110 |
| | `vat` | 9 or 12 digits, `GD`/`HA` for public bodies (Faker, stdnum) | VIES |
| | `identity_document` | `passport` 9 digits (Faker's US one, digits only; no); `licence` 16 characters from an invented surname and birth date (shape, no); `nhs` number (shape, stdnum) | DVLA, NHS data dictionary |
| US | `tax_code` | `ssn`, `itin`, `ein` (Faker, stdnum) | SSA, IRS |
| | `vat` | **left out: the United States have no VAT and no VAT number** | |
| | `identity_document` | `passport` (Faker, no); `licence` four common state shapes (shape, no); `medicare` MBI (shape, no) | State Department, CMS |
| FR | `tax_code` | `spi` numéro fiscal (shape, stdnum); `siren`, `siret` (Faker, stdnum) | OECD TIN sheet |
| | `vat` | TVA (Faker `company_vat`; its `vat_id` has a random key and is not used; stdnum) | VIES |
| | `identity_document` | `cni` 9 characters, `cni_old` 12 digits, `passport`, `licence` 12 digits (shape, no); `nir` social security number (Faker, stdnum) | ANTS, INSEE |
| DE | `tax_code` | `idnr` (shape: Faker's `ssn` for Germany is a US one; stdnum); `stnr` Steuernummer of the Länder (shape, stdnum) | OECD TIN sheet, BZSt |
| | `vat` | USt-IdNr. (Faker, stdnum) | VIES |
| | `identity_document` | `perso`, `passport` 9 characters, `licence` 11 (shape, no); `rvnr` pension number, `kvnr` first 10 characters, those on the card (Faker, no) | BMI, Deutsche Rentenversicherung, GKV |
| ES | `tax_code` | `nif` (DNI announced as tax number), `cif` company (Faker, stdnum) | OECD TIN sheet |
| | `vat` | `ES` + `cif` or `nif` (Faker's `vat_id` is right one time in twenty and is not used; stdnum) | VIES |
| | `identity_document` | `dni`, `nie` (Faker, stdnum); `passport` (shape, no); `nuss` social security number (Faker, no) | OECD TIN sheet, Seguridad Social |
| all | `bank_account` | `iban` of the country and, about one in twelve, of another one (Faker, stdnum). GB also `account_number` and `sort_account` (sort code and account written together); ES also `ccc` (Faker, stdnum); US `account_number` and foreign IBANs only: there is no US IBAN | SWIFT IBAN registry |
| | `card` | Visa, Mastercard, Amex, Discover, JCB, Diners (Faker, Luhn) | |
| | `phone` | see below | national numbering plans |
| | `vehicle` | `plate` (Faker, without the letters and years the country does not use), `vin` (Faker, no) | |

Phones. Faker's own numbers for IT, FR, ES and US. For GB Faker has ten landline ranges and only the mobile range reserved
for films, and for DE almost no mobiles: about three quarters (GB) and two thirds (DE) come from `numerify` on the national
prefixes. Numbers that the numbering plan does not have (`phonenumbers`) are thrown away. One value in three is written
with the country prefix.

Draws thrown away, where the source is Faker itself: codes of `python-stdnum` none; phones US 44%, IT, FR and ES about 1% or none;
plates GB 67%, IT 52%, FR 38%, US 6% (letters or years the country does not use); French and German company names that are a
bare surname 49% and 36%. Where a shape is filled until the check passes, the share says only how rare a valid number is.

## Counts

Each file has 2,500-2,800 texts and 1.4-1.6 MB; `check.py` prints every table. For every kind and file:

| | |
|---|---|
| Right values | 206-292 of each kind (450-527 of `person`, 305-442 of `date` with the log dates); the check asks for 150 |
| Mistyped values | 23-42 of `phone`, `card`, `vat`, `tax_code` (GB 12-14) and `bank_account` (GB 9-17, US 1-3); 10-26 of `identity_document` in GB, FR, ES and none in the others. Codes without a public check are never mistyped on purpose |
| Forms | about 155 in conversation, 60 in structured text, 30 in mixed text |
| Styles, by text | 64-70% as written, 24-28% lower, 5% upper, 2-6% without accents (none in English) |
| Harmless | about 240 texts with no value; 26,000-31,000 harmless words; 1,800-2,000 planted harmless values |
| Long | 16 texts over 2,000 characters, 4 of them chat transcripts |

## Checks

`check.py` on two builds made with different hash seeds: every `value` is the text between its offsets; no overlap between
values and planted harmless ones, no value glued to a letter or digit outside it; no repeated text; no sentence, first name,
surname, street or text in both halves; the two builds are identical byte by byte; all the right values with a public check
pass it and all the mistyped ones fail it, except phones: seven mistyped
numbers in ten are still numbers that can exist.

## What to know before reading numbers made with these texts

- **Report `bare` apart.** One value in eight of the kinds made of codes has nothing around it that says what it is.
  Ten digits alone may be an NHS number, a UTR or a phone: no one can tell. Against a threshold of 90 in 100 these alone
  can decide the outcome for codes without a check digit (GB and US account numbers, passports, customer numbers).
- **Report `mistyped` apart**, and `timestamp` and `speaker` too: the first names in chat transcripts repeat.
- **Sentences are few and written by one author**: 8-17 for each kind and half (names and addresses have more), so each is used about ten
  times. The effective
  number of cases is nearer to the number of sentences than to that of values: confidence intervals on values are too narrow.
  The sentences for GB and US are the same, except for the names of codes.
- The English, French, German and Spanish sentences were not read by native speakers. They follow the Italian ones, so phrases
  and errors are correlated between languages. In a few, article and noun do not agree with the value put in.
- Person and address sentences come from `../languages`, whose thresholds were chosen on the same halves. On those kinds this is
  not a new test of a model measured there.
- Records are drawn field by field: the tax code does not match the name, nor the postcode the town (except where IT takes them
  together), nor the age the birth date. Amounts are not plausible for what they pay.
- Faker's names include rare and dated ones, and its towns for GB, US and FR are partly made up (`composed-town`). Its Italian
  and French IBANs have random national check characters, so a rule that verifies those would refuse them. URLs have odd paths.
- Some planted order numbers of 9-11 digits have by chance the shape of a phone, and a few pass the check of a VAT number.
- Half of the French plates have the shape used before 2009, as Faker draws them: more than on the road today.
- Mistyped e-mails, URLs, IPs, plates and document numbers without a check are missing. So are: free forms such as spelled-out
  digits or `name at domain`, HTML, code, PDF or OCR noise, ages and nicknames as kinds, other countries' phones, regional
  codes such as US state tax numbers, languages mixed in one text, Austrian, Swiss, Latin American or Canadian values.
- The shapes of the French identity card and driving licence, of the Italian and German licences, of the Spanish passport and of
  the US state licences are written from general knowledge and were not checked against a document. Checked: tax numbers of
  FR, DE and ES (OECD sheets), NINO, German document numbers and KVNR, French plates, the US Medicare number (CMS).
