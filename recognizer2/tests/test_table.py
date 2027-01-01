"""T-2716: the table of thresholds and the two bars are those of the design."""
import unittest

from _fakes import limits, model

CODE = ("TAX_ID", "NATIONAL_ID", "PASSPORT", "DRIVER_LICENSE", "MEDICAL_ID", "LICENSE_NUMBER")
TABLE = {
    "person": (("PERSON",), 0.005), "place": (("LOCATION",), 0.01), "email": (("EMAIL",), 0.01), "phone": (("PHONE",), 0.01),
    "organization": (("ORGANIZATION",), 0.01), "url": (("URL",), 0.01), "coordinates": (("COORDINATE",), 0.01),
    "vehicle": (("VEHICLE_ID",), 0.01), "card": (("CREDIT_CARD", "CREDIT_CARD_CVV"), 0.02),
    "bank_account": (("BANK_ACCOUNT", "CREDIT_CARD"), 0.02),
    "network_address": (("IP_ADDRESS", "MAC_ADDRESS", "DEVICE_ID"), 0.03), "secret": (("PASSWORD", "SECRET"), 0.05),
    "account": (("USERNAME", "ACCOUNT_ID"), 0.45), "id_code": (CODE, 0.51), "date": (("DATE", "DATE_OF_BIRTH"), 0.93),
}


class Table(unittest.TestCase):
    def test_every_kind_the_model_reads(self):
        read = dict(model.KINDS)
        labels, _ = read.pop("address")
        self.assertEqual(labels, ("STREET_ADDRESS", "POSTCODE"))
        self.assertEqual(read, TABLE)

    def test_an_address(self):
        self.assertEqual((model.ADDRESS_LOW, model.ADDRESS_HIGH), (0.01, 0.65))
        self.assertEqual(model.LABELS[model.COLUMNS.index("near an address")], ("STREET_ADDRESS", "POSTCODE", "LOCATION"))

    def test_the_bars_of_the_verdicts(self):
        self.assertEqual((model.KNOWN_BAR, model.SIMILAR_BAR, model.SIMILAR_NAME_BAR), (1.77828e-05, 0.8, 0.01))

    def test_the_parts_of_a_long_text(self):
        self.assertEqual((limits.PART_TOKENS, limits.PART_OVERLAP), (512, 64))
