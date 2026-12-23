package config

import (
	"net/netip"
	"strconv"
	"time"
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
	// OAuth configures the renewal of credentials.
	OAuth CredentialBrokerOAuth `yaml:"oauth"`
}

// CredentialBrokerOAuth configures the OAuth grant of a connection.
type CredentialBrokerOAuth struct {
	TokenTimeout Duration `yaml:"token_timeout"` // one token request
	// PublicOrigin is the origin at which browsers reach the data plane; the address of the return of a consent is
	// built from it.
	PublicOrigin string `yaml:"public_origin"`
}

// RedirectURI is the address of the return of a consent at this installation, empty without a public origin.
func (c CredentialBroker) RedirectURI() string {
	if c.OAuth.PublicOrigin == "" {
		return ""
	}
	return c.OAuth.PublicOrigin + brokerCallbackPath
}

// brokerCallbackPath is the path of the return of a consent on the data plane.
const brokerCallbackPath = "/-/oauth/callback"

// CredentialBrokerCall configures the brokered call.
type CredentialBrokerCall struct {
	Enabled             bool     `yaml:"enabled"`
	Timeout             Duration `yaml:"timeout"`      // to the headers of the answer of the external API
	MaxDuration         Duration `yaml:"max_duration"` // the whole call
	MaxRequestBodyBytes int64    `yaml:"max_request_body_bytes"`
	MaxConcurrent       int      `yaml:"max_concurrent"` // calls in flight in one instance
	// MaxConcurrentPerTenant is the share of one tenant in MaxConcurrent; a larger value counts as MaxConcurrent.
	MaxConcurrentPerTenant int `yaml:"max_concurrent_per_tenant"`
	// RecordRetention is how long the worker keeps the records of calls.
	RecordRetention Duration `yaml:"record_retention"`
}

func defaultBrokerCall() CredentialBrokerCall {
	return CredentialBrokerCall{Timeout: Duration(time.Minute), MaxDuration: Duration(5 * time.Minute),
		MaxRequestBodyBytes: 10 << 20, MaxConcurrent: 128, MaxConcurrentPerTenant: 32, RecordRetention: Duration(2160 * time.Hour)}
}

func defaultBrokerOAuth() CredentialBrokerOAuth {
	return CredentialBrokerOAuth{TokenTimeout: Duration(10 * time.Second)}
}

func brokerKeys() []keyDef {
	return []keyDef{
		serveDef("credential-broker.private_networks", "list", "", "Deprecated: provisional and discouraged, one rule for every tenant. CIDR prefixes, separated by commas in the environment, of the networks that connections marked private may reach; empty means none",
			func(c *Config, v string) error { c.CredentialBroker.Networks = listValue(v); return nil }),
		serveDef("credential-broker.call.enabled", "boolean", "false", "Serve brokered calls under /-/ on the inference listener of the gateway role; with upstream.proxy.url set, the proxy must refuse internal destinations, because the egress guard cannot check the address the proxy connects to",
			setBool(func(c *Config) *bool { return &c.CredentialBroker.Call.Enabled })),
		serveDef("credential-broker.call.timeout", "duration", "60s", "Time allowed to the external API of a brokered call to send the headers of its answer; 1s to 10m",
			setDuration(func(c *Config) *Duration { return &c.CredentialBroker.Call.Timeout })),
		serveDef("credential-broker.call.max_duration", "duration", "5m", "Longest life of a brokered call; 1s to 1h, not below credential-broker.call.timeout",
			setDuration(func(c *Config) *Duration { return &c.CredentialBroker.Call.MaxDuration })),
		serveDef("credential-broker.call.max_request_body_bytes", "integer", "10485760", "Larger bodies of a brokered call get 413 request_too_large; 1 to 1073741824",
			func(c *Config, v string) error {
				n, err := parseInt64(v)
				if err != nil {
					return err
				}
				c.CredentialBroker.Call.MaxRequestBodyBytes = n
				return nil
			}),
		serveDef("credential-broker.call.max_concurrent", "integer", "128", "Brokered calls in flight in one instance, above which a call gets 503; 1 to 10000",
			setInt(func(c *Config) *int { return &c.CredentialBroker.Call.MaxConcurrent })),
		serveDef("credential-broker.call.max_concurrent_per_tenant", "integer", "32", "Brokered calls of one tenant in flight in one instance, above which a call of that tenant gets 503; 1 to 10000, and never more than credential-broker.call.max_concurrent, which a larger value counts as",
			setInt(func(c *Config) *int { return &c.CredentialBroker.Call.MaxConcurrentPerTenant })),
		serveDef("credential-broker.call.record_retention", "duration", "2160h", "How long the records of brokered calls are kept, after which the worker removes them; 24h to 87600h, whole hours",
			setDuration(func(c *Config) *Duration { return &c.CredentialBroker.Call.RecordRetention })),
		serveDef("credential-broker.oauth.token_timeout", "duration", "10s", "Time allowed to one token request of a connection whose credential is renewed; 1s to 60s",
			setDuration(func(c *Config) *Duration { return &c.CredentialBroker.OAuth.TokenTimeout })),
		serveDef("credential-broker.oauth.public_origin", "URL", "", "Origin at which browsers reach the data plane, https://host[:port], or http:// with a loopback host; the address of the return of a consent, registered at providers, is made of it; empty means no consent can be started",
			func(c *Config, v string) error { c.CredentialBroker.OAuth.PublicOrigin = v; return nil }),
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
	ps := validateBrokerCall(&b.Call)
	if o := b.OAuth.PublicOrigin; o != "" {
		if problem := checkPublicOrigin(o); problem != "" {
			ps = append(ps, Problem{Key: "credential-broker.oauth.public_origin", Message: problem})
		}
	}
	if d := time.Duration(b.OAuth.TokenTimeout); d < time.Second || d > time.Minute {
		ps = append(ps, Problem{Key: "credential-broker.oauth.token_timeout", Message: "must be between 1s and 60s"})
	}
	return ps
}

func validateBrokerCall(c *CredentialBrokerCall) []Problem {
	var ps []Problem
	add := func(key, msg string) { ps = append(ps, Problem{Key: "credential-broker.call." + key, Message: msg}) }
	timeout, longest := time.Duration(c.Timeout), time.Duration(c.MaxDuration)
	if timeout < time.Second || timeout > 10*time.Minute {
		add("timeout", "must be between 1s and 10m")
	}
	switch {
	case longest < time.Second || longest > time.Hour:
		add("max_duration", "must be between 1s and 1h")
	case longest < timeout:
		add("max_duration", "must not be below credential-broker.call.timeout")
	}
	if c.MaxRequestBodyBytes < 1 || c.MaxRequestBodyBytes > 1<<30 {
		add("max_request_body_bytes", "must be between 1 and 1073741824")
	}
	if c.MaxConcurrent < 1 || c.MaxConcurrent > 10000 {
		add("max_concurrent", "must be between 1 and 10000")
	}
	if c.MaxConcurrentPerTenant < 1 || c.MaxConcurrentPerTenant > 10000 {
		add("max_concurrent_per_tenant", "must be between 1 and 10000")
	}
	switch d := time.Duration(c.RecordRetention); {
	case d < 24*time.Hour || d > 87600*time.Hour:
		add("record_retention", "must be between 24h and 87600h")
	case d%time.Hour != 0:
		add("record_retention", "must be a whole number of hours")
	}
	return ps
}

// brokerWarnings are the deprecation of the list of private networks, discouraged from the start, and the reminder
// that a proxy takes from the egress guard the check of the address of a public destination.
func brokerWarnings(c *Config) []Warning {
	var ws []Warning
	if len(c.CredentialBroker.Networks) != 0 {
		ws = append(ws, Warning{Key: "credential-broker.private_networks", Message: "deprecated: one list opens a private network to the connections of every tenant; the key is provisional and may be replaced in a later release"})
	}
	if c.CredentialBroker.Call.Enabled && c.Upstream.Proxy.URL != "" {
		ws = append(ws, Warning{Key: "credential-broker.call.enabled", Message: "brokered calls to public destinations go through upstream.proxy.url, where the egress guard cannot check the address that is reached: the proxy must refuse internal destinations"})
	}
	return ws
}
