package credentialbroker_test

// What the move opens of the module's sealed values while it rewraps a bundle (sprint 15.4, section 5.4): T-1842.
// The bundle is written here, in the text format of COPY, with the columns in the order the part declares them.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

const (
	moveTenant = "01890000-0000-7000-8000-000000000001"
	moveConn   = "01890000-0000-7000-8000-000000000002"
	moveCred   = "01890000-0000-7000-8000-000000000003"
	moveAccess = "01890000-0000-7000-8000-000000000004"
	moveRenew  = "01890000-0000-7000-8000-000000000005"
)

// sealedRows are the values of a bundle of one tenant: a credential and the two tokens of a grant.
type sealedRows struct {
	key                         *vault.DataKey
	credential, access, refresh []byte
	fingerprint, keyVersion     string
}

func newSealedRows(t *testing.T) *sealedRows {
	t.Helper()
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	id, err := tenant.ParseID(moveTenant)
	if err != nil {
		t.Fatal(err)
	}
	k, err := vault.NewDataKey(raw, connection.CredentialDomain(), id, 1)
	if err != nil {
		t.Fatal(err)
	}
	s := &sealedRows{key: k, keyVersion: "1"}
	for _, v := range []struct {
		to *[]byte
		id string
	}{{&s.credential, moveCred}, {&s.access, moveAccess}, {&s.refresh, moveRenew}} {
		if *v.to, err = k.Seal(v.id, []byte("plain "+v.id)); err != nil {
			t.Fatal(err)
		}
	}
	if s.fingerprint, err = k.Fingerprint([]byte("plain " + moveCred)); err != nil {
		t.Fatal(err)
	}
	return s
}

func bytea(b []byte) string {
	if b == nil {
		return `\N`
	}
	return `\\x` + hex.EncodeToString(b)
}

func (s *sealedRows) credentialRow() []string {
	return []string{moveTenant, moveCred, moveConn, s.keyVersion, bytea(s.credential), s.fingerprint, `\N`, "2026-01-01 00:00:00+00"}
}

func (s *sealedRows) grantRow() []string {
	id := func(v []byte, i string) string {
		if v == nil {
			return `\N`
		}
		return i
	}
	const at = "2026-01-01 00:00:00+00"
	return []string{moveTenant, moveConn, "1", s.keyVersion, id(s.access, moveAccess), bytea(s.access), at, at,
		`\N`, `\N`, `\N`, "0", `\N`, `\N`, `\N`, at, "1", id(s.refresh, moveRenew), bytea(s.refresh), at}
}

// bundle writes the two files of the tenant.
func bundle(t *testing.T, credentials, grants [][]string) string {
	t.Helper()
	dir := t.TempDir()
	for table, rows := range map[string][][]string{"connection_credential": credentials, "connection_grant": grants} {
		path := filepath.Join(dir, filepath.FromSlash(move.TenantTablePath(moveTenant, table)))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		var text strings.Builder
		for _, r := range rows {
			text.WriteString(strings.Join(r, "\t") + "\n")
		}
		if err := os.WriteFile(path, []byte(text.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func (s *sealedRows) open(d vault.Domain, version string) (*vault.DataKey, error) {
	if d.Module() != "credential-broker" {
		return nil, errors.New("another domain")
	}
	if version != "1" {
		return nil, errors.New("has a data key version that the bundle lacks")
	}
	return s.key, nil
}

func (s *sealedRows) check(t *testing.T, dir string) (int, error) {
	t.Helper()
	m := broker(t).Lifecycle().Move
	if m.CheckSecrets == nil {
		t.Fatal("the part of the module has no CheckSecrets")
	}
	return m.CheckSecrets(dir, moveTenant, s.open)
}

func TestMoveCheckSecrets(t *testing.T) {
	t.Parallel()
	s := newSealedRows(t)
	empty := func(s sealedRows) sealedRows { s.access, s.refresh = nil, nil; return s }(*s)
	accessOnly := func(s sealedRows) sealedRows { s.refresh = nil; return s }(*s)
	for what, c := range map[string]struct {
		grant sealedRows
		want  int
	}{"a credential and both tokens": {*s, 3}, "a grant without its renewal token": {accessOnly, 2}, "a grant with no token": {empty, 1}} {
		n, err := s.check(t, bundle(t, [][]string{s.credentialRow()}, [][]string{c.grant.grantRow()}))
		if err != nil || n != c.want {
			t.Errorf("%s: %d %v, want %d", what, n, err, c.want)
		}
	}

	changed := func(b []byte) []byte {
		out := append([]byte(nil), b...)
		out[len(out)-1] ^= 1
		return out
	}
	refusals := map[string]struct {
		change  func(s *sealedRows)
		short   bool
		message string
	}{
		"a changed byte of the credential":    {change: func(s *sealedRows) { s.credential = changed(s.credential) }, message: "a sealed credential of a connection"},
		"a changed byte of the access token":  {change: func(s *sealedRows) { s.access = changed(s.access) }, message: "a sealed token of a connection"},
		"a changed byte of the renewal token": {change: func(s *sealedRows) { s.refresh = changed(s.refresh) }, message: "a sealed token of a connection"},
		"a fingerprint that does not match":   {change: func(s *sealedRows) { s.fingerprint = strings.Repeat("0", 32) }, message: "a sealed credential of a connection"},
		"a key version the bundle lacks":      {change: func(s *sealedRows) { s.keyVersion = "2" }, message: "of a connection"},
		"a row with too few fields":           {change: func(*sealedRows) {}, short: true, message: "too few fields"},
	}
	for what, c := range refusals {
		r := *s
		c.change(&r)
		credential, grant := r.credentialRow(), r.grantRow()
		if c.short {
			credential = credential[:5]
		}
		_, err := s.check(t, bundle(t, [][]string{credential}, [][]string{grant}))
		if err == nil || !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: %v, want %q", what, err, c.message)
			continue
		}
		for _, v := range []string{"plain ", moveCred, moveAccess, moveRenew, hex.EncodeToString(r.credential), hex.EncodeToString(r.access), r.fingerprint} {
			if strings.Contains(err.Error(), v) {
				t.Errorf("%s: the error quotes a value of the row: %v", what, err)
			}
		}
	}
	// A grant row with too few fields.
	if _, err := s.check(t, bundle(t, nil, [][]string{s.grantRow()[:8]})); err == nil || !strings.Contains(err.Error(), "too few fields") {
		t.Errorf("a short grant row: %v", err)
	}
}
