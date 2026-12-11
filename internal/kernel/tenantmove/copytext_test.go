package tenantmove

import (
	"bytes"
	"testing"
)

// TestCopyTextRoundTrip: a value written as a field reads back as it was, the NULL stays NULL, a bytea reads
// back its bytes, and a row split and joined is the row.
func TestCopyTextRoundTrip(t *testing.T) {
	for _, v := range [][]byte{nil, []byte("plain"), []byte("a\tb"), []byte("line\nbreak\r"), []byte(`back\slash`), []byte("\b\f\v"), []byte(`\N`), {0xff, 0x00, 'x'}} {
		got, null, err := decodeField(encodeField(v, false))
		if err != nil || null || !bytes.Equal(got, v) {
			t.Errorf("%q: read back %q (null %v, error %v)", v, got, null, err)
		}
	}
	if _, null, err := decodeField(encodeField(nil, true)); err != nil || !null {
		t.Errorf("a NULL does not read back as one: %v %v", null, err)
	}
	raw := []byte{0, 1, 2, 0xfe, 0xff}
	field := encodeField(byteaText(raw), false)
	if string(field) != `\\x000102feff` {
		t.Errorf("a bytea is written %q", field)
	}
	text, _, err := decodeField(field)
	if err != nil {
		t.Fatal(err)
	}
	if back, err := byteaOf(text); err != nil || !bytes.Equal(back, raw) {
		t.Errorf("a bytea reads back %x (%v)", back, err)
	}
	line := []byte("a\t\\N\t\\\\x6162\tz")
	if !bytes.Equal(joinRow(splitRow(line)), line) {
		t.Error("a row split and joined is not the row")
	}
	lines, err := rows([]byte("one\ntwo\n"))
	if err != nil || len(lines) != 2 || !bytes.Equal(joinRows(lines), []byte("one\ntwo\n")) {
		t.Errorf("rows and joinRows: %q %v", lines, err)
	}
	if _, err := rows([]byte("no newline at the end")); err == nil {
		t.Error("a file that does not end with a newline was accepted")
	}
}

// FuzzCopyText: a field the reader accepts is written back by the writer into a field that reads as the same
// value; nothing panics.
func FuzzCopyText(f *testing.F) {
	for _, s := range []string{"", `\N`, `a\tb`, `\\x6162`, `\x`, `\`, "a\tb\nc", `A`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		_, _ = rows(raw)
		_ = splitRow(raw)
		val, null, err := decodeField(raw)
		if err != nil {
			return
		}
		again, null2, err := decodeField(encodeField(val, null))
		if err != nil || null2 != null || !bytes.Equal(again, val) {
			t.Fatalf("%q read as %q (null %v) is written as a field that reads %q (null %v, error %v)", raw, val, null, again, null2, err)
		}
		if !null {
			_, _ = byteaOf(val)
		}
	})
}
