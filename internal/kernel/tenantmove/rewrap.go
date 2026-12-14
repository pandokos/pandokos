package tenantmove

import (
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
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// webhookDomain is the key domain of the signing secrets of event destinations, a kernel table of a bundle.
var webhookDomain = func() vault.Domain {
	d, err := vault.NewDomain("kernel", "webhook-secret")
	if err != nil {
		panic(err)
	}
	return d
}()

// bundleKey is one data key version of a bundle as the destination wraps it: the key-encryption key version and
// the wrapped bytes, from which the data key is opened in the domain a part asks for.
type bundleKey struct {
	kekVersion string
	wrapped    []byte
}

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
	if err := m.checkInventory(o.Parts); err != nil {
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
			if _, err := vault.UnwrapDataKey(ctx, to, webhookDomain, id, k.version, k.kekVersion, k.wrapped); err != nil {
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

	archive, err := readOrganizationKEKs(o.BundleDir, m)
	if err != nil {
		return nil, err
	}
	keys := map[int32]bundleKey{}
	newLines := make([][]byte, 0, len(lines))
	for _, line := range lines {
		k, err := parseDataKey(line, id)
		if err != nil {
			return nil, err
		}
		version, wrapped, _, err := vault.RewrapDataKey(ctx, from, archive, to, webhookDomain, id, k.version, k.kekVersion, k.wrapped)
		if err != nil {
			return nil, fmt.Errorf("a data key of the bundle cannot be re-wrapped: %w", err)
		}
		keys[k.version] = bundleKey{kekVersion: version, wrapped: wrapped}
		k.fields[3] = encodeField([]byte(version), false)
		k.fields[4] = encodeField(byteaText(wrapped), false)
		newLines = append(newLines, joinRow(k.fields))
	}

	checked, err := checkSecrets(ctx, o.BundleDir, to, id, keys, o.Parts)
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

// readOrganizationKEKs reads the keys of the tenant's organization that the bundle carries (none for a manifest of
// version 1), wrapped by the source's installation key, which the --from configuration holds. A retired version
// has no key and is left out: no data key is wrapped by it.
func readOrganizationKEKs(dir string, m *Manifest) ([]vault.ArchivedOrganizationKey, error) {
	if _, ok := m.file(organizationKEKTable); !ok {
		return nil, nil
	}
	text, err := readTable(dir, organizationKEKTable)
	if err != nil {
		return nil, err
	}
	lines, err := rows(text)
	if err != nil {
		return nil, err
	}
	var out []vault.ArchivedOrganizationKey
	for _, line := range lines {
		f := splitRow(line)
		if len(f) < len(columnsOrganizationKEK) {
			return nil, errors.New("a row of organization_kek.copy has too few fields")
		}
		var vals [5][]byte
		for i := range vals {
			v, null, err := decodeField(f[i])
			if err != nil {
				return nil, errors.New("a row of organization_kek.copy is not valid")
			}
			if null {
				v = nil
			}
			vals[i] = v
		}
		org, err := organization.ParseID(string(vals[0]))
		if err != nil {
			return nil, errors.New("organization_kek.copy holds a row with no organization")
		}
		version, err := strconv.ParseInt(string(vals[1]), 10, 32)
		if err != nil {
			return nil, errors.New("organization_kek.copy holds a row with no version")
		}
		if vals[4] == nil { // retired
			continue
		}
		wrapped, err := byteaOf(vals[4])
		if err != nil {
			return nil, errors.New("a wrapped organization key is not a bytea")
		}
		out = append(out, vault.ArchivedOrganizationKey{Organization: org, Version: int32(version), KEKVersion: string(vals[3]), Wrapped: wrapped})
	}
	return out, nil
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

// checkSecrets opens every sealed secret of the bundle with the data keys, in memory: the parts' own through
// their CheckSecrets, and the signing secrets of the event destinations here. It returns how many secrets
// opened. A data key is opened from its wrapped bytes under the destination's provider, once for each domain
// that asks for it.
func checkSecrets(ctx context.Context, dir string, to vault.KeyProvider, id tenant.ID, keys map[int32]bundleKey, parts []Part) (int, error) {
	type cacheKey struct {
		d       vault.Domain
		version int32
	}
	cache := map[cacheKey]*vault.DataKey{}
	open := func(d vault.Domain, version string) (*vault.DataKey, error) {
		v, err := strconv.ParseInt(version, 10, 32)
		if err != nil {
			return nil, errNoKeyVersion
		}
		bk, ok := keys[int32(v)]
		if !ok {
			return nil, errUnknownKey
		}
		if dk, ok := cache[cacheKey{d, int32(v)}]; ok {
			return dk, nil
		}
		dk, err := vault.UnwrapDataKey(ctx, to, d, id, int32(v), bk.kekVersion, bk.wrapped)
		if err != nil {
			return nil, errors.New("has a data key that does not unwrap in its domain")
		}
		cache[cacheKey{d, int32(v)}] = dk
		return dk, nil
	}

	n := 0
	for _, p := range parts {
		if p.CheckSecrets == nil {
			continue
		}
		owned := func(d vault.Domain, version string) (*vault.DataKey, error) {
			if d.Module() != p.Owner {
				return nil, errForeignDomain
			}
			return open(d, version)
		}
		c, err := p.CheckSecrets(dir, owned)
		if err != nil {
			return 0, err
		}
		n += c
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
			dk, err := open(webhookDomain, string(kv))
			if err != nil {
				return 0, fmt.Errorf("a sealed webhook secret %w", err)
			}
			plain, err := dk.OpenSecret(vault.KindWebhookSecret, string(destID), raw)
			if err != nil {
				return 0, errors.New("a sealed webhook secret of the bundle does not open with its data key")
			}
			clear(plain)
			n++
		}
	}
	return n, nil
}

// The refusals of the callback of CheckSecrets: a part says what the secret is that has them ("a sealed
// credential " and the text).
var (
	errNoKeyVersion = errors.New("has no key version")
	errUnknownKey   = errors.New("names a data key the bundle does not hold")
	// errForeignDomain: a part opens in the domains of its own module only.
	errForeignDomain = errors.New("asks for a key domain that is not the domain of its owner")
)
