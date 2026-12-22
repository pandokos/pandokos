package vault_test

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// TestBrokerDomainLabels is the golden part of T-1662 (sprint 15.1): the labels of the credential broker's key
// domain are pandokos/credential-broker/v1/connection-credentials with /encryption and /fingerprint. It lives here
// because only the vault imports the ciphers (T-R21).
func TestBrokerDomainLabels(t *testing.T) {
	const domainLabel = "pandokos/credential-broker/v1/connection-credentials"
	broker, err := vault.NewDomain("credential-broker", "connection-credentials")
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 7)
	}
	var tid tenant.ID
	tid[0], tid[6], tid[8] = 1, 0x70, 0x80
	const record = "0192f0f0-0000-7000-8000-000000000001"
	plain := []byte("a value of the golden labels")

	key := func(info string) []byte {
		k, err := hkdf.Key(sha256.New, raw, nil, info, 32)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	dk, err := vault.NewDataKey(raw, broker, tid, 1)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := dk.Seal(record, plain)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := aes.NewCipher(key(domainLabel + "/encryption"))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatal(err)
	}
	rid, err := tenant.ParseID(record)
	if err != nil {
		t.Fatal(err)
	}
	aad := append([]byte(domainLabel), 0)
	aad = append(append(aad, tid[:]...), rid[:]...)
	aad = binary.BigEndian.AppendUint32(aad, 1)
	n := gcm.NonceSize()
	if got, err := gcm.Open(nil, sealed[1:1+n], sealed[1+n:], aad); err != nil || string(got) != string(plain) || sealed[0] != 1 {
		t.Errorf("a value does not open with the subkey %s/encryption and the label: %v", domainLabel, err)
	}
	m := hmac.New(sha256.New, key(domainLabel+"/fingerprint"))
	m.Write(plain)
	if fp, err := dk.Fingerprint(plain); err != nil || fp != hex.EncodeToString(m.Sum(nil)[:16]) {
		t.Errorf("the fingerprint is not that of the subkey %s/fingerprint: %v", domainLabel, err)
	}
}
