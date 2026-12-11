package vault

import (
	"errors"
	"fmt"
	"regexp"
)

// The labels of the two domains that existed before key domains. They are the only place where these
// strings are written; they never change, because values sealed under them are stored.
const (
	hkdfInfoLegacyEncryption  = "pandokos/vault/v1/credential-encryption"
	hkdfInfoLegacyFingerprint = "pandokos/vault/v1/credential-fingerprint"
	labelLegacyCredentialAAD  = "pandokos/credential/v1" //nolint:gosec // a format label, not a credential
)

// Domain is one use of a tenant's keys: a module and a purpose. A sealer and an unsealer are bound to one,
// and a value sealed in one domain opens in no other. Its zero value is not usable.
type Domain struct {
	module, purpose string
	encInfo         string // the HKDF info of the encryption subkey
	fpInfo          string // the HKDF info of the fingerprint subkey; empty when the domain has none
	aadLabel        string // the first part of the associated data of a value
}

var (
	domainName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

	// reservedModules are names whose labels belong to the formats of v0.4, so that no new label can equal one.
	reservedModules = map[string]bool{"vault": true, "credential": true, "webhook-secret": true, "dek": true}

	// legacyDomains is the table of the domains of v0.4: they keep their subkeys and labels, and are
	// separated by the associated data only.
	legacyDomains = map[[2]string]Domain{
		{"llm-gateway", "provider-credentials"}: {
			module: "llm-gateway", purpose: "provider-credentials",
			encInfo: hkdfInfoLegacyEncryption, fpInfo: hkdfInfoLegacyFingerprint, aadLabel: labelLegacyCredentialAAD,
		},
		{"kernel", "webhook-secret"}: {
			module: "kernel", purpose: "webhook-secret",
			encInfo: hkdfInfoLegacyEncryption, aadLabel: string(KindWebhookSecret),
		},
	}

	// kernelWebhookDomain is the domain of the signing secrets of event destinations.
	kernelWebhookDomain = legacyDomains[[2]string{"kernel", "webhook-secret"}]
)

// NewDomain returns the domain of a module and a purpose, both in kebab case. The label is
// "pandokos/<module>/v1/<purpose>": the encryption subkey is derived with the label followed by
// "/encryption", the fingerprint subkey with "/fingerprint", and the associated data of a value start with
// the label. The two domains of v0.4 keep the labels of their stored values.
func NewDomain(module, purpose string) (Domain, error) {
	if !domainName.MatchString(module) || !domainName.MatchString(purpose) {
		return Domain{}, errors.New("vault: a domain is a module and a purpose in kebab case")
	}
	if d, ok := legacyDomains[[2]string{module, purpose}]; ok {
		return d, nil
	}
	if reservedModules[module] {
		return Domain{}, fmt.Errorf("vault: %q is not a module name for a domain", module)
	}
	label := "pandokos/" + module + "/v1/" + purpose
	return Domain{
		module: module, purpose: purpose,
		encInfo: label + "/encryption", fpInfo: label + "/fingerprint", aadLabel: label,
	}, nil
}

// Module returns the name of the module that owns the domain.
func (d Domain) Module() string { return d.module }

// String returns "<module>/<purpose>", for logs and errors: a label is not a secret.
func (d Domain) String() string {
	if d.zero() {
		return "(no domain)"
	}
	return d.module + "/" + d.purpose
}

func (d Domain) zero() bool { return d.encInfo == "" }
