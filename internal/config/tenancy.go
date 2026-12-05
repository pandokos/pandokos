package config

import (
	"regexp"

	"github.com/pandokos/pandokos/internal/tenant"
)

func init() { keyTable = append(keyTable, tenancyKeys()...) }

// tenancyKeys returns the keys of sprint 8.3: the pin of a cell and mutual TLS on the inference listener.
func tenancyKeys() []keyDef {
	return []keyDef{
		def("tenancy.pinned_tenant", "tenant ID", "", "The one tenant this cell serves; empty: a pool cell",
			setString(func(c *Config) *string { return &c.Tenancy.PinnedTenant })),
		def("tenancy.cell_name", "name", "", "A name for the cell, written in the start line, in the manifest of a move and in the audit rows of a move",
			setString(func(c *Config) *string { return &c.Tenancy.CellName })),
		serveDef("listeners.inference.tls.client_ca_file", "path", "", "PEM bundle of the certificate authorities whose client certificates the inference listener accepts; set: mutual TLS is on; needs cert_file and key_file",
			setString(func(c *Config) *string { return &c.Listeners.Inference.TLS.ClientCAFile })),
		serveDef("listeners.inference.tls.client_max_lifetime", "duration", "0", "Longest validity a client certificate may have; 0: no bound, otherwise 1m to 8760h",
			setDuration(func(c *Config) *Duration { return &c.Listeners.Inference.TLS.ClientMaxLifetime })),
		serveDef("listeners.inference.tls.request_client_certificate", "boolean", "false", "The inference listener requests a client certificate, for the tokens that are bound to one; accepted and not used yet (sprint 8.4)",
			setBool(func(c *Config) *bool { return &c.Listeners.Inference.TLS.RequestClientCertificate })),
	}
}

var reCellName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// validateTenancy applies the rules of section 5.1: the pin is the canonical text of a non-zero tenant ID and
// the cell name is a DNS label. No message quotes a value.
func validateTenancy(c *Config) []Problem {
	var ps []Problem
	if v := c.Tenancy.PinnedTenant; v != "" {
		if _, err := tenant.ParseID(v); err != nil {
			ps = append(ps, Problem{Key: "tenancy.pinned_tenant", Message: "must be empty or the ID of a tenant: a lower-case UUID with hyphens"})
		}
	}
	if v := c.Tenancy.CellName; v != "" && !reCellName.MatchString(v) {
		ps = append(ps, Problem{Key: "tenancy.cell_name", Message: "must be empty or a name of 1 to 63 characters: lower-case letters, digits and hyphens, starting and ending with a letter or digit"})
	}
	return ps
}

// Pin returns the pin the configuration describes: the zero Pin (a pool cell) when tenancy.pinned_tenant is
// empty. The value is validated by Load; an invalid one reads as a pool cell only on a Config not made by Load.
func (c *Config) Pin() tenant.Pin {
	if c.Tenancy.PinnedTenant == "" {
		return tenant.Pin{}
	}
	id, err := tenant.ParseID(c.Tenancy.PinnedTenant)
	if err != nil {
		return tenant.Pin{}
	}
	return tenant.PinTo(id)
}
