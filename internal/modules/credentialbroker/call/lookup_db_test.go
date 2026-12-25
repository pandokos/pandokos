package call_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/test/boundtest"
)

// resolveBounded requires the read of a connection to end with vault.ErrUnavailable after lookup.Timeout.
func resolveBounded(t *testing.T, r *call.Resolver, tid tenant.ID, account, name string) {
	t.Helper()
	err := boundtest.Within(t, "the connection", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 3*lookup.Timeout)
		defer cancel()
		_, err := r.Resolve(ctx, principalOf(tid, account), strings.Repeat("a", 32), name)
		return err
	})
	if !errors.Is(err, vault.ErrUnavailable) || errors.Is(err, call.ErrNotFound) {
		t.Errorf("%v, want vault.ErrUnavailable", err)
	}
}

func TestResolveOnASilentDatabase(t *testing.T) {
	t.Parallel()
	key, err := vault.GenerateLocalKey()
	if err != nil {
		t.Fatal(err)
	}
	local, err := vault.NewLocalProvider(key)
	if err != nil {
		t.Fatal(err)
	}
	r, err := call.NewResolver(call.ResolverOptions{DB: boundtest.SilentStore(t, store.RoleGateway, 1), Keyring: vault.InstallationKeyring(local),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CredentialTTL: time.Minute, DataKeyTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	tid, err := tenant.ParseID("0192f0f0-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	resolveBounded(t, r, tid, "0192f0f0-2222-7000-8000-000000000001", "api")
}

func TestResolveOnLockedRows(t *testing.T) {
	t.Parallel()
	w := newDBWorld(t)
	tid := w.d.SeedTenant(t, "res-a")
	account := w.d.SeedServiceAccount(t, tid, "caller")
	value := random("value")
	w.write(t, tid, w.create(t, tid, spec{name: "api", all: true}), value)
	r := w.resolver(t)
	release := w.d.Lock(t, "connection")
	resolveBounded(t, r, tid, account, "api")
	release()
	ready(t, r, principalOf(tid, account), "api", value)
}
