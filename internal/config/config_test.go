package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

const envKEKFile = "PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE"

func randomSecret(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "pw-" + hex.EncodeToString(b)
}

// dbServeEnv sets the database variables that the serve purpose needs: the address, the TLS mode
// (disable, so that no CA file is needed) and the three runtime password files.
func dbServeEnv(t *testing.T) []string {
	t.Helper()
	return []string{
		"PANDOKOS_DATABASE_ADDRESS=127.0.0.1:5432",
		"PANDOKOS_DATABASE_TLS_MODE=disable",
		"PANDOKOS_DATABASE_GATEWAY_PASSWORD_FILE=" + testutil.WriteSecret(t, "db_gateway", randomSecret(t)),
		"PANDOKOS_DATABASE_ADMIN_PASSWORD_FILE=" + testutil.WriteSecret(t, "db_admin", randomSecret(t)),
		"PANDOKOS_DATABASE_WORKER_PASSWORD_FILE=" + testutil.WriteSecret(t, "db_worker", randomSecret(t)),
	}
}

// validSource returns a Source for the serve purpose with the key-encryption key file and the
// database settings in the environment.
func validSource(t *testing.T) Source {
	t.Helper()
	return Source{Environ: append([]string{
		envKEKFile + "=" + testutil.WriteKEK(t),
	}, dbServeEnv(t)...)}
}

// validInitSource returns a Source for the init purpose: the address, the TLS mode and the admin
// password file only.
func validInitSource(t *testing.T) Source {
	t.Helper()
	return Source{Purpose: PurposeInit, Environ: []string{
		"PANDOKOS_DATABASE_ADDRESS=127.0.0.1:5432",
		"PANDOKOS_DATABASE_TLS_MODE=disable",
		"PANDOKOS_DATABASE_ADMIN_PASSWORD_FILE=" + testutil.WriteSecret(t, "db_admin", randomSecret(t)),
	}}
}

// pair writes a certificate and its key valid in the given window and returns the two paths.
func pair(t *testing.T, notBefore, notAfter time.Time) (certFile, keyFile string) {
	t.Helper()
	ca, err := testcert.NewCA(48 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := ca.Issue([]string{"localhost"}, nil, notBefore, notAfter)
	if err != nil {
		t.Fatal(err)
	}
	_, certFile, keyFile, err = testcert.WriteFiles(t.TempDir(), ca, certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

// validPair returns a pair that is valid for a month.
func validPair(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	return pair(t, time.Now().Add(-time.Hour), time.Now().Add(30*24*time.Hour))
}

// validMigrateSource returns a Source for the migrate purpose: the address, the TLS mode and
// the owner password file only.
func validMigrateSource(t *testing.T) Source {
	t.Helper()
	return Source{Purpose: PurposeMigrate, Environ: []string{
		"PANDOKOS_DATABASE_ADDRESS=127.0.0.1:5432",
		"PANDOKOS_DATABASE_TLS_MODE=disable",
		"PANDOKOS_DATABASE_OWNER_PASSWORD_FILE=" + testutil.WriteSecret(t, "db_owner", randomSecret(t)),
	}}
}

// without returns environ minus the variables with the given names.
func without(environ []string, names ...string) []string {
	var out []string
outer:
	for _, e := range environ {
		for _, n := range names {
			if strings.HasPrefix(e, n+"=") {
				continue outer
			}
		}
		out = append(out, e)
	}
	return out
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pandokos.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func problemKeys(err error) []string {
	var ve *ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	var keys []string
	for _, p := range ve.Problems {
		keys = append(keys, p.Key)
	}
	return keys
}

func hasProblem(err error, key string) bool {
	for _, k := range problemKeys(err) {
		if k == key {
			return true
		}
	}
	return false
}

func mustLoad(t *testing.T, src Source) (*Config, []Warning) {
	t.Helper()
	c, w, err := Load(src)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return c, w
}

func TestDefaults(t *testing.T) {
	d := Defaults()
	checks := []struct {
		key  string
		got  any
		want any
	}{
		{"log.level", d.Log.Level, "info"},
		{"listeners.inference.address", d.Listeners.Inference.Address, "0.0.0.0:8080"},
		{"listeners.inference.read_header_timeout", time.Duration(d.Listeners.Inference.ReadHeaderTimeout), 10 * time.Second},
		{"listeners.inference.idle_timeout", time.Duration(d.Listeners.Inference.IdleTimeout), 120 * time.Second},
		{"listeners.inference.max_header_bytes", d.Listeners.Inference.MaxHeaderBytes, 65536},
		{"listeners.inference.tls.cert_file", d.Listeners.Inference.TLS.CertFile, ""},
		{"listeners.inference.tls.key_file", d.Listeners.Inference.TLS.KeyFile, ""},
		{"listeners.inference.tls.min_version", d.Listeners.Inference.TLS.MinVersion, "TLS1.2"},
		{"listeners.admin.address", d.Listeners.Admin.Address, "127.0.0.1:8081"},
		{"listeners.admin.read_header_timeout", time.Duration(d.Listeners.Admin.ReadHeaderTimeout), 10 * time.Second},
		{"listeners.admin.idle_timeout", time.Duration(d.Listeners.Admin.IdleTimeout), 120 * time.Second},
		{"listeners.admin.max_header_bytes", d.Listeners.Admin.MaxHeaderBytes, 65536},
		{"listeners.admin.tls.cert_file", d.Listeners.Admin.TLS.CertFile, ""},
		{"listeners.admin.tls.key_file", d.Listeners.Admin.TLS.KeyFile, ""},
		{"listeners.admin.tls.min_version", d.Listeners.Admin.TLS.MinVersion, "TLS1.2"},
		{"listeners.admin.allow_plaintext", d.Listeners.Admin.AllowPlaintext, false},
		{"limits.max_request_body_bytes", d.Limits.MaxRequestBodyBytes, int64(10485760)},
		{"limits.request_body_read_timeout", time.Duration(d.Limits.RequestBodyReadTimeout), 30 * time.Second},
		{"limits.max_request_duration", time.Duration(d.Limits.MaxRequestDuration), 10 * time.Minute},
		{"limits.default_output_tokens", d.Limits.DefaultOutputTokens, int64(4096)},
		{"limits.time_zone", d.Limits.TimeZone, "UTC"},
		{"limits.on_unknown_price", d.Limits.OnUnknownPrice, "refuse"},
		{"limits.on_store_failure", d.Limits.OnStoreFailure, "refuse"},
		{"limits.reconcile_interval", time.Duration(d.Limits.ReconcileInterval), 5 * time.Minute},
		{"upstream.connect_timeout", time.Duration(d.Upstream.ConnectTimeout), 10 * time.Second},
		{"shutdown.drain_timeout", time.Duration(d.Shutdown.DrainTimeout), 30 * time.Second},
		{"cache.principal_ttl", time.Duration(d.Cache.PrincipalTTL), 30 * time.Second},
		{"cache.credential_ttl", time.Duration(d.Cache.CredentialTTL), 30 * time.Second},
		{"cache.data_key_ttl", time.Duration(d.Cache.DataKeyTTL), 5 * time.Minute},
		{"cache.catalog_ttl", time.Duration(d.Cache.CatalogTTL), 30 * time.Second},
		{"cache.limits_ttl", time.Duration(d.Cache.LimitsTTL), 30 * time.Second},
		{"database.address", d.Database.Address, ""},
		{"database.direct_address", d.Database.DirectAddress, ""},
		{"database.name", d.Database.Name, "pandokos"},
		{"database.tls.mode", d.Database.TLS.Mode, "verify-full"},
		{"database.tls.ca_file", d.Database.TLS.CAFile, ""},
		{"database.connect_timeout", time.Duration(d.Database.ConnectTimeout), 5 * time.Second},
		{"database.gateway.user", d.Database.Gateway.User, "pandokos_gateway"},
		{"database.gateway.password_file", d.Database.Gateway.PasswordFile, ""},
		{"database.gateway.max_connections", d.Database.Gateway.MaxConnections, 10},
		{"database.admin.user", d.Database.Admin.User, "pandokos_admin"},
		{"database.admin.password_file", d.Database.Admin.PasswordFile, ""},
		{"database.admin.max_connections", d.Database.Admin.MaxConnections, 10},
		{"database.worker.user", d.Database.Worker.User, "pandokos_worker"},
		{"database.worker.password_file", d.Database.Worker.PasswordFile, ""},
		{"database.worker.max_connections", d.Database.Worker.MaxConnections, 5},
		{"database.owner.user", d.Database.Owner.User, "pandokos_owner"},
		{"database.owner.password_file", d.Database.Owner.PasswordFile, ""},
		{"vault.kek.provider", d.Vault.KEK.Provider, "local"},
		{"vault.kek.local.key_file", d.Vault.KEK.Local.KeyFile, ""},
		{"upstream.tls.ca_file", d.Upstream.TLS.CAFile, ""},
		{"upstream.proxy.url", d.Upstream.Proxy.URL, ""},
		{"pricing.import_at_start", d.Pricing.ImportAtStart, true},
		{"pricing.default_currency", d.Pricing.DefaultCurrency, "USD"},
		{"pricing.refresh.enabled", d.Pricing.Refresh.Enabled, false},
		{"pricing.refresh.url", d.Pricing.Refresh.URL, "https://raw.githubusercontent.com/pydantic/genai-prices/main/prices/new_data/v2/data.json"},
		{"pricing.refresh.interval", time.Duration(d.Pricing.Refresh.Interval), 24 * time.Hour},
		{"ledger.flush_interval", time.Duration(d.Ledger.FlushInterval), 50 * time.Millisecond},
		{"ledger.batch_size", d.Ledger.BatchSize, 500},
		{"ledger.buffer_size", d.Ledger.BufferSize, 10000},
		{"ledger.shutdown_flush_timeout", time.Duration(d.Ledger.ShutdownFlushTimeout), 10 * time.Second},
		{"telemetry.otlp.endpoint", d.Telemetry.OTLP.Endpoint, ""},
		{"telemetry.otlp.protocol", d.Telemetry.OTLP.Protocol, "http/protobuf"},
		{"telemetry.otlp.headers_file", d.Telemetry.OTLP.HeadersFile, ""},
		{"telemetry.otlp.timeout", time.Duration(d.Telemetry.OTLP.Timeout), 10 * time.Second},
		{"telemetry.traces.sample_ratio", d.Telemetry.Traces.SampleRatio, 1.0},
		{"telemetry.traces.propagate", d.Telemetry.Traces.Propagate, false},
		{"telemetry.metrics.otlp", d.Telemetry.Metrics.OTLP, true},
		{"telemetry.metrics.export_interval", time.Duration(d.Telemetry.Metrics.ExportInterval), 60 * time.Second},
		{"telemetry.metrics.prometheus", d.Telemetry.Metrics.Prometheus, false},
		{"telemetry.resource.attributes", d.Telemetry.Resource.Attributes, ""},
		{"listeners.admin.tls.hsts_max_age", time.Duration(d.Listeners.Admin.TLS.HSTSMaxAge), 8760 * time.Hour},
		{"security.strict_secret_files", d.Security.StrictSecretFiles, false},
	}
	for _, c := range checks {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: got %v, want %v", c.key, c.got, c.want)
		}
	}
}

var wantKeys = []string{
	"log.level",
	"listeners.inference.address",
	"listeners.inference.read_header_timeout",
	"listeners.inference.idle_timeout",
	"listeners.inference.max_header_bytes",
	"listeners.inference.tls.cert_file",
	"listeners.inference.tls.key_file",
	"listeners.inference.tls.min_version",
	"listeners.admin.address",
	"listeners.admin.read_header_timeout",
	"listeners.admin.idle_timeout",
	"listeners.admin.max_header_bytes",
	"listeners.admin.tls.cert_file",
	"listeners.admin.tls.key_file",
	"listeners.admin.tls.min_version",
	"listeners.admin.tls.hsts_max_age",
	"listeners.admin.allow_plaintext",
	"listeners.admin.trusted_proxies",
	"listeners.health.address",
	"listeners.health.metrics_token_file",
	"security.strict_secret_files",
	"limits.max_request_body_bytes",
	"limits.request_body_read_timeout",
	"limits.max_request_duration",
	"limits.default_output_tokens",
	"limits.time_zone",
	"limits.on_unknown_price",
	"limits.on_store_failure",
	"limits.reconcile_interval",
	"limits.store.kind",
	"limits.store.valkey.addresses",
	"limits.store.valkey.sentinel.master_name",
	"limits.store.valkey.sentinel.password_file",
	"limits.store.valkey.username",
	"limits.store.valkey.password_file",
	"limits.store.valkey.tls.mode",
	"limits.store.valkey.tls.ca_file",
	"limits.store.valkey.key_prefix",
	"limits.store.valkey.timeout",
	"limits.store.valkey.connect_timeout",
	"upstream.connect_timeout",
	"upstream.tls.ca_file",
	"upstream.proxy.url",
	"shutdown.drain_timeout",
	"shutdown.readiness_delay",
	"cache.principal_ttl",
	"cache.credential_ttl",
	"cache.data_key_ttl",
	"cache.catalog_ttl",
	"cache.limits_ttl",
	"database.address",
	"database.direct_address",
	"database.name",
	"database.tls.mode",
	"database.tls.ca_file",
	"database.connect_timeout",
	"database.gateway.user",
	"database.gateway.password_file",
	"database.gateway.max_connections",
	"database.admin.user",
	"database.admin.password_file",
	"database.admin.max_connections",
	"database.worker.user",
	"database.worker.password_file",
	"database.worker.max_connections",
	"database.owner.user",
	"database.owner.password_file",
	"vault.kek.provider",
	"vault.kek.local.key_file",
	"vault.kek.local.unwrap_key_files",
	"vault.kek.transit.address",
	"vault.kek.transit.namespace",
	"vault.kek.transit.mount",
	"vault.kek.transit.key_name",
	"vault.kek.transit.tls.ca_file",
	"vault.kek.transit.auth.method",
	"vault.kek.transit.auth.token_file",
	"vault.kek.transit.auth.approle.mount",
	"vault.kek.transit.auth.approle.role_id_file",
	"vault.kek.transit.auth.approle.secret_id_file",
	"vault.kek.transit.request_timeout",
	"vault.kek.transit.max_concurrent_requests",
	"vault.kek.transit.start_timeout",
	"vault.kek.transit.allow_exportable_key",
	"vault.kek.transit.organization_keys.enabled",
	"vault.kek.transit.organization_keys.prefix",
	"pricing.import_at_start",
	"pricing.default_currency",
	"pricing.refresh.enabled",
	"pricing.refresh.url",
	"pricing.refresh.interval",
	"ledger.flush_interval",
	"ledger.batch_size",
	"ledger.buffer_size",
	"ledger.shutdown_flush_timeout",
	"telemetry.otlp.endpoint",
	"telemetry.otlp.protocol",
	"telemetry.otlp.headers_file",
	"telemetry.otlp.timeout",
	"telemetry.traces.sample_ratio",
	"telemetry.traces.propagate",
	"telemetry.metrics.otlp",
	"telemetry.metrics.export_interval",
	"telemetry.metrics.prometheus",
	"telemetry.resource.attributes",
	"tokens.enabled",
	"tokens.max_token_bytes",
	"tokens.clock_skew",
	"tokens.max_lifetime",
	"tokens.private_hosts",
	"tokens.jwks.fetch_timeout",
	"tokens.jwks.refresh_interval",
	"tokens.jwks.min_refetch_interval",
	"tokens.jwks.max_stale",
	"tokens.admin_listener",
	"auth.public_origin",
	"auth.local.enabled",
	"auth.local.password_min_length",
	"auth.local.generated_password_ttl",
	"auth.local.max_failures",
	"auth.local.failure_window",
	"auth.local.lock_duration",
	"auth.local.source_max_failures",
	"auth.local.argon2.memory_kib",
	"auth.local.argon2.iterations",
	"auth.local.argon2.parallelism",
	"auth.local.max_concurrent_hashes",
	"auth.session.idle_timeout",
	"auth.session.absolute_lifetime",
	"auth.session.max_per_user",
	"auth.oidc.enabled",
	"auth.oidc.issuer",
	"auth.oidc.client_id",
	"auth.oidc.client_secret_file",
	"auth.oidc.client_auth",
	"auth.oidc.scopes",
	"auth.oidc.algorithms",
	"auth.oidc.display_name",
	"auth.oidc.name_claim",
	"auth.oidc.email_claim",
	"auth.oidc.groups_claim",
	"auth.oidc.group_mappings",
	"auth.oidc.auto_provision",
	"auth.oidc.private_hosts",
	"auth.oidc.post_sign_in_path",
	"auth.organization_oidc.enabled",
	"auth.organization_oidc.private_hosts",
	"idempotency.retention",
	"support.enabled",
	"support.max_duration",
	"credential-broker.private_networks",
	"credential-broker.call.enabled",
	"credential-broker.call.timeout",
	"credential-broker.call.max_duration",
	"credential-broker.call.max_request_body_bytes",
	"credential-broker.call.max_concurrent",
	"credential-broker.call.max_concurrent_per_tenant",
	"credential-broker.call.record_retention",
	"credential-broker.oauth.token_timeout",
	"credential-broker.oauth.public_origin",
	"tenant_deletion.grace_period",
	"tenant_deletion.interval",
	"pseudonymization.recognizer.address",
	"pseudonymization.recognizer.local_networks",
	"pseudonymization.recognizer.tls.ca_file",
	"pseudonymization.recognizer.tls.client_cert_file",
	"pseudonymization.recognizer.tls.client_key_file",
	"pseudonymization.recognizer.request_timeout",
	"pseudonymization.recognizer.max_request_bytes",
	"pseudonymization.recognizer.model_digest",
	"pseudonymization.gateway.protect_timeout",
	"pseudonymization.gateway.max_characters",
	"pseudonymization.gateway.max_new_values",
	"pseudonymization.gateway.recognizer_concurrency",
	"pseudonymization.gateway.recognizer_cache",
	"reports.rollup_interval",
	"retention.usage_months",
	"retention.audit_months",
	"events.source",
	"events.retention",
	"events.relay.interval",
	"events.relay.workers",
	"events.relay.batch_size",
	"events.delivery.timeout",
	"events.delivery.max_attempts",
	"events.delivery.backoff_max",
	"events.webhook.private_hosts",
	"tenancy.pinned_organization",
	"tenancy.cell_name",
	"listeners.inference.tls.request_client_certificate",
	"listeners.admin.tls.request_client_certificate",
}

var wantDefaultText = []string{"info", "0.0.0.0:8080", "10s", "120s", "65536", "", "", "TLS1.2",
	"127.0.0.1:8081", "10s", "120s", "65536", "", "", "TLS1.2", "8760h", "false", "", "", "", "false",
	"10485760", "30s", "10m", "4096", "UTC", "refuse", "refuse", "5m",
	"memory", "", "", "", "", "", "verify-full", "", "pandokos", "100ms", "2s",
	"10s", "", "", "30s", "0s", "30s", "30s", "5m", "30s", "30s",
	"", "", "pandokos", "verify-full", "", "5s", "pandokos_gateway", "", "10", "pandokos_admin", "", "10", "pandokos_worker", "", "5", "pandokos_owner", "",
	"local", "", "",
	"", "", "transit", "", "", "", "", "approle", "", "", "2s", "32", "0", "false", "false", "pandokos-org-",
	"true", "USD", "false", "https://raw.githubusercontent.com/pydantic/genai-prices/main/prices/new_data/v2/data.json", "24h",
	"50ms", "500", "10000", "10s", "", "http/protobuf", "", "10s", "1", "false", "true", "60s", "false", "",
	"true", "8192", "60s", "24h", "", "5s", "15m", "10s", "6h",
	"false", "", "true", "12", "72h", "10", "15m", "15m", "50", "65536", "3", "1", "4", "30m", "12h", "10",
	"false", "", "", "", "basic", "openid profile email", "RS256 ES256", "Single sign-on", "name", "email", "groups", "", "false", "", "/", "true", "", "24h", "true", "1h", "", "false", "60s", "5m", "10485760", "128", "32", "2160h", "10s", "", "168h", "1m", "", "", "", "", "", "10s", "262144", "", "20s", "1000000", "2000", "2", "67108864",
	"1m", "24", "24",
	"urn:pandokos", "168h", "1s", "4", "100", "10s", "10", "15m", ""}

func leafKeys(t reflect.Type, prefix string, out *[]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if f.Anonymous && opts == "inline" {
			leafKeys(f.Type, prefix, out)
			continue
		}
		if tag == "" || tag == "-" {
			continue
		}
		name := prefix + tag
		if f.Type.Kind() == reflect.Struct {
			leafKeys(f.Type, name+".", out)
			continue
		}
		*out = append(*out, name)
	}
}

func TestKeysTable(t *testing.T) {
	keys := Keys()
	var names []string
	seenEnv := map[string]bool{}
	for _, k := range keys {
		names = append(names, k.Name)
		want := "PANDOKOS_" + strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(k.Name))
		if k.Env != want {
			t.Errorf("%s: env %q, want %q", k.Name, k.Env, want)
		}
		if seenEnv[k.Env] {
			t.Errorf("duplicate env name %s", k.Env)
		}
		seenEnv[k.Env] = true
		if strings.HasPrefix(k.Name, "service") || strings.HasPrefix(k.Name, "port") || strings.HasPrefix(k.Name, "cli") {
			t.Errorf("key %s starts with a reserved prefix", k.Name)
		}
		segments := strings.Split(k.Name, ".")
		if segments[len(segments)-1] == "port" {
			t.Errorf("key %s has port as its last segment: Kubernetes service links would collide", k.Name)
		}
		for _, seg := range segments {
			if strings.HasPrefix(seg, "service_") {
				t.Errorf("key %s has a segment that starts with service_", k.Name)
			}
		}
		if k.Type == "" || k.Description == "" {
			t.Errorf("%s: type or description empty", k.Name)
		}
	}
	if !reflect.DeepEqual(names, wantKeys) {
		t.Errorf("Keys() = %v, want %v", names, wantKeys)
	}
	for i, k := range keys {
		if i < len(wantDefaultText) && k.Default != wantDefaultText[i] {
			t.Errorf("%s: default text %q, want %q", k.Name, k.Default, wantDefaultText[i])
		}
	}
	var fromStruct []string
	leafKeys(reflect.TypeOf(Config{}), "", &fromStruct)
	// The table lists tenant_deletion with the other serve keys of the jobs; the structure ends with it.
	sortedStruct, sortedWant := append([]string(nil), fromStruct...), append([]string(nil), wantKeys...)
	sort.Strings(sortedStruct)
	sort.Strings(sortedWant)
	if !reflect.DeepEqual(sortedStruct, sortedWant) {
		t.Errorf("struct leaves = %v, want %v", fromStruct, wantKeys)
	}
}

// keyCase gives two valid values per key; yamlInt marks keys that are integers in YAML.
type keyCase struct {
	key, a, b string
	yamlInt   bool // an integer in YAML
	yamlBool  bool // a boolean in YAML
	tlsFile   bool // a certificate or key file: only meaningful as a pair, tested by TestListenerTLS
}

func keyCases(t *testing.T) []keyCase {
	t.Helper()
	d := t.TempDir()
	mk := func(name, v string) string {
		p := filepath.Join(d, name)
		if err := os.WriteFile(p, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	infCert, infKey := validPair(t)
	admCert, admKey := validPair(t)
	return []keyCase{
		{key: "log.level", a: "debug", b: "warn"},
		{key: "listeners.inference.address", a: "127.0.0.1:1111", b: "127.0.0.1:2222"},
		{key: "listeners.inference.read_header_timeout", a: "11s", b: "12s"},
		{key: "listeners.inference.idle_timeout", a: "21s", b: "22s"},
		{key: "listeners.inference.max_header_bytes", a: "16384", b: "32768", yamlInt: true},
		{key: "listeners.inference.tls.cert_file", a: infCert, b: admCert, tlsFile: true},
		{key: "listeners.inference.tls.key_file", a: infKey, b: admKey, tlsFile: true},
		{key: "listeners.inference.tls.min_version", a: "TLS1.3", b: "TLS1.2"},
		{key: "listeners.admin.address", a: "127.0.0.1:3333", b: "127.0.0.1:4444"},
		{key: "listeners.admin.read_header_timeout", a: "13s", b: "14s"},
		{key: "listeners.admin.idle_timeout", a: "23s", b: "24s"},
		{key: "listeners.admin.max_header_bytes", a: "9192", b: "17384", yamlInt: true},
		{key: "listeners.admin.tls.cert_file", a: admCert, b: infCert, tlsFile: true},
		{key: "listeners.admin.tls.key_file", a: admKey, b: infKey, tlsFile: true},
		{key: "listeners.admin.tls.min_version", a: "TLS1.3", b: "TLS1.2"},
		{key: "listeners.admin.tls.hsts_max_age", a: "1h0m0s", b: "2h0m0s"},
		{key: "listeners.admin.allow_plaintext", a: "true", b: "false", yamlBool: true},
		{key: "security.strict_secret_files", a: "true", b: "false", yamlBool: true},
		{key: "cache.principal_ttl", a: "11s", b: "12s"},
		{key: "cache.credential_ttl", a: "13s", b: "14s"},
		{key: "cache.data_key_ttl", a: "3m", b: "4m"},
		{key: "credential-broker.call.enabled", a: "true", b: "false", yamlBool: true},
		{key: "credential-broker.call.timeout", a: "31s", b: "32s"},
		{key: "credential-broker.call.max_duration", a: "6m", b: "7m"},
		{key: "credential-broker.call.max_request_body_bytes", a: "2048", b: "4096", yamlInt: true},
		{key: "credential-broker.call.max_concurrent", a: "7", b: "8", yamlInt: true},
		{key: "credential-broker.call.max_concurrent_per_tenant", a: "5", b: "6", yamlInt: true},
		{key: "credential-broker.oauth.token_timeout", a: "9s", b: "11s"},
		{key: "credential-broker.oauth.public_origin", a: "https://a.example.test", b: "https://b.example.test:8443"},
		{key: "database.direct_address", a: "db-direct-a.example.test:5432", b: "db-direct-b.example.test:6432"},
		{key: "limits.max_request_body_bytes", a: "2048", b: "4096", yamlInt: true},
		{key: "limits.request_body_read_timeout", a: "31s", b: "32s"},
		{key: "limits.max_request_duration", a: "41s", b: "42s"},
		{key: "upstream.connect_timeout", a: "5s", b: "6s"},
		{key: "shutdown.drain_timeout", a: "7s", b: "8s"},
		{key: "database.address", a: "db-a.example.test:5432", b: "db-b.example.test:6432"},
		{key: "database.name", a: "dba", b: "dbb"},
		{key: "database.tls.mode", a: "disable", b: "verify-full"},
		{key: "database.tls.ca_file", a: testutil.WriteCA(t), b: testutil.WriteCA(t)},
		{key: "database.connect_timeout", a: "3s", b: "4s"},
		{key: "database.gateway.user", a: "gw-a", b: "gw-b"},
		{key: "database.gateway.password_file", a: mk("gwp_a", "pw-gateway-a"), b: mk("gwp_b", "pw-gateway-b")},
		{key: "database.gateway.max_connections", a: "21", b: "22", yamlInt: true},
		{key: "database.admin.user", a: "adm-a", b: "adm-b"},
		{key: "database.admin.password_file", a: mk("adp_a", "pw-admin-a"), b: mk("adp_b", "pw-admin-b")},
		{key: "database.admin.max_connections", a: "31", b: "32", yamlInt: true},
		{key: "database.worker.user", a: "wk-a", b: "wk-b"},
		{key: "database.worker.password_file", a: mk("wkp_a", "pw-worker-a"), b: mk("wkp_b", "pw-worker-b")},
		{key: "database.worker.max_connections", a: "41", b: "42", yamlInt: true},
		{key: "database.owner.user", a: "own-a", b: "own-b"},
		{key: "database.owner.password_file", a: mk("owp_a", "pw-owner-a"), b: mk("owp_b", "pw-owner-b")},
		{key: "vault.kek.provider", a: "local", b: "local"},
		{key: "vault.kek.local.key_file", a: testutil.WriteKEK(t), b: testutil.WriteKEK(t)},
		{key: "upstream.tls.ca_file", a: testutil.WriteCA(t), b: testutil.WriteCA(t)},
		{key: "upstream.proxy.url", a: "http://proxy-a.example.test:3128", b: "https://proxy-b.example.test:3129"},
		{key: "pseudonymization.recognizer.address", a: "http://recognizer-a.example.test:8090", b: "http://recognizer-b.example.test:8090"},
	}
}

func yamlFor(key, value string, isInt bool) string { // isInt: written without quotes
	parts := strings.Split(key, ".")
	var sb strings.Builder
	for i, p := range parts {
		sb.WriteString(strings.Repeat("  ", i) + p + ":")
		if i < len(parts)-1 {
			sb.WriteString("\n")
		}
	}
	if isInt {
		sb.WriteString(" " + value + "\n")
	} else {
		sb.WriteString(" '" + value + "'\n")
	}
	return sb.String()
}

func field(c *Config, key string) string {
	switch key {
	case "log.level":
		return c.Log.Level
	case "listeners.inference.address":
		return c.Listeners.Inference.Address
	case "listeners.inference.read_header_timeout":
		return time.Duration(c.Listeners.Inference.ReadHeaderTimeout).String()
	case "listeners.inference.idle_timeout":
		return time.Duration(c.Listeners.Inference.IdleTimeout).String()
	case "listeners.inference.max_header_bytes":
		return strconv.Itoa(c.Listeners.Inference.MaxHeaderBytes)
	case "listeners.inference.tls.cert_file":
		return c.Listeners.Inference.TLS.CertFile
	case "listeners.inference.tls.key_file":
		return c.Listeners.Inference.TLS.KeyFile
	case "listeners.inference.tls.min_version":
		return c.Listeners.Inference.TLS.MinVersion
	case "listeners.admin.address":
		return c.Listeners.Admin.Address
	case "listeners.admin.read_header_timeout":
		return time.Duration(c.Listeners.Admin.ReadHeaderTimeout).String()
	case "listeners.admin.idle_timeout":
		return time.Duration(c.Listeners.Admin.IdleTimeout).String()
	case "listeners.admin.max_header_bytes":
		return strconv.Itoa(c.Listeners.Admin.MaxHeaderBytes)
	case "listeners.admin.tls.cert_file":
		return c.Listeners.Admin.TLS.CertFile
	case "listeners.admin.tls.key_file":
		return c.Listeners.Admin.TLS.KeyFile
	case "listeners.admin.tls.min_version":
		return c.Listeners.Admin.TLS.MinVersion
	case "listeners.admin.tls.hsts_max_age":
		return time.Duration(c.Listeners.Admin.TLS.HSTSMaxAge).String()
	case "security.strict_secret_files":
		return strconv.FormatBool(c.Security.StrictSecretFiles)
	case "listeners.admin.allow_plaintext":
		return strconv.FormatBool(c.Listeners.Admin.AllowPlaintext)
	case "cache.principal_ttl":
		return time.Duration(c.Cache.PrincipalTTL).String()
	case "cache.credential_ttl":
		return time.Duration(c.Cache.CredentialTTL).String()
	case "cache.data_key_ttl":
		return time.Duration(c.Cache.DataKeyTTL).String()
	case "vault.kek.provider":
		return c.Vault.KEK.Provider
	case "vault.kek.local.key_file":
		return c.Vault.KEK.Local.KeyFile
	case "database.direct_address":
		return c.Database.DirectAddress
	case "limits.max_request_body_bytes":
		return strconv.FormatInt(c.Limits.MaxRequestBodyBytes, 10)
	case "limits.request_body_read_timeout":
		return time.Duration(c.Limits.RequestBodyReadTimeout).String()
	case "limits.max_request_duration":
		return time.Duration(c.Limits.MaxRequestDuration).String()
	case "upstream.connect_timeout":
		return time.Duration(c.Upstream.ConnectTimeout).String()
	case "shutdown.drain_timeout":
		return time.Duration(c.Shutdown.DrainTimeout).String()
	case "database.address":
		return c.Database.Address
	case "database.name":
		return c.Database.Name
	case "database.tls.mode":
		return c.Database.TLS.Mode
	case "database.tls.ca_file":
		return c.Database.TLS.CAFile
	case "database.connect_timeout":
		return time.Duration(c.Database.ConnectTimeout).String()
	case "database.gateway.user":
		return c.Database.Gateway.User
	case "database.gateway.password_file":
		return c.Database.Gateway.PasswordFile
	case "database.gateway.max_connections":
		return strconv.Itoa(c.Database.Gateway.MaxConnections)
	case "database.admin.user":
		return c.Database.Admin.User
	case "database.admin.password_file":
		return c.Database.Admin.PasswordFile
	case "database.admin.max_connections":
		return strconv.Itoa(c.Database.Admin.MaxConnections)
	case "database.worker.user":
		return c.Database.Worker.User
	case "database.worker.password_file":
		return c.Database.Worker.PasswordFile
	case "database.worker.max_connections":
		return strconv.Itoa(c.Database.Worker.MaxConnections)
	case "database.owner.user":
		return c.Database.Owner.User
	case "database.owner.password_file":
		return c.Database.Owner.PasswordFile
	case "upstream.tls.ca_file":
		return c.Upstream.TLS.CAFile
	case "upstream.proxy.url":
		return c.Upstream.Proxy.URL
	case "credential-broker.call.enabled":
		return strconv.FormatBool(c.CredentialBroker.Call.Enabled)
	case "credential-broker.call.timeout":
		return time.Duration(c.CredentialBroker.Call.Timeout).String()
	case "credential-broker.call.max_duration":
		return time.Duration(c.CredentialBroker.Call.MaxDuration).String()
	case "credential-broker.call.max_request_body_bytes":
		return strconv.FormatInt(c.CredentialBroker.Call.MaxRequestBodyBytes, 10)
	case "credential-broker.call.max_concurrent":
		return strconv.Itoa(c.CredentialBroker.Call.MaxConcurrent)
	case "credential-broker.call.max_concurrent_per_tenant":
		return strconv.Itoa(c.CredentialBroker.Call.MaxConcurrentPerTenant)
	case "credential-broker.oauth.token_timeout":
		return time.Duration(c.CredentialBroker.OAuth.TokenTimeout).String()
	case "credential-broker.oauth.public_origin":
		return c.CredentialBroker.OAuth.PublicOrigin
	case "pseudonymization.recognizer.address":
		return c.Pseudonymization.Recognizer.Address
	}
	panic("unknown key " + key)
}

func normalize(key, v string) string {
	if strings.HasSuffix(key, "_timeout") || strings.HasSuffix(key, "_ttl") || strings.HasPrefix(key, "credential-broker.call.") && (strings.HasSuffix(key, ".timeout") || strings.HasSuffix(key, ".max_duration")) {
		d, err := time.ParseDuration(v)
		if err != nil {
			panic(err)
		}
		return d.String()
	}
	return v
}

// yamlOf renders the "a" value of every case, except the keys in skip, as one YAML document.
func yamlOf(t *testing.T, cases []keyCase, skip ...string) string {
	t.Helper()
	root := map[string]any{}
outer:
	for _, kc := range cases {
		for _, k := range skip {
			if kc.key == k {
				continue outer
			}
		}
		parts := strings.Split(kc.key, ".")
		m := root
		for _, p := range parts[:len(parts)-1] {
			sub, ok := m[p].(map[string]any)
			if !ok {
				sub = map[string]any{}
				m[p] = sub
			}
			m = sub
		}
		if kc.yamlBool {
			m[parts[len(parts)-1]] = kc.a == "true"
		} else if kc.yamlInt {
			n, err := strconv.Atoi(kc.a)
			if err != nil {
				t.Fatal(err)
			}
			m[parts[len(parts)-1]] = n
		} else {
			m[parts[len(parts)-1]] = kc.a
		}
	}
	b, err := yaml.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func caseOf(t *testing.T, cases []keyCase, key string) keyCase {
	t.Helper()
	for _, kc := range cases {
		if kc.key == key {
			return kc
		}
	}
	t.Fatalf("no case for %s", key)
	return keyCase{}
}

func TestLoadFile(t *testing.T) {
	cases := keyCases(t)
	// The CA file is only valid with TLS mode verify-full, which the other cases do not use.
	c, _ := mustLoad(t, Source{File: writeFile(t, yamlOf(t, cases, "database.tls.ca_file"))})
	for _, kc := range cases {
		if kc.key == "database.tls.ca_file" {
			continue
		}
		if got, want := field(c, kc.key), normalize(kc.key, kc.a); got != want {
			t.Errorf("%s: got %q, want %q", kc.key, got, want)
		}
	}
	if c.Upstream.TLS.RootCAs == nil {
		t.Error("the upstream roots were not built from the CA file")
	}
	if got, err := os.ReadFile(caseOf(t, cases, "vault.kek.local.key_file").a); err != nil || c.Vault.KEK.Local.Key.Reveal() != strings.TrimSpace(string(got)) {
		t.Errorf("the key-encryption key was not read from its file: %v", err)
	}
	if c.Listeners.Inference.TLS.Certificate == nil || c.Listeners.Admin.TLS.Certificate == nil {
		t.Error("the listener certificates were not loaded")
	}
	if c.Database.DirectHost != "db-direct-a.example.test" || c.Database.DirectPort != 5432 {
		t.Errorf("DirectHost and DirectPort: %q %d", c.Database.DirectHost, c.Database.DirectPort)
	}
	if c.Upstream.Proxy.ParsedURL == nil || c.Upstream.Proxy.ParsedURL.Host != "proxy-a.example.test:3128" {
		t.Error("the parsed proxy URL was not filled")
	}
	d := c.Database
	if d.Host != "db-a.example.test" || d.Port != 5432 {
		t.Errorf("Host and Port: %q %d", d.Host, d.Port)
	}
	if d.Gateway.Password.Reveal() != "pw-gateway-a" || d.Admin.Password.Reveal() != "pw-admin-a" || d.Worker.Password.Reveal() != "pw-worker-a" {
		t.Error("the runtime passwords were not read from their files")
	}
	if !d.Owner.Password.IsZero() {
		t.Error("serve must not read the owner password file")
	}

	t.Run("CA file", func(t *testing.T) {
		src := validSource(t)
		src.Environ = without(src.Environ, "PANDOKOS_DATABASE_TLS_MODE")
		ca := caseOf(t, cases, "database.tls.ca_file").a
		src.File = writeFile(t, "database:\n  tls:\n    ca_file: "+ca+"\n")
		got, _ := mustLoad(t, src)
		if got.Database.TLS.Mode != "verify-full" || got.Database.TLS.CAFile != ca {
			t.Errorf("TLS: %+v", got.Database.TLS)
		}
	})
}

func TestEnvironmentOverridesFile(t *testing.T) {
	for _, kc := range keyCases(t) {
		if kc.tlsFile {
			continue // a certificate and a key only mean something together: see TestListenerTLS
		}
		t.Run(kc.key, func(t *testing.T) {
			var envName string
			for _, k := range Keys() {
				if k.Name == kc.key {
					envName = k.Env
				}
			}
			// The base environment sets the two secret files, except the one under test, so the
			// file value is the only competitor of the environment value.
			drop := []string{envName}
			if kc.key == "database.tls.ca_file" {
				drop = append(drop, "PANDOKOS_DATABASE_TLS_MODE") // the CA file needs verify-full
			}
			base := without(validSource(t).Environ, drop...)
			file := writeFile(t, yamlFor(kc.key, kc.a, kc.yamlInt || kc.yamlBool))
			load := func(extra ...string) *Config {
				c, _ := mustLoad(t, Source{File: file, Environ: append(append([]string{}, base...), extra...)})
				return c
			}
			if got, want := field(load(), kc.key), normalize(kc.key, kc.a); got != want {
				t.Fatalf("file value: got %q want %q", got, want)
			}
			if got, want := field(load(envName+"="+kc.b), kc.key), normalize(kc.key, kc.b); got != want {
				t.Fatalf("environment value: got %q want %q", got, want)
			}
			if got, want := field(load(envName+"="), kc.key), normalize(kc.key, kc.a); got != want {
				t.Fatalf("empty variable must be ignored: got %q want %q", got, want)
			}
		})
	}
}

func TestNoFile(t *testing.T) {
	src := validSource(t)
	src.Environ = append(src.Environ, "PANDOKOS_LOG_LEVEL=warn", "PANDOKOS_LISTENERS_INFERENCE_ADDRESS=127.0.0.1:0")
	c, _ := mustLoad(t, src)
	if c.Log.Level != "warn" || c.Listeners.Inference.Address != "127.0.0.1:0" {
		t.Errorf("environment not applied: %+v", c.Log)
	}
	if c.Limits.MaxRequestBodyBytes != 10485760 {
		t.Error("defaults not applied")
	}
}

func TestUnknownKeyRejected(t *testing.T) {
	inputs := map[string]string{
		"unknown key":        "nope: 1\n",
		"secret as value":    "upstream:\n  proxy:\n    password: " + fixtures.CanaryProviderKey + "\n",
		"second document":    "log:\n  level: info\n---\nlog:\n  level: debug\n",
		"unknown nested key": "log:\n  levl: info\n",
	}
	for name, content := range inputs {
		t.Run(name, func(t *testing.T) {
			src := validSource(t)
			src.File = writeFile(t, content)
			_, _, err := Load(src)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !hasProblem(err, "file") {
				t.Errorf("no problem under key file: %v", err)
			}
			testutil.AssertNoCanary(t, "error text", err.Error())
		})
	}
	t.Run("empty file is valid", func(t *testing.T) {
		src := validSource(t)
		src.File = writeFile(t, "")
		mustLoad(t, src)
	})
	t.Run("unreadable file", func(t *testing.T) {
		src := validSource(t)
		src.File = filepath.Join(t.TempDir(), "missing.yaml")
		if _, _, err := Load(src); err == nil || !hasProblem(err, "file") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestYAMLErrorsDoNotQuoteValues(t *testing.T) {
	inputs := []string{
		"upstream: " + fixtures.CanaryProviderKey + "\n",
		"listeners:\n  inference:\n    max_header_bytes: " + fixtures.CanaryProviderKey + "\n",
		"log: [" + fixtures.CanaryProviderKey + "]\n",
		"log:\n  level: {" + fixtures.CanaryProviderKey + ": 1}\n",
	}
	for _, content := range inputs {
		src := validSource(t)
		src.File = writeFile(t, content)
		_, _, err := Load(src)
		if err == nil {
			t.Fatalf("expected an error for %q", content)
		}
		testutil.AssertNoCanary(t, "error text", err.Error())
		if strings.Contains(err.Error(), "canary") {
			t.Errorf("error quotes the value: %v", err)
		}
	}
}

func TestUnknownEnvironment(t *testing.T) {
	src := validSource(t)
	src.Environ = append(src.Environ,
		"PANDOKOS_FOO="+fixtures.CanaryPrompt,
		"PANDOKOS_SERVICE_HOST=10.0.0.1",
		"PANDOKOS_PORT=tcp://10.0.0.1:8080",
		"PANDOKOS_PORT_8080_TCP=tcp://10.0.0.1:8080",
		"PANDOKOS_DATABASE_PORT=tcp://10.0.0.1:5432",
		"PANDOKOS_FOO_SERVICE_HOST=10.0.0.1",
		"PANDOKOS_CONFIG=/nonexistent/ignored-here",
		"OTHER=1",
	)
	_, warnings := mustLoad(t, src)
	var env []Warning
	for _, w := range warnings {
		if w.Key == "environment" {
			env = append(env, w)
		}
	}
	if len(env) != 1 || env[0].Message != "unknown variable PANDOKOS_FOO ignored" {
		t.Fatalf("environment warnings: %+v", env)
	}
	for _, w := range warnings {
		testutil.AssertNoCanary(t, "warning", w.Key+" "+w.Message)
	}
}

func TestFileFromEnviron(t *testing.T) {
	if FileFromEnviron([]string{"A=1", "PANDOKOS_CONFIG=/x.yaml"}) != "/x.yaml" {
		t.Error("value not returned")
	}
	if FileFromEnviron([]string{"PANDOKOS_CONFIG="}) != "" || FileFromEnviron(nil) != "" {
		t.Error("empty expected")
	}
}

func TestValidation(t *testing.T) {
	rows := []struct{ key, value string }{
		{"log.level", "verbose"},
		{"listeners.inference.address", "nohost"},
		{"listeners.inference.address", ":99999"},
		{"listeners.inference.address", "host:port:extra"},
		{"listeners.inference.read_header_timeout", "0s"},
		{"listeners.inference.idle_timeout", "0s"},
		{"limits.request_body_read_timeout", "0s"},
		{"limits.max_request_duration", "0s"},
		{"upstream.connect_timeout", "0s"},
		{"shutdown.drain_timeout", "0s"},
		{"listeners.inference.max_header_bytes", "100"},
		{"listeners.inference.max_header_bytes", "2000000"},
		{"limits.max_request_body_bytes", "0"},
		{"limits.max_request_body_bytes", "104857601"},
	}
	envOf := map[string]string{}
	for _, k := range Keys() {
		envOf[k.Name] = k.Env
	}
	for _, r := range rows {
		t.Run(r.key+"="+r.value, func(t *testing.T) {
			src := validSource(t)
			src.Environ = append(src.Environ, envOf[r.key]+"="+r.value)
			_, _, err := Load(src)
			if err == nil || !hasProblem(err, r.key) {
				t.Fatalf("expected a problem under %s, got %v", r.key, err)
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("error is %T, want *ValidationError", err)
			}
		})
	}
	t.Run("valid addresses", func(t *testing.T) {
		for _, a := range []string{"127.0.0.1:0", ":8080", "localhost:9", "[::1]:80", "example.com:443"} {
			src := validSource(t)
			src.Environ = append(src.Environ, envOf["listeners.inference.address"]+"="+a)
			mustLoad(t, src)
		}
	})
}

func TestAllProblemsReported(t *testing.T) {
	src := validSource(t)
	src.Environ = append(src.Environ,
		"PANDOKOS_LOG_LEVEL=verbose",
		"PANDOKOS_LISTENERS_INFERENCE_ADDRESS=nohost",
		"PANDOKOS_LISTENERS_INFERENCE_MAX_HEADER_BYTES=100",
	)
	_, _, err := Load(src)
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("got %v", err)
	}
	if len(ve.Problems) != 3 {
		t.Fatalf("got %d problems: %v", len(ve.Problems), ve)
	}
	if !strings.Contains(ve.Error(), "log.level: ") || !strings.Contains(ve.Error(), "; ") {
		t.Errorf("Error() format: %q", ve.Error())
	}
}

func TestWarnings(t *testing.T) {
	envOf := map[string]string{}
	for _, k := range Keys() {
		envOf[k.Name] = k.Env
	}
	warn := func(t *testing.T, kv ...string) map[string]string {
		t.Helper()
		src := validSource(t)
		src.Environ = append(src.Environ, kv...)
		_, ws := mustLoad(t, src)
		out := map[string]string{}
		for _, w := range ws {
			out[w.Key] = w.Message
		}
		return out
	}
	const kAddr = "listeners.inference.address"
	w := warn(t, envOf[kAddr]+"=0.0.0.0:8080")
	if w[kAddr] != "the listener serves plain HTTP; set listeners.inference.tls.cert_file and key_file, or terminate TLS in front of it" {
		t.Errorf("address warning: %q", w[kAddr])
	}
	t.Run("unknown environment variable", func(t *testing.T) {
		w := warn(t, "PANDOKOS_BOGUS=x")
		if w["environment"] != "unknown variable PANDOKOS_BOGUS ignored" {
			t.Errorf("environment warning: %q", w["environment"])
		}
		if m, ok := warn(t)["environment"]; ok {
			t.Errorf("unexpected environment warning: %s", m)
		}
	})
	for _, a := range []string{"127.0.0.1:0", "localhost:8080", "[::1]:8080"} {
		if m, ok := warn(t, envOf[kAddr]+"="+a)[kAddr]; ok {
			t.Errorf("unexpected warning for %s: %s", a, m)
		}
	}
}

func TestDuration(t *testing.T) {
	ok := map[string]time.Duration{"30s": 30 * time.Second, "10m": 10 * time.Minute}
	for in, want := range ok {
		src := validSource(t)
		src.File = writeFile(t, "upstream:\n  connect_timeout: \""+in+"\"\n")
		c, _ := mustLoad(t, src)
		if time.Duration(c.Upstream.ConnectTimeout) != want {
			t.Errorf("%s: got %v", in, c.Upstream.ConnectTimeout)
		}
	}
	for _, in := range []string{"30", `"abc"`, `"-1s"`, `"0s"`, "[1]", "1.5"} {
		src := validSource(t)
		src.File = writeFile(t, "upstream:\n  connect_timeout: "+in+"\n")
		_, _, err := Load(src)
		if err == nil {
			t.Errorf("%s: expected an error", in)
		}
	}
}

func problemMessage(err error, key string) (string, bool) {
	var ve *ValidationError
	if !errors.As(err, &ve) {
		return "", false
	}
	for _, p := range ve.Problems {
		if p.Key == key {
			return p.Message, true
		}
	}
	return "", false
}

// TestDatabaseValidation is T-113: one case per rule of sprint.md section 5.2.
func TestDatabaseValidation(t *testing.T) {
	const (
		nameMsg = "must be 1 to 63 characters: letters, digits, underscore, dot, hyphen"
		portMsg = "the port must be an integer between 1 and 65535"
		hostMsg = "the host must be an IP address or a host name"
		rangeMs = "must be between 1 and 1000"
	)
	envOf := map[string]string{}
	for _, k := range Keys() {
		envOf[k.Name] = k.Env
	}
	dir := t.TempDir()
	mkfile := func(name string, content []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, content, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	notPEM := mkfile("not-pem", []byte("this is not a certificate\n"))
	huge := mkfile("huge", []byte(strings.Repeat("x", 1048577)))
	ca := testutil.WriteCA(t)
	long := strings.Repeat("a", 64)

	type row struct {
		name, key string
		file      string   // YAML of the file
		env       []string // extra environment
		dropTLS   bool     // remove the TLS mode of the base environment (so verify-full applies)
		want      string
		prefix    bool // want is a prefix of the message
	}
	rows := []row{
		{name: "address empty", key: "database.address", file: "database:\n  address: ''\n", want: "must be set"},
		{name: "address without port", key: "database.address", file: "database:\n  address: nohost\n", want: "must be host:port"},
		{name: "port zero", key: "database.address", file: "database:\n  address: 'db:0'\n", want: portMsg},
		{name: "port too large", key: "database.address", file: "database:\n  address: 'db:70000'\n", want: portMsg},
		{name: "host empty", key: "database.address", file: "database:\n  address: ':5432'\n", want: hostMsg},
		{name: "host is a path", key: "database.address", file: "database:\n  address: '/var/run/postgresql:5432'\n", want: hostMsg},
		{name: "tls mode", key: "database.tls.mode", env: []string{envOf["database.tls.mode"] + "=require"}, want: "must be verify-full or disable"},
		{name: "ca file with disable", key: "database.tls.ca_file", env: []string{envOf["database.tls.ca_file"] + "=" + ca}, want: "is only used when database.tls.mode is verify-full"},
		{name: "ca file missing", key: "database.tls.ca_file", dropTLS: true, env: []string{envOf["database.tls.ca_file"] + "=/nonexistent/ca.pem"}, want: "cannot read the file: ", prefix: true},
		{name: "ca file without certificate", key: "database.tls.ca_file", dropTLS: true, env: []string{envOf["database.tls.ca_file"] + "=" + notPEM}, want: "the file contains no PEM certificate"},
		{name: "ca file too large", key: "database.tls.ca_file", dropTLS: true, env: []string{envOf["database.tls.ca_file"] + "=" + huge}, want: "the file is larger than 1048576 bytes"},
		{name: "connect timeout", key: "database.connect_timeout", env: []string{envOf["database.connect_timeout"] + "=0s"}, want: "must be greater than zero"},
		{name: "admin equals gateway", key: "database.admin.user",
			env:  []string{envOf["database.gateway.user"] + "=same-user", envOf["database.admin.user"] + "=same-user"},
			want: "must differ from database.gateway.user: each role needs its own database user"},
		{name: "worker equals admin", key: "database.worker.user",
			env:  []string{envOf["database.admin.user"] + "=same-user", envOf["database.worker.user"] + "=same-user"},
			want: "must differ from database.admin.user: each role needs its own database user"},
		{name: "owner equals worker", key: "database.owner.user",
			env:  []string{envOf["database.worker.user"] + "=same-user", envOf["database.owner.user"] + "=same-user"},
			want: "must differ from database.worker.user: each role needs its own database user"},
		{name: "owner equals gateway", key: "database.owner.user",
			env:  []string{envOf["database.gateway.user"] + "=same-user", envOf["database.owner.user"] + "=same-user"},
			want: "must differ from database.gateway.user: each role needs its own database user"},
	}
	for _, key := range []string{"database.name", "database.gateway.user", "database.admin.user", "database.worker.user", "database.owner.user"} {
		parts := strings.Split(key, ".")
		render := func(v string) string {
			if len(parts) == 2 {
				return "database:\n  " + parts[1] + ": '" + v + "'\n"
			}
			return "database:\n  " + parts[1] + ":\n    " + parts[2] + ": '" + v + "'\n"
		}
		for label, v := range map[string]string{"empty": "", "space": "a b", "leading hyphen": "-x", "64 characters": long} {
			rows = append(rows, row{name: key + " " + label, key: key, file: render(v), want: nameMsg})
		}
	}
	for _, role := range []string{"gateway", "admin", "worker"} {
		key := "database." + role + ".max_connections"
		for _, v := range []string{"0", "1001"} {
			rows = append(rows, row{name: key + "=" + v, key: key, env: []string{envOf[key] + "=" + v}, want: rangeMs})
		}
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			src := validSource(t)
			drop := []string{envOf[r.key]}
			for _, e := range r.env {
				name, _, _ := strings.Cut(e, "=")
				drop = append(drop, name)
			}
			if r.dropTLS {
				drop = append(drop, envOf["database.tls.mode"])
			}
			src.Environ = append(without(src.Environ, drop...), r.env...)
			if r.file != "" {
				src.File = writeFile(t, r.file)
			}
			_, _, err := Load(src)
			msg, ok := problemMessage(err, r.key)
			if !ok {
				t.Fatalf("expected a problem under %s, got %v", r.key, err)
			}
			if r.prefix && !strings.HasPrefix(msg, r.want) || !r.prefix && msg != r.want {
				t.Errorf("message %q, want %q", msg, r.want)
			}
		})
	}
	t.Run("valid values", func(t *testing.T) {
		for _, a := range []string{"127.0.0.1:5432", "db:5432", "[::1]:5432", "pooler.internal.example:6432", "10.0.0.1:1", "db:65535"} {
			src := validSource(t)
			src.Environ = append(without(src.Environ, envOf["database.address"]), envOf["database.address"]+"="+a)
			c, _ := mustLoad(t, src)
			if c.Database.Host == "" || c.Database.Port == 0 {
				t.Errorf("%s: Host and Port were not filled: %q %d", a, c.Database.Host, c.Database.Port)
			}
		}
		src := validSource(t)
		src.Environ = append(without(src.Environ, envOf["database.tls.mode"]), envOf["database.tls.ca_file"]+"="+ca)
		mustLoad(t, src) // verify-full with a CA file
	})
}

// TestPurpose is T-114.
func TestPurpose(t *testing.T) {
	envOf := map[string]string{}
	for _, k := range Keys() {
		envOf[k.Name] = k.Env
	}
	t.Run("serve reads the runtime secrets and not the owner's", func(t *testing.T) {
		gw, ad, wk := randomSecret(t), randomSecret(t), randomSecret(t)
		src := validSource(t)
		src.Environ = append(without(src.Environ, envOf["database.gateway.password_file"], envOf["database.admin.password_file"], envOf["database.worker.password_file"]),
			envOf["database.gateway.password_file"]+"="+testutil.WriteSecret(t, "g", gw),
			envOf["database.admin.password_file"]+"="+testutil.WriteSecret(t, "a", ad),
			envOf["database.worker.password_file"]+"="+testutil.WriteSecret(t, "w", wk),
			"PANDOKOS_DATABASE_OWNER_PASSWORD_FILE=/nonexistent/owner",
		)
		c, _ := mustLoad(t, src)
		if c.Database.Gateway.Password.Reveal() != gw || c.Database.Admin.Password.Reveal() != ad || c.Database.Worker.Password.Reveal() != wk {
			t.Error("runtime passwords not read")
		}
		if !c.Database.Owner.Password.IsZero() {
			t.Error("the owner password must not be read by serve")
		}
		for _, k := range []string{"database.gateway.password_file", "database.admin.password_file", "database.worker.password_file"} {
			s := validSource(t)
			s.Environ = without(s.Environ, envOf[k])
			_, _, err := Load(s)
			if msg, ok := problemMessage(err, k); !ok || msg != "must be set" {
				t.Errorf("%s not set: %q %v", k, msg, err)
			}
			s.Environ = append(s.Environ, envOf[k]+"=/nonexistent/pw")
			_, _, err = Load(s)
			if msg, ok := problemMessage(err, k); !ok || !strings.Contains(msg, "cannot read secret file") {
				t.Errorf("%s missing file: %q %v", k, msg, err)
			}
		}
	})
	t.Run("migrate reads the owner secret only", func(t *testing.T) {
		ow := randomSecret(t)
		src := validMigrateSource(t)
		src.Environ = append(without(src.Environ, envOf["database.owner.password_file"]), envOf["database.owner.password_file"]+"="+testutil.WriteSecret(t, "o", ow))
		// The runtime password files may point to files that do not exist.
		src.Environ = append(src.Environ,
			envOf["database.gateway.password_file"]+"=/nonexistent/gateway",
			envOf["database.admin.password_file"]+"=/nonexistent/admin",
			envOf["database.worker.password_file"]+"=/nonexistent/worker",
			envKEKFile+"=/nonexistent/kek",
		)
		c, _ := mustLoad(t, src)
		if !c.Vault.KEK.Local.Key.IsZero() {
			t.Error("migrate must not read the key-encryption key")
		}
		if c.Database.Owner.Password.Reveal() != ow {
			t.Error("the owner password was not read")
		}
		if !c.Database.Gateway.Password.IsZero() || !c.Database.Admin.Password.IsZero() || !c.Database.Worker.Password.IsZero() {
			t.Error("migrate must not read the other secrets")
		}
		// And it needs none of them to be set.
		mustLoad(t, validMigrateSource(t))

		s := validMigrateSource(t)
		s.Environ = without(s.Environ, envOf["database.owner.password_file"])
		_, _, err := Load(s)
		if msg, ok := problemMessage(err, "database.owner.password_file"); !ok || msg != "must be set" {
			t.Errorf("owner file not set: %q %v", msg, err)
		}
		s.Environ = append(s.Environ, envOf["database.owner.password_file"]+"=/nonexistent/owner")
		_, _, err = Load(s)
		if msg, ok := problemMessage(err, "database.owner.password_file"); !ok || !strings.Contains(msg, "cannot read secret file") {
			t.Errorf("owner file missing: %q %v", msg, err)
		}
	})
	t.Run("the format rules apply to both purposes", func(t *testing.T) {
		s := validMigrateSource(t)
		s.Environ = append(s.Environ, "PANDOKOS_LOG_LEVEL=verbose")
		if _, _, err := Load(s); !hasProblem(err, "log.level") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("no problem text contains a password", func(t *testing.T) {
		pw := randomSecret(t)
		s := validSource(t)
		s.Environ = append(s.Environ,
			envOf["database.admin.user"]+"=pandokos_gateway",
			envOf["database.gateway.max_connections"]+"=0",
			envOf["database.gateway.password_file"]+"="+testutil.WriteSecret(t, "gw", pw),
		)
		_, _, err := Load(s)
		if err == nil {
			t.Fatal("expected problems")
		}
		testutil.AssertAbsent(t, "error text", err.Error(), pw)
	})
}

// TestKubernetesServiceVariables is T-115.
func TestKubernetesServiceVariables(t *testing.T) {
	src := validSource(t)
	src.Environ = append(src.Environ,
		"PANDOKOS_DATABASE_PORT=tcp://10.0.0.1:5432",
		"PANDOKOS_DATABASE_PORT_5432_TCP=tcp://10.0.0.1:5432",
		"PANDOKOS_DATABASE_PORT_5432_TCP_PROTO=tcp",
		"PANDOKOS_DATABASE_PORT_5432_TCP_PORT=5432",
		"PANDOKOS_DATABASE_PORT_5432_TCP_ADDR=10.0.0.1",
		"PANDOKOS_DATABASE_SERVICE_HOST=10.0.0.1",
		"PANDOKOS_DATABASE_SERVICE_PORT=5432",
		"PANDOKOS_DATABASE_SERVICE_PORT_POSTGRES=5432",
	)
	_, ws := mustLoad(t, src)
	for _, w := range ws {
		if w.Key == "environment" {
			t.Errorf("unexpected warning: %s", w.Message)
		}
	}
	src.Environ = append(src.Environ, "PANDOKOS_DATABASE_FOO=1")
	_, ws = mustLoad(t, src)
	var got []string
	for _, w := range ws {
		if w.Key == "environment" {
			got = append(got, w.Message)
		}
	}
	if len(got) != 1 || got[0] != "unknown variable PANDOKOS_DATABASE_FOO ignored" {
		t.Errorf("environment warnings: %v", got)
	}
}

// TestDatabaseWarnings is T-116.
func TestDatabaseWarnings(t *testing.T) {
	warn := func(addr string, tlsMode string, more ...string) (string, bool) {
		src := validSource(t)
		src.Environ = append(without(src.Environ, "PANDOKOS_DATABASE_ADDRESS", "PANDOKOS_DATABASE_TLS_MODE"), more...)
		src.Environ = append(src.Environ, "PANDOKOS_DATABASE_ADDRESS="+addr, "PANDOKOS_DATABASE_TLS_MODE="+tlsMode)
		_, ws := mustLoad(t, src)
		for _, w := range ws {
			if w.Key == "database.tls.mode" {
				return w.Message, true
			}
		}
		return "", false
	}
	if m, ok := warn("db.example.test:5432", "disable"); !ok || m != "the database connection is not encrypted" {
		t.Errorf("disable with a remote host: %q %v", m, ok)
	}
	if m, ok := warn("10.0.0.5:5432", "disable"); !ok || m != "the database connection is not encrypted" {
		t.Errorf("disable with a private address: %q %v", m, ok)
	}
	for _, a := range []string{"127.0.0.1:5432", "[::1]:5432", "localhost:5432"} {
		if m, ok := warn(a, "disable"); ok {
			t.Errorf("disable with %s warned: %s", a, m)
		}
	}
	if m, ok := warn("db.example.test:5432", "verify-full"); ok {
		t.Errorf("verify-full warned: %s", m)
	}
	// database.direct_address is judged in the same way.
	const pooler = "127.0.0.1:6432"
	if m, ok := warn(pooler, "disable", "PANDOKOS_DATABASE_DIRECT_ADDRESS=db.example.test:5432"); !ok || m != "the database connection is not encrypted" {
		t.Errorf("disable with a remote direct address: %q %v", m, ok)
	}
	for _, v := range [][2]string{{"disable", "127.0.0.1:5432"}, {"verify-full", "db.example.test:5432"}} {
		if m, ok := warn(pooler, v[0], "PANDOKOS_DATABASE_DIRECT_ADDRESS="+v[1]); ok {
			t.Errorf("%s with the direct address %s warned: %s", v[0], v[1], m)
		}
	}
}

// tlsKeys returns the environment names of the TLS keys of a listener.
func tlsKeys(listener string) (cert, key, minVersion string) {
	p := "PANDOKOS_LISTENERS_" + strings.ToUpper(listener) + "_TLS_"
	return p + "CERT_FILE", p + "KEY_FILE", p + "MIN_VERSION"
}

// TestListenerTLS is T-213: every row of the TLS rules of sprint 1.3, section 5.2.
func TestListenerTLS(t *testing.T) {
	now := time.Now()
	validCert, validKey := validPair(t)
	otherCert, _ := validPair(t)
	notYetCert, notYetKey := pair(t, now.Add(time.Hour), now.Add(48*time.Hour))
	expiredCert, expiredKey := pair(t, now.Add(-48*time.Hour), now.Add(-time.Hour))
	soonCert, soonKey := pair(t, now.Add(-time.Hour), now.Add(10*24*time.Hour))
	huge := filepath.Join(t.TempDir(), "huge.pem")
	if err := os.WriteFile(huge, []byte(strings.Repeat("x", 1048577)), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, l := range []string{"inference", "admin"} {
		cK, kK := "listeners."+l+".tls.cert_file", "listeners."+l+".tls.key_file"
		cE, kE, vE := tlsKeys(l)
		load := func(t *testing.T, purpose Purpose, kv ...string) (*Config, []Warning, error) {
			t.Helper()
			var src Source
			switch purpose {
			case PurposeMigrate:
				src = validMigrateSource(t)
			case PurposeInit:
				src = validInitSource(t)
			default:
				src = validSource(t)
			}
			src.Environ = append(src.Environ, kv...)
			return Load(src)
		}
		listener := func(c *Config) ListenerTLS {
			if l == "admin" {
				return c.Listeners.Admin.TLS.ListenerTLS
			}
			return c.Listeners.Inference.TLS
		}
		rows := []struct {
			name string
			env  []string
			key  string // the problem's key
			msg  string
			pre  bool // msg is a prefix
		}{
			{"certificate without key", []string{cE + "=" + validCert}, kK, "must be set when " + cK + " is set", false},
			{"key without certificate", []string{kE + "=" + validKey}, cK, "must be set when " + kK + " is set", false},
			{"bad minimum version", []string{vE + "=TLS1.1"}, "listeners." + l + ".tls.min_version", "must be TLS1.2 or TLS1.3", false},
			{"unreadable certificate", []string{cE + "=/nonexistent/server.pem", kE + "=" + validKey}, cK, "cannot read the file: ", true},
			{"unreadable key", []string{cE + "=" + validCert, kE + "=/nonexistent/server.key"}, kK, "cannot read the file: ", true},
			{"certificate too large", []string{cE + "=" + huge, kE + "=" + validKey}, cK, "the file is larger than 1048576 bytes", false},
			{"key too large", []string{cE + "=" + validCert, kE + "=" + huge}, kK, "the file is larger than 1048576 bytes", false},
			{"mismatched pair", []string{cE + "=" + otherCert, kE + "=" + validKey}, cK, "the certificate and the key are not a valid pair", false},
			{"key as certificate", []string{cE + "=" + validKey, kE + "=" + validKey}, cK, "the certificate and the key are not a valid pair", false},
			{"not yet valid", []string{cE + "=" + notYetCert, kE + "=" + notYetKey}, cK, "the certificate is not valid before ", true},
			{"expired", []string{cE + "=" + expiredCert, kE + "=" + expiredKey}, cK, "the certificate expired on ", true},
		}
		for _, r := range rows {
			t.Run(l+"/"+r.name, func(t *testing.T) {
				_, _, err := load(t, PurposeServe, r.env...)
				msg, ok := problemMessage(err, r.key)
				if !ok {
					t.Fatalf("expected a problem under %s, got %v", r.key, err)
				}
				if r.pre && !strings.HasPrefix(msg, r.msg) || !r.pre && msg != r.msg {
					t.Errorf("message %q, want %q", msg, r.msg)
				}
				if r.msg == "the certificate and the key are not a valid pair" && strings.Contains(msg, "tls:") {
					t.Error("the library's text was passed on")
				}
				if strings.Contains(err.Error(), "PRIVATE KEY") || strings.Contains(err.Error(), "BEGIN") {
					t.Error("the error contains file content")
				}
			})
		}
		t.Run(l+"/valid pair", func(t *testing.T) {
			c, ws, err := load(t, PurposeServe, cE+"="+validCert, kE+"="+validKey, vE+"=TLS1.3")
			if err != nil {
				t.Fatal(err)
			}
			if got := listener(c); got.Certificate == nil || got.CertFile != validCert || got.KeyFile != validKey || got.MinVersion != "TLS1.3" {
				t.Errorf("TLS: %+v", got)
			}
			for _, w := range ws {
				if w.Key == cK {
					t.Errorf("unexpected warning %q", w.Message)
				}
			}
		})
		t.Run(l+"/expires soon", func(t *testing.T) {
			c, ws, err := load(t, PurposeServe, cE+"="+soonCert, kE+"="+soonKey)
			if err != nil {
				t.Fatal(err)
			}
			if listener(c).Certificate == nil {
				t.Error("the certificate was not loaded")
			}
			found := false
			for _, w := range ws {
				if w.Key == cK && strings.HasPrefix(w.Message, "the certificate expires on ") {
					found = true
					if _, perr := time.Parse(time.RFC3339, strings.TrimPrefix(w.Message, "the certificate expires on ")); perr != nil {
						t.Errorf("the date is not RFC 3339: %q", w.Message)
					}
				}
			}
			if !found {
				t.Errorf("no expiry warning: %+v", ws)
			}
		})
		t.Run(l+"/environment overrides the file", func(t *testing.T) {
			src := validSource(t)
			src.File = writeFile(t, "listeners:\n  "+l+":\n    tls:\n      cert_file: "+otherCert+"\n      key_file: "+validKey+"\n")
			src.Environ = append(src.Environ, cE+"="+validCert)
			c, _, err := Load(src)
			if err != nil {
				t.Fatal(err)
			}
			if listener(c).CertFile != validCert {
				t.Errorf("CertFile = %q", listener(c).CertFile)
			}
		})
		for _, purpose := range []Purpose{PurposeMigrate, PurposeInit} {
			name := map[Purpose]string{PurposeMigrate: "migrate", PurposeInit: "init"}[purpose]
			t.Run(l+"/"+name+" does not open the files", func(t *testing.T) {
				c, _, err := load(t, purpose, cE+"=/nonexistent/server.pem", kE+"=/nonexistent/server.key")
				if err != nil {
					t.Fatalf("the files were opened: %v", err)
				}
				if listener(c).Certificate != nil {
					t.Error("a certificate was loaded")
				}
				// The format rules still apply.
				if _, _, err := load(t, purpose, cE+"=/nonexistent/server.pem"); !hasProblem(err, kK) {
					t.Errorf("one file without the other: %v", err)
				}
				if _, _, err := load(t, purpose, vE+"=SSL3"); !hasProblem(err, "listeners."+l+".tls.min_version") {
					t.Errorf("bad version: %v", err)
				}
			})
		}
		t.Run(l+"/no TLS, no certificate", func(t *testing.T) {
			c, _, err := load(t, PurposeServe)
			if err != nil {
				t.Fatal(err)
			}
			if listener(c).Certificate != nil {
				t.Error("a certificate without files")
			}
		})
	}
}

// TestAdminListener is T-214.
func TestAdminListener(t *testing.T) {
	const (
		kAddr  = "listeners.admin.address"
		kPlain = "listeners.admin.allow_plaintext"
		eAddr  = "PANDOKOS_LISTENERS_ADMIN_ADDRESS"
		ePlain = "PANDOKOS_LISTENERS_ADMIN_ALLOW_PLAINTEXT"
		refuse = "the administration API must not be served without TLS on a non-loopback address: set listeners.admin.tls.cert_file and key_file, or set listeners.admin.allow_plaintext when TLS ends in front of it"
	)
	if Defaults().Listeners.Admin.Address != "127.0.0.1:8081" {
		t.Error("the default address of the administration API is not loopback")
	}
	load := func(kv ...string) (*Config, map[string]string, error) {
		t.Helper()
		src := validSource(t)
		src.Environ = append(src.Environ, kv...)
		c, ws, err := Load(src)
		out := map[string]string{}
		for _, w := range ws {
			out[w.Key] = w.Message
		}
		return c, out, err
	}
	if c, ws, err := load(); err != nil || c.Listeners.Admin.Address != "127.0.0.1:8081" || ws[kAddr] != "" || ws[kPlain] != "" {
		t.Errorf("defaults: %v %v", err, ws)
	}
	for _, a := range []string{"0.0.0.0:8081", ":8081", "admin.example.test:8081", "10.0.0.5:8081", "[::]:8081"} {
		_, _, err := load(eAddr + "=" + a)
		if msg, ok := problemMessage(err, kAddr); !ok || msg != refuse {
			t.Errorf("%s without TLS: %q %v", a, msg, err)
		}
	}
	for _, a := range []string{"127.0.0.1:8081", "localhost:8081", "[::1]:8081", "127.0.0.1:0"} {
		if _, ws, err := load(eAddr + "=" + a); err != nil || ws[kAddr] != "" {
			t.Errorf("%s: %v %v", a, err, ws)
		}
	}
	t.Run("allow_plaintext acknowledges", func(t *testing.T) {
		_, ws, err := load(eAddr+"=0.0.0.0:8081", ePlain+"=true")
		if err != nil {
			t.Fatal(err)
		}
		if ws[kAddr] != "the administration API is served without TLS; keys travel in clear text unless TLS ends in front of it" {
			t.Errorf("warning %q", ws[kAddr])
		}
	})
	t.Run("TLS needs no acknowledgement", func(t *testing.T) {
		cert, key := validPair(t)
		_, ws, err := load(eAddr+"=0.0.0.0:8081", "PANDOKOS_LISTENERS_ADMIN_TLS_CERT_FILE="+cert, "PANDOKOS_LISTENERS_ADMIN_TLS_KEY_FILE="+key)
		if err != nil || ws[kAddr] != "" || ws[kPlain] != "" {
			t.Errorf("%v %v", err, ws)
		}
	})
	t.Run("allow_plaintext has no effect on loopback or with TLS", func(t *testing.T) {
		if _, ws, err := load(ePlain + "=true"); err != nil || ws[kPlain] != "has no effect" {
			t.Errorf("loopback: %v %v", err, ws)
		}
		cert, key := validPair(t)
		_, ws, err := load(eAddr+"=0.0.0.0:8081", ePlain+"=true", "PANDOKOS_LISTENERS_ADMIN_TLS_CERT_FILE="+cert, "PANDOKOS_LISTENERS_ADMIN_TLS_KEY_FILE="+key)
		if err != nil || ws[kPlain] != "has no effect" || ws[kAddr] != "" {
			t.Errorf("with TLS: %v %v", err, ws)
		}
		if _, ws, err := load(); err != nil || ws[kPlain] != "" {
			t.Errorf("false: %v %v", err, ws)
		}
	})
	t.Run("must differ from the inference address", func(t *testing.T) {
		_, _, err := load(eAddr+"=127.0.0.1:9000", "PANDOKOS_LISTENERS_INFERENCE_ADDRESS=127.0.0.1:9000")
		if msg, ok := problemMessage(err, kAddr); !ok || msg != "must differ from listeners.inference.address" {
			t.Errorf("%q %v", msg, err)
		}
		if _, _, err := load(eAddr+"=127.0.0.1:0", "PANDOKOS_LISTENERS_INFERENCE_ADDRESS=127.0.0.1:0"); err != nil {
			t.Errorf("two port-0 addresses are fine: %v", err)
		}
		if _, _, err := load(eAddr+"=127.0.0.1:9001", "PANDOKOS_LISTENERS_INFERENCE_ADDRESS=127.0.0.1:9000"); err != nil {
			t.Error(err)
		}
	})
	t.Run("the other rules", func(t *testing.T) {
		for _, c := range []struct{ env, key string }{
			{eAddr + "=nohost", kAddr},
			{eAddr + "=127.0.0.1:99999", kAddr},
			{"PANDOKOS_LISTENERS_ADMIN_READ_HEADER_TIMEOUT=0s", "listeners.admin.read_header_timeout"},
			{"PANDOKOS_LISTENERS_ADMIN_IDLE_TIMEOUT=0s", "listeners.admin.idle_timeout"},
			{"PANDOKOS_LISTENERS_ADMIN_MAX_HEADER_BYTES=100", "listeners.admin.max_header_bytes"},
			{"PANDOKOS_LISTENERS_ADMIN_MAX_HEADER_BYTES=2000000", "listeners.admin.max_header_bytes"},
		} {
			if _, _, err := load(c.env); !hasProblem(err, c.key) {
				t.Errorf("%s: %v", c.env, err)
			}
		}
		if _, _, err := load(ePlain + "=maybe"); !hasProblem(err, kPlain) {
			t.Errorf("a boolean that is not one: %v", err)
		}
	})
	t.Run("the inference warning names the TLS keys", func(t *testing.T) {
		_, ws, err := load("PANDOKOS_LISTENERS_INFERENCE_ADDRESS=0.0.0.0:8080")
		if err != nil {
			t.Fatal(err)
		}
		if ws["listeners.inference.address"] != "the listener serves plain HTTP; set listeners.inference.tls.cert_file and key_file, or terminate TLS in front of it" {
			t.Errorf("%q", ws["listeners.inference.address"])
		}
		cert, key := validPair(t)
		_, ws, err = load("PANDOKOS_LISTENERS_INFERENCE_ADDRESS=0.0.0.0:8080", "PANDOKOS_LISTENERS_INFERENCE_TLS_CERT_FILE="+cert, "PANDOKOS_LISTENERS_INFERENCE_TLS_KEY_FILE="+key)
		if err != nil || ws["listeners.inference.address"] != "" {
			t.Errorf("with TLS: %v %v", err, ws)
		}
	})
}

// TestInitPurposeAndNewKeys is T-215.
func TestInitPurposeAndNewKeys(t *testing.T) {
	envOf := map[string]string{}
	for _, k := range Keys() {
		envOf[k.Name] = k.Env
	}
	t.Run("init needs only the admin password file", func(t *testing.T) {
		src := validInitSource(t)
		// Nothing else is read, even when it points nowhere.
		src.Environ = append(src.Environ,
			envOf["database.gateway.password_file"]+"=/nonexistent/gateway",
			envOf["database.worker.password_file"]+"=/nonexistent/worker",
			envOf["database.owner.password_file"]+"=/nonexistent/owner",
			envKEKFile+"=/nonexistent/kek",
		)
		c, _ := mustLoad(t, src)
		if !c.Vault.KEK.Local.Key.IsZero() {
			t.Error("init must not read the key-encryption key")
		}
		if c.Database.Admin.Password.IsZero() {
			t.Error("the admin password was not read")
		}
		if !c.Database.Gateway.Password.IsZero() || !c.Database.Worker.Password.IsZero() || !c.Database.Owner.Password.IsZero() {
			t.Error("init read a secret it does not need")
		}
		mustLoad(t, validInitSource(t))
		s := validInitSource(t)
		s.Environ = without(s.Environ, envOf["database.admin.password_file"])
		_, _, err := Load(s)
		if msg, ok := problemMessage(err, "database.admin.password_file"); !ok || msg != "must be set" {
			t.Errorf("admin file not set: %q %v", msg, err)
		}
		s.Environ = append(s.Environ, envOf["database.admin.password_file"]+"=/nonexistent/admin")
		_, _, err = Load(s)
		if msg, ok := problemMessage(err, "database.admin.password_file"); !ok || !strings.Contains(msg, "cannot read secret file") {
			t.Errorf("admin file missing: %q %v", msg, err)
		}
		s = validInitSource(t)
		s.Environ = append(s.Environ, "PANDOKOS_LOG_LEVEL=verbose")
		if _, _, err := Load(s); !hasProblem(err, "log.level") {
			t.Errorf("the format rules apply to init: %v", err)
		}
	})
	t.Run("cache.principal_ttl", func(t *testing.T) {
		for _, bad := range []string{"0s", "500ms", "61s", "2m"} {
			src := validSource(t)
			src.Environ = append(src.Environ, envOf["cache.principal_ttl"]+"="+bad)
			_, _, err := Load(src)
			if msg, ok := problemMessage(err, "cache.principal_ttl"); !ok || msg != "must be between 1s and 60s" {
				t.Errorf("%s: %q %v", bad, msg, err)
			}
		}
		for good, want := range map[string]time.Duration{"1s": time.Second, "60s": time.Minute, "45s": 45 * time.Second} {
			src := validSource(t)
			src.Environ = append(src.Environ, envOf["cache.principal_ttl"]+"="+good)
			c, _ := mustLoad(t, src)
			if time.Duration(c.Cache.PrincipalTTL) != want {
				t.Errorf("%s: %v", good, c.Cache.PrincipalTTL)
			}
		}
	})
	t.Run("database.direct_address", func(t *testing.T) {
		const (
			portMsg = "the port must be an integer between 1 and 65535"
			hostMsg = "the host must be an IP address or a host name"
		)
		for addr, want := range map[string]string{"nohost": "must be host:port", "db:0": portMsg, "db:70000": portMsg, ":5432": hostMsg, "/var/run/pg:5432": hostMsg} {
			src := validSource(t)
			src.Environ = append(src.Environ, envOf["database.direct_address"]+"="+addr)
			_, _, err := Load(src)
			if msg, ok := problemMessage(err, "database.direct_address"); !ok || msg != want {
				t.Errorf("%s: %q %v", addr, msg, err)
			}
		}
		src := validSource(t)
		src.Environ = append(src.Environ, envOf["database.direct_address"]+"=pg.internal.example:5433")
		c, _ := mustLoad(t, src)
		if c.Database.DirectHost != "pg.internal.example" || c.Database.DirectPort != 5433 || c.Database.Host != "127.0.0.1" || c.Database.Port != 5432 {
			t.Errorf("hosts: %q %d / %q %d", c.Database.DirectHost, c.Database.DirectPort, c.Database.Host, c.Database.Port)
		}
		c, _ = mustLoad(t, validSource(t))
		if c.Database.DirectHost != c.Database.Host || c.Database.DirectPort != c.Database.Port || c.Database.DirectHost == "" {
			t.Errorf("without a direct address the direct host is the host: %q %d", c.Database.DirectHost, c.Database.DirectPort)
		}
	})
	t.Run("the CLI variables belong to the API commands", func(t *testing.T) {
		src := validSource(t)
		src.Environ = append(src.Environ, "PANDOKOS_CLI_SERVER=https://127.0.0.1:8081", "PANDOKOS_CLI_KEY_FILE=/run/secrets/key", "PANDOKOS_CLI_CA_FILE=/ca.pem")
		_, ws := mustLoad(t, src)
		for _, w := range ws {
			if w.Key == "environment" {
				t.Errorf("unexpected warning: %s", w.Message)
			}
		}
	})
}

// TestCurrencyAndUsageDetailKeys is T-762: the default currency from the file and the environment; a
// default currency that is not three capital letters is refused. The key
// telemetry.tenant_usage_details no longer exists (ADR 0055): in a file it is an unknown key.
func TestCurrencyAndUsageDetailKeys(t *testing.T) {
	envOf := map[string]string{}
	for _, k := range Keys() {
		envOf[k.Name] = k.Env
	}
	if envOf["pricing.default_currency"] != "PANDOKOS_PRICING_DEFAULT_CURRENCY" {
		t.Fatalf("environment name: %q", envOf["pricing.default_currency"])
	}
	if _, ok := envOf["telemetry.tenant_usage_details"]; ok {
		t.Fatal("telemetry.tenant_usage_details is still a key")
	}
	t.Run("from the file", func(t *testing.T) {
		src := validSource(t)
		src.File = writeFile(t, "pricing:\n  default_currency: EUR\n")
		c, _ := mustLoad(t, src)
		if c.Pricing.DefaultCurrency != "EUR" {
			t.Errorf("%q", c.Pricing.DefaultCurrency)
		}
	})
	t.Run("from the environment, which wins over the file", func(t *testing.T) {
		src := validSource(t)
		src.File = writeFile(t, "pricing:\n  default_currency: EUR\n")
		src.Environ = append(src.Environ, "PANDOKOS_PRICING_DEFAULT_CURRENCY=GBP")
		c, _ := mustLoad(t, src)
		if c.Pricing.DefaultCurrency != "GBP" {
			t.Errorf("%q", c.Pricing.DefaultCurrency)
		}
	})
	t.Run("the default", func(t *testing.T) {
		c, _ := mustLoad(t, validSource(t))
		if c.Pricing.DefaultCurrency != "USD" {
			t.Errorf("%q", c.Pricing.DefaultCurrency)
		}
	})
	t.Run("the removed key is unknown in a file", func(t *testing.T) {
		src := validSource(t)
		src.File = writeFile(t, "telemetry:\n  tenant_usage_details: true\n")
		if _, _, err := Load(src); err == nil || !hasProblem(err, "file") {
			t.Errorf("%v", err)
		}
	})
	for _, bad := range []string{"usd", "US", "USDD", "U1D", "EU R"} {
		t.Run("refused "+bad, func(t *testing.T) {
			src := validSource(t)
			src.Environ = append(src.Environ, "PANDOKOS_PRICING_DEFAULT_CURRENCY="+bad)
			if _, _, err := Load(src); err == nil || !hasProblem(err, "pricing.default_currency") {
				t.Errorf("%q: %v", bad, err)
			}
		})
	}
}

// TestKeyScope is T-1147: every configuration key has a scope, instance (two instances of one
// installation may differ in it) or installation (they must not), and the keys that sprint 12.3
// names in its design (5.10) have the scope stated there.
func TestKeyScope(t *testing.T) {
	t.Parallel()
	scope := map[string]string{}
	for _, k := range Keys() {
		switch k.Scope {
		case ScopeInstance, ScopeInstallation:
		default:
			t.Errorf("%s: the scope is %q, want %q or %q", k.Name, k.Scope, ScopeInstance, ScopeInstallation)
		}
		scope[k.Name] = k.Scope
	}
	if len(scope) != len(Keys()) {
		t.Fatal("the key table repeats a name")
	}
	want := func(scopeWanted string, match func(name string) bool, atLeast int, what string) {
		t.Helper()
		n := 0
		for name, got := range scope {
			if !match(name) {
				continue
			}
			n++
			if got != scopeWanted {
				t.Errorf("%s (%s): the scope is %q, want %q", name, what, got, scopeWanted)
			}
		}
		if n < atLeast {
			t.Errorf("%s: %d keys match, want at least %d: the design names keys that the table lacks", what, n, atLeast)
		}
	}
	prefix := func(p string) func(string) bool { return func(n string) bool { return strings.HasPrefix(n, p) } }
	named := func(names ...string) func(string) bool {
		return func(n string) bool {
			for _, x := range names {
				if n == x {
					return true
				}
			}
			return false
		}
	}

	// May differ between two instances of one installation.
	want(ScopeInstance, func(n string) bool {
		return strings.HasPrefix(n, "listeners.") && !strings.HasSuffix(n, ".tls.request_client_certificate")
	}, 15, "the listeners and their TLS files")
	want(ScopeInstance, named("log.level"), 1, "the log level")
	want(ScopeInstance, prefix("cache."), 5, "the cache lifetimes")
	want(ScopeInstance, named("database.gateway.max_connections", "database.admin.max_connections", "database.worker.max_connections"), 3, "the pool sizes")
	want(ScopeInstance, named("database.connect_timeout"), 1, "a timeout")
	want(ScopeInstance, prefix("telemetry."), 10, "telemetry")
	want(ScopeInstance, prefix("shutdown."), 1, "shutdown")

	// Must be the same on every instance that shares a database.
	want(ScopeInstallation, named("database.address", "database.name"), 2, "the database")
	want(ScopeInstallation, prefix("vault.kek."), 15, "the key-encryption key")
	want(ScopeInstallation, named("limits.time_zone"), 1, "the time zone")
	want(ScopeInstallation, prefix("limits.on_"), 2, "what a limit does when it cannot decide")
	want(ScopeInstallation, named("pricing.default_currency"), 1, "the default currency")
	want(ScopeInstallation, prefix("retention."), 2, "retention")
	want(ScopeInstallation, prefix("tenant_deletion."), 2, "tenant deletion")
	want(ScopeInstallation, prefix("events."), 5, "events")
	want(ScopeInstallation, prefix("tokens."), 5, "tokens")
	want(ScopeInstallation, prefix("auth."), 20, "sign-in")
	want(ScopeInstallation, prefix("support."), 2, "support")
	want(ScopeInstallation, prefix("idempotency."), 1, "idempotency")
}
