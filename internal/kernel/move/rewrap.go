package move

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"time"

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

// purposeSigninProvider is the purpose under which the client secret of an organization's sign-in provider is sealed.
const purposeSigninProvider = "signin-provider"

// keyRow is a row of organization_kek.copy: its fields as the file holds them, and the ones the re-wrap reads.
type keyRow struct {
	fields  Row
	version int32
	live    bool // not retired: it holds a key
	kek     string
	wrapped []byte
}

// dataKeyRow is a row of tenant_data_key.copy.
type dataKeyRow struct {
	fields  Row
	version int32
	kek     string
	wrapped []byte
}

// Rewrap makes a bundle ready for another cell (section 5.2). The data keys of the tenants and the secrets of the
// organization cross as they are, sealed under the keys of the organization; what changes is the wrapping of those
// few keys: each live version is opened with the source's keys (the installation's, or the organization's own in
// the key service), wrapped with the destination's installation provider, and relabelled with the destination's
// active version in organization_kek and in every tenant_data_key. Before anything is written every key opens again
// with the destination, every data key opens with its key, and every sealed secret of the bundle opens. It needs no
// database. Running it again for the same destination changes nothing. A manifest that does not have the digest given
// is refused before a key is opened.
func Rewrap(ctx context.Context, o RewrapOptions) (*RewrapReport, error) {
	m, sum, err := readGivenManifest(o.BundleDir, o.ManifestSHA256)
	if err != nil {
		return nil, err
	}
	if err := m.checkInventory(o.Parts); err != nil {
		return nil, err
	}
	if err := checkFiles(o.BundleDir, m); err != nil {
		return nil, err
	}
	org, err := organization.ParseID(m.OrganizationID)
	if err != nil {
		return nil, errors.New("the manifest names no organization")
	}
	to, closeTo, err := providersOf(ctx, o.To)
	if err != nil {
		return nil, fmt.Errorf("the destination configuration: %w", err)
	}
	defer closeTo()
	toVersion, err := vault.Probe(ctx, to.provider)
	if err != nil {
		return nil, fmt.Errorf("the destination's key provider: %w", err)
	}

	orgKeys, err := readKeyRows(o.BundleDir, m, org)
	if err != nil {
		return nil, err
	}
	datas, err := readDataKeys(o.BundleDir, m)
	if err != nil {
		return nil, err
	}
	rep := &RewrapReport{}
	for _, ks := range datas {
		rep.DataKeys += len(ks)
	}
	keys := vault.NewMoveKeys(org)
	defer keys.Close()

	done := m.Keys.RewrappedFor != nil && m.Keys.RewrappedFor.CellName == o.ToCell && m.Keys.RewrappedFor.KEKVersion == toVersion
	if done {
		// Already done for this destination: check that it holds, change nothing.
		for _, k := range orgKeys {
			if !k.live {
				continue
			}
			if k.kek != toVersion {
				return nil, errors.New("the bundle says it was re-wrapped for this destination, but an organization key is not wrapped under its key: export again")
			}
			if err := keys.Open(ctx, to.provider, k.archived(org)); err != nil {
				return nil, errors.New("an organization key of the bundle does not open with the destination's key")
			}
		}
		for _, ks := range datas {
			for _, d := range ks {
				if d.kek != toVersion {
					return nil, errors.New("the bundle says it was re-wrapped for this destination, but a data key is labelled with another key: export again")
				}
			}
		}
	} else {
		from, closeFrom, err := providersOf(ctx, o.From)
		if err != nil {
			return nil, fmt.Errorf("the source configuration: %w", err)
		}
		defer closeFrom()
		if m.Keys.OrganizationKeys == keysTransit && from.orgKeys == nil {
			return nil, errors.New("the organization's keys are wrapped by its own key in the key service: the source configuration must enable vault.kek.transit.organization_keys")
		}
		for _, k := range orgKeys {
			if !k.live {
				continue
			}
			version, wrapped, err := keys.Rewrap(ctx, from.provider, from.orgKeys, to.provider, k.archived(org))
			if err != nil {
				return nil, fmt.Errorf("version %d of the organization's key cannot be re-wrapped: %w", k.version, err)
			}
			k.fields[3], k.fields[4] = encodeField([]byte(version), false), encodeField(byteaText(wrapped), false)
		}
	}

	checked, err := checkSecrets(o.BundleDir, m, keys, datas, o.Parts)
	if err != nil {
		return nil, err
	}
	rep.SecretsChecked = checked
	rep.ManifestSHA256 = sum
	if done {
		return rep, nil
	}

	// Nothing has been written so far. The files first, then the manifest that names their digests.
	for _, ks := range datas {
		for _, d := range ks {
			d.fields[3] = encodeField([]byte(toVersion), false)
		}
	}
	kekFile, ok := fileOf(m.Organization.Files, "organization_kek")
	if !ok {
		return nil, errors.New("the bundle has no file of organization keys")
	}
	kekText := joinRows(keyLines(orgKeys))
	if err := writeFileAtomic(filepath.Join(o.BundleDir, filepath.FromSlash(kekFile.File)), kekText); err != nil {
		return nil, err
	}
	setDigest(m.Organization.Files, "organization_kek", sumHex(kekText))
	for i := range m.Tenants {
		t := &m.Tenants[i]
		f, ok := fileOf(t.Files, "tenant_data_key")
		if !ok {
			return nil, errors.New("the bundle has no file of data keys")
		}
		text := joinRows(dataLines(datas[t.TenantID]))
		if err := writeFileAtomic(filepath.Join(o.BundleDir, filepath.FromSlash(f.File)), text); err != nil {
			return nil, err
		}
		setDigest(t.Files, "tenant_data_key", sumHex(text))
	}
	at := time.Now().UTC().Truncate(time.Second)
	if m.Keys.SourceSHA256 == "" {
		m.Keys.SourceSHA256 = sum
	}
	m.Keys.Provider = to.provider.Name()
	m.Keys.KEKVersions = []string{toVersion}
	m.Keys.RewrappedAt = &at
	m.Keys.RewrappedFor = &RewrappedFor{CellName: o.ToCell, KEKVersion: toVersion}
	newSum, err := WriteManifest(o.BundleDir, m)
	if err != nil {
		return nil, err
	}
	rep.Changed, rep.ManifestSHA256 = true, newSum
	return rep, nil
}

func setDigest(files []File, table, digest string) {
	for i := range files {
		if files[i].Table == table {
			files[i].SHA256 = digest
		}
	}
}

func (k *keyRow) archived(org organization.ID) vault.ArchivedOrganizationKey {
	return vault.ArchivedOrganizationKey{Organization: org, Version: k.version, KEKVersion: k.kek, Wrapped: k.wrapped}
}

func keyLines(ks []*keyRow) [][]byte {
	out := make([][]byte, len(ks))
	for i, k := range ks {
		out[i] = joinRow(k.fields)
	}
	return out
}

func dataLines(ks []*dataKeyRow) [][]byte {
	out := make([][]byte, len(ks))
	for i, k := range ks {
		out[i] = joinRow(k.fields)
	}
	return out
}

// fieldText returns the decoded text of field i of a row, and whether it is NULL.
func fieldText(r Row, i int) (string, bool, error) {
	v, err := r.Field(i)
	if err != nil {
		return "", false, errCopyText
	}
	return string(v.Text), v.Null, nil
}

// readKeyRows reads organization_kek.copy of a bundle. The positions are those of columnsOrganizationKEK, which export
// and import check against the catalogue. A retired version has no key.
func readKeyRows(dir string, m *Manifest, org organization.ID) ([]*keyRow, error) {
	rs, err := m.readRows(dir, OrganizationTablePath("organization_kek"))
	if err != nil {
		return nil, err
	}
	out := make([]*keyRow, 0, len(rs))
	for _, r := range rs {
		if r.Len() < len(columnsOrganizationKEK) {
			return nil, errors.New("a row of organization_kek.copy has too few fields")
		}
		id, _, err := fieldText(r, 0)
		if err != nil {
			return nil, err
		}
		if id != org.String() {
			return nil, errors.New("organization_kek.copy holds a row of another organization")
		}
		ver, null, err := fieldText(r, 1)
		n, perr := strconv.ParseInt(ver, 10, 32)
		if err != nil || null || perr != nil || n < 1 {
			return nil, errors.New("organization_kek.copy holds a row with no version")
		}
		state, _, err := fieldText(r, 2)
		if err != nil {
			return nil, err
		}
		k := &keyRow{fields: r, version: int32(n), live: state != "retired"}
		if k.live {
			var wrapped Value
			if k.kek, _, err = fieldText(r, 3); err != nil {
				return nil, err
			}
			if wrapped, err = r.Field(4); err != nil || wrapped.Null {
				return nil, errors.New("a live version of an organization key has no wrapped key")
			}
			if k.wrapped, err = wrapped.Bytea(); err != nil {
				return nil, errors.New("a wrapped organization key is not a bytea")
			}
		}
		out = append(out, k)
	}
	return out, nil
}

// readDataKeys reads tenant_data_key.copy of every tenant of a bundle, by tenant ID. A data key that is not in the organization
// form is refused: the export refuses them, and a bundle that has one is not trusted.
func readDataKeys(dir string, m *Manifest) (map[string][]*dataKeyRow, error) {
	out := map[string][]*dataKeyRow{}
	for _, t := range m.Tenants {
		rs, err := m.readRows(dir, TenantTablePath(t.TenantID, "tenant_data_key"))
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			if r.Len() < len(columnsTenantDataKey) {
				return nil, errors.New("a row of tenant_data_key.copy has too few fields")
			}
			id, _, err := fieldText(r, 0)
			if err != nil {
				return nil, err
			}
			if id != t.TenantID {
				return nil, errors.New("tenant_data_key.copy holds a row of another tenant")
			}
			ver, null, err := fieldText(r, 2)
			n, perr := strconv.ParseInt(ver, 10, 32)
			if err != nil || null || perr != nil || n < 1 {
				return nil, errors.New("a data key has no version")
			}
			d := &dataKeyRow{fields: r, version: int32(n)}
			if d.kek, null, err = fieldText(r, 3); err != nil || null {
				return nil, errors.New("a data key has no key-encryption key version")
			}
			wrapped, err := r.Field(4)
			if err != nil || wrapped.Null {
				return nil, errors.New("a data key is not wrapped")
			}
			if d.wrapped, err = wrapped.Bytea(); err != nil {
				return nil, errors.New("a wrapped data key is not a bytea")
			}
			if !vault.IsOrganizationForm(d.wrapped) {
				return nil, errors.New("a data key of the bundle is not in the organization form: complete the upgrade at the source and export again")
			}
			out[t.TenantID] = append(out[t.TenantID], d)
		}
	}
	return out, nil
}

// checkSecrets opens, in memory, every data key of the bundle with the organization's keys and every sealed secret with
// its data key or its key: the parts' own through their CheckSecrets and the signing secrets of the event destinations
// per tenant, the secrets of the organization's webhook and of its sign-in provider. It returns how many secrets opened.
func checkSecrets(dir string, m *Manifest, keys *vault.MoveKeys, datas map[string][]*dataKeyRow, parts []Part) (int, error) {
	n := 0
	for _, t := range m.Tenants {
		id, err := tenant.ParseID(t.TenantID)
		if err != nil {
			return 0, errors.New("the manifest names a tenant that is not one")
		}
		opener := newDataKeyOpener(keys, id, datas[t.TenantID])
		if err := opener.openAll(); err != nil {
			return 0, err
		}
		for _, p := range parts {
			if p.CheckSecrets == nil {
				continue
			}
			owned := func(d vault.Domain, version string) (*vault.DataKey, error) {
				if d.Module() != p.Owner {
					return nil, errForeignDomain
				}
				return opener.open(d, version)
			}
			c, err := p.CheckSecrets(dir, t.TenantID, owned)
			if err != nil {
				return 0, err
			}
			n += c
		}
		c, err := checkDestinations(dir, t.TenantID, opener)
		if err != nil {
			return 0, err
		}
		n += c
	}
	for _, s := range organizationSecrets {
		c, err := checkOrganizationSecrets(dir, s.table, s.positions, s.purpose, keys)
		if err != nil {
			return 0, err
		}
		n += c
	}
	return n, nil
}

// organizationSecrets are the sealed secrets the organization owns: the files that hold them, the positions of a secret and
// of its key version in a row, and the purpose they are sealed for: a constant, or for the secrets that modules own
// the purpose and the record of the row.
var organizationSecrets = []struct {
	table     string
	positions [][2]int
	purpose   func(Row) (string, error)
}{
	{"organization_event_webhook", [][2]int{{3, 4}, {6, 7}}, fixedPurpose(vault.PurposeEventWebhook)},
	{"organization_signin_provider", [][2]int{{4, 5}}, fixedPurpose(purposeSigninProvider)},
	{"organization_secret", [][2]int{{3, 4}}, recordPurposeOf},
}

func fixedPurpose(purpose string) func(Row) (string, error) {
	return func(Row) (string, error) { return purpose, nil }
}

// recordPurposeOf is the purpose of a row of organization_secret: its purpose column and its identifier.
func recordPurposeOf(r Row) (string, error) {
	id, nullID, err := fieldText(r, columnOrganizationSecretID)
	purpose, nullPurpose, perr := fieldText(r, columnOrganizationSecretPurpose)
	if err != nil || perr != nil || nullID || nullPurpose {
		return "", errors.New("a row of organization_secret.copy has no record or no purpose")
	}
	return purpose + "#" + id, nil
}

// checkOrganizationSecrets opens the secrets of an organization's file, at the positions given.
func checkOrganizationSecrets(dir, table string, secrets [][2]int, purposeOf func(Row) (string, error), keys *vault.MoveKeys) (int, error) {
	rs, err := ReadRows(dir, OrganizationTablePath(table))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rs {
		for _, s := range secrets {
			if r.Len() <= s[1] {
				return 0, fmt.Errorf("a row of %s.copy has too few fields", table)
			}
			sealed, err := r.Field(s[0])
			if err != nil {
				return 0, errCopyText
			}
			if sealed.Null {
				continue
			}
			raw, err := sealed.Bytea()
			if err != nil {
				return 0, fmt.Errorf("a sealed secret of %s is not a bytea", table)
			}
			kv, null, err := fieldText(r, s[1])
			v, perr := strconv.ParseInt(kv, 10, 32)
			if err != nil || null || perr != nil {
				return 0, fmt.Errorf("a sealed secret of %s has no key version", table)
			}
			purpose, err := purposeOf(r)
			if err != nil {
				return 0, err
			}
			if err := keys.CheckSecret(purpose, int32(v), raw); err != nil {
				return 0, fmt.Errorf("a sealed secret of %s does not open with the organization's key", table)
			}
			n++
		}
	}
	return n, nil
}

// dataKeyOpener opens the data keys of one tenant, in the domain a part asks for, by their version.
type dataKeyOpener struct {
	keys  *vault.MoveKeys
	id    tenant.ID
	wraps map[int32][]byte
	cache map[domainVersion]*vault.DataKey
}

type domainVersion struct {
	d       vault.Domain
	version int32
}

func newDataKeyOpener(keys *vault.MoveKeys, id tenant.ID, ds []*dataKeyRow) *dataKeyOpener {
	o := &dataKeyOpener{keys: keys, id: id, wraps: map[int32][]byte{}, cache: map[domainVersion]*vault.DataKey{}}
	for _, d := range ds {
		o.wraps[d.version] = d.wrapped
	}
	return o
}

// openAll proves that every data key of the tenant opens with the organization's keys.
func (o *dataKeyOpener) openAll() error {
	for version := range o.wraps {
		if _, err := o.open(webhookDomain, strconv.Itoa(int(version))); err != nil {
			return errors.New("a data key of the bundle does not open with the organization's keys")
		}
	}
	return nil
}

func (o *dataKeyOpener) open(d vault.Domain, version string) (*vault.DataKey, error) {
	v, err := strconv.ParseInt(version, 10, 32)
	if err != nil {
		return nil, errNoKeyVersion
	}
	wrapped, ok := o.wraps[int32(v)]
	if !ok {
		return nil, errUnknownKey
	}
	if dk, ok := o.cache[domainVersion{d, int32(v)}]; ok {
		return dk, nil
	}
	dk, err := o.keys.DataKey(d, o.id, int32(v), wrapped)
	if err != nil {
		return nil, errors.New("has a data key that does not open in its domain")
	}
	o.cache[domainVersion{d, int32(v)}] = dk
	return dk, nil
}

// checkDestinations opens the signing secrets of the event destinations of a tenant with its data keys.
func checkDestinations(dir, tenantID string, o *dataKeyOpener) (int, error) {
	rs, err := ReadRows(dir, TenantTablePath(tenantID, "event_destination"))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rs {
		if r.Len() < len(columnsDestination) {
			return 0, errors.New("a row of event_destination.copy has too few fields")
		}
		destID, _, err := fieldText(r, 1)
		if err != nil {
			return 0, err
		}
		for _, pair := range [][2]int{{7, 8}, {10, 11}} { // the secret and the previous one
			sealed, err := r.Field(pair[0])
			if err != nil {
				return 0, errCopyText
			}
			if sealed.Null {
				continue
			}
			raw, err := sealed.Bytea()
			if err != nil {
				return 0, errors.New("a sealed webhook secret is not a bytea")
			}
			kv, _, err := fieldText(r, pair[1])
			if err != nil {
				return 0, err
			}
			dk, err := o.open(webhookDomain, kv)
			if err != nil {
				return 0, fmt.Errorf("a sealed webhook secret %w", err)
			}
			plain, err := dk.OpenSecret(vault.KindWebhookSecret, destID, raw)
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
