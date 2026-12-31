# The canonical form of numbers, and whether it survives the analyzer service

Trials 1 and 6 of "Passo 5. Un valore, un token" (`planning/proposals/recognizer-on-presidio.md`). Run on 2026-12-30 with
python-stdnum 2.2, phonenumbers 9.0.46, Faker 40.83.0, presidio-analyzer 2.2.366, gunicorn 25.3.0, Python 3.13, on a
shared machine. Invented values only. Nothing was tuned.

| File | What it does |
|---|---|
| `forms.py` | the form: `compact` of the module of python-stdnum, or `phonenumbers` with a country |
| `numbers_trial.py` | trial 1, at least 300 values of each code and country; writes `canonical.md` and `canonical.json` |
| `cases.py` | single cases: leading zero, extensions, short codes, two countries, the leading 1 |
| `service/` | trial 6: `ours.py`, `conf.yaml`, `try_service.py`, `regions.py` |

```sh
pip install Faker==40.83.0 python-stdnum==2.2 phonenumbers==9.0.46 regex
python3 numbers_trial.py                 # writes to /tmp/pandokos-kinds; about 1 minute
python3 cases.py
# the service: also presidio-analyzer==2.2.366 flask gunicorn==25.3.0, app.py and logging.ini of the tag 2.2.366
cd service && APP_DIR=/tmp/app python3 try_service.py && WITH_STOCK=1 APP_DIR=/tmp/app python3 try_service.py
PYTHONPATH=.:..:../../m2 python3 regions.py
```

## Trial 1: codes

- **`compact` of the library is not enough on the text as found.** Each module takes out its own few signs. Dots are kept
  by `it.codicefiscale`, `it.iva` (also the dot of `IT.`), `fr.nif`, `es.*`, `gb.utr`, `gb.nhs`; dashes by `fr.nif`,
  `fr.siren`, `fr.siret`, `fr.nir`, `gb.utr`; spaces by `us.ssn`, `us.itin`, `us.ein`; slashes by all but `de.*`.
  Taking every sign out first, then calling `compact`, gave the same form for all the writings tried, in every code.
- **Distinct values never shared a form** (0 pairs, every code, both ways).
- **One string, two codes.** The kind separates most cases. It does not for: DE IdNr. and Steuernummer; US SSN, ITIN and
  EIN (all `tax_code`: an SSN and an EIN with the same nine digits would get one token).
- **One number, two keys.** IT company tax code and VAT number (same digits, two kinds); ES VAT written without `ES` is
  found as CIF or DNI (`tax_code`, `identity_document`); DE Steuernummer in the form of the Land and in the federal form;
  a Spanish CCC and its IBAN. FR and DE VAT numbers without the country letters are not found at all by the m2 table, and
  about half of the British ones.
- **No module**: card (only stripped), GB and US account numbers, NINO, GB driving licence, US Medicare number.
- **One wrong character**: `compact` always returns a form, and a different one. It does not validate. `is_valid` accepts
  70% of mistyped SSNs, 61% of ITINs, 70% of EINs, 83% of German Steuernummern, 22% of British VAT numbers, at most 4% of
  the others. A value found only by the model has a form that nothing has checked.

## Trial 1: phones

- With the right country every national writing and every `+` writing gave the same E.164 form. Exceptions: `00…` read as
  US and `011…` read elsewhere give another, invalid form; a country code without `+` gave, for Germany, another valid
  number in 78% of cases.
- With no country no national writing is readable, nor `00…`; `+` writings are right.
- With a wrong country no national writing is right: 21 to 34% (by country of the number) give **another number that the
  numbering plan knows**, the rest an invalid form. Up to 82% for one pair (ES read as DE). `+` writings stay right.
- Italian landlines keep the zero: `+390669821234`.
- **Extensions are dropped by E.164**: two extensions of one number get one form. Some ways of writing an extension
  (`-12`, `interno 34`, `poste 12`, `Durchwahl 12`) are glued to the number or make it unreadable.
- Short codes get a form (`+39112`) that the plan calls invalid.
- One digit changed: still a form, and `is_valid_number` refused none of the 1,800 tried.

## Trial 1: time

2 to 8 µs for `compact`, 6 to 15 µs with the signs taken out first, 13 to 18 µs for a phone (22 to 35 µs with
`is_valid_number`).

## Trial 6: the service

- **`recognition_metadata` does not arrive.** `app.py` deletes it from every result (`_exclude_attributes_from_dto`).
- **An attribute added to the result does arrive**, unchanged: `to_dict` returns `__dict__`. Seen with `+39…` and with
  non-ASCII text (escaped by JSON, equal after decoding), also for a list of texts.
- The only other stock place is `analysis_explanation.textual_explanation`, sent only with `return_decision_process`.
- The stock `PhoneRecognizer` gives no E.164, only the region inside that explanation. A subclass that adds it is one
  method, 5 lines with its `class` line (`ours.py`).
- **With the stock `PhoneRecognizer` listed too, the form is lost**: of two equal results the first one stays.
- **The region that wins decides the form.** Without configuration the regions are Presidio's defaults, without Italy:
  `06 12 34 56 78` came out as `+49612345678`. With several regions the first listed that accepts the number wins
  (`regions.py`). A subclass gets `supported_regions` from YAML only if registered in `CONFIG_MODEL_MAP` (see
  `../../presidio/d`). A request cannot name the country.

## Not done, not verified

- The values come from the generator, the writings from the list in the script: how often people use each is not measured,
  so "all" shares are not shares of real texts. Whether the recognizer finds each writing was not measured.
- E-mail lower case; persons; other national account numbers.
- Extensions, short codes and the Steuernummer forms are single cases, not samples.
- Phones: only the six countries, geographic and mobile numbers of the generator.
- No model in the service; `ad_hoc_recognizers`, overlaps of two different spans and the official image were not tried.
