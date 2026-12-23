package credentialbroker

// The check of the module's sealed values in a bundle of a move: every stored credential and token opens.

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// The columns of the tables that hold sealed values, in the order of the catalogue: the export and the import refuse
// a cell whose tables differ, and the check below reads the fields by these positions.
var (
	columnsCredential = []string{"tenant_id", "id", "connection_id", "key_version", "sealed", "fingerprint", "hint", "created_at"}
	columnsGrant      = []string{"tenant_id", "connection_id", "settings_version", "key_version", "access_id", "access_sealed",
		"access_obtained_at", "access_expires_at", "scope", "failure", "failed_at", "failures", "retry_at", "lease_token", "lease_until",
		"updated_at", "application_version", "refresh_id", "refresh_sealed", "consented_at"}
)

var (
	credentialID          = columnAt(columnsCredential, "id")
	credentialKeyVersion  = columnAt(columnsCredential, "key_version")
	credentialSealed      = columnAt(columnsCredential, "sealed")
	credentialFingerprint = columnAt(columnsCredential, "fingerprint")

	grantKeyVersion = columnAt(columnsGrant, "key_version")
	// grantTokens are the positions of the identifier and of the sealed value of each token of a grant.
	grantTokens = [][2]int{
		{columnAt(columnsGrant, "access_id"), columnAt(columnsGrant, "access_sealed")},
		{columnAt(columnsGrant, "refresh_id"), columnAt(columnsGrant, "refresh_sealed")},
	}
)

// columnAt is the position of a column in a list; it panics when the list lacks it, so that a renamed column fails
// at the start of the program and not in the middle of a move.
func columnAt(columns []string, name string) int {
	i := slices.Index(columns, name)
	if i < 0 {
		panic("credential-broker: no column " + name + " in the columns of the move")
	}
	return i
}

const (
	aCredential = "a sealed credential of a connection" //nolint:gosec // a kind of value in an error, not a credential
	aToken      = "a sealed token of a connection"
)

// checkSecrets opens, in memory, every sealed credential and token of a tenant of the bundle in dir with the data keys
// that open gives, and compares the fingerprint of each credential. It returns how many values opened. Its errors say
// which kind of value failed and never quote a value, a name or an identifier.
func checkSecrets(dir, tenantID string, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (int, error) {
	credentials, err := rowsOf(dir, tenantID, "connection_credential", columnsCredential)
	if err != nil {
		return 0, err
	}
	grants, err := rowsOf(dir, tenantID, "connection_grant", columnsGrant)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range credentials {
		if err := checkCredential(r, open); err != nil {
			return 0, err
		}
		n++
	}
	for _, r := range grants {
		for _, token := range grantTokens {
			opened, err := checkToken(r, token[0], token[1], open)
			if err != nil {
				return 0, err
			}
			if opened {
				n++
			}
		}
	}
	return n, nil
}

// rowsOf reads the rows of a table of the tenant in the bundle, each with every column.
func rowsOf(dir, tenantID, table string, columns []string) ([]move.Row, error) {
	rows, err := move.ReadRows(dir, move.TenantTablePath(tenantID, table))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Len() < len(columns) {
			return nil, errors.New("a row of " + table + ".copy has too few fields")
		}
	}
	return rows, nil
}

func checkCredential(r move.Row, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) error {
	fingerprint, err := r.Field(credentialFingerprint)
	if err != nil || fingerprint.Null {
		return errors.New(aCredential + " of the bundle has no readable fingerprint")
	}
	dk, plain, err := openField(r, aCredential, credentialKeyVersion, credentialID, credentialSealed, open)
	if err != nil {
		return err
	}
	got, ferr := dk.Fingerprint(plain)
	clear(plain)
	if ferr != nil {
		return errors.New(aCredential + " of the bundle cannot be fingerprinted")
	}
	if !bytes.Equal([]byte(got), fingerprint.Text) {
		return errors.New(aCredential + " of the bundle does not match its fingerprint")
	}
	return nil
}

// checkToken opens one token of a grant; a grant that does not hold it has neither its identifier nor its value.
func checkToken(r move.Row, idAt, sealedAt int, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (bool, error) {
	id, err := r.Field(idAt)
	if err != nil {
		return false, errors.New(aToken + " of the bundle cannot be read")
	}
	sealed, err := r.Field(sealedAt)
	if err != nil {
		return false, errors.New(aToken + " of the bundle cannot be read")
	}
	if id.Null && sealed.Null {
		return false, nil
	}
	_, plain, err := openField(r, aToken, grantKeyVersion, idAt, sealedAt, open)
	if err != nil {
		return false, err
	}
	clear(plain)
	return true, nil
}

// openField opens the sealed value of a row under the record that names it, with the data key of the row's version.
// The caller clears the plaintext.
func openField(r move.Row, what string, versionAt, idAt, sealedAt int,
	open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (*vault.DataKey, []byte, error) {
	var fields [3]move.Value
	for i, at := range []int{versionAt, idAt, sealedAt} {
		v, err := r.Field(at)
		if err != nil || v.Null {
			return nil, nil, errors.New(what + " of the bundle is incomplete or cannot be read")
		}
		fields[i] = v
	}
	raw, err := fields[2].Bytea()
	if err != nil {
		return nil, nil, errors.New(what + " of the bundle is not a bytea")
	}
	dk, err := open(connection.CredentialDomain(), string(fields[0].Text))
	if err != nil {
		return nil, nil, fmt.Errorf("%s %w", what, err)
	}
	plain, err := dk.Open(string(fields[1].Text), raw)
	if err != nil {
		return nil, nil, errors.New(what + " of the bundle does not open with its data key")
	}
	return dk, plain, nil
}
