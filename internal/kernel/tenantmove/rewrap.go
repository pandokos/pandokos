package tenantmove

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"time"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// credentialDomain is the key domain of the sealed provider credentials of a bundle (C5 moves this into the
// gateway's part of the move).
var credentialDomain = func() vault.Domain {
	d, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		panic(err)
	}
	return d
}()

// webhookDomain is the key domain of the signing secrets of event destinations, a kernel table of a bundle.
var webhookDomain = func() vault.Domain {
	d, err := vault.NewDomain("kernel", "webhook-secret")
	if err != nil {
		panic(err)
	}
	return d
}()

// bundleKeys are the keys of one data key version of a bundle: one per key domain the bundle holds secrets of.
type bundleKeys struct{ credential, webhook *vault.DataKey }

// providersOf builds the key providers of a configuration as serve does, through vault.BuildProviders, and
// starts the transit provider when there is one. Only the vault.kek keys of the configuration (and the upstream
// settings the key service's transport shares) are read. The second result releases what was opened.
func providersOf(ctx context.Context, cfg *config.Config) (vault.KeyProvider, func(), error) {
	if cfg == nil {
		return nil, nil, errors.New("tenantmove: no configuration")
	}
	guard, err := egress.New(egress.Options{
		ConnectTimeout: time.Duration(cfg.Upstream.ConnectTimeout),
		RootCAs:        cfg.Upstream.TLS.RootCAs,
		Proxy:          cfg.Upstream.Proxy.ParsedURL,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot build the key service transport: %w", err)
	}
	k := cfg.Vault.KEK
	settings := vault.ProviderSettings{Active: k.Provider, LocalKey: k.Local.Key, UnwrapKeys: k.Local.UnwrapKeys}
	if k.Transit.Configured() {
		t := k.Transit
		settings.Transit = &vault.TransitOptions{
			Transport: guard.KeyService(t.TLS.RootCAs), Address: t.URL, Namespace: t.Namespace,
			Mount: t.Mount, KeyName: t.KeyName, AuthMethod: t.Auth.Method, TokenFile: t.Auth.TokenFile,
			AppRoleMount: t.Auth.AppRole.Mount, RoleIDFile: t.Auth.AppRole.RoleIDFile, SecretIDFile: t.Auth.AppRole.SecretIDFile,
			RequestTimeout: time.Duration(t.RequestTimeout), MaxConcurrent: t.MaxConcurrentRequests, AllowExportable: t.AllowExportableKey,
			UserAgent: "pandokos/" + buildinfo.Version, Logger: slog.New(slog.DiscardHandler),
		}
	}
	p, err := vault.BuildProviders(settings)
	if err != nil {
		guard.CloseIdleConnections()
		return nil, nil, fmt.Errorf("cannot build the key provider: %w", err)
	}
	if p.Transit != nil {
		if err := p.Transit.Start(ctx); err != nil {
			guard.CloseIdleConnections()
			return nil, nil, fmt.Errorf("cannot reach the key service: %w", err)
		}
	}
	if p.Provider == nil {
		guard.CloseIdleConnections()
		return nil, nil, errors.New("the configuration holds no key-encryption key")
	}
	return p.Provider, guard.CloseIdleConnections, nil
}

// Providers is what Provider of ImportOptions needs: the key provider of the destination, to unwrap the data
// keys of a bundle before anything is written. The second result releases what was opened.
func Providers(ctx context.Context, cfg *config.Config) (vault.KeyProvider, func(), error) {
	return providersOf(ctx, cfg)
}

// Rewrap moves the data keys of a bundle from the source's key-encryption key to the destination's (section
// 5.6): each data key is unwrapped under the source's provider and wrapped under the destination's, with the
// same associated data; then every sealed credential and webhook secret of the bundle is opened in memory
// and, for a credential, its fingerprint compared. A bundle whose secrets do not open is not written. It
// needs no database. Running it again for the same destination changes nothing.
func Rewrap(ctx context.Context, o RewrapOptions) (*RewrapReport, error) {
	m, sum, err := ReadManifest(o.BundleDir)
	if err != nil {
		return nil, err
	}
	if err := m.checkInventory(); err != nil {
		return nil, err
	}
	if err := checkFiles(o.BundleDir, m); err != nil {
		return nil, err
	}
	id, err := tenant.ParseID(m.TenantID)
	if err != nil {
		return nil, errors.New("the manifest names no tenant")
	}
	to, closeTo, err := providersOf(ctx, o.To)
	if err != nil {
		return nil, fmt.Errorf("the destination configuration: %w", err)
	}
	defer closeTo()
	toVersion, err := vault.Probe(ctx, to)
	if err != nil {
		return nil, fmt.Errorf("the destination's key provider: %w", err)
	}

	keyText, err := readTable(o.BundleDir, "tenant_data_key")
	if err != nil {
		return nil, err
	}
	lines, err := rows(keyText)
	if err != nil {
		return nil, err
	}
	rep := &RewrapReport{DataKeys: len(lines)}

	if rf := m.DataKeys.RewrappedFor; rf != nil && rf.CellName == o.ToCell && rf.KEKVersion == toVersion {
		// Already done for this destination: check that it holds, change nothing.
		for _, line := range lines {
			k, err := parseDataKey(line, id)
			if err != nil {
				return nil, err
			}
			if k.kekVersion != toVersion {
				return nil, errors.New("the bundle says it was re-wrapped for this destination, but a data key is not wrapped under its key: export again")
			}
			if _, err := vault.UnwrapDataKey(ctx, to, credentialDomain, id, k.version, k.kekVersion, k.wrapped); err != nil {
				return nil, errors.New("a data key of the bundle does not unwrap with the destination's key")
			}
		}
		rep.ManifestSHA256 = sum
		return rep, nil
	}

	from, closeFrom, err := providersOf(ctx, o.From)
	if err != nil {
		return nil, fmt.Errorf("the source configuration: %w", err)
	}
	defer closeFrom()

	keys := map[int32]bundleKeys{}
	newLines := make([][]byte, 0, len(lines))
	for _, line := range lines {
		k, err := parseDataKey(line, id)
		if err != nil {
			return nil, err
		}
		version, wrapped, dk, err := vault.RewrapDataKey(ctx, from, to, credentialDomain, id, k.version, k.kekVersion, k.wrapped)
		if err != nil {
			return nil, fmt.Errorf("a data key of the bundle cannot be re-wrapped: %w", err)
		}
		wk, err := vault.UnwrapDataKey(ctx, to, webhookDomain, id, k.version, version, wrapped)
		if err != nil {
			return nil, errors.New("a re-wrapped data key does not unwrap in the webhook domain")
		}
		keys[k.version] = bundleKeys{credential: dk, webhook: wk}
		k.fields[3] = encodeField([]byte(version), false)
		k.fields[4] = encodeField(byteaText(wrapped), false)
		newLines = append(newLines, joinRow(k.fields))
	}

	checked, err := checkSecrets(o.BundleDir, keys)
	if err != nil {
		return nil, err
	}
	rep.SecretsChecked = checked

	// Nothing has been written so far. The file first, then the manifest that names its digest.
	keyFile := joinRows(newLines)
	if err := writeFileAtomic(filepath.Join(o.BundleDir, filepath.FromSlash(tableFilePath("tenant_data_key"))), keyFile); err != nil {
		return nil, err
	}
	for i := range m.Files {
		if m.Files[i].Table == "tenant_data_key" {
			m.Files[i].SHA256 = sumHex(keyFile)
		}
	}
	at := time.Now().UTC().Truncate(time.Second)
	if m.DataKeys.SourceSHA256 == "" {
		m.DataKeys.SourceSHA256 = sum
	}
	m.DataKeys.Provider = to.Name()
	m.DataKeys.KEKVersions = []string{toVersion}
	m.DataKeys.RewrappedAt = &at
	m.DataKeys.RewrappedFor = &RewrappedFor{CellName: o.ToCell, KEKVersion: toVersion}
	newSum, err := WriteManifest(o.BundleDir, m)
	if err != nil {
		return nil, err
	}
	rep.Changed, rep.ManifestSHA256 = true, newSum
	return rep, nil
}

// dataKeyRow is a row of tenant_data_key.copy with the fields the re-wrap reads.
type dataKeyRow struct {
	fields     [][]byte
	version    int32
	kekVersion string
	wrapped    []byte
}

// parseDataKey takes a row of tenant_data_key.copy apart. The positions are those of columnsTenantDataKey,
// which export and import check against the catalogue.
func parseDataKey(line []byte, id tenant.ID) (*dataKeyRow, error) {
	f := splitRow(line)
	if len(f) < len(columnsTenantDataKey) {
		return nil, errors.New("a row of tenant_data_key.copy has too few fields")
	}
	tid, null, err := decodeField(f[0])
	if err != nil || null || string(tid) != id.String() {
		return nil, errors.New("tenant_data_key.copy holds a row of another tenant")
	}
	ver, null, err := decodeField(f[2])
	if err != nil || null {
		return nil, errors.New("a data key has no version")
	}
	n, err := strconv.ParseInt(string(ver), 10, 32)
	if err != nil {
		return nil, errors.New("a data key has no version")
	}
	kek, null, err := decodeField(f[3])
	if err != nil || null {
		return nil, errors.New("a data key has no key-encryption key version")
	}
	wv, null, err := decodeField(f[4])
	if err != nil || null {
		return nil, errors.New("a data key is not wrapped")
	}
	wrapped, err := byteaOf(wv)
	if err != nil {
		return nil, errors.New("a wrapped data key is not a bytea")
	}
	return &dataKeyRow{fields: f, version: int32(n), kekVersion: string(kek), wrapped: wrapped}, nil
}

// checkSecrets opens every sealed credential and webhook secret of the bundle with the data keys, in
// memory, and compares each credential's fingerprint. It returns how many secrets opened.
func checkSecrets(dir string, keys map[int32]bundleKeys) (int, error) {
	n := 0
	open := func(version, kind string) (bundleKeys, error) {
		v, err := strconv.ParseInt(version, 10, 32)
		if err != nil {
			return bundleKeys{}, fmt.Errorf("a sealed %s has no key version", kind)
		}
		dk, ok := keys[int32(v)]
		if !ok {
			return bundleKeys{}, fmt.Errorf("a sealed %s names a data key the bundle does not hold", kind)
		}
		return dk, nil
	}

	credText, err := readTable(dir, "provider_credential")
	if err != nil {
		return 0, err
	}
	creds, err := rows(credText)
	if err != nil {
		return 0, err
	}
	for _, line := range creds {
		f := splitRow(line)
		if len(f) < len(columnsCredential) {
			return 0, errors.New("a row of provider_credential.copy has too few fields")
		}
		sealed, null, err := decodeField(f[8])
		if err != nil {
			return 0, err
		}
		if null {
			continue // revoked: no secret
		}
		raw, err := byteaOf(sealed)
		if err != nil {
			return 0, errors.New("a sealed credential is not a bytea")
		}
		credID, _, err := decodeField(f[1])
		if err != nil {
			return 0, err
		}
		kv, _, err := decodeField(f[7])
		if err != nil {
			return 0, err
		}
		ks, err := open(string(kv), "credential")
		if err != nil {
			return 0, err
		}
		plain, err := ks.credential.Open(string(credID), raw)
		if err != nil {
			return 0, errors.New("a sealed credential of the bundle does not open with its data key")
		}
		got, ferr := ks.credential.Fingerprint(plain)
		clear(plain)
		if ferr != nil {
			return 0, errors.New("a sealed credential of the bundle cannot be fingerprinted")
		}
		fp, _, err := decodeField(f[9])
		if err != nil || !bytes.Equal([]byte(got), fp) {
			return 0, errors.New("a sealed credential of the bundle does not match its fingerprint")
		}
		n++
	}

	destText, err := readTable(dir, "event_destination")
	if err != nil {
		return 0, err
	}
	dests, err := rows(destText)
	if err != nil {
		return 0, err
	}
	for _, line := range dests {
		f := splitRow(line)
		if len(f) < len(columnsDestination) {
			return 0, errors.New("a row of event_destination.copy has too few fields")
		}
		destID, _, err := decodeField(f[1])
		if err != nil {
			return 0, err
		}
		for _, pair := range [][2]int{{7, 8}, {10, 11}} { // the secret and the previous one
			sealed, null, err := decodeField(f[pair[0]])
			if err != nil {
				return 0, err
			}
			if null {
				continue
			}
			raw, err := byteaOf(sealed)
			if err != nil {
				return 0, errors.New("a sealed webhook secret is not a bytea")
			}
			kv, _, err := decodeField(f[pair[1]])
			if err != nil {
				return 0, err
			}
			ks, err := open(string(kv), "webhook secret")
			if err != nil {
				return 0, err
			}
			plain, err := ks.webhook.OpenSecret(vault.KindWebhookSecret, string(destID), raw)
			if err != nil {
				return 0, errors.New("a sealed webhook secret of the bundle does not open with its data key")
			}
			clear(plain)
			n++
		}
	}
	return n, nil
}
