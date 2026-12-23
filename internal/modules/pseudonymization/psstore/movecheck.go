package psstore

// The check of the sealed values of a bundle of a move: every entry opens and holds the token of its row. It is here
// because it needs the types of the vault; the module gives it to the move.

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// EntryColumns are the columns of pseudonymization_entry in the order of the table: the module's part of the move
// names them, and the check reads the fields by these positions.
var EntryColumns = []string{"tenant_id", "id", "scope_id", "kind", "label", "number", "role", "as_number", "part",
	"alias_of", "lookup", "key_version", "sealed", "created_at", "last_used_on"}

const anEntry = "a sealed value of pseudonymization"

// CheckSecrets opens, in memory, every entry of a tenant of the bundle in dir with the data keys that open gives, and
// compares the token it holds with its row. It returns how many opened. Its errors quote no value and no identifier.
// It is the module's move.Part.CheckSecrets.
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
	return len(rows), nil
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
	if _, _, ok := bound(t, canon.Normalized, plain); !ok {
		return errors.New(anEntry + " of the bundle does not hold the token of its row")
	}
	return nil
}
