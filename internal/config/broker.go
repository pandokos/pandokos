package config

import (
	"net/netip"
	"strconv"
)

// CredentialBroker configures the module credential-broker (ADR 0098). Only serve reads and validates these
// settings.
type CredentialBroker struct {
	// Networks are the CIDR prefixes as configured; Load rewrites each to its masked form.
	Networks []string `yaml:"private_networks"`
	// PrivateNetworks are the parsed Networks, filled by Load: the networks that a connection marked private
	// may reach.
	PrivateNetworks []netip.Prefix `yaml:"-"`
	// Call is the entry of brokered calls on the data plane.
	Call CredentialBrokerCall `yaml:"call"`
}

// CredentialBrokerCall configures the brokered call.
type CredentialBrokerCall struct{}

func brokerKeys() []keyDef {
	return []keyDef{
		serveDef("credential-broker.private_networks", "list", "", "Deprecated: provisional and discouraged, one rule for every tenant. CIDR prefixes, separated by commas in the environment, of the networks that connections marked private may reach; empty means none",
			func(c *Config, v string) error { c.CredentialBroker.Networks = listValue(v); return nil }),
	}
}

func validateBroker(c *Config) []Problem {
	b := &c.CredentialBroker
	b.PrivateNetworks = make([]netip.Prefix, 0, len(b.Networks))
	for i, entry := range b.Networks {
		p, err := netip.ParsePrefix(entry)
		if err != nil {
			return []Problem{{Key: "credential-broker.private_networks", Message: "entry " + strconv.Itoa(i+1) + " must be a CIDR prefix such as 10.0.0.0/8"}}
		}
		p = p.Masked()
		b.Networks[i] = p.String()
		b.PrivateNetworks = append(b.PrivateNetworks, p)
	}
	return nil
}

// brokerWarnings is the deprecation of the list of private networks, discouraged from the start.
func brokerWarnings(c *Config) []Warning {
	if len(c.CredentialBroker.Networks) == 0 {
		return nil
	}
	return []Warning{{Key: "credential-broker.private_networks", Message: "deprecated: one list opens a private network to the connections of every tenant; the key is provisional and may be replaced in a later release"}}
}
