"""T-2721: the parts of the name of a person, in each language. Every name is invented."""
import shutil
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from _fakes import MODULES
from modules import Language, Modules
from names import divide, pieces
from resolve import Found, written as findings

MODULE = Modules(MODULES)
PARTICLES = frozenset(MODULE.names["particles"].split())

# Names and how many bear them: the lists of this test, the same for each language.
FIRST = ("mario", "anna", "john", "mary", "jean", "marie", "hans", "greta", "juan", "lucia", "carlos", "pierre", "peter", "paola")
LAST = ("rossi", "deluca", "smith", "jones", "dupont", "martin", "muller", "schmidt", "garcia", "lopez", "conti", "vanderberg",
        "dangelo", "mcdonald")


def languages():
    out = {}
    with TemporaryDirectory() as directory:
        for code in ("de", "en", "es", "fr", "it"):
            folder = Path(directory) / code
            folder.mkdir()
            shutil.copy(MODULES / "languages" / code / "words.toml", folder)
            (folder / "first.txt").write_text("".join(f"{n}\t1000\n" for n in FIRST), encoding="utf-8")
            (folder / "last.txt").write_text("".join(f"{n}\t1000\n" for n in LAST), encoding="utf-8")
            (folder / "common.txt").write_text("casa\t10\n", encoding="utf-8")
            out[code] = Language(folder, PARTICLES)
    return out


LANGUAGES = languages()

TABLE = {
    "it": (("Mario Rossi", "Mario/given Rossi/family"), ("Anna De Luca", "Anna/given De Luca/family"),
           ("Rossi Mario", "Rossi/family Mario/given"), ("Rossi, Mario", "Rossi/family Mario/given"),
           ("dott. Mario Rossi", "dott/title Mario/given Rossi/family"), ("sig.ra Rossi", "sig.ra/title Rossi/family"),
           ("M. Rossi", "Rossi/family"), ("Paola D'Angelo", "Paola/given D'Angelo/family")),
    "en": (("John Smith", "John/given Smith/family"), ("Mr John Smith Jr", "Mr/title John/given Smith/family Jr/title"),
           ("Dr. Mary Jones PhD", "Dr/title Mary/given Jones/family PhD/title"), ("Smith, John", "Smith/family John/given"),
           ("J. P. Smith", "Smith/family"), ("Mary McDonald", "Mary/given McDonald/family")),
    "fr": (("Jean Dupont", "Jean/given Dupont/family"), ("Mme Marie Martin", "Mme/title Marie/given Martin/family"),
           ("Dupont, Pierre", "Dupont/family Pierre/given"), ("M. Jean Martin", "M/title Jean/given Martin/family")),
    "de": (("Hans Müller", "Hans/given Müller/family"), ("Herr Hans Schmidt", "Herr/title Hans/given Schmidt/family"),
           ("Frau Dr. Greta Müller", "Frau/title Dr/title Greta/given Müller/family"), ("Peter van der Berg", "Peter/given van der Berg/family")),
    "es": (("Juan García López", "Juan/given García/family López/family"), ("Sra. Lucia Lopez", "Sra/title Lucia/given Lopez/family"),
           ("don Carlos García", "don/title Carlos/given García/family"), ("García López, Juan", "García/family López/family Juan/given")),
}


def parts(text, language, start=0, end=None):
    found = divide(text, start, len(text) if end is None else end, language, PARTICLES)
    if found is None:
        return None
    return [(text[p["start"]:p["end"]], p["role"], p.get("canonical")) for p in found[2]]


def written(got):
    return " ".join(f"{word.rstrip('.') if role == 'title' and word != 'sig.ra' else word}/{role}" for word, role, _ in got)


def people(text, language):
    """The persons of one finding that covers the whole text, each as its parts."""
    out = findings(text, [], [Found(0, 1, "person", (0, len(text)))], language, PARTICLES)
    return [" ".join(f"{text[p['start']:p['end']]}/{p['role']}" for p in found["parts"]) for found in out]


class Names(unittest.TestCase):
    def test_tables(self):
        for code, table in TABLE.items():
            for text, expected in table:
                with self.subTest(language=code, name=text):
                    self.assertEqual(written(parts(text, LANGUAGES[code])), expected)

    def test_a_title_before_the_name_makes_a_single_word_a_surname(self):
        text = "Buongiorno dottor Rossi"
        self.assertEqual(written(parts(text, LANGUAGES["it"], text.index("Rossi"))), "Rossi/family")

    def test_the_form_of_a_word_is_the_same_word_in_other_capitals(self):
        self.assertEqual(parts("anna", LANGUAGES["it"])[0][2], "Anna")
        self.assertEqual(parts("ışık", LANGUAGES["it"])[0][2], None)

    def test_initials_stay_in_the_name_and_are_no_part(self):
        found = divide("M. Rossi", 0, 8, LANGUAGES["it"], PARTICLES)
        self.assertEqual((found[0], found[1], len(found[2])), (0, 8, 1))

    def test_a_title_or_initials_alone_are_no_name(self):
        for text in ("dott.", "M. P.", "..."):
            with self.subTest(text=text):
                self.assertIsNone(parts(text, LANGUAGES["it"]))

    def test_a_letter_with_no_capitals_is_a_word_of_a_name(self):
        for text in ("王 伟", "李 娜", "王 伟, 李 娜"):
            for language in (MODULE.no_language, *LANGUAGES.values()):
                with self.subTest(text=text):
                    self.assertEqual([p[0] for p in parts(text, language)], [c for c in text if c.isalpha()])
        self.assertEqual([p[0] for p in parts("J. 王", MODULE.no_language)], ["王"])
        for text in ("Ж. П.", "Å Ø", "j.-p."):
            with self.subTest(text=text):
                self.assertIsNone(parts(text, MODULE.no_language))

    def test_capitals(self):
        for text, expected in (("ROSSI MARIO", ["Rossi", "Mario"]), ("mario rossi", ["Mario", "Rossi"]),
                               ("Mario rossi", [None, None]), ("Mary McDonald", [None, None]), ("d'angelo paola", ["D'Angelo", "Paola"])):
            with self.subTest(name=text):
                self.assertEqual([p[2] for p in parts(text, LANGUAGES["it"])], expected)

    def test_a_name_is_divided_at_a_line_end_and_at_each_sign(self):
        for sign in ("\n", "\r\n", "\t", ";", ":", "|", "!", "?", '"', "<", ">", "{", "}", "[", "]", "(", ")", "«", "»", "“", "”", "„"):
            with self.subTest(sign=sign):
                text = "Mario Rossi" + sign + "Anna Conti"
                got = [text[a:b].strip() for a, b in pieces(text, 0, len(text)) if text[a:b].strip()]
                self.assertEqual(got, ["Mario Rossi", "Anna Conti"])

    def test_without_a_language_the_roles_and_the_titles_are_not_known(self):
        got = parts("Dr. Mario Rossi", MODULE.no_language)
        self.assertEqual({role for _, role, _ in got}, {"name"})
        self.assertEqual({role for _, role, _ in parts("Rossi, Mario", MODULE.no_language)}, {"name"})

    def test_a_list_of_people_is_one_person_each(self):
        for text, expected in (
                ("Mario Rossi, Anna Conti, John Smith", ["Mario/given Rossi/family", "Anna/given Conti/family",
                                                         "John/given Smith/family"]),
                ("Mario Rossi, Anna Conti", ["Mario/given Rossi/family", "Anna/given Conti/family"]),
                ("Mario, Anna, Paola", ["Mario/given", "Anna/given", "Paola/given"])):
            with self.subTest(finding=text):
                self.assertEqual(people(text, LANGUAGES["it"]), expected)

    def test_the_comma_of_family_before_given_divides_nothing(self):
        for text, expected in (("Rossi, Mario", "Rossi/family Mario/given"), ("Smith, John", "Smith/family John/given"),
                               ("García López, Juan", "García/family López/family Juan/given"),
                               ("De Luca, Maria", "De Luca/family Maria/given")):
            with self.subTest(finding=text):
                self.assertEqual(people(text, LANGUAGES["it"]), [expected])

    def test_the_comma_before_a_suffix_belongs_to_the_name(self):
        for text, expected in (
                ("John Smith, Jr", ["John/given Smith/family Jr/title"]),
                ("John Smith, Jr.", ["John/given Smith/family Jr./title"]),
                ("John Smith, PhD", ["John/given Smith/family PhD/title"]),
                ("John Smith, Jr., Mary Jones", ["John/given Smith/family Jr./title", "Mary/given Jones/family"]),
                ("Smith, John, Jr.", ["Smith/family John/given Jr./title"]),
                ("John Smith, Dr. Mary Jones", ["John/given Smith/family", "Dr./title Mary/given Jones/family"])):
            with self.subTest(finding=text):
                self.assertEqual(people(text, LANGUAGES["en"]), expected)

    def test_without_lists_a_single_comma_does_not_divide_and_two_do(self):
        self.assertEqual(people("Mario Rossi, Anna Conti", MODULE.no_language), ["Mario/name Rossi/name Anna/name Conti/name"])
        self.assertEqual(people("Mario Rossi, Anna Conti, Luca Neri", MODULE.no_language),
                         ["Mario/name Rossi/name", "Anna/name Conti/name", "Luca/name Neri/name"])
