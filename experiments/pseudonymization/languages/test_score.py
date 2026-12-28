"""python3 -m pytest test_score.py (needs what run.py needs, for its names)."""
import importlib.util
from pathlib import Path

_spec = importlib.util.spec_from_file_location("five_score", Path(__file__).parent / "score.py")
score = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(score)

TEXT = "ciao Mario De Luca, a dopo"
ROW = {"id": "x", "lang": "it", "style": "as-written", "text": TEXT,
       "entities": [{"start": 5, "end": 18, "label": "person", "tags": ["full"]}]}


def token(word, person=0.0, street=0.0, place=0.0):
    at = TEXT.index(word)
    return [at, at + len(word), person, street, place]


def records(row, tokens, variant="A"):
    return [score.record(row, *score.chars(row["text"], tokens, variant))]


def test_piece_of_a_word_marks_the_whole_word():
    values, _ = score.chars(TEXT, [token("Mar", .9)], "A")
    assert values[5:10] == [.9] * 5 and values[10] == 0


def test_partial_surname_is_a_miss():
    r = records(ROW, [token("Mario", .9), token("Luca", .9)])
    assert score.found(r, "person", .5) == (0, 1)
    r = records(ROW, [token("Mario", .9), token("De", .9), token("Luca", .9)])
    assert score.found(r, "person", .5) == (1, 1)


def test_any_kind_counts_as_found_but_not_as_right():
    r = records(ROW, [token(w, street=.9) for w in ("Mario", "De", "Luca")])
    assert score.found(r, "person", .5) == (1, 1)
    assert score.found(r, "person", .5, right=True) == (0, 1)


def test_places_count_only_with_the_second_variant_and_sums():
    tokens = [token("dopo", place=.9)]
    assert records(ROW, tokens)[0]["harmless"][-1] == 0
    assert records(ROW, tokens, "A+P")[0]["harmless"][-1] == .9
    tokens = [token("dopo", person=.3, street=.3)]
    assert records(ROW, tokens)[0]["harmless"][-1] == .3
    assert records(ROW, tokens, "A sum")[0]["harmless"][-1] == .6


def test_city_rows_are_not_counted_with_the_harmless_words():
    plain = records(ROW, [token("ciao", .9)])
    city = records(dict(ROW, tags=["city"]), [token("ciao", .9), token("dopo", .9)])
    assert score.false_rate(plain + city, .5) == (1, 3)
    assert score.measures(plain + city, .5)["city"] == (1, 1)


def test_threshold_is_the_lowest_within_the_budget():
    words = [0.0] * 198 + [.305, .6, .7]  # 201 words: 2 may be marked
    assert score.threshold([{"city": False, "harmless": words}]) == .31
    assert score.threshold([{"city": False, "harmless": [1.0, 1.0]}]) is None


def test_variant_choice():
    assert score.choose({"A": (.80, .5), "A+P": (.83, .1)}) == "A+P"
    assert score.choose({"A": (.80, .5), "A+P": (.81, .1)}) == "A"


def test_wilson():
    low, high = score.wilson(50, 100)
    assert round(low, 3) == .404 and round(high, 3) == .596
