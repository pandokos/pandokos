package family

import (
	"strings"
	"testing"
)

// TestWholeDigits: the digits of a number that is whole, in every way JSON writes one, and none of any other.
func TestWholeDigits(t *testing.T) {
	for written, want := range map[string]string{
		"3951234567": "3951234567", "-3951234567": "3951234567", "0": "0", "7": "7",
		"3951234567.0": "3951234567", "-3951234567.000": "3951234567", "3951234567.5": "", "0.82312": "", "-1.5": "", "0.0": "0",
		"3.951234567e9": "3951234567", "3.951234567E+9": "3951234567", "0.3951234567e10": "3951234567", "395e7": "3950000000",
		"39512345670e-1": "3951234567", "3951234567.00e-0": "3951234567",
		"3.9512345675e9": "", "3951234567e-1": "", "5e-1": "", "1e-999999999": "", "0e5": "0",
		"1e64": "1" + strings.Repeat("0", 64), "1e65": "", "1e999999999": "", "1e99999999999999999999": "",
	} {
		if got := wholeDigits(written); got != want {
			t.Errorf("%s: %q, want %q", written, got, want)
		}
	}
}
