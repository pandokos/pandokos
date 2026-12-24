package pattern_test

import (
	"reflect"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
)

// TestPhone is T-1977: the numbering rules of section 6.7 one by one.
func TestPhone(t *testing.T) {
	same := func(v string) writing { return writing{v, v} }
	none := func(v string) writing { return writing{v, ""} }
	table(t, canon.Phone, []writing{
		// Italian mobile numbers: 9 or 10 digits that start with 3.
		same("395123456"), same("3951234567"), none("39512345"), none("39512345678"),
		// Landlines: 6 to 11 that start with 0.
		same("099900"), same("09990000000"), none("099900000000"),
		// 6 to 10 that start with 8.
		same("800000"), same("8000000000"), none("80000000000"),
		// Other first digits.
		none("4951234567"), none("123456789"),
		// The Italian prefix is dropped before the rules.
		same("+393951234567"), same("00393951234567"), same("+39 09 9900000"), none("+39 495 1234567"),
		// Another prefix: 8 to 15 digits.
		same("+44 20 0000 0000"), same("0044 20 0000 0000"), same("+4912345678"), none("+491234"),
		// The writings of a number.
		same("395 123 4567"), same("395-123-4567"), same("395.123.4567"), same("395/1234567"),
		same("+39 (395) 123 4567"), {"(+39 395 1234567)", "+39 395 1234567"},
		{"chiama il 3951234567, grazie", "3951234567"},
		{"3951234567 2 volte", "3951234567"},
		// Announced numbers: any candidate.
		{"tel 4951234567", "4951234567"}, {"Tel. 123456", "123456"}, {"cell:123456", "123456"},
		{"telefono: 123456", "123456"}, {"cellulare 123456", "123456"}, {"fax (123456)", "123456"},
		{"numero 123456", "123456"}, {"WhatsApp: 123456", "123456"}, {"chiamare al 123456", "123456"},
		{`{"tel":"123456"}`, "123456"}, {`{"telefono": "123456"}`, "123456"}, {`{"tel" : "123456"}`, "123456"},
		{"tel='123456'", "123456"}, {"cell. : <123456>", "123456"},
		none("hotel 123456"), none("tel del cliente 123456"), none("tel ---- 123456"),
		// An order number that looks like a phone is one for this stage.
		{"ordine 3000000001", "3000000001"},
	})
}

// TestNoPhone is T-1977: dates, amounts, times, postcodes and years are no phone, unless a word announces one.
func TestNoPhone(t *testing.T) {
	none := func(v string) writing { return writing{v, ""} }
	table(t, canon.Phone, []writing{
		// Dates.
		none("il 03/06/2022"), none("il 03-06-2022"), none("il 03.06.2022"), none("il 08/12/99"),
		none("il 2022-06-03"), none("sono passato il 12-08-2024 senza"), none("2020-08-22T21:05:00Z"),
		none("dal 01/02/2024 10:00"),
		// Amounts.
		none("8.832.297 euro"), none("euro 8 832 297"), none("EUR 3 400 000"), none("8.832.297,00"),
		none("€ 3.400.000.000"), none("3.400.000.000 €"), none("€ 3951234567"), none("3951234567 euro"),
		// Times.
		none("alle 08.30.00"), none("alle 08:30"),
		none("dalle 03.45-06.45"), none("20270601_043500"),
		// A piece of a longer number written in groups.
		none("6200 0041 5099 6143"), none("3782-823196-26153"),
		// Postcodes and years.
		none("CAP 05625 Roma"), none("nel 2024"), none("dal 2023 al 2024"),
		// The phone wins: a prefix, or nine or more digits that only spaces make look like an amount.
		{"+39 800 000 000 euro", "+39 800 000 000"}, {"00 39 800 000 000", "00 39 800 000 000"},
		{"il 800 000 000", "800 000 000"},
		// A word that announces a phone wins over the shape.
		{"tel 03/06/2022", "03/06/2022"}, {"tel. 8.832.297", "8.832.297"},
		// A number inside a longer one of groups is none.
		none("IT00 E999 9967 1683 0414 5061 724"),
	})
}

// TestPhonesInARow is T-1977: phones that follow each other with a separator between them are all found, and a long
// number that is not made of phones is none.
func TestPhonesInARow(t *testing.T) {
	const (
		a, b, c = "347 123 4567", "348 765 4321", "349 111 2222"
		x, y, z = "+39 347 123 4567", "+39 348 765 4321", "0039 349 111 2222"
	)
	for i, r := range []struct {
		text string
		want []string
	}{
		{a + " " + b, []string{a, b}},
		{a + " " + b + " " + c, []string{a, b, c}},
		{"chiama " + a + "-" + b + " oggi", []string{a, b}},
		{a + "." + b, []string{a, b}},
		{a + "/" + b, []string{a, b}},
		{"tel " + a + " " + b, []string{a, b}},
		{x + " " + y, []string{x, y}},
		{x + " " + y + " " + z, []string{x, y, z}},
		{x + " " + b, []string{x, b}},
		{a + " " + y + " " + c, []string{a, y, c}},
		{"099 900 0000 099 900 0001", []string{"099 900 0000", "099 900 0001"}},
		{"4111 1111 1111 1112", nil},
		{"3000 0000 0000 0004", nil}, // a card number of a network
		{a + " " + b + " 12", []string{a, b}},
		{"chiama " + a + " " + b + " 2 volte", []string{a, b}},
		{a + " " + b + " 2volte", []string{a, b}},
		{"2 " + a + " " + b, []string{a, b}},
		{a + " 12 " + b, []string{a, b}},
		{"02 1234567 " + a + " 3", []string{"02 1234567", a}},
		{x + " " + y + " 2 volte", []string{x, y}},
		{"1 " + x + " 12 " + z + " 7", []string{x, z}},
		{a + " " + b + " 03/06/2022", []string{a, b}},
		{a + " " + b + " 08.08.2024 alle 08.30.00", []string{a, b}},
		{x + " " + y + " 1.250,00 euro", []string{x, y}},
		{a + " " + b + " 8.000.000 euro", []string{a, b}},
		{"tel 4951234567 " + a, []string{"4951234567", a}},
		{a + " 999999", []string{a}},
		{"4111 1111 1111 1112 " + a, nil}, // beside what is written as a card number
		{a + " 3782 822463 10006", nil},
		{"6200 0041 5099 6143 072", nil},
		{"IT00 E999 9967 1683 0414 5061 724", nil},
		{"IT18 X999 9900 0000 0000 0000 123", nil},
	} {
		var want []string
		for _, w := range r.want {
			want = append(want, "phone:"+w)
		}
		if got := found(r.text, pattern.Of(canon.Phone)); !reflect.DeepEqual(got, want) {
			t.Errorf("row %d: %d values found, want %d; %v", i, len(got), len(want), spans(r.text, canon.Phone))
		}
	}
}

// TestPhonesBesideBrackets is T-1977: a number with its prefix in brackets stays a phone when another number follows
// it.
func TestPhonesBesideBrackets(t *testing.T) {
	const a, b, c = "(080) 5931359", "3331511619", "080 5931360"
	for i, r := range []struct {
		text string
		want []string
	}{
		{"tel. " + a + " " + b, []string{a, b}},
		{a + "/" + b, []string{a, b}},
		{`{"tel":"` + a + " " + b + `"}`, []string{a, b}},
		{"casa (02) 5931359 02 5931360", []string{"(02) 5931359", "02 5931360"}},
		{"+39 " + a + " " + b, []string{"+39 " + a, b}},
		{"+39 " + a + "/" + c, []string{"+39 " + a, c}},
		{a + " " + b + " " + c, []string{a, b, c}},
		{a + " (080) 5931360 " + b, []string{a, "(080) 5931360", b}},
		{b + " " + a, []string{b, a}},
		{b + " " + a + " " + c, []string{b, a, c}},
		{"(080) 0931359 " + b, []string{"(080) 0931359", b}},
		{"080 - 5931359 " + b, []string{"080 - 5931359", b}},
		// Short groups make the run that follows look like a long number.
		{"(02) 593135 02 593136", []string{"(02) 593135", "02 593136"}},
	} {
		var want []string
		for _, v := range r.want {
			want = append(want, "phone:"+v)
		}
		if got := found(r.text, pattern.Of(canon.Phone)); !reflect.DeepEqual(got, want) {
			t.Errorf("row %d: %d values found, want %d; %v", i, len(got), len(want), spans(r.text, canon.Phone))
		}
	}
}
