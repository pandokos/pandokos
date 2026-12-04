package config

// Tenancy configures the tier of the cell (sprint 8.3, section 5.1): the one tenant it serves and its
// name. Both are read by serve, config check and tenant-move. The keys are parsed and not validated or
// used yet.
type Tenancy struct {
	PinnedTenant string `yaml:"pinned_tenant"`
	CellName     string `yaml:"cell_name"`
}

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
	}
}
