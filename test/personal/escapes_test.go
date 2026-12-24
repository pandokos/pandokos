package personal

import "testing"

// A number that is no character is left as it is written, and what follows it is still read.
func TestEscapesOutOfRange(t *testing.T) {
	for in, want := range map[string]string{
		`\UFFFFFFFF\u0041`: `\UFFFFFFFFA`,
		`\U00110000x`:      `\U00110000x`,
		`\U0010FFFF`:       "\U0010FFFF",
		`\x41\xZZ\x4`:      `A\xZZ\x4`,
		`\x`:               `\x`,
	} {
		if got := string(unbackslash([]byte(in))); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
