# National codes: one table, with and without Presidio

Measure 2, written on 2026-12-30. presidio-analyzer 2.2.366, python-stdnum 2.2, regex, Python 3.13.

**The comparison on the choose halves was not run.** This folder has the table, its two forms and a check on 60 invented
strings. It has no percentage of values found, no count of harmless findings and no comparison with Presidio's classes.

## What it is

`codes.py` has 25 rows: country, code, kind, the module of `python-stdnum` that checks, the shape to search. Everything else is
an adapter. A value that fails its check is not returned.

| File | What it does | Lines (no blank, no comment) |
|---|---|---|
| `codes.py` | the table (25 rows), the separators and boundaries, the call to the check | 46 |
| `plain.py` | without Presidio: `find(text, country)` | 7 |
| `on_presidio.py` | inside Presidio: one class, one recognizer for each row; run alone, prints the entries of the configuration | 20 |
| `examples.py` | the check on invented strings, in both forms | 60 |

Both forms read the shapes with `regex`, the engine of Presidio. For the form without Presidio it is one more dependency; in
exchange the same expression means the same thing in both, and it allows "after the name of the code" (a lookbehind of
variable length, which `re` does not have).

```sh
pip install presidio-analyzer==2.2.366 python-stdnum==2.2
python3 examples.py                    # 60 texts, 0 wrong
python3 on_presidio.py                 # entries to add to the recognizers of a configuration
```

## The rows

| Country | Checked by python-stdnum | Shape alone |
|---|---|---|
| IT | codice fiscale, partita IVA | |
| FR | numéro fiscal, SIREN, SIRET, TVA, NIR | |
| DE | IdNr., Steuernummer (format of the Länder only: it has no public check digit), USt-IdNr. | |
| ES | DNI, NIE, CIF, IVA, CCC | |
| GB | UTR, VAT, NHS | NINO, driving licence |
| US | SSN, ITIN, EIN (ranges only: they have no check digit) | Medicare number |

- **Shapes alone.** Three were kept, because letters and digits alternate in fixed places over 9 to 16 characters: NINO, the GB
  driving licence and the US Medicare number. Their expressions are Presidio's, with separators added. Passports, the Italian,
  French and German cards and licences and the US licences are left to the model: 7 to 9 characters, or digits only, that
  an order or product number may have too. This is an argument from the shapes, not a measured result.
- **Nine digits with no check.** A bare SSN, ITIN, EIN or Steuernummer is taken only right after its name. Any nine digits
  would otherwise be an SSN. A bare one with other words before it is left to the model.
- **Weak checks.** SIREN, UTR and NHS let through one random number in ten or eleven, and are taken without their name.
  Whether that marks too many order numbers has to be measured; the remedy, if needed, is `NAMED` in those three rows.
- **Two kinds for one number.** A DNI or NIE is given as `identity_document`, an SSN as `tax_code`; each is really both.
- Spanish NUSS, German pension and health insurance numbers and the French RIB are not in the table, since `python-stdnum`
  has no module for them. Presidio 2.2.366 checks the two German ones.

## What the community has

Read on 2026-12-30, on public pages and in the published packages.

| Source | What it has | Licence | State | Used |
|---|---|---|---|---|
| python-stdnum 2.2 | checks for all the numbered codes above; no search | LGPL 2.1 or later | release of 2026-01 | every check |
| Presidio, main branch | no French folder | MIT | active | NINO, licence and Medicare shapes |
| Presidio pull request 2314 | NIR | MIT | open, no review | described on its page: dots and spaces, no dashes |
| Presidio 2321 | SIREN, SIRET | MIT | open, one approval | no: its package was read instead |
| Presidio 2716 | French VAT, numeric key | MIT | open, no review | no |
| Presidio 2515 | French RIB | MIT | open, no review | no |
| Presidio 2506, 2504 | Spanish CIF, NUSS, CCC; NIF and NIE with dots | MIT | open, no approval | no |
| `presidio-fr` 0.1.1 | SIREN, SIRET, VAT, associations; no NIR, no numéro fiscal | MIT | one release, 2026-12-01, one author | grouping of digits, the narrow no-break space |
| `pii-extract-plg-regex` 0.5.1 | NIR, numéro fiscal, DNI, NIE, GB VAT; it too checks with python-stdnum | Apache 2.0 | last release 2024-01, needs stdnum below 2.0 | the shapes of NIR and numéro fiscal |
| `pii-firewall` 0.3.9 | French NIR without its key, no check | Apache 2.0 | active | no |
| `openmed` 4.3.0 | NIR and German IdNr. with checks | Apache 2.0 | active | no |

No ready recognizer was found for the GB VAT number with its check, or for the UTR.

The source of the pull requests was not read: from here their diffs are refused, and this was not worked around. What is said of them comes from their
pages.

## Presidio's own classes, from reading their code

What each class does not accept, from its source. How many values that costs is not measured.

| Country | Class for the code | Not covered |
|---|---|---|
| IT | codice fiscale, partita IVA | tax code in groups; VAT with the prefix `IT` attached |
| DE | IdNr., Steuernummer, USt-IdNr. | IdNr. in groups; Steuernummer with spaces; a wrong check digit of the USt-IdNr. is returned unless `strict_checksum` is set |
| ES | DNI, NIE | dots, a space before the letter; CIF and VAT have no class |
| GB | NINO, NHS, licence | UTR and VAT have no class |
| US | SSN, ITIN, EIN, Medicare | nothing evident; but any nine digits are an SSN, with score 0.05 |
| FR | none | everything |

For the US Presidio's classes look sufficient if a minimum score is set. They also accept ITIN groups 50 to 65, which python-stdnum 2.2 refuses.

## Licence of python-stdnum

Information, not legal advice. Shipping the library unmodified in an image requires keeping its copyright notices, including the text of the LGPL, saying that
it is used, and making its source available, which the installed Python files largely are already. Whoever receives the image must be able to
replace the library with a modified version, which holds while it stays a separate package; our own code keeps its licence.

## Not done, not verified

- **The comparison on the choose halves**: found whole, harmless, mistyped, per country and code, against Presidio's classes; what each one misses; the
  time for each text. The only time taken is on the 60 short strings: 0.08 ms plain, 0.30 ms in Presidio.
- The choose halves were read to see how the codes are written and which words come before them, so the writings of the
  table are not independent of them. The measure halves were not opened.
- The examples come from the documentation of python-stdnum, and only show that each row works.
- A value right after a longer group of digits, codes broken over two lines, and the names that announce a code beyond the usual ones.
- The configuration entries were loaded by Presidio's registry, not by the HTTP service, where the class must be imported as in `../../presidio/c`.
