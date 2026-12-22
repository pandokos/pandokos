package connection

import "github.com/pandokos/pandokos/internal/kernel/vault"

// credentialDomain is the key domain of the credentials of connections.
var credentialDomain = func() vault.Domain {
	d, err := vault.NewDomain("credential-broker", "connection-credentials") // literal: the repository test reads it
	if err != nil {
		panic(err)
	}
	return d
}()

// CredentialDomain is the key domain the administration seals a credential in and the brokered call opens it from.
func CredentialDomain() vault.Domain { return credentialDomain }
