// Package config loads and validates the static configuration: built-in defaults, one YAML
// file and environment variables, with secrets referenced as files.
package config

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// Duration is a time.Duration written as a string in Go syntax ("30s", "10m") in YAML.
type Duration time.Duration

// UnmarshalYAML accepts only a string scalar parsed by time.ParseDuration.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
		return invalidValue(node)
	}
	v, err := time.ParseDuration(node.Value)
	if err != nil {
		return invalidValue(node)
	}
	*d = Duration(v)
	return nil
}

// invalidValue reports a bad value without quoting it: a value typed in the wrong place may be a secret.
func invalidValue(node *yaml.Node) error {
	return &yaml.TypeError{Errors: []string{fmt.Sprintf("line %d: invalid value", node.Line)}}
}

// Config is the whole static configuration.
type Config struct {
	Log       Log       `yaml:"log"`
	Listeners Listeners `yaml:"listeners"`
	Limits    Limits    `yaml:"limits"`
	Upstream  Upstream  `yaml:"upstream"`
	Shutdown  Shutdown  `yaml:"shutdown"`
	Cache     Cache     `yaml:"cache"`
	Database  Database  `yaml:"database"`
	Vault     Vault     `yaml:"vault"`
	Pricing   Pricing   `yaml:"pricing"`
	Ledger    Ledger    `yaml:"ledger"`
	Telemetry Telemetry `yaml:"telemetry"`
	Tokens    Tokens    `yaml:"tokens"`
	Auth      Auth      `yaml:"auth"`

	Idempotency Idempotency `yaml:"idempotency"`
	Support     Support     `yaml:"support"`
	Reports     Reports     `yaml:"reports"`
	Retention   Retention   `yaml:"retention"`
	Events      Events      `yaml:"events"`

	TenantDeletion TenantDeletion `yaml:"tenant_deletion"`

	Tenancy Tenancy `yaml:"tenancy"`

	CredentialBroker CredentialBroker `yaml:"credential-broker"`

	Pseudonymization Pseudonymization `yaml:"pseudonymization"`
	Security         Security         `yaml:"security"`
}

// Reports configures the usage rollup that the worker keeps (ADR 0064). Only serve reads and
// validates these settings.
type Reports struct {
	RollupInterval Duration `yaml:"rollup_interval"`
}

// TenantDeletion configures the deletion of tenants (ADR 0067): the grace period between a request
// and the start of the removal, and the time between two passes of the worker's deletion job.
// Only serve reads and validates these settings.
type TenantDeletion struct {
	GracePeriod Duration `yaml:"grace_period"`
	Interval    Duration `yaml:"interval"`
}

// Retention configures how long usage and audit rows are kept, in months, 24 by default; 0 keeps
// everything (ADR 0064, ADR 0065). Only serve reads and validates these settings.
type Retention struct {
	UsageMonths int `yaml:"usage_months"`
	AuditMonths int `yaml:"audit_months"`
	// Unset holds the names of the two keys that neither the file nor the environment set, sorted: those run with
	// the default, which the worker says once.
	Unset []string `yaml:"-"`
}

// Tokens configures the validation of tokens of trusted issuers on the inference listener. Only
// serve reads and validates these settings.
type Tokens struct {
	Enabled       bool       `yaml:"enabled"`
	MaxTokenBytes int        `yaml:"max_token_bytes"`
	ClockSkew     Duration   `yaml:"clock_skew"`
	MaxLifetime   Duration   `yaml:"max_lifetime"`
	PrivateHosts  []string   `yaml:"private_hosts"` // lower-cased by Load
	JWKS          TokensJWKS `yaml:"jwks"`
	// AdminListener accepts tokens of trusted issuers on the administration listener too.
	AdminListener bool `yaml:"admin_listener"`
}

// TokensJWKS configures the retrieval and the cache of the keys of token issuers.
type TokensJWKS struct {
	FetchTimeout       Duration `yaml:"fetch_timeout"`
	RefreshInterval    Duration `yaml:"refresh_interval"`
	MinRefetchInterval Duration `yaml:"min_refetch_interval"`
	MaxStale           Duration `yaml:"max_stale"`
}

// Ledger configures the usage ledger writer. Only serve reads and validates these settings.
type Ledger struct {
	FlushInterval        Duration `yaml:"flush_interval"`
	BatchSize            int      `yaml:"batch_size"`
	BufferSize           int      `yaml:"buffer_size"`
	ShutdownFlushTimeout Duration `yaml:"shutdown_flush_timeout"`
}

// Telemetry configures trace and metric export. Only serve reads and validates these settings.
type Telemetry struct {
	OTLP     TelemetryOTLP     `yaml:"otlp"`
	Traces   TelemetryTraces   `yaml:"traces"`
	Metrics  TelemetryMetrics  `yaml:"metrics"`
	Resource TelemetryResource `yaml:"resource"`

	ResourceAttributes map[string]string `yaml:"-"` // filled by Load when the purpose is serve
}

// TelemetryOTLP configures the OTLP/HTTP trace exporter.
type TelemetryOTLP struct {
	Endpoint    string   `yaml:"endpoint"`
	Protocol    string   `yaml:"protocol"`
	HeadersFile string   `yaml:"headers_file"`
	Timeout     Duration `yaml:"timeout"`

	ParsedEndpoint *url.URL                 `yaml:"-"` // filled by Load when the purpose is serve and Endpoint is set
	Headers        map[string]secret.Secret `yaml:"-"` // filled by Load when the purpose is serve and HeadersFile is set
}

// TelemetryTraces configures sampling and propagation.
type TelemetryTraces struct {
	SampleRatio float64 `yaml:"sample_ratio"`
	Propagate   bool    `yaml:"propagate"`
}

// TelemetryMetrics configures the export of metrics over OTLP and the scrape endpoint.
type TelemetryMetrics struct {
	OTLP           bool     `yaml:"otlp"`
	ExportInterval Duration `yaml:"export_interval"`
	Prometheus     bool     `yaml:"prometheus"`
}

// TelemetryResource configures the resource attributes: comma-separated key=value pairs.
type TelemetryResource struct {
	Attributes string `yaml:"attributes"`
}

// Log configures logging.
type Log struct {
	Level string `yaml:"level"`
}

// Listeners configures the listeners.
type Listeners struct {
	Inference Listener       `yaml:"inference"`
	Admin     AdminListener  `yaml:"admin"`
	Health    HealthListener `yaml:"health"`
}

// HealthListener configures the health listener of a process (sprint 8.2, section 5.3): plain HTTP, for
// the platform that starts and watches the process, off while Address is empty.
type HealthListener struct {
	Address string `yaml:"address"`
	// MetricsTokenFile holds the bearer token of GET /metrics on this listener; without it that path answers 404.
	MetricsTokenFile string        `yaml:"metrics_token_file"`
	MetricsToken     secret.Secret `yaml:"-"` // filled by Load when the purpose is serve and MetricsTokenFile is set
}

// Listener configures one HTTP listener.
type Listener struct {
	Address           string      `yaml:"address"`
	ReadHeaderTimeout Duration    `yaml:"read_header_timeout"`
	IdleTimeout       Duration    `yaml:"idle_timeout"`
	MaxHeaderBytes    int         `yaml:"max_header_bytes"`
	TLS               ListenerTLS `yaml:"tls"`
}

// AdminListener configures the listener of the administration API.
type AdminListener struct {
	Address           string   `yaml:"address"`
	ReadHeaderTimeout Duration `yaml:"read_header_timeout"`
	IdleTimeout       Duration `yaml:"idle_timeout"`
	MaxHeaderBytes    int      `yaml:"max_header_bytes"`
	TLS               AdminTLS `yaml:"tls"`
	AllowPlaintext    bool     `yaml:"allow_plaintext"`
	// TrustedProxies are the CIDR prefixes of the proxies in front of the listener whose
	// X-Forwarded-For header is believed (sprint 4.2: the source of a sign-in).
	TrustedProxies []string `yaml:"trusted_proxies"`
}

// AdminTLS is the TLS of the administration listener: that of any listener, and the header that browsers read.
type AdminTLS struct {
	ListenerTLS `yaml:",inline"`
	// HSTSMaxAge is the max-age of Strict-Transport-Security; zero tells a browser to forget the host.
	HSTSMaxAge Duration `yaml:"hsts_max_age"`
}

// ListenerTLS configures native TLS on a listener.
type ListenerTLS struct {
	CertFile   string `yaml:"cert_file"`
	KeyFile    string `yaml:"key_file"`
	MinVersion string `yaml:"min_version"`
	// RequestClientCertificate makes the listener request a client certificate during the TLS
	// handshake, without requiring one and without verifying its chain (sprint 8.4, section 5.4): the tokens
	// that are bound to a certificate (RFC 8705) need it. On the administration listener it also needs tokens.admin_listener.
	RequestClientCertificate bool `yaml:"request_client_certificate"`

	Certificate *tls.Certificate `yaml:"-"` // filled by Load when the purpose is serve and both files are set
}

// Cache configures the caches of the gateway.
type Cache struct {
	PrincipalTTL  Duration `yaml:"principal_ttl"`
	CredentialTTL Duration `yaml:"credential_ttl"`
	DataKeyTTL    Duration `yaml:"data_key_ttl"`
	CatalogTTL    Duration `yaml:"catalog_ttl"`
	LimitsTTL     Duration `yaml:"limits_ttl"`
}

// Pricing configures the price list: the import of the embedded snapshot at start and the
// optional periodic download. Only serve reads and validates the download settings.
type Pricing struct {
	ImportAtStart   bool           `yaml:"import_at_start"`
	DefaultCurrency string         `yaml:"default_currency"`
	Refresh         PricingRefresh `yaml:"refresh"`
}

// PricingRefresh configures the periodic download of the price dataset.
type PricingRefresh struct {
	Enabled  bool     `yaml:"enabled"`
	URL      string   `yaml:"url"`
	Interval Duration `yaml:"interval"`

	ParsedURL *url.URL `yaml:"-"` // filled by Load when the purpose is serve
}

// DefaultPriceURL is the default address of the price dataset (the v2 data file of genai-prices).
const DefaultPriceURL = "https://raw.githubusercontent.com/pydantic/genai-prices/main/prices/new_data/v2/data.json"

// Vault configures the credential vault.
type Vault struct {
	KEK VaultKEK `yaml:"kek"`
}

// VaultKEK configures the key-encryption key.
type VaultKEK struct {
	Provider string          `yaml:"provider"`
	Local    VaultKEKLocal   `yaml:"local"`
	Transit  VaultKEKTransit `yaml:"transit"`
}

// VaultKEKTransit configures the transit key provider: a transit key of OpenBao or HashiCorp
// Vault. The secrets are files; serve and kek check only.
type VaultKEKTransit struct {
	Address               string              `yaml:"address"`
	Namespace             string              `yaml:"namespace"`
	Mount                 string              `yaml:"mount"`
	KeyName               string              `yaml:"key_name"`
	TLS                   VaultKEKTransitTLS  `yaml:"tls"`
	Auth                  VaultKEKTransitAuth `yaml:"auth"`
	RequestTimeout        Duration            `yaml:"request_timeout"`
	MaxConcurrentRequests int                 `yaml:"max_concurrent_requests"`
	StartTimeout          Duration            `yaml:"start_timeout"`
	AllowExportableKey    bool                `yaml:"allow_exportable_key"`
	OrganizationKeys      VaultKEKOrgKeys     `yaml:"organization_keys"`

	URL *url.URL `yaml:"-"` // filled by Load
}

// VaultKEKOrgKeys configures the transit key of each organization (sprint 13.4, section 5.5).
type VaultKEKOrgKeys struct {
	Enabled bool   `yaml:"enabled"`
	Prefix  string `yaml:"prefix"`
}

// VaultKEKTransitTLS configures how the key service is trusted.
type VaultKEKTransitTLS struct {
	CAFile string `yaml:"ca_file"`

	RootCAs *x509.CertPool `yaml:"-"` // filled by Load; nil means the guard's roots
}

// VaultKEKTransitAuth configures how Pandokos authenticates to the key service.
type VaultKEKTransitAuth struct {
	Method    string                 `yaml:"method"`
	TokenFile string                 `yaml:"token_file"`
	AppRole   VaultKEKTransitAppRole `yaml:"approle"`
}

// VaultKEKTransitAppRole configures the AppRole authentication.
type VaultKEKTransitAppRole struct {
	Mount        string `yaml:"mount"`
	RoleIDFile   string `yaml:"role_id_file"`
	SecretIDFile string `yaml:"secret_id_file"`
}

// Configured reports whether a key service address is set.
func (t VaultKEKTransit) Configured() bool { return t.Address != "" }

// VaultKEKLocal configures the local key provider: a key file.
type VaultKEKLocal struct {
	KeyFile string `yaml:"key_file"`
	// UnwrapKeyFiles are the files of the earlier key-encryption keys that still unwrap data keys
	// (ADR 0068); serve only.
	UnwrapKeyFiles []string `yaml:"unwrap_key_files"`

	Key        secret.Secret   `yaml:"-"` // filled by Load when the purpose is serve
	UnwrapKeys []secret.Secret `yaml:"-"` // filled by Load when the purpose is serve, in the order of UnwrapKeyFiles
}

// Limits configures request limits.
type Limits struct {
	MaxRequestBodyBytes    int64    `yaml:"max_request_body_bytes"`
	RequestBodyReadTimeout Duration `yaml:"request_body_read_timeout"`
	MaxRequestDuration     Duration `yaml:"max_request_duration"`
	DefaultOutputTokens    int64    `yaml:"default_output_tokens"`
	TimeZone               string   `yaml:"time_zone"`
	OnUnknownPrice         string   `yaml:"on_unknown_price"`
	OnStoreFailure         string   `yaml:"on_store_failure"`
	ReconcileInterval      Duration `yaml:"reconcile_interval"`

	// Store says where the counters live: in this process, or in a Valkey the instances share
	// (sprint 8.1).
	Store LimitsStore `yaml:"store"`

	// Location is the zone named by TimeZone, parsed by Load.
	Location *time.Location `yaml:"-"`
}

// LimitsStore configures the counter store of quotas, budgets, rate limits and concurrency limits.
type LimitsStore struct {
	Kind   string            `yaml:"kind"` // memory or valkey
	Valkey LimitsStoreValkey `yaml:"valkey"`
}

// LimitsStoreValkey configures the connection to the shared counter store. Only kind valkey reads it.
type LimitsStoreValkey struct {
	Addresses      []string            `yaml:"addresses"`
	Sentinel       LimitsStoreSentinel `yaml:"sentinel"`
	Username       string              `yaml:"username"`
	PasswordFile   string              `yaml:"password_file"`
	TLS            LimitsStoreTLS      `yaml:"tls"`
	KeyPrefix      string              `yaml:"key_prefix"`
	Timeout        Duration            `yaml:"timeout"`
	ConnectTimeout Duration            `yaml:"connect_timeout"`

	Password         secret.Secret `yaml:"-"` // filled by Load when the purpose is serve and the kind is valkey
	SentinelPassword secret.Secret `yaml:"-"` // filled by Load when the purpose is serve and the Sentinel password file is set
}

// LimitsStoreSentinel turns on discovery of the primary through Sentinel.
type LimitsStoreSentinel struct {
	MasterName   string `yaml:"master_name"`
	PasswordFile string `yaml:"password_file"`
}

// LimitsStoreTLS configures TLS towards the counter store.
type LimitsStoreTLS struct {
	Mode   string `yaml:"mode"`
	CAFile string `yaml:"ca_file"`
}

// Upstream configures the connection to providers.
type Upstream struct {
	ConnectTimeout Duration      `yaml:"connect_timeout"`
	TLS            UpstreamTLS   `yaml:"tls"`
	Proxy          UpstreamProxy `yaml:"proxy"`
}

// UpstreamTLS configures the certificate authorities trusted for outbound TLS connections, in
// addition to the system roots.
type UpstreamTLS struct {
	CAFile string `yaml:"ca_file"`

	RootCAs *x509.CertPool `yaml:"-"` // filled by Load when the purpose is serve and CAFile is set
}

// UpstreamProxy configures the proxy used for provider calls to public endpoints, credential
// validation and the price download.
type UpstreamProxy struct {
	URL string `yaml:"url"`

	ParsedURL *url.URL `yaml:"-"` // filled by Load when the purpose is serve and URL is set
}

// Shutdown configures graceful shutdown.
type Shutdown struct {
	DrainTimeout Duration `yaml:"drain_timeout"`
	// ReadinessDelay is how long after a termination signal the listeners keep accepting while
	// /readyz answers 503, so that a load balancer notices before the port closes.
	ReadinessDelay Duration `yaml:"readiness_delay"`
}

// Database configures the connection to PostgreSQL: one address, one database, and one database
// user per process role, each with its password in a file.
type Database struct {
	Address        string        `yaml:"address"`
	DirectAddress  string        `yaml:"direct_address"`
	Name           string        `yaml:"name"`
	TLS            DatabaseTLS   `yaml:"tls"`
	ConnectTimeout Duration      `yaml:"connect_timeout"`
	Gateway        DatabaseRole  `yaml:"gateway"`
	Admin          DatabaseRole  `yaml:"admin"`
	Worker         DatabaseRole  `yaml:"worker"`
	Owner          DatabaseOwner `yaml:"owner"`

	Host string `yaml:"-"` // filled by Load from Address
	Port int    `yaml:"-"` // filled by Load from Address

	DirectHost string `yaml:"-"` // filled by Load; equal to Host when DirectAddress is empty
	DirectPort int    `yaml:"-"`
}

// DatabaseTLS configures TLS towards the database.
type DatabaseTLS struct {
	Mode   string `yaml:"mode"`
	CAFile string `yaml:"ca_file"`
}

// DatabaseRole configures the database user and pool of one runtime role.
type DatabaseRole struct {
	User           string `yaml:"user"`
	PasswordFile   string `yaml:"password_file"`
	MaxConnections int    `yaml:"max_connections"`

	Password secret.Secret `yaml:"-"` // filled by Load when the purpose is serve
}

// DatabaseOwner configures the database user of the migrate command.
type DatabaseOwner struct {
	User         string `yaml:"user"`
	PasswordFile string `yaml:"password_file"`

	Password secret.Secret `yaml:"-"` // filled by Load when the purpose is migrate
}

// Purpose says which command the configuration is loaded for. It decides which secrets are
// required and read. The zero value is PurposeServe.
type Purpose int

// The purposes of a configuration.
const (
	PurposeServe   Purpose = iota // serve and config check: runtime secrets
	PurposeMigrate                // migrate and migrate status: the owner's password only
	PurposeInit                   // init and config check --for init: the admin password only
)

// Source says where Load reads from.
type Source struct {
	File    string   // "" means no file
	Environ []string // "NAME=value" pairs, as os.Environ()
	Purpose Purpose  // which secrets are required and read
	// Roles are the roles of the process that loads the configuration; the zero value is all three.
	Roles Roles
}

// Warning is a condition that does not prevent start.
type Warning struct{ Key, Message string }

// Problem is one violation found by Load.
type Problem struct{ Key, Message string }

// ValidationError lists every problem found by Load.
type ValidationError struct{ Problems []Problem }

// Error joins "key: message" with "; ".
func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		parts[i] = p.Key + ": " + p.Message
	}
	return strings.Join(parts, "; ")
}

// Defaults returns the built-in defaults.
func Defaults() *Config {
	return &Config{
		Log: Log{Level: "info"},
		Listeners: Listeners{
			Inference: Listener{
				Address:           "0.0.0.0:8080",
				ReadHeaderTimeout: Duration(10 * time.Second),
				IdleTimeout:       Duration(120 * time.Second),
				MaxHeaderBytes:    65536,
				TLS:               ListenerTLS{MinVersion: "TLS1.2"},
			},
			Admin: AdminListener{
				Address:           "127.0.0.1:8081",
				ReadHeaderTimeout: Duration(10 * time.Second),
				IdleTimeout:       Duration(120 * time.Second),
				MaxHeaderBytes:    65536,
				TLS:               AdminTLS{ListenerTLS: ListenerTLS{MinVersion: "TLS1.2"}, HSTSMaxAge: Duration(8760 * time.Hour)},
				TrustedProxies:    []string{},
			},
		},
		Limits: Limits{
			MaxRequestBodyBytes:    10485760,
			RequestBodyReadTimeout: Duration(30 * time.Second),
			MaxRequestDuration:     Duration(10 * time.Minute),
			DefaultOutputTokens:    4096,
			TimeZone:               "UTC",
			OnUnknownPrice:         "refuse",
			OnStoreFailure:         "refuse",
			ReconcileInterval:      Duration(5 * time.Minute),
			Store: LimitsStore{Kind: "memory", Valkey: LimitsStoreValkey{
				Addresses:      []string{},
				TLS:            LimitsStoreTLS{Mode: "verify-full"},
				KeyPrefix:      "pandokos",
				Timeout:        Duration(100 * time.Millisecond),
				ConnectTimeout: Duration(2 * time.Second),
			}},
			Location: time.UTC,
		},
		Upstream: Upstream{ConnectTimeout: Duration(10 * time.Second)},
		Shutdown: Shutdown{DrainTimeout: Duration(30 * time.Second)},
		Cache: Cache{
			PrincipalTTL:  Duration(30 * time.Second),
			CredentialTTL: Duration(30 * time.Second),
			DataKeyTTL:    Duration(5 * time.Minute),
			CatalogTTL:    Duration(30 * time.Second),
			LimitsTTL:     Duration(30 * time.Second),
		},
		Pricing: Pricing{
			ImportAtStart:   true,
			DefaultCurrency: "USD",
			Refresh:         PricingRefresh{URL: DefaultPriceURL, Interval: Duration(24 * time.Hour)},
		},
		Ledger: Ledger{
			FlushInterval:        Duration(50 * time.Millisecond),
			BatchSize:            500,
			BufferSize:           10000,
			ShutdownFlushTimeout: Duration(10 * time.Second),
		},
		Telemetry: Telemetry{
			OTLP:    TelemetryOTLP{Protocol: "http/protobuf", Timeout: Duration(10 * time.Second)},
			Traces:  TelemetryTraces{SampleRatio: 1},
			Metrics: TelemetryMetrics{OTLP: true, ExportInterval: Duration(60 * time.Second)},
		},
		Tokens: Tokens{
			Enabled:       true,
			MaxTokenBytes: 8192,
			ClockSkew:     Duration(60 * time.Second),
			MaxLifetime:   Duration(24 * time.Hour),
			PrivateHosts:  []string{},
			JWKS: TokensJWKS{
				FetchTimeout:       Duration(5 * time.Second),
				RefreshInterval:    Duration(15 * time.Minute),
				MinRefetchInterval: Duration(10 * time.Second),
				MaxStale:           Duration(6 * time.Hour),
			},
		},
		Auth:        authDefaults(),
		Idempotency: Idempotency{Retention: Duration(24 * time.Hour)},
		Retention:   Retention{UsageMonths: 24, AuditMonths: 24},
		Events:      eventsDefaults(),

		CredentialBroker: CredentialBroker{Networks: []string{}, Call: defaultBrokerCall(), OAuth: defaultBrokerOAuth()},
		Reports:          Reports{RollupInterval: Duration(time.Minute)},
		TenantDeletion:   TenantDeletion{GracePeriod: Duration(168 * time.Hour), Interval: Duration(time.Minute)},
		Support:          Support{Enabled: true, MaxDuration: Duration(time.Hour)},
		Pseudonymization: Pseudonymization{
			Recognizer: Recognizer{RequestTimeout: Duration(10 * time.Second), MaxRequestBytes: 262144},
			Gateway: ProtectedCalls{ProtectTimeout: Duration(20 * time.Second), MaxCharacters: 1000000, MaxNewValues: 2000,
				RecognizerConcurrency: 2, RecognizerCache: 67108864},
		},
		Vault: Vault{KEK: VaultKEK{Provider: "local", Transit: VaultKEKTransit{
			Mount:                 "transit",
			Auth:                  VaultKEKTransitAuth{AppRole: VaultKEKTransitAppRole{Mount: "approle"}},
			RequestTimeout:        Duration(2 * time.Second),
			MaxConcurrentRequests: 32,
			OrganizationKeys:      VaultKEKOrgKeys{Prefix: "pandokos-org-"},
		}}},
		Database: Database{
			Name:           "pandokos",
			TLS:            DatabaseTLS{Mode: "verify-full"},
			ConnectTimeout: Duration(5 * time.Second),
			Gateway:        DatabaseRole{User: "pandokos_gateway", MaxConnections: 10},
			Admin:          DatabaseRole{User: "pandokos_admin", MaxConnections: 10},
			Worker:         DatabaseRole{User: "pandokos_worker", MaxConnections: 5},
			Owner:          DatabaseOwner{User: "pandokos_owner"},
		},
	}
}

// Tenancy configures the tier of the cell (sprint 8.3, section 5.1): the one organization it serves
// and its name. Both are read by serve, config check and organization-move.
type Tenancy struct {
	RemovedTenancy     `yaml:",inline"`
	PinnedOrganization string `yaml:"pinned_organization"`
	CellName           string `yaml:"cell_name"`
}
