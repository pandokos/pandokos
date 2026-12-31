"""The rules of ../contract.md, asked over HTTP. Every person and value is invented."""
import json
import socket
import unicodedata

import pytest
from client import call, every_kind

ALL = ["person", "address", "place", "email", "phone", "card", "bank_account", "date", "organization", "account", "secret",
       "network_address", "url", "coordinates", "vehicle", "id_code", "tax_code", "vat", "identity_document"]
CF = "RSSMRA85T10A562S"  # the example of the documentation of the tax code
IBAN = "IT60X0542811101000000123456"  # the example of the register of IBAN
TEXTS = [
    "Sono il dott. Mario De Luca, tel. 342 000 1234, scrivi a mario.deluca@gmail.com",
    f"Abito in via Giuseppe Verdi 3, 20121 Milano. IBAN {IBAN}, codice fiscale {CF}, carta 4111 1111 1111 1111.",
    "Il server 10.0.0.12 e il sito https://www.studiobianchi.it, nato il 12/03/1980, targa FA123BC",
    "",
    "😀👩‍👩‍👧 Oggi ho visto Lucia Ferrari 😀 allo 06 6982 1234!",
]


def ask(port, texts, kinds, status=200, **more):
    got, answer = call(port, "/v2/analyze", {"texts": texts, "kinds": kinds, **more})
    assert got == status, answer
    return answer["results"] if status == 200 else answer["error"]


def one(port, text, kinds, **more):
    return ask(port, [text], kinds, **{"language": "it", "country": "IT"} | more)[0]


def shown(text, result):
    return [(text[f["start"]:f["end"]], f["kind"]) for f in result["findings"]]


def verdict(port, text, word, mark="known", kinds=("person",), **more):
    at = text.index(word)
    result = one(port, text, list(kinds), candidates=[[{"start": at, "end": at + len(word), "mark": mark}]], **more)
    return result["verdicts"][0], result["findings"]


# ---- the description

def test_the_description_is_a_catalogue(port):
    status, info = call(port, "/v2/info")
    assert status == 200 and info["contract"].startswith("2.")
    assert set(info["kinds"]) == set(ALL)
    assert set(info["languages"]) == {"it", "en", "fr", "de", "es"} and info["countries"] == ["DE", "ES", "FR", "GB", "IT", "US"]
    for kind, entry in info["kinds"].items():
        assert entry["level"] in ("measured", "declared")
        assert ("measured" in entry) == (entry["level"] == "measured")
        for pair in entry.get("measured", ()):
            language, country = pair.split("-")
            assert language in info["languages"] and country in entry.get("countries", info["countries"])
    assert "US" not in info["kinds"]["vat"]["countries"]
    assert info["limits"]["max_candidates"] > 0
    assert info["model"]["digest"].startswith("sha256:")


def test_every_kind_that_the_description_gives_a_country_can_be_asked(port):
    for country in call(port, "/v2/info")[1]["countries"]:
        ask(port, ["ok"], every_kind(port, country), country=country)


def test_the_paths_of_version_1_are_gone(port):
    assert call(port, "/v1/info")[0] == 404
    assert call(port, "/v1/analyze", {"texts": ["x"]})[0] == 404


# ---- the request

@pytest.mark.parametrize("member, value, code", [
    ("kinds", ["person", "horoscope"], "unknown_kind"), ("language", "pt", "unknown_language"), ("country", "PT", "unknown_country")])
def test_what_is_not_known_is_an_error_that_names_it(port, member, value, code):
    error = ask(port, ["ok"], **{"kinds": ["person"]} | {member: value}, status=400)
    assert error["code"] == code and error["value"] == (value[-1] if member == "kinds" else value)


def test_a_national_kind_needs_a_country_that_has_it(port):
    assert ask(port, ["ok"], ["tax_code"], 400) == {"code": "country_required", "message": "a kind needs a country", "value": "tax_code"}
    error = ask(port, ["ok"], ["person", "vat"], 400, country="US")
    assert (error["code"], error["value"]) == ("kind_unavailable", "vat")
    ask(port, ["ok"], ["id_code"])  # it is read by the model too, and needs none


@pytest.mark.parametrize("change", [
    {"kinds": None}, {"kinds": "person"}, {"kinds": ["person", "person"]}, {"kinds": [1]}, {"kinds": ["Mario Rossi"]}, {"language": "italiano"},
    {"language": None}, {"country": "it"}, {"country": "Mario Rossi"}, {"timeout_ms": 0}, {"timeout_ms": 1.5}, {"other": 1}, {"texts": "ok"},
    {"candidates": []}, {"candidates": [[], []]}, {"candidates": [{"start": 0}]}])
def test_a_request_that_is_not_the_one_of_the_contract(port, change):
    status, answer = call(port, "/v2/analyze", {"texts": ["Mario Rossi"], "kinds": ["person"], **change})
    assert status == 400 and answer == {"error": {"code": "invalid_request", "message": "the request is not valid"}}


def test_kinds_must_be_said(port):
    assert call(port, "/v2/analyze", {"texts": ["ok"]})[0] == 400


@pytest.mark.parametrize("candidate", [
    (0, 6, "maybe"), (0, 0, "known"), (3, 2, "known"), (-1, 3, "known"), (0, 99, "known"), (True, 3, "known"), (5, 6, "known"), (12, 14, "known")])
def test_a_candidate_that_points_at_nothing(port, candidate):
    c = dict(zip(("start", "end", "mark"), candidate))
    assert ask(port, ["Mario Rossi 12"], ["person"], 400, candidates=[[c]])["code"] == "invalid_request"


def test_candidates_are_in_order_and_do_not_overlap(port):
    a, b = {"start": 0, "end": 5, "mark": "known"}, {"start": 6, "end": 11, "mark": "known"}
    assert len(ask(port, ["Mario Rossi"], ["person"], candidates=[[a, b]])[0]["verdicts"]) == 2
    for wrong in ([b, a], [a, a], [a, {**b, "start": 4}]):
        assert ask(port, ["Mario Rossi"], ["person"], 400, candidates=[wrong])["code"] == "invalid_request"


def test_over_a_limit(port):
    limits = call(port, "/v2/info")[1]["limits"]
    n = limits["max_candidates"] + 1
    many = [{"start": i, "end": i + 1, "mark": "known"} for i in range(0, 2 * n, 2)]
    for request in ({"texts": ["a" * (limits["max_text_chars"] + 1)]}, {"texts": [""] * (limits["max_texts"] + 1)},
                    {"texts": ["a " * n], "candidates": [many]}):
        status, answer = call(port, "/v2/analyze", {"kinds": ["person"], **request})
        assert (status, answer["error"]["code"]) == (413, "too_large")


def test_the_time_of_the_caller(port):
    texts = [" ".join(["Mario Rossi abita a Roma."] * 700)] * 3
    assert ask(port, texts, ["person"], 504, timeout_ms=50)["code"] == "timeout"


def test_the_head_and_the_type_are_checked_as_before(port):
    assert call(port, "/v2/analyze", b"{}", {"Content-Type": "text/plain"})[0] == 415
    assert call(port, "/v2/analyze")[0] == 405
    assert call(port, "/v2/analyze", b'{"texts": [], "texts": [], "kinds": []}')[0] == 400
    with socket.create_connection(("127.0.0.1", port)) as s:
        s.sendall(b"NONSENSE\r\n\r\n")
        assert b"invalid_request" in s.recv(65536)


# ---- the answer

def every(port, text, **more):
    return one(port, text, every_kind(port, "IT"), **more)


def test_findings_are_in_the_text_sorted_and_never_overlap(port):
    asked = every_kind(port, "IT")
    results = ask(port, TEXTS, asked, language="it", country="IT")
    assert len(results) == len(TEXTS) and results[3] == {"findings": []}
    for text, result in zip(TEXTS, results):
        past = 0
        for f in result["findings"]:
            assert set(f) <= {"start", "end", "kind", "canonical", "parts"} and f["kind"] in asked
            assert past <= f["start"] < f["end"] <= len(text)
            assert ("parts" in f) == (f["kind"] == "person")
            assert text[f["start"]:f["end"]].strip() == text[f["start"]:f["end"]]
            past, inside = f["end"], f["start"]
            for p in f.get("parts", ()):
                assert inside <= p["start"] < p["end"] <= f["end"] and p["role"] in ("given", "family", "name", "title")
                inside = p["end"]


def test_what_is_found(port):
    results = ask(port, TEXTS, every_kind(port, "IT"), language="it", country="IT")
    found = [shown(t, r) for t, r in zip(TEXTS, results)]
    assert ("342 000 1234", "phone") in found[0] and ("mario.deluca@gmail.com", "email") in found[0]
    assert ("via Giuseppe Verdi 3, 20121 Milano", "address") in found[1]
    assert {(IBAN, "bank_account"), (CF, "tax_code"), ("4111 1111 1111 1111", "card")} <= set(found[1])
    assert ("10.0.0.12", "network_address") in found[2] and ("12/03/1980", "date") in found[2]
    assert ("Lucia Ferrari", "person") in found[4] and ("06 6982 1234", "phone") in found[4]


def test_the_parts_of_a_name(port):
    text = TEXTS[0]
    person = one(port, text, ["person"])["findings"][0]
    parts = [(text[p["start"]:p["end"]], p["role"]) for p in person["parts"] if p["role"] != "title"]
    assert [p for p, _ in parts] == ["Mario", "De Luca"] and [r for _, r in parts] in (["given", "family"], ["name", "name"])
    text = "La firma è di ROSSI MARIO, grazie"
    person = one(port, text, ["person"])["findings"][0]
    assert [p.get("canonical") for p in person["parts"]] == ["Rossi", "Mario"]


def test_without_a_language_the_roles_are_not_known(port):
    person = ask(port, ["Buongiorno, sono Mario Rossi di Torino"], ["person"])[0]["findings"][0]
    assert {p["role"] for p in person["parts"]} == {"name"}


def test_only_what_is_asked(port):
    for kinds in (["person"], ["phone"], ["email", "date"], ["address"]):
        for result in ask(port, TEXTS, kinds, language="it", country="IT"):
            assert {f["kind"] for f in result["findings"]} <= set(kinds)
    assert ask(port, TEXTS, [], country="IT") == [{"findings": []}] * len(TEXTS)


def test_the_codes_of_a_person_or_firm(port):
    text = f"codice fiscale {CF}, l'altro è RSSMRA85T10A562X"  # the second has a wrong check letter
    kinds = lambda asked: [(f["kind"], text[f["start"]:f["end"]], "canonical" in f) for f in one(port, text, asked)["findings"]]
    assert kinds(["tax_code"]) == [("tax_code", CF, True)]
    assert kinds(["id_code"])[0] == ("id_code", CF, True)
    both = kinds(["id_code", "tax_code"])
    assert both[0] == ("tax_code", CF, True) and all(k == "id_code" and not c for k, _, c in both[1:])


def test_one_value_has_one_canonical_form(port):
    for kind, ways in (("phone", ["342 000 1234", "+39 342 0001234", "0039 342.000.1234"]), ("bank_account", [IBAN, "IT60 X054 2811 1010 0000 0123 456"]),
                       ("tax_code", [CF, "rssmra85t10a562s", "RSSMRA 85T10 A562S"]), ("card", ["4111111111111111", "4111-1111-1111-1111"]),
                       ("email", ["Mario.Bianchi@Gmail.com", "mario.bianchi@gmail.com"])):
        got = {f.get("canonical") for way in ways for f in one(port, f"eccolo: {way} grazie", [kind])["findings"]}
        assert len(got) == 1 and None not in got, (kind, got)


def test_a_phone_with_no_country(port):
    text = "chiama +39 342 000 1234"
    f = ask(port, [text], ["phone"])[0]["findings"]
    assert [(text[x["start"]:x["end"]], x.get("canonical")) for x in f] == [("+39 342 000 1234", "+393420001234")]


def test_positions_are_code_points(port):
    before = "😀🇮🇹 e\u0301 " + unicodedata.normalize("NFD", "perché così ") + "👩‍👩‍👧 "
    text = before + f"mail lucia.ferrari@gmail.com, cf {CF}, sono Nicolo\u0300 Ferrari"
    result = one(port, text, ["email", "tax_code", "person"])
    assert {("lucia.ferrari@gmail.com", "email"), (CF, "tax_code"), ("Nicolo\u0300 Ferrari", "person")} <= set(shown(text, result))


def test_texts_share_nothing(port):
    alone = [every(port, t) for t in TEXTS]
    assert ask(port, TEXTS, every_kind(port, "IT"), language="it", country="IT") == alone


def test_a_long_text_has_no_edges(port):
    """Values all along a text of many parts, found and judged wherever they fall."""
    line = "Lucia Ferrari ha scritto da lucia.ferrari@gmail.com e ha chiamato dal 342 000 1234 per la riunione del reparto. "
    text = line * 80
    at = [i * len(line) for i in range(80)]
    result = one(port, text, ["person", "email", "phone"], candidates=[[{"start": a, "end": a + 5, "mark": "known"} for a in at]])
    found = shown(text, result)
    assert [found.count(x) for x in (("Lucia Ferrari", "person"), ("lucia.ferrari@gmail.com", "email"), ("342 000 1234", "phone"))] == [80] * 3
    assert len(found) == 240 and result["verdicts"] == ["name"] * 80


# ---- the verdicts

def test_verdicts_are_there_when_candidates_are(port):
    assert "verdicts" not in one(port, "Mario", ["person"])
    assert one(port, "Mario", ["person"], candidates=[[]])["verdicts"] == []


def test_a_known_word_is_a_name_unless_there_is_evidence_against(port):
    assert verdict(port, "Domani viene Rosa Conti a firmare", "Rosa")[0] == "name"
    assert verdict(port, "zorvan ok", "zorvan")[0] == "name"  # a word that says nothing
    assert verdict(port, "Il codice della riunione è di 12 cifre e la porta si apre con la chiave", "chiave")[0] == "not_a_name"


def test_a_similar_word_is_a_name_written_wrong_only_with_evidence(port, server):
    if not call(port, "/v2/info")[1]["languages"]["it"]["similar"]:
        pytest.skip("no lists installed")
    assert verdict(port, "Buongiorno, sono Giovvanni Conti e abito a Roma", "Giovvanni", "similar")[0] == "misspelled"
    assert verdict(port, "Buongiorno, sono Giovanna Conti e abito a Roma", "Giovanna", "similar")[0] == "name"  # another name
    assert verdict(port, "La riunione è spostata al 12 marzo alle 10", "marzo", "similar")[0] == "not_a_name"


def test_similar_words_need_a_language(port):
    c = [[{"start": 0, "end": 5, "mark": "similar"}]]
    error = ask(port, ["Marco viene"], ["person"], 400, candidates=c)
    assert error["code"] == "similar_unavailable"


def test_candidates_are_judged_when_no_person_is_asked(port):
    got, findings = verdict(port, "Domani viene Rosa Conti a firmare", "Rosa", kinds=("phone",))
    assert got == "name" and findings == []


def test_nothing_but_the_person_stays_on_a_name(port):
    kinds = every_kind(port, "IT")
    for text, word in (("Il signor Molfetta arriva domani", "Molfetta"), ("Domani viene Rosa Conti a firmare", "Rosa Conti"),
                       ("Ho visto Milano ieri", "Milano"), ("Firenze Conti ha chiamato", "Firenze")):
        got, findings = verdict(port, text, word, kinds=kinds)
        a, b = text.index(word), text.index(word) + len(word)
        over = {f["kind"] for f in findings if f["start"] < b and a < f["end"]}
        assert got == "not_a_name" or over <= {"person"}, (text, over)


def test_a_known_word_inside_a_longer_value(port):
    text = "Abito in via Rosa 3, 20121 Milano"
    got, findings = verdict(port, text, "Rosa", kinds=("person", "address"))
    assert got == "not_a_name" and shown(text, {"findings": findings}) == [("via Rosa 3, 20121 Milano", "address")]
    text = "scrivi a rosa.conti@gmail.com"
    got, findings = verdict(port, text, "rosa", kinds=("email",))
    assert got == "not_a_name" and shown(text, {"findings": findings}) == [("rosa.conti@gmail.com", "email")]


# ---- failures

NAMED = {"language": "it", "country": "IT"}


@pytest.mark.parametrize("fault", ["model", "model-nan"])
def test_a_model_that_fails_is_an_error(faulty, fault):
    s = faulty(fault)
    assert ask(s.port, ["Sono Mario Rossi"], ["person"], 500, **NAMED) == {"code": "internal", "message": "the recognizer failed"}
    assert ask(s.port, ["Sono Mario"], ["tax_code"], 500, candidates=[[{"start": 5, "end": 10, "mark": "known"}]], **NAMED)["code"] == "internal"
    # a request that needs only rules does not run it
    assert shown(f"cf {CF}", ask(s.port, [f"cf {CF}"], ["tax_code"], **NAMED)[0]) == [(CF, "tax_code")]
    log = s.log.read_text()
    assert "Rossi" not in log and "Fantozzini" not in log and '"error": "' in log


@pytest.mark.parametrize("fault", ["engine", "warning"])
def test_an_engine_that_fails_is_an_error(faulty, fault):
    s = faulty(fault)
    assert ask(s.port, ["chiama 342 000 1234"], ["phone"], 500, **NAMED)["code"] == "internal"
    assert "Fantozzini" not in s.log.read_text()


def test_the_log_holds_no_part_of_a_request(server):
    port, log = server
    if log is None:
        pytest.skip("the log of a recognizer started elsewhere")
    ask(port, [f"Ermete Zacconi {CF} IT60X054281110100000012345Z"], every_kind(port, "IT"), **NAMED)
    ask(port, ["ok"], ["zacconi"], 400)
    text = log.read_text().lower()
    assert "zacconi" not in text and CF.lower() not in text and "it60" not in text
    assert all(json.loads(line) for line in text.splitlines())
