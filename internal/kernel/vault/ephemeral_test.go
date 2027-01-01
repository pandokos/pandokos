package vault_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// A value sealed in memory opens with its key and its associated data alone, and holds nothing in clear.
func TestEphemeral(t *testing.T) {
	seal, open, err := vault.Ephemeral(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	plaintext, aad := []byte("a value held for a while"), []byte("its entry")
	sealed := seal(plaintext, aad)
	if bytes.Contains(sealed, plaintext) || bytes.Equal(sealed, seal(plaintext, aad)) {
		t.Error("the plaintext can be seen, or two seals of it are the same")
	}
	if got, err := open(sealed, aad); err != nil || !bytes.Equal(got, plaintext) {
		t.Errorf("not opened: %v", err)
	}
	_, other, err := vault.Ephemeral(bytes.Repeat([]byte{2}, 32))
	if err != nil {
		t.Fatal(err)
	}
	for what, try := range map[string]func() ([]byte, error){
		"another key":             func() ([]byte, error) { return other(sealed, aad) },
		"another associated data": func() ([]byte, error) { return open(sealed, []byte("another entry")) },
		"a cut value":             func() ([]byte, error) { return open(sealed[:len(sealed)-1], aad) },
	} {
		if got, err := try(); !errors.Is(err, vault.ErrUndecryptable) || got != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, n := range []int{0, 16, 24, 31, 33} {
		if seal, open, err := vault.Ephemeral(make([]byte, n)); err == nil || seal != nil || open != nil {
			t.Errorf("a key of %d bytes is taken", n)
		}
	}
}
