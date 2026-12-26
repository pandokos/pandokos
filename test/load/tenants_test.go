//go:build load

package load_test

// Tenants by the thousand. The command line takes six commands for one tenant, so they are written in SQL, by sets,
// and what only the product can make is made by the functions of the product: the keys and their hashes, the data key
// of each tenant and the sealed provider credential.

import (
	"context"
	"crypto/rand"
	"fmt"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	gwqueries "github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/test/load/drive"
)

type seededTenant struct {
	id tenant.ID
	// sa and keyRow are the identifiers of the service account and of the row of its key.
	sa, keyRow, key string
}

// localKeys is the key provider of the installation, on the key file that the processes read.
func (w *world) localKeys(t *testing.T) vault.KeyProvider {
	t.Helper()
	line, err := secret.ReadFile(w.db.KEKFile(t))
	if err != nil {
		t.Fatal(err)
	}
	p, err := vault.NewLocalProvider(line)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// seed makes n tenants, each in an organization of its own, with a service account of the role inference, one key and a
// credential of the provider "openai" sealed under its own data key, which keys wraps.
func (w *world) seed(t *testing.T, n int, keys vault.KeyProvider) []seededTenant {
	t.Helper()
	ctx := context.Background()
	var ids []tenant.ID
	for from := 0; from < n; from += 1000 {
		ids = append(ids, w.db.SeedTenants(t, fmt.Sprintf("many%d", from/1000), min(1000, n-from))...)
	}
	out := make([]seededTenant, n)
	tids := make([]string, n)
	index := make(map[string]int, n)
	for i, id := range ids {
		out[i].id, tids[i], index[id.String()] = id, id.String(), i
	}
	super := w.db.Super(t)
	// byTenant runs a statement that returns a tenant and one value of it, and gives the value to the tenant.
	byTenant := func(set func(*seededTenant, string), sql string, args ...any) {
		t.Helper()
		rows, err := super.Query(ctx, sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id, v string
			if err := rows.Scan(&id, &v); err != nil {
				t.Fatal(err)
			}
			if set != nil {
				set(&out[index[id]], v)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	byTenant(func(s *seededTenant, v string) { s.sa = v }, `INSERT INTO pandokos.service_account (tenant_id, name)
		SELECT unnest($1::uuid[]), 'workload' RETURNING tenant_id::text, id::text`, tids)
	accounts, keyIDs, hashes := make([]string, n), make([]string, n), make([][]byte, n)
	for i := range out {
		key, keyID, hash, err := authn.Generate(authn.KindTenant)
		if err != nil {
			t.Fatal(err)
		}
		out[i].key, accounts[i], keyIDs[i], hashes[i] = key.Reveal(), out[i].sa, keyID, hash[:]
	}
	byTenant(nil, `INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role)
		SELECT u.t, u.a, 'inference' FROM unnest($1::uuid[], $2::uuid[]) AS u(t, a) RETURNING tenant_id::text, role`, tids, accounts)
	byTenant(func(s *seededTenant, v string) { s.keyRow = v }, `INSERT INTO pandokos.virtual_key (tenant_id, service_account_id, key_id, secret_hash)
		SELECT * FROM unnest($1::uuid[], $2::uuid[], $3::text[], $4::bytea[]) RETURNING tenant_id::text, id::text`, tids, accounts, keyIDs, hashes)
	w.seedCredentials(t, out, keys)
	if _, err := super.Exec(ctx, "ANALYZE"); err != nil {
		t.Fatal(err)
	}
	return out
}

// seedCredentials seals one credential for each tenant, four tenants at a time, in the session of the tenant and with
// the role of the administration, as the API does.
func (w *world) seedCredentials(t *testing.T, tenants []seededTenant, keys vault.KeyProvider) {
	t.Helper()
	domain, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := vault.NewSealer(vault.InstallationKeyring(keys), domain)
	if err != nil {
		t.Fatal(err)
	}
	db := w.db.Open(t, store.RoleAdmin)
	// The mock reads no credential: any value serves.
	credential := secret.New("synthetic-" + rand.Text())
	work := make(chan tenant.ID)
	errs := make(chan error, 4)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var first error
			for id := range work {
				if first != nil {
					continue
				}
				first = db.WithTenant(context.Background(), id, func(ctx context.Context, tx store.Tx) error {
					var credentialID string
					if err := tx.QueryRow(ctx, "SELECT pandokos.uuid_v7()::text").Scan(&credentialID); err != nil {
						return err
					}
					sealed, err := sealer.Seal(ctx, tx, id, credentialID, credential)
					if err != nil {
						return err
					}
					_, err = gwqueries.New(tx).CreateCredential(ctx, gwqueries.CreateCredentialParams{TenantID: id.String(), ID: credentialID,
						Provider: "openai", Label: "main", KeyVersion: sealed.KeyVersion, Secret: sealed.Secret,
						Fingerprint: sealed.Fingerprint, Hint: sealed.Hint})
					return err
				})
			}
			if first != nil {
				errs <- first
			}
		}()
	}
	for _, s := range tenants {
		work <- s.id
	}
	close(work)
	wg.Wait()
	select {
	case err := <-errs:
		t.Fatalf("seal the credentials: %v", err)
	default:
	}
}

// seededCallers is one caller for each tenant, in turn at each of the addresses, with one body.
func seededCallers(body string, tenants []seededTenant, urls ...string) []drive.Caller {
	out := make([]drive.Caller, len(tenants))
	for i, s := range tenants {
		out[i] = caller(urls[i%len(urls)], s.key, body)
	}
	return out
}
