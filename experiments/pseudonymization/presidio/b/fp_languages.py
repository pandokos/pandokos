"""Part 2: what Presidio's rules mark in the five languages where nothing but names and addresses is labelled."""
import collections
import inspect
import json
import re

from common import LANGS, OUT, analyze, engine, go, load, predefined

from presidio_analyzer import PatternRecognizer, RecognizerRegistry
from presidio_analyzer.nlp_engine.no_op_nlp_engine import NoOpNlpEngine

FLAGS = RecognizerRegistry().global_regex_flags
ITALY = ["ItDriverLicenseRecognizer", "ItFiscalCodeRecognizer", "ItVatCodeRecognizer", "ItIdentityCardRecognizer",
         "ItPassportRecognizer"]


def default_registry():
    """What load_predefined_recognizers gives, each language its own set."""
    nlp = NoOpNlpEngine(models=[{"lang_code": x, "model_name": "none"} for x in LANGS])
    nlp.load()
    registry = RecognizerRegistry(supported_languages=LANGS)
    registry.load_predefined_recognizers(languages=LANGS, nlp_engine=nlp)
    return registry.recognizers


def built(cls, language, **args):
    r = cls(supported_language=language, **args)
    if isinstance(r, PatternRecognizer):
        r.global_regex_flags = FLAGS
    return r


def national():
    """Every recognizer class of predefined_recognizers that carries a country."""
    return sorted((c for _, c in inspect.getmembers(predefined, inspect.isclass) if getattr(c, "COUNTRY_CODE", None)),
                  key=lambda c: c.__name__)


default = default_registry()
international = [r for r in default if type(r).COUNTRY_CODE is None] if hasattr(default[0], "COUNTRY_CODE") else \
    [r for r in default if getattr(r, "COUNTRY_CODE", None) is None]


def intl_italy(regions=None):
    out = []
    for r in international:
        if regions and type(r).__name__ == "PhoneRecognizer":
            r = built(predefined.PhoneRecognizer, r.supported_language, supported_regions=regions)
        out.append(r)
    return out + [built(getattr(predefined, n), x) for n in ITALY for x in LANGS]


every = [r for r in default if getattr(r, "COUNTRY_CODE", None) is None] + \
    [built(c, x) for c in national() for x in LANGS]
CONFIGS = {
    "default": default,
    "every-country": every,
    "intl+italy": intl_italy(),
    "intl+italy, phone IT": intl_italy(("IT",)),
}

if __name__ == "__main__":
    for x in LANGS:
        print(f"default, {x}:", ", ".join(sorted(type(r).__name__ for r in default if r.supported_language == x)))
    print("national classes in every-country:", len(national()))
    rows = {x: load(f"experiments/pseudonymization/languages/corpus/{x}-measure.jsonl") for x in LANGS}
    words = {x: sum(not any(m.start() < e["end"] and e["start"] < m.end() for e in r["entities"])
                    for r in rows[x] for m in re.finditer(r"\S+", r["text"])) for x in LANGS}
    print("harmless words:", words)
    summary = {}
    for name, recognizers in CONFIGS.items():
        a = engine(recognizers, LANGS)
        table = collections.defaultdict(collections.Counter)
        examples = collections.defaultdict(list)
        with open(OUT / f"fp-{re.sub(r'[^a-z]+', '-', name.lower())}.jsonl", "w") as f:
            for x in LANGS:
                for r in rows[x]:
                    for h in analyze(a, r["text"], x):
                        if any(h.start < e["end"] and e["start"] < h.end for e in r["entities"]):
                            continue
                        table[h.entity_type][x] += 1
                        value = r["text"][h.start:h.end]
                        examples[h.entity_type].append((x, h.score, value, r["text"][:90]))
                        f.write(json.dumps({"id": r["id"], "type": h.entity_type, "score": h.score, "value": value},
                                           ensure_ascii=False) + "\n")
        summary[name] = {"words": words, "table": table, "examples": {k: v[:200] for k, v in examples.items()}}
        print(f"\n== {name}: findings on harmless text (per 100 harmless words)")
        print(f"{'entity':28}" + "".join(f"{x:>14}" for x in LANGS) + f"{'all':>14}")
        total = collections.Counter()
        for t in sorted(table):
            total.update(table[t])
        for t, c in [*sorted(table.items()), ("TOTAL", total)]:
            cells = [f"{c[x]} ({100 * c[x] / words[x]:.2f})" for x in LANGS]
            cells.append(f"{sum(c.values())} ({100 * sum(c.values()) / sum(words.values()):.2f})")
            print(f"{t:28}" + "".join(f"{v:>14}" for v in cells))
        for t, v in sorted(examples.items()):
            seen, shown = collections.Counter(), []
            for x, score, value, text in v:
                if seen[x] < 2 and len(shown) < 8:
                    seen[x] += 1
                    shown.append(f"{x} {value!r} {score}")
            print(f"  e.g. {t}: " + "; ".join(shown))
    json.dump(summary, open(OUT / "fp_languages.json", "w"), ensure_ascii=False, indent=1)

    # The five-language texts hold few numbers: the same four configurations on the Italian texts that are full of
    # numbers with no value (dates, times, amounts, order numbers, wrong check digits).
    negative = load("experiments/pseudonymization/corpus/structured-negative.jsonl")
    digits = sum(bool(re.search(r"\d", m)) for x in LANGS for r in rows[x] for m in
                 [w.group() for w in re.finditer(r"\S+", r["text"])
                  if not any(w.start() < e["end"] and e["start"] < w.end() for e in r["entities"])])
    print(f"\nharmless words with a digit in the five-language texts: {digits}")
    print(f"\n== structured-negative ({len(negative)} Italian texts, language it): texts with a finding, and findings by type")
    for name, recognizers in CONFIGS.items():
        a = engine(recognizers, LANGS)
        by, texts = collections.Counter(), 0
        for r in negative:
            hits = analyze(a, r["text"], "it")
            texts += bool(hits)
            by.update(h.entity_type for h in hits)
        print(f"{name:22} texts {texts:5}  findings {sum(by.values()):5}  {dict(by.most_common())}")

    # v0.7 on the same texts: its six kinds are the baseline. The five-language texts label none of them.
    for name, texts in [(x, rows[x]) for x in LANGS] + [("structured-negative", negative)]:
        by_id = {r["id"]: r for r in texts}
        found = [(f["kind"], by_id[i]["text"][f["start"]:f["end"]]) for i, v in go(
            [(r["id"], r["text"]) for r in texts]).items() for f in v["all"]
            if not any(f["start"] < e["end"] and e["start"] < f["end"] for e in by_id[i]["entities"])]
        print(f"v0.7 patterns, {name}: {len(found)} findings on harmless text "
              f"{dict(collections.Counter(k for k, _ in found))} {[v for _, v in found[:5]] if name in LANGS else ''}")
