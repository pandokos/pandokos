package cbadmin_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// T-1679: the stored bytes open, with an unsealer of the module's domain, to what was written, for each scheme,
// bound to the record of the row; the old bytes of a replaced credential do not open under the new record.
func TestSealedAtRest(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	domain, err := vault.NewDomain("credential-broker", "connection-credentials")
	if err != nil {
		t.Fatal(err)
	}
	u, err := vault.NewUnsealer(vault.UnsealerOptions{DB: w.api.DB.Open(t, store.RoleGateway), Keyring: w.api.Keyring,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DataKeyTTL: time.Minute, Domain: domain})
	if err != nil {
		t.Fatal(err)
	}
	tid, err := tenant.ParseID(w.tid)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	type stored struct {
		id      string
		version int32
		sealed  []byte
	}
	read := func(connection string) (s stored) {
		t.Helper()
		if err := w.api.Super(t).QueryRow(ctx, `SELECT id::text, key_version, sealed FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, connection).Scan(&s.id, &s.version, &s.sealed); err != nil {
			t.Fatal(err)
		}
		return s
	}
	for name, c := range map[string]struct {
		scheme obj
		value  string
	}{
		"header": {obj{"type": "api_key_header", "header_name": "authorization"}, "Token value-of-the-header-scheme-01"},
		"bearer": {obj{"type": "bearer"}, "value-of-the-bearer-scheme-0001"},
		"basic":  {obj{"type": "basic", "username": "alice"}, "pàss word of the basic scheme"},
	} {
		created := w.create(t, body(name, obj{"scheme": c.scheme}))
		w.write(t, name, c.value)
		old := read(created.ID)
		open := func(s stored, record string) (string, error) {
			v, err := u.Unseal(ctx, tid, record, s.version, s.sealed)
			if err != nil {
				return "", err
			}
			return v.Reveal(), nil
		}
		if got, err := open(old, old.id); err != nil || got != c.value {
			t.Errorf("%s: the stored bytes do not open to the value: %v", name, err)
		}
		w.write(t, name, c.value+" again")
		now := read(created.ID)
		if now.id == old.id {
			t.Errorf("%s: the replacement kept the record", name)
		}
		if _, err := open(old, now.id); err == nil {
			t.Errorf("%s: the old bytes open under the new record", name)
		}
		if got, err := open(now, now.id); err != nil || got != c.value+" again" {
			t.Errorf("%s: the new bytes: %v", name, err)
		}
	}
}
