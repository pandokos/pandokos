package psstore

// The check of the sealed values of a bundle of a move: every entry opens and holds the token of its row, and the
// content of every policy opens and is one. It is here
// because it needs the types of the vault; the module gives it to the move.

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// EntryColumns are the columns of pseudonymization_entry in the order of the table: the module's part of the move
// names them, and the check reads the fields by these positions.
var EntryColumns = []string{"tenant_id", "id", "scope_id", "kind", "label", "number", "role", "as_number", "part",
	"alias_of", "lookup", "key_version", "sealed", "created_at", "last_used_on"}

// PolicyColumns are those of pseudonymization_policy, for the same use.
var PolicyColumns = []string{"tenant_id", "id", "name", "description", "is_default", "kinds", "ordinary_words", "labels",
	"unreadable", "exempt_models", "patterns", "terms", "allowed", "key_version", "sealed", "content_lost", "version",
	"created_at", "updated_at", "analyse", "scope_required"}

// SettingsColumns are those of pseudonymization_settings, for the same use.
var SettingsColumns = []string{"tenant_id", "default_restore", "default_similar_words", "unused_retention_days", "scopes",
	"name_key_version", "updated_at", "export_enabled", "export_endpoint", "export_headers", "export_headers_key_version",
	"language", "country"}

const (
	someHeaders = "the headers of a text export"
	anEntry     = "a sealed value of pseudonymization"
	aContent    = "the content of a policy of pseudonymization"
)

// CheckSecrets opens, in memory, every entry and every content of a policy of a tenant of the bundle in dir with the
// data keys that open gives, compares the token of an entry with its row and reads a content. It returns how many
// opened. Its errors quote no value and no identifier. It is the module's move.Part.CheckSecrets.
func CheckSecrets(dir, tenantID string, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (int, error) {
	rows, err := move.ReadRows(dir, move.TenantTablePath(tenantID, "pseudonymization_entry"))
	if err != nil {
		return 0, err
	}
	d, err := domain()
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		if err := checkEntry(r, d, open); err != nil {
			return 0, err
		}
	}
	// That a bundle has the file of every table is what the move verifies against its manifest: here a table with no
	// file has no row to open.
	policies, err := move.ReadRows(dir, move.TenantTablePath(tenantID, "pseudonymization_policy"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	opened := len(rows)
	for _, r := range policies {
		sealed, err := checkContent(r, d, open)
		if err != nil {
			return 0, err
		}
		if sealed {
			opened++
		}
	}
	n, err := checkHeaderRows(dir, tenantID, open)
	if err != nil {
		return 0, err
	}
	return opened + n, nil
}

// checkHeaderRows opens the sealed headers of the text export of a tenant of the bundle and reads them.
func checkHeaderRows(dir, tenantID string, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (int, error) {
	rows, err := move.ReadRows(dir, move.TenantTablePath(tenantID, "pseudonymization_settings"))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	d, err := headersDomain()
	if err != nil {
		return 0, err
	}
	opened := 0
	for _, r := range rows {
		if r.Len() < len(SettingsColumns) {
			return 0, errors.New("a row of pseudonymization_settings.copy has too few fields")
		}
		field := func(name string) (move.Value, error) { return r.Field(slices.Index(SettingsColumns, name)) }
		sealed, err := field("export_headers")
		if err != nil {
			return 0, errors.New(someHeaders + " of the bundle cannot be read")
		}
		if sealed.Null {
			continue
		}
		raw, err := sealed.Bytea()
		if err != nil {
			return 0, errors.New(someHeaders + " of the bundle are not a bytea")
		}
		version, err := field("export_headers_key_version")
		if err != nil || version.Null {
			return 0, errors.New(someHeaders + " of the bundle have no key version")
		}
		dk, err := open(d, string(version.Text))
		if err != nil {
			return 0, fmt.Errorf("%s %w", someHeaders, err)
		}
		plain, err := dk.Open(tenantID, raw)
		if err != nil {
			return 0, errors.New(someHeaders + " of the bundle do not open with their data key")
		}
		clear(plain)
		opened++
	}
	return opened, nil
}

// checkContent opens the content of a row of a policy, when it has one.
func checkContent(r move.Row, d vault.Domain, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (bool, error) {
	if r.Len() < len(PolicyColumns) {
		return false, errors.New("a row of pseudonymization_policy.copy has too few fields")
	}
	fields := map[string]move.Value{}
	for _, name := range []string{"id", "key_version", "sealed"} {
		v, err := r.Field(slices.Index(PolicyColumns, name))
		if err != nil || v.Null && name == "id" {
			return false, errors.New(aContent + " of the bundle is incomplete or cannot be read")
		}
		fields[name] = v
	}
	if fields["sealed"].Null {
		return false, nil
	}
	sealed, err := fields["sealed"].Bytea()
	if err != nil {
		return false, errors.New(aContent + " of the bundle is not a bytea")
	}
	dk, err := open(d, string(fields["key_version"].Text))
	if err != nil {
		return false, fmt.Errorf("%s %w", aContent, err)
	}
	plain, err := dk.Open(string(fields["id"].Text), sealed)
	if err != nil {
		return false, errors.New(aContent + " of the bundle does not open with its data key")
	}
	defer clear(plain)
	if _, err := policy.Decode(plain); err != nil {
		return false, errors.New(aContent + " of the bundle is not a content")
	}
	return true, nil
}

func checkEntry(r move.Row, d vault.Domain, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) error {
	if r.Len() < len(EntryColumns) {
		return errors.New("a row of pseudonymization_entry.copy has too few fields")
	}
	fields := map[string]move.Value{}
	for _, name := range []string{"id", "kind", "label", "number", "as_number", "part", "key_version", "sealed"} {
		v, err := r.Field(slices.Index(EntryColumns, name))
		if err != nil || v.Null {
			return errors.New(anEntry + " of the bundle is incomplete or cannot be read")
		}
		fields[name] = v
	}
	number, err := strconv.Atoi(string(fields["number"].Text))
	if err != nil {
		return errors.New(anEntry + " of the bundle has no readable number")
	}
	sealed, err := fields["sealed"].Bytea()
	if err != nil {
		return errors.New(anEntry + " of the bundle is not a bytea")
	}
	dk, err := open(d, string(fields["key_version"].Text))
	if err != nil {
		return fmt.Errorf("%s %w", anEntry, err)
	}
	plain, err := dk.Open(string(fields["id"].Text), sealed)
	if err != nil {
		return errors.New(anEntry + " of the bundle does not open with its data key")
	}
	defer clear(plain)
	t := rowToken{kind: string(fields["kind"].Text), label: string(fields["label"].Text), number: number,
		asNumber: string(fields["as_number"].Text) == "t", part: string(fields["part"].Text) == "t"}
	if _, _, _, ok := bound(t, canon.Normalized, plain); !ok {
		return errors.New(anEntry + " of the bundle does not hold the token of its row")
	}
	return nil
}
