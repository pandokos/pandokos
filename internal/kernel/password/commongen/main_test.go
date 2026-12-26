package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// TestEncode: short lines are left out by characters, not bytes; letter case and repeats count once; the order of the
// lines does not matter.
func TestEncode(t *testing.T) {
	data, n := encode([]byte("Longenough\nshort\nlongenough\r\nпривет\nанастасия\n\n"))
	if n != 2 || len(data) != 16+2*8 || binary.BigEndian.Uint32(data[8:12]) != 2 {
		t.Fatalf("%d entries in %d bytes, want 2", n, len(data))
	}
	for _, pw := range []string{"longenough", "анастасия"} {
		if sum := sha256.Sum256([]byte(pw)); !bytes.Contains(data[16:], sum[:8]) {
			t.Errorf("%q is not in the list", pw)
		}
	}
	if again, _ := encode([]byte("анастасия\nlongenough\n")); !bytes.Equal(again, data) {
		t.Error("the same passwords in another order give other bytes")
	}
}

// TestRunRefuses: a source with another digest and a record with another count change nothing.
func TestRunRefuses(t *testing.T) {
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "list.txt"), filepath.Join(dir, "common.bin")
	list := []byte("longenough\n")
	write := func(path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	record := func(of []byte, entries int) {
		write(filepath.Join(dir, "common.source"), fmt.Appendf(nil, "sha256: %x\nentries: %d\n", sha256.Sum256(of), entries))
	}
	write(src, list)
	for name, set := range map[string]func(){
		"another source": func() { record([]byte("x"), 1) },
		"another count":  func() { record(list, 2) },
	} {
		set()
		if err := run(src, dir, io.Discard); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Stat(bin); err == nil {
			t.Fatalf("%s: common.bin was written", name)
		}
	}
	record(list, 1)
	if err := run(src, dir, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(bin); err != nil || len(got) != 24 {
		t.Errorf("common.bin has %d bytes (%v), want 24", len(got), err)
	}
}
