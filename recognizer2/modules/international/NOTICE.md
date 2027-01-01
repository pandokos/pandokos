# Shapes taken from another project

The shapes of these rules of `rules.toml` come from presidio-analyzer 2.2.366 (github.com/microsoft/presidio),
MIT License, Copyright (c) Presidio Contributors. The licence text is `licenses/presidio-MIT.txt`, in the image
`/licenses/presidio-MIT.txt`.

| Rule | Class of Presidio | What differs |
|---|---|---|
| `url` | `UrlRecognizer` | the two shapes with and without a scheme are taken, not the two between quotes; a host without a scheme is tried only where a run of its characters starts |
| `ip` | `IpRecognizer` | four of its five shapes: the one of `::` alone is not taken |
| `mac` | `MacAddressRecognizer` | nothing |
| `date` | `DateRecognizer` | eleven of its thirteen shapes: the two of a month and a year in figures are not taken |

The other rules are not taken from it.
