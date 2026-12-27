package config

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Key describes one configuration key. Scope is ScopeInstance or ScopeInstallation (scope.go).
type Key struct{ Name, Env, Type, Default, Description, Scope string }

type keyDef struct {
	Key
	set       func(c *Config, v string) error
	serveOnly bool // read from the environment only when the purpose is serve
}

var (
	errNotDuration = errors.New("not a valid duration such as 30s")
	errNotInteger  = errors.New("not an integer")
	errNotBoolean  = errors.New("not a boolean (true or false)")
	errNotDecimal  = errors.New("not a decimal number")
)

func setString(f func(c *Config) *string) func(*Config, string) error {
	return func(c *Config, v string) error { *f(c) = v; return nil }
}

func setDuration(f func(c *Config) *Duration) func(*Config, string) error {
	return func(c *Config, v string) error {
		d, err := time.ParseDuration(v)
		if err != nil {
			return errNotDuration
		}
		*f(c) = Duration(d)
		return nil
	}
}

func setBool(f func(c *Config) *bool) func(*Config, string) error {
	return func(c *Config, v string) error {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return errNotBoolean
		}
		*f(c) = b
		return nil
	}
}

func parseInt(v string) (int, error) {
	n, err := strconv.ParseInt(v, 10, strconv.IntSize)
	if err != nil {
		return 0, errNotInteger
	}
	return int(n), nil
}

func parseInt64(v string) (int64, error) {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, errNotInteger
	}
	return n, nil
}

func setInt(f func(c *Config) *int) func(*Config, string) error {
	return func(c *Config, v string) error {
		n, err := parseInt(v)
		if err != nil {
			return err
		}
		*f(c) = n
		return nil
	}
}

func setDecimal(f func(c *Config) *float64) func(*Config, string) error {
	return func(c *Config, v string) error {
		x, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return errNotDecimal
		}
		*f(c) = x
		return nil
	}
}

func envName(key string) string {
	return "PANDOKOS_" + strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(key))
}

func def(name, typ, dflt, desc string, set func(*Config, string) error) keyDef {
	return keyDef{Key: Key{Name: name, Env: envName(name), Type: typ, Default: dflt, Description: desc}, set: set}
}

var keyTable = []keyDef{
	def("log.level", "debug, info, warn, error", "info", "Minimum level written",
		setString(func(c *Config) *string { return &c.Log.Level })),
	def("listeners.inference.address", "host:port", "0.0.0.0:8080", "Listen address of the inference API",
		setString(func(c *Config) *string { return &c.Listeners.Inference.Address })),
	def("listeners.inference.read_header_timeout", "duration", "10s", "Time allowed to read request headers",
		setDuration(func(c *Config) *Duration { return &c.Listeners.Inference.ReadHeaderTimeout })),
	def("listeners.inference.idle_timeout", "duration", "120s", "Keep-alive idle time",
		setDuration(func(c *Config) *Duration { return &c.Listeners.Inference.IdleTimeout })),
	def("listeners.inference.max_header_bytes", "integer", "65536", "Maximum size of request headers",
		func(c *Config, v string) error {
			n, err := parseInt(v)
			if err != nil {
				return err
			}
			c.Listeners.Inference.MaxHeaderBytes = n
			return nil
		}),
	def("listeners.inference.tls.cert_file", "path", "", "PEM file with the server certificate and any intermediate certificates; with key_file, turns TLS on",
		setString(func(c *Config) *string { return &c.Listeners.Inference.TLS.CertFile })),
	def("listeners.inference.tls.key_file", "path", "", "PEM file with the private key of the certificate",
		setString(func(c *Config) *string { return &c.Listeners.Inference.TLS.KeyFile })),
	def("listeners.inference.tls.min_version", "TLS1.2, TLS1.3", "TLS1.2", "Lowest protocol version accepted",
		setString(func(c *Config) *string { return &c.Listeners.Inference.TLS.MinVersion })),
	def("listeners.admin.address", "host:port", "127.0.0.1:8081", "Listen address of the administration API",
		setString(func(c *Config) *string { return &c.Listeners.Admin.Address })),
	def("listeners.admin.read_header_timeout", "duration", "10s", "Time allowed to read request headers",
		setDuration(func(c *Config) *Duration { return &c.Listeners.Admin.ReadHeaderTimeout })),
	def("listeners.admin.idle_timeout", "duration", "120s", "Keep-alive idle time",
		setDuration(func(c *Config) *Duration { return &c.Listeners.Admin.IdleTimeout })),
	def("listeners.admin.max_header_bytes", "integer", "65536", "Maximum size of request headers",
		func(c *Config, v string) error {
			n, err := parseInt(v)
			if err != nil {
				return err
			}
			c.Listeners.Admin.MaxHeaderBytes = n
			return nil
		}),
	def("listeners.admin.tls.cert_file", "path", "", "PEM file with the server certificate and any intermediate certificates; with key_file, turns TLS on",
		setString(func(c *Config) *string { return &c.Listeners.Admin.TLS.CertFile })),
	def("listeners.admin.tls.key_file", "path", "", "PEM file with the private key of the certificate",
		setString(func(c *Config) *string { return &c.Listeners.Admin.TLS.KeyFile })),
	def("listeners.admin.tls.min_version", "TLS1.2, TLS1.3", "TLS1.2", "Lowest protocol version accepted",
		setString(func(c *Config) *string { return &c.Listeners.Admin.TLS.MinVersion })),
	def("listeners.admin.tls.hsts_max_age", "duration", "8760h", "max-age of the Strict-Transport-Security header that the administration listener sends when it serves TLS itself, 0s to 17520h; 0 tells a browser to forget the host",
		setDuration(func(c *Config) *Duration { return &c.Listeners.Admin.TLS.HSTSMaxAge })),
	def("listeners.admin.allow_plaintext", "boolean", "false", "Acknowledges that the administration API is served without TLS on an address that is not loopback because TLS ends in front of it",
		setBool(func(c *Config) *bool { return &c.Listeners.Admin.AllowPlaintext })),
	serveDef("listeners.admin.trusted_proxies", "list", "", "CIDR prefixes, separated by commas in the environment, of the proxies in front of the administration listener whose X-Forwarded-For is believed",
		func(c *Config, v string) error { c.Listeners.Admin.TrustedProxies = listValue(v); return nil }),
	def("listeners.health.address", "host:port", "", "Listen address of the health listener (plain HTTP: /healthz, /readyz and, with a token file, /metrics); empty turns it off",
		setString(func(c *Config) *string { return &c.Listeners.Health.Address })),
	def("listeners.health.metrics_token_file", "path", "", "File with the bearer token of GET /metrics on the health listener; without it that path answers 404",
		setString(func(c *Config) *string { return &c.Listeners.Health.MetricsTokenFile })),
	def("security.strict_secret_files", "boolean", "false", "Refuse to start when a file that holds a secret can be accessed by users other than its owner and group; not checked on Windows",
		setBool(func(c *Config) *bool { return &c.Security.StrictSecretFiles })),
	def("limits.max_request_body_bytes", "integer", "10485760", "Larger bodies get 413 request_too_large",
		func(c *Config, v string) error {
			n, err := parseInt64(v)
			if err != nil {
				return err
			}
			c.Limits.MaxRequestBodyBytes = n
			return nil
		}),
	def("limits.request_body_read_timeout", "duration", "30s", "Time allowed to read the request body",
		setDuration(func(c *Config) *Duration { return &c.Limits.RequestBodyReadTimeout })),
	def("limits.max_request_duration", "duration", "10m", "Total time for one proxied request, stream included, measured from the end of the body read",
		setDuration(func(c *Config) *Duration { return &c.Limits.MaxRequestDuration })),
	def("limits.default_output_tokens", "integer", "4096", "Output tokens reserved per choice for a request that sets no output limit; capped by the model's max_output_tokens when the catalogue has it; 1 to 1000000",
		func(c *Config, v string) error {
			n, err := parseInt64(v)
			if err != nil {
				return err
			}
			c.Limits.DefaultOutputTokens = n
			return nil
		}),
	def("limits.time_zone", "IANA zone name", "UTC", "The zone in which the days and months of quotas and budgets start for the tenants that have no time zone of their own (a tenant's zone is set through the administration API); a name known to the embedded time zone database whose offsets are whole minutes",
		setString(func(c *Config) *string { return &c.Limits.TimeZone })),
	def("limits.on_unknown_price", "refuse, allow", "refuse", "What happens to a request that a budget applies to and cannot measure because the model has no price in the budget's currency: refused with 409 no_price, or admitted",
		setString(func(c *Config) *string { return &c.Limits.OnUnknownPrice })),
	def("limits.on_store_failure", "refuse, allow", "refuse", "What happens to a request whose quota and budget counters cannot be verified: refused with 503 unavailable, or admitted (allow is a start-up warning)",
		setString(func(c *Config) *string { return &c.Limits.OnStoreFailure })),
	def("limits.reconcile_interval", "duration", "5m", "How often the period counters of quotas and budgets are folded into the usage ledger; 10s to 1h",
		setDuration(func(c *Config) *Duration { return &c.Limits.ReconcileInterval })),
	def("limits.store.kind", "memory, valkey", "memory", "Where the counters of limits live: in this process (memory), or in a Valkey that every instance of the installation shares (valkey)",
		setString(func(c *Config) *string { return &c.Limits.Store.Kind })),
	def("limits.store.valkey.addresses", "list of host:port", "", "The counter store's primary, separated by commas in the environment; with limits.store.valkey.sentinel.master_name, the Sentinels; required with kind valkey",
		func(c *Config, v string) error { c.Limits.Store.Valkey.Addresses = addressList(v); return nil }),
	def("limits.store.valkey.sentinel.master_name", "name", "", "Name of the primary known to the Sentinels; setting it turns on discovery through Sentinel",
		setString(func(c *Config) *string { return &c.Limits.Store.Valkey.Sentinel.MasterName })),
	def("limits.store.valkey.sentinel.password_file", "path", "", "File with the password of the Sentinels, when they have one",
		setString(func(c *Config) *string { return &c.Limits.Store.Valkey.Sentinel.PasswordFile })),
	def("limits.store.valkey.username", "name", "", "ACL user of the counter store; empty is the default user",
		setString(func(c *Config) *string { return &c.Limits.Store.Valkey.Username })),
	def("limits.store.valkey.password_file", "path", "", "File with the password of the counter store (required with kind valkey)",
		setString(func(c *Config) *string { return &c.Limits.Store.Valkey.PasswordFile })),
	def("limits.store.valkey.tls.mode", "verify-full, disable", "verify-full", "TLS towards the counter store: verified (certificate chain and host name) or none",
		setString(func(c *Config) *string { return &c.Limits.Store.Valkey.TLS.Mode })),
	def("limits.store.valkey.tls.ca_file", "path", "", "PEM file with the certificate authorities to trust for the counter store; empty means the system roots",
		setString(func(c *Config) *string { return &c.Limits.Store.Valkey.TLS.CAFile })),
	def("limits.store.valkey.key_prefix", "name", "pandokos", "Prefix of every key in the counter store: a lower-case letter, then up to 31 lower-case letters, digits or hyphens; two installations on one Valkey need two prefixes",
		setString(func(c *Config) *string { return &c.Limits.Store.Valkey.KeyPrefix })),
	def("limits.store.valkey.timeout", "duration", "100ms", "Time one reservation, settle or release waits for the counter store; 10ms to 5s",
		setDuration(func(c *Config) *Duration { return &c.Limits.Store.Valkey.Timeout })),
	def("limits.store.valkey.connect_timeout", "duration", "2s", "Time allowed to connect to the counter store: the first contact at start, and each probe after a failure; 100ms to 30s",
		setDuration(func(c *Config) *Duration { return &c.Limits.Store.Valkey.ConnectTimeout })),
	def("upstream.connect_timeout", "duration", "10s", "TCP connect timeout, and separately TLS handshake timeout, towards the provider",
		setDuration(func(c *Config) *Duration { return &c.Upstream.ConnectTimeout })),
	def("upstream.tls.ca_file", "path", "", "PEM file with certificate authorities added to the system roots for every outbound TLS connection (providers, validation, price download)",
		setString(func(c *Config) *string { return &c.Upstream.TLS.CAFile })),
	def("upstream.proxy.url", "URL", "", "Proxy for provider calls to public endpoints, credential validation and the price download; http or https, no user information",
		setString(func(c *Config) *string { return &c.Upstream.Proxy.URL })),
	def("shutdown.drain_timeout", "duration", "30s", "Time in-flight requests get to finish after a termination signal",
		setDuration(func(c *Config) *Duration { return &c.Shutdown.DrainTimeout })),
	def("shutdown.readiness_delay", "duration", "0s", "Time after a termination signal during which /readyz answers 503 and the listeners keep accepting, before the drain starts, so that a load balancer stops sending new requests first; up to 60s",
		setDuration(func(c *Config) *Duration { return &c.Shutdown.ReadinessDelay })),
	def("cache.principal_ttl", "duration", "30s", "Lifetime of a cached principal in the gateway: the upper bound on the time a revocation or a suspension takes to reach the inference listener",
		setDuration(func(c *Config) *Duration { return &c.Cache.PrincipalTTL })),
	def("cache.credential_ttl", "duration", "30s", "Lifetime of a cached credential in the gateway role: the upper bound on the time a disable, revocation or replacement of a provider credential or of a connection's credential takes to reach a call when notifications are not delivered; 1s to 60s",
		setDuration(func(c *Config) *Duration { return &c.Cache.CredentialTTL })),
	def("cache.data_key_ttl", "duration", "5m", "Lifetime of an unwrapped data key in the gateway; 1s to 15m",
		setDuration(func(c *Config) *Duration { return &c.Cache.DataKeyTTL })),
	def("cache.catalog_ttl", "duration", "30s", "Lifetime of the cached catalogue in the gateway: the upper bound on the time a catalogue or price change takes to reach the inference listener when notifications are not delivered; 1s to 5m",
		setDuration(func(c *Config) *Duration { return &c.Cache.CatalogTTL })),
	def("cache.limits_ttl", "duration", "30s", "Lifetime of a tenant's cached limit rules in the gateway: the upper bound on the time a changed rule takes to apply when no notification arrives; 1s to 5m",
		setDuration(func(c *Config) *Duration { return &c.Cache.LimitsTTL })),
	def("database.address", "host:port", "", "Address of PostgreSQL, or of the connection pooler in front of it (required)",
		setString(func(c *Config) *string { return &c.Database.Address })),
	def("database.direct_address", "host:port", "", "Address of PostgreSQL itself, used only by the notification listener; set it when database.address is a pooler in transaction mode",
		setString(func(c *Config) *string { return &c.Database.DirectAddress })),
	def("database.name", "name", "pandokos", "Database name",
		setString(func(c *Config) *string { return &c.Database.Name })),
	def("database.tls.mode", "verify-full, disable", "verify-full", "TLS towards the database: verified (certificate chain and host name) or none",
		setString(func(c *Config) *string { return &c.Database.TLS.Mode })),
	def("database.tls.ca_file", "path", "", "PEM file with the certificate authorities to trust; empty means the system roots",
		setString(func(c *Config) *string { return &c.Database.TLS.CAFile })),
	def("database.connect_timeout", "duration", "5s", "Time allowed to establish one database connection",
		setDuration(func(c *Config) *Duration { return &c.Database.ConnectTimeout })),
	def("database.gateway.user", "name", "pandokos_gateway", "Database user of the gateway role",
		setString(func(c *Config) *string { return &c.Database.Gateway.User })),
	def("database.gateway.password_file", "path", "", "File with that user's password (required by serve)",
		setString(func(c *Config) *string { return &c.Database.Gateway.PasswordFile })),
	def("database.gateway.max_connections", "integer", "10", "Size limit of the gateway pool",
		func(c *Config, v string) error {
			n, err := parseInt(v)
			if err != nil {
				return err
			}
			c.Database.Gateway.MaxConnections = n
			return nil
		}),
	def("database.admin.user", "name", "pandokos_admin", "Database user of the admin role",
		setString(func(c *Config) *string { return &c.Database.Admin.User })),
	def("database.admin.password_file", "path", "", "File with that user's password (required by serve)",
		setString(func(c *Config) *string { return &c.Database.Admin.PasswordFile })),
	def("database.admin.max_connections", "integer", "10", "Size limit of the admin pool",
		func(c *Config, v string) error {
			n, err := parseInt(v)
			if err != nil {
				return err
			}
			c.Database.Admin.MaxConnections = n
			return nil
		}),
	def("database.worker.user", "name", "pandokos_worker", "Database user of the worker role",
		setString(func(c *Config) *string { return &c.Database.Worker.User })),
	def("database.worker.password_file", "path", "", "File with that user's password (required by serve)",
		setString(func(c *Config) *string { return &c.Database.Worker.PasswordFile })),
	def("database.worker.max_connections", "integer", "5", "Size limit of the worker pool",
		func(c *Config, v string) error {
			n, err := parseInt(v)
			if err != nil {
				return err
			}
			c.Database.Worker.MaxConnections = n
			return nil
		}),
	def("database.owner.user", "name", "pandokos_owner", "Database user of pandokos migrate",
		setString(func(c *Config) *string { return &c.Database.Owner.User })),
	def("database.owner.password_file", "path", "", "File with that user's password (required by migrate, never read by serve)",
		setString(func(c *Config) *string { return &c.Database.Owner.PasswordFile })),
	def("vault.kek.provider", "local, transit", "local", "Key-encryption key provider that wraps data keys: local (a key file) or transit (an OpenBao or HashiCorp Vault transit key)",
		setString(func(c *Config) *string { return &c.Vault.KEK.Provider })),
	def("vault.kek.local.key_file", "path", "", "File with the key-encryption key: 32 random bytes in standard base64 (required by serve; create it with pandokos kek generate)",
		setString(func(c *Config) *string { return &c.Vault.KEK.Local.KeyFile })),
	serveDef("vault.kek.local.unwrap_key_files", "list", "", "Files with earlier key-encryption keys that still unwrap data keys during a rotation, separated by commas in the environment; up to 8, each as key_file (see docs/operations/vault.md)",
		func(c *Config, v string) error { c.Vault.KEK.Local.UnwrapKeyFiles = listValue(v); return nil }),
	serveDef("vault.kek.transit.address", "URL", "", "Address of the key service: https, or http for a loopback host only; with provider local it makes the service an unwrap-only provider",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.Address })),
	serveDef("vault.kek.transit.namespace", "string", "", "Namespace of the key service, sent as X-Vault-Namespace; empty for none",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.Namespace })),
	serveDef("vault.kek.transit.mount", "string", "transit", "Mount path of the transit engine",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.Mount })),
	serveDef("vault.kek.transit.key_name", "string", "", "Name of the transit key, which must exist (required with an address)",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.KeyName })),
	serveDef("vault.kek.transit.tls.ca_file", "path", "", "PEM file with the only certificate authorities trusted for the key service",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.TLS.CAFile })),
	serveDef("vault.kek.transit.auth.method", "token, approle", "", "How Pandokos authenticates to the key service (required with an address)",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.Auth.Method })),
	serveDef("vault.kek.transit.auth.token_file", "path", "", "File with the token (required with method token)",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.Auth.TokenFile })),
	serveDef("vault.kek.transit.auth.approle.mount", "string", "approle", "Mount path of the AppRole auth method",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.Auth.AppRole.Mount })),
	serveDef("vault.kek.transit.auth.approle.role_id_file", "path", "", "File with the AppRole role ID (required with method approle)",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.Auth.AppRole.RoleIDFile })),
	serveDef("vault.kek.transit.auth.approle.secret_id_file", "path", "", "File with the AppRole secret ID (required with method approle)",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.Auth.AppRole.SecretIDFile })),
	serveDef("vault.kek.transit.request_timeout", "duration", "2s", "Time allowed to each request to the key service, from 100ms to 30s",
		setDuration(func(c *Config) *Duration { return &c.Vault.KEK.Transit.RequestTimeout })),
	serveDef("vault.kek.transit.max_concurrent_requests", "integer", "32", "Requests in flight to the key service at most, from 1 to 1024",
		setInt(func(c *Config) *int { return &c.Vault.KEK.Transit.MaxConcurrentRequests })),
	serveDef("vault.kek.transit.start_timeout", "duration", "0", "Time serve waits for the key service at start, up to 1h; 0 waits without limit",
		setDuration(func(c *Config) *Duration { return &c.Vault.KEK.Transit.StartTimeout })),
	serveDef("vault.kek.transit.allow_exportable_key", "boolean", "false", "Accept a key of the key service that was created exportable; without it such a key is refused at start",
		setBool(func(c *Config) *bool { return &c.Vault.KEK.Transit.AllowExportableKey })),
	serveDef("vault.kek.transit.organization_keys.enabled", "boolean", "false", "Give each organization a transit key of its own, which wraps the organization's key; needs vault.kek.provider transit",
		setBool(func(c *Config) *bool { return &c.Vault.KEK.Transit.OrganizationKeys.Enabled })),
	serveDef("vault.kek.transit.organization_keys.prefix", "name", "pandokos-org-", "Start of the name of the transit key of an organization, followed by the organization's ID; letters, digits, - and _, at most 40 characters; not changed once a key exists",
		setString(func(c *Config) *string { return &c.Vault.KEK.Transit.OrganizationKeys.Prefix })),
	def("pricing.import_at_start", "boolean", "true", "Import the embedded price snapshot when serve starts, unless a newer or identical import exists",
		setBool(func(c *Config) *bool { return &c.Pricing.ImportAtStart })),
	serveDef("pricing.default_currency", "ISO 4217 code", "USD", "The currency in which the costs of the tenants that have not chosen an active currency are computed, and in which their cost budgets apply; three capital letters",
		setString(func(c *Config) *string { return &c.Pricing.DefaultCurrency })),
	def("pricing.refresh.enabled", "boolean", "false", "Download the price dataset periodically (an outbound request to pricing.refresh.url)",
		setBool(func(c *Config) *bool { return &c.Pricing.Refresh.Enabled })),
	def("pricing.refresh.url", "URL", DefaultPriceURL, "Address of the price dataset; https only, without user information",
		setString(func(c *Config) *string { return &c.Pricing.Refresh.URL })),
	def("pricing.refresh.interval", "duration", "24h", "Time between downloads; 1h to 720h",
		setDuration(func(c *Config) *Duration { return &c.Pricing.Refresh.Interval })),
	serveDef("ledger.flush_interval", "duration", "50ms", "Longest time a usage record waits in memory before it is written; 1ms to 10s",
		setDuration(func(c *Config) *Duration { return &c.Ledger.FlushInterval })),
	serveDef("ledger.batch_size", "integer", "500", "Most usage records written in one transaction; 1 to 5000",
		setInt(func(c *Config) *int { return &c.Ledger.BatchSize })),
	serveDef("ledger.buffer_size", "integer", "10000", "Usage records held in memory, admitted requests included, of which one tenant holds at most nine tenths; when it is full the gateway answers 503; 100 to 1000000, at least ledger.batch_size",
		setInt(func(c *Config) *int { return &c.Ledger.BufferSize })),
	serveDef("ledger.shutdown_flush_timeout", "duration", "10s", "Time allowed to write the records still in memory when the process stops; 1s to 5m",
		setDuration(func(c *Config) *Duration { return &c.Ledger.ShutdownFlushTimeout })),
	serveDef("telemetry.otlp.endpoint", "URL", "", "Base URL of the OTLP/HTTP collector, http or https, without user information, query or fragment; /v1/traces is appended; empty means no export",
		setString(func(c *Config) *string { return &c.Telemetry.OTLP.Endpoint })),
	serveDef("telemetry.otlp.protocol", "http/protobuf", "http/protobuf", "Export protocol; only http/protobuf",
		setString(func(c *Config) *string { return &c.Telemetry.OTLP.Protocol })),
	serveDef("telemetry.otlp.headers_file", "path", "", "File with the headers sent to the collector, one Name: value per line; the values are secrets",
		setString(func(c *Config) *string { return &c.Telemetry.OTLP.HeadersFile })),
	serveDef("telemetry.otlp.timeout", "duration", "10s", "Time allowed for one export; 1s to 60s",
		setDuration(func(c *Config) *Duration { return &c.Telemetry.OTLP.Timeout })),
	serveDef("telemetry.traces.sample_ratio", "decimal", "1", "Share of the traces started here that is sampled, 0 to 1; a caller's sampled flag is followed",
		setDecimal(func(c *Config) *float64 { return &c.Telemetry.Traces.SampleRatio })),
	serveDef("telemetry.traces.propagate", "boolean", "false", "Send the trace context to the provider in a traceparent header",
		setBool(func(c *Config) *bool { return &c.Telemetry.Traces.Propagate })),
	serveDef("telemetry.metrics.otlp", "boolean", "true", "Export metrics over OTLP to telemetry.otlp.endpoint, when that is set",
		setBool(func(c *Config) *bool { return &c.Telemetry.Metrics.OTLP })),
	serveDef("telemetry.metrics.export_interval", "duration", "60s", "Time between two OTLP metric exports; 5s to 10m, and at least telemetry.otlp.timeout",
		setDuration(func(c *Config) *Duration { return &c.Telemetry.Metrics.ExportInterval })),
	serveDef("telemetry.metrics.prometheus", "boolean", "false", "Serve GET /metrics: on the administration listener, for a platform key holding metrics:read, and on the health listener, with the bearer token of listeners.health.metrics_token_file",
		setBool(func(c *Config) *bool { return &c.Telemetry.Metrics.Prometheus })),
	serveDef("telemetry.resource.attributes", "list", "", "Resource attributes of the traces: key=value pairs separated by commas, at most 32",
		setString(func(c *Config) *string { return &c.Telemetry.Resource.Attributes })),
	serveDef("tokens.enabled", "boolean", "true", "Accept tokens of trusted issuers on the inference listener; false: every value that is not a virtual key is malformed and no key of an issuer is ever fetched",
		setBool(func(c *Config) *bool { return &c.Tokens.Enabled })),
	serveDef("tokens.max_token_bytes", "integer", "8192", "Largest token accepted; 1024 to 16384, at most half of listeners.inference.max_header_bytes",
		setInt(func(c *Config) *int { return &c.Tokens.MaxTokenBytes })),
	serveDef("tokens.clock_skew", "duration", "60s", "Tolerance on exp, nbf and iat; 0 to 5m",
		setDuration(func(c *Config) *Duration { return &c.Tokens.ClockSkew })),
	serveDef("tokens.max_lifetime", "duration", "24h", "Longest lifetime (exp minus iat) a token may have; 1m to 720h",
		setDuration(func(c *Config) *Duration { return &c.Tokens.MaxLifetime })),
	serveDef("tokens.private_hosts", "list", "", "Host names, separated by commas in the environment, whose issuer and key URLs may resolve to private addresses; at most 32 lower-case DNS names, no address literal, no wildcard",
		func(c *Config, v string) error {
			c.Tokens.PrivateHosts = strings.Split(v, ",")
			return nil
		}),
	serveDef("tokens.jwks.fetch_timeout", "duration", "5s", "Time allowed to fetch one document of an issuer; 1s to 30s",
		setDuration(func(c *Config) *Duration { return &c.Tokens.JWKS.FetchTimeout })),
	serveDef("tokens.jwks.refresh_interval", "duration", "15m", "Time between background refreshes of the key set of an issuer; 1m to 1h",
		setDuration(func(c *Config) *Duration { return &c.Tokens.JWKS.RefreshInterval })),
	serveDef("tokens.jwks.min_refetch_interval", "duration", "10s", "Shortest time between two fetches of a key set caused by an unknown key ID; 1s to 5m",
		setDuration(func(c *Config) *Duration { return &c.Tokens.JWKS.MinRefetchInterval })),
	serveDef("tokens.jwks.max_stale", "duration", "6h", "Time a key set is used after its last successful fetch; at least twice tokens.jwks.refresh_interval, at most 72h",
		setDuration(func(c *Config) *Duration { return &c.Tokens.JWKS.MaxStale })),
	serveDef("tokens.admin_listener", "boolean", "false", "Accept tokens of trusted issuers on the administration listener too; needs tokens.enabled",
		setBool(func(c *Config) *bool { return &c.Tokens.AdminListener })),
}

func init() { keyTable = append(keyTable, authKeys()...) }

func init() { keyTable = append(keyTable, brokerKeys()...) }

// serveDef is def for a key that only serve reads.
func serveDef(name, typ, dflt, desc string, set func(*Config, string) error) keyDef {
	k := def(name, typ, dflt, desc, set)
	k.serveOnly = true
	return k
}

// Keys returns every configuration key, in a fixed order.
func Keys() []Key {
	out := make([]Key, len(keyTable))
	for i, k := range keyTable {
		out[i] = k.Key
		out[i].Scope = scopeOf(k.Name)
	}
	return out
}
