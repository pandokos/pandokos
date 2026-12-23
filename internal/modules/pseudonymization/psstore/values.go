package psstore

// The sealed value of an entry and the opening of it. The value is bound to its row twice: the associated data of
// the kernel hold the tenant and the identifier of the entry, and the plaintext holds the token, which is compared
// with the columns of the row when it is opened.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

const (
	// plainText holds the text to restore, which gives back the key of identity; plainKeyed holds the key too, for
	// the few values whose text to restore would give another key.
	plainText, plainKeyed = 0x01, 0x02
	// maxPlaintext is the longest plaintext whose sealed form the table takes.
	maxPlaintext = 640 - 29
)

// token is what a row says it holds.
type rowToken struct {
	kind           string
	label          string
	number         int
	asNumber, part bool
}

func (t rowToken) marks() []byte {
	m := []byte("--")
	if t.asNumber {
		m[0] = 'n'
	}
	if t.part {
		m[1] = 'p'
	}
	return m
}

// head is the part of a plaintext that names the token.
func (t rowToken) head(version byte) []byte {
	b := []byte{version}
	b = append(append(b, t.kind...), 0)
	b = append(append(b, t.label...), 0)
	b = append(strconv.AppendInt(b, int64(t.number), 10), 0)
	return append(append(b, t.marks()...), 0)
}

// identityOf is the key of identity a State derives from a text to restore.
func identityOf(kind canon.Kind, mode canon.Mode, shown string) string {
	key := canon.Key(kind, mode, shown)
	if key == "" {
		return shown
	}
	return key
}

// plaintext is what is sealed for an entry.
func plaintext(t rowToken, mode canon.Mode, key, shown string) []byte {
	if identityOf(canon.Kind(t.kind), mode, shown) == key {
		return append(t.head(plainText), shown...)
	}
	b := binary.AppendUvarint(t.head(plainKeyed), uint64(len(key)))
	return append(append(b, key...), shown...)
}

// bound reads a plaintext and compares the token it holds with that of the row. It gives the key of identity and
// the text to restore.
func bound(t rowToken, mode canon.Mode, plain []byte) (key, shown string, ok bool) {
	if len(plain) == 0 {
		return "", "", false
	}
	rest, ok := bytes.CutPrefix(plain, t.head(plain[0]))
	if !ok {
		return "", "", false
	}
	switch plain[0] {
	case plainText:
		shown = string(rest)
		return identityOf(canon.Kind(t.kind), mode, shown), shown, true
	case plainKeyed:
		n, size := binary.Uvarint(rest)
		if size <= 0 || n > uint64(len(rest)-size) { //nolint:gosec // size is at most len(rest)
			return "", "", false
		}
		end := size + int(n) //nolint:gosec // bounded above
		return string(rest[size:end]), string(rest[end:]), true
	}
	return "", "", false
}

// lookupMessage is the message whose fingerprint is the blind index of an entry: the scope is in it, so that one
// value has another index in another scope.
func lookupMessage(scopeID [16]byte, t rowToken, key string) []byte {
	b := append([]byte{0x01}, scopeID[:]...)
	b = append(append(b, t.kind...), 0)
	b = append(append(b, t.label...), 0)
	b = append(append(b, t.marks()...), 0)
	return append(b, key...)
}

// nameMessage is the message whose fingerprint takes the place of the name of an erased scope.
func nameMessage(name string) []byte { return append([]byte{0x02}, name...) }

// open opens the sealed value of an entry.
func (s *Store) open(ctx context.Context, tid tenant.ID, id string, keyVersion int32, sealed []byte, t rowToken, mode canon.Mode) (key, shown string, err error) {
	if s.keysErr != nil {
		return "", "", s.keysErr
	}
	value, err := s.unsealer.Unseal(ctx, tid, id, keyVersion, sealed)
	if err != nil {
		var ue *vault.UnsealError
		if errors.As(err, &ue) && ue.Cause == "authentication" {
			return "", "", s.unreadable(ctx, "authentication")
		}
		return "", "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	key, shown, ok := bound(t, mode, []byte(value.Reveal()))
	if !ok {
		return "", "", s.unreadable(ctx, "binding")
	}
	return key, shown, nil
}

func (s *Store) unreadable(ctx context.Context, cause string) error {
	s.log.ErrorContext(ctx, "pseudonymization entry unreadable", "request_id", admin.RequestID(ctx), "cause", cause)
	return ErrIntegrity
}

func tokenOf(ref scope.Ref, asNumber, part bool) rowToken {
	return rowToken{kind: string(ref.Kind), label: ref.Label, number: ref.Number, asNumber: asNumber, part: part}
}
