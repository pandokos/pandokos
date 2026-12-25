package config

import (
	"regexp"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

func init() { keyTable = append(keyTable, tenancyKeys()...) }

// tenancyKeys returns the keys of sprint 8.3: the pin of a cell, and sprint 8.4: the request of a client certificate.
func tenancyKeys() []keyDef {
	return []keyDef{
		def("tenancy.pinned_organization", "organization ID", "", "The one organization this cell serves, with its tenants; empty: a pool cell",
			setString(func(c *Config) *string { return &c.Tenancy.PinnedOrganization })),
		def("tenancy.cell_name", "name", "", "A name for the cell, written in the start line, in the manifest of a move and in the audit rows of a move",
			setString(func(c *Config) *string { return &c.Tenancy.CellName })),
		serveDef("listeners.inference.tls.request_client_certificate", "boolean", "false", "The inference listener asks every caller for a client certificate during the TLS handshake and does not require one; tokens bound to a certificate (RFC 8705) need it. Needs the listener's cert_file and key_file",
			setBool(func(c *Config) *bool { return &c.Listeners.Inference.TLS.RequestClientCertificate })),
		serveDef("listeners.admin.tls.request_client_certificate", "boolean", "false", "The administration listener asks every caller for a client certificate during the TLS handshake and does not require one; tokens bound to a certificate (RFC 8705) need it. Needs the listener's cert_file and key_file, tokens.enabled and tokens.admin_listener",
			setBool(func(c *Config) *bool { return &c.Listeners.Admin.TLS.RequestClientCertificate })),
	}
}

var reCellName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// validateTenancy applies the rules of section 5.1: the pin is the canonical text of a non-zero organization ID,
// and the cell name is a DNS label. No message quotes a value.
func validateTenancy(c *Config) []Problem {
	var ps []Problem
	if v := c.Tenancy.PinnedOrganization; v != "" {
		if _, err := organization.ParseID(v); err != nil {
			ps = append(ps, Problem{Key: "tenancy.pinned_organization", Message: "must be empty or the ID of an organization: a lower-case UUID with hyphens"})
		}
	}
	if v := c.Tenancy.CellName; v != "" && !reCellName.MatchString(v) {
		ps = append(ps, Problem{Key: "tenancy.cell_name", Message: "must be empty or a name of 1 to 63 characters: lower-case letters, digits and hyphens, starting and ending with a letter or digit"})
	}
	return ps
}

// Pin returns the pin the configuration describes: the zero Pin (a pool cell) when the key is empty, else the pin
// of the organization. The value is validated by Load; an invalid one reads as a pool cell only on a Config not
// made by Load.
func (c *Config) Pin() tenant.Pin {
	if id, err := organization.ParseID(c.Tenancy.PinnedOrganization); err == nil {
		return tenant.PinToOrganization(id)
	}
	return tenant.Pin{}
}
