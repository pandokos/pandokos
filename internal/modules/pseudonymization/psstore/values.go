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
	// The forms of v0.7, read and never written: plainText holds the text to restore; plainKeyed holds a key too.
	plainText, plainKeyed = 0x01, 0x02
	// plainNatured is the form written: a byte of flags, the key when the text does not give it back, the text.
	plainNatured = 0x03
	// The flags: the value is compared as written; a key follows.
	flagAsWritten, flagKeyed = 0x01, 0x02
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

// keyFrom is the key a State derives from a text: that of the entry is held only when the text to restore gives
// another. Token-shaped input is compared exactly; a name word of a scope that keeps the writing is composed.
func keyFrom(kind scope.Kind, mode canon.Mode, asWritten bool, text string) string {
	switch {
	case kind == scope.KindText:
		return text
	case mode == canon.Exact && kind == scope.KindName:
		return canon.NFC(text)
	}
	return scope.KeyAs(mode, asWritten, text)
}

// writtenByV07 says whether a row of v0.7 is a given value. v0.7 dropped the separators of these five kinds and of
// no other; a row of its forms is compared as it compared it. Only stored rows are read this way.
func writtenByV07(kind scope.Kind) (given bool) {
	switch kind {
	case scope.KindPhone, scope.KindTaxCode, scope.KindIBAN, scope.KindCard, scope.KindVAT, scope.KindName:
		return true
	}
	return false
}

// plaintext is what is sealed for an entry.
func plaintext(t rowToken, mode canon.Mode, asWritten bool, key, shown string) []byte {
	var flags byte
	if asWritten {
		flags |= flagAsWritten
	}
	keyed := keyFrom(scope.Kind(t.kind), mode, asWritten, shown) != key
	if keyed {
		flags |= flagKeyed
	}
	b := append(t.head(plainNatured), flags)
	if keyed {
		b = append(binary.AppendUvarint(b, uint64(len(key))), key...)
	}
	return append(b, shown...)
}

// bound reads a plaintext and compares the token it holds with that of the row. It gives the key, the text to
// restore and whether the value is compared as written.
func bound(t rowToken, mode canon.Mode, plain []byte) (key, shown string, asWritten, ok bool) {
	if len(plain) == 0 {
		return "", "", false, false
	}
	rest, ok := bytes.CutPrefix(plain, t.head(plain[0]))
	if !ok {
		return "", "", false, false
	}
	kind := scope.Kind(t.kind)
	keyed := false
	switch plain[0] {
	case plainText, plainKeyed:
		keyed, asWritten = plain[0] == plainKeyed, !writtenByV07(kind)
	case plainNatured:
		if len(rest) == 0 || rest[0]&^(flagAsWritten|flagKeyed) != 0 {
			return "", "", false, false
		}
		keyed, asWritten, rest = rest[0]&flagKeyed != 0, rest[0]&flagAsWritten != 0, rest[1:]
	default:
		return "", "", false, false
	}
	// A scope that keeps the writing has one way of comparing, and so has token-shaped input.
	asWritten = asWritten || mode == canon.Exact || kind == scope.KindText
	from := ""
	if keyed {
		n, size := binary.Uvarint(rest)
		if size <= 0 || n > uint64(len(rest)-size) { //nolint:gosec // size is at most len(rest)
			return "", "", false, false
		}
		end := size + int(n) //nolint:gosec // bounded above
		from, rest = string(rest[size:end]), rest[end:]
	}
	shown = string(rest)
	if !keyed {
		from = shown
	}
	// A number with a sign is not the number without it, in a row of v0.7 too.
	asWritten = asWritten || t.asNumber && scope.SignedNumber(from)
	return keyFrom(kind, mode, asWritten, from), shown, asWritten, true
}

// lookupMessage is the message whose fingerprint is the blind index of an entry: the scope is in it, so that one
// value has another index in another scope. The message of v0.7 began with 0x01 and was made over other keys: with
// another first byte a new index never equals an old one, and no row of v0.7 is rewritten. A value as written and a
// given one with the same key are two entries, and have two indexes.
func lookupMessage(scopeID [16]byte, t rowToken, asWritten bool, key string) []byte {
	b := append([]byte{0x03}, scopeID[:]...)
	b = append(append(b, t.kind...), 0)
	b = append(append(b, t.label...), 0)
	b = append(b, t.marks()...)
	if asWritten {
		b = append(b, 'w')
	}
	return append(append(b, 0), key...)
}

// nameMessage is the message whose fingerprint takes the place of the name of an erased scope.
func nameMessage(name string) []byte { return append([]byte{0x02}, name...) }

// open opens the sealed value of an entry.
func (s *Store) open(ctx context.Context, tid tenant.ID, id string, keyVersion int32, sealed []byte, t rowToken, mode canon.Mode) (key, shown string, asWritten bool, err error) {
	if s.keysErr != nil {
		return "", "", false, s.keysErr
	}
	value, err := s.unsealer.Unseal(ctx, tid, id, keyVersion, sealed)
	if err != nil {
		var ue *vault.UnsealError
		if errors.As(err, &ue) && ue.Cause == "authentication" {
			return "", "", false, s.unreadable(ctx, "authentication")
		}
		return "", "", false, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	key, shown, asWritten, ok := bound(t, mode, []byte(value.Reveal()))
	if !ok {
		return "", "", false, s.unreadable(ctx, "binding")
	}
	return key, shown, asWritten, nil
}

func (s *Store) unreadable(ctx context.Context, cause string) error {
	s.log.ErrorContext(ctx, "pseudonymization entry unreadable", "request_id", admin.RequestID(ctx), "cause", cause)
	return ErrIntegrity
}

func tokenOf(ref scope.Ref, asNumber, part bool) rowToken {
	return rowToken{kind: string(ref.Kind), label: ref.Label, number: ref.Number, asNumber: asNumber, part: part}
}
