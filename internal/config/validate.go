package config

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/secret"
)

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`)
var reCurrencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

func validate(c *Config, purpose Purpose, roles Roles) []Problem {
	var ps []Problem
	add := func(key, msg string) { ps = append(ps, Problem{Key: key, Message: msg}) }

	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		add("log.level", "must be one of debug, info, warn, error")
	}

	if msg := checkAddress(c.Listeners.Inference.Address); msg != "" {
		add("listeners.inference.address", msg)
	}
	ps = append(ps, validateAdmin(c)...)
	if c.Listeners.Health.Address != "" {
		if msg := checkAddress(c.Listeners.Health.Address); msg != "" {
			ps = append(ps, Problem{Key: "listeners.health.address", Message: msg})
		}
	}
	for _, l := range []struct {
		name string
		tls  *ListenerTLS
		role Role
	}{{"inference", &c.Listeners.Inference.TLS, RoleGateway}, {"admin", &c.Listeners.Admin.TLS, RoleAdmin}} {
		ps = append(ps, validateTLS(l.name, l.tls, purpose == PurposeServe && roles.Has(l.role))...)
	}

	for _, d := range []struct {
		key string
		v   Duration
	}{
		{"listeners.inference.read_header_timeout", c.Listeners.Inference.ReadHeaderTimeout},
		{"listeners.inference.idle_timeout", c.Listeners.Inference.IdleTimeout},
		{"limits.request_body_read_timeout", c.Limits.RequestBodyReadTimeout},
		{"limits.max_request_duration", c.Limits.MaxRequestDuration},
		{"upstream.connect_timeout", c.Upstream.ConnectTimeout},
		{"shutdown.drain_timeout", c.Shutdown.DrainTimeout},
		{"listeners.admin.read_header_timeout", c.Listeners.Admin.ReadHeaderTimeout},
		{"listeners.admin.idle_timeout", c.Listeners.Admin.IdleTimeout},
		{"database.connect_timeout", c.Database.ConnectTimeout},
	} {
		if time.Duration(d.v) <= 0 {
			add(d.key, "must be greater than zero")
		}
	}

	if n := c.Listeners.Inference.MaxHeaderBytes; n < 4096 || n > 1048576 {
		add("listeners.inference.max_header_bytes", "must be between 4096 and 1048576")
	}
	if n := c.Listeners.Admin.MaxHeaderBytes; n < 4096 || n > 1048576 {
		add("listeners.admin.max_header_bytes", "must be between 4096 and 1048576")
	}
	if d := time.Duration(c.Cache.PrincipalTTL); d < time.Second || d > time.Minute {
		add("cache.principal_ttl", "must be between 1s and 60s")
	}
	if d := time.Duration(c.Cache.CredentialTTL); d < time.Second || d > time.Minute {
		add("cache.credential_ttl", "must be between 1s and 60s")
	}
	if d := time.Duration(c.Cache.DataKeyTTL); d < time.Second || d > 15*time.Minute {
		add("cache.data_key_ttl", "must be between 1s and 15m")
	}
	if d := time.Duration(c.Cache.CatalogTTL); d < time.Second || d > 5*time.Minute {
		add("cache.catalog_ttl", "must be between 1s and 5m")
	}
	if d := time.Duration(c.Cache.LimitsTTL); d < time.Second || d > 5*time.Minute {
		add("cache.limits_ttl", "must be between 1s and 5m")
	}
	if purpose == PurposeServe {
		ps = append(ps, validatePricing(c)...)
		ps = append(ps, validateUpstream(c)...)
		ps = append(ps, validateLedger(c)...)
		ps = append(ps, validateReports(c)...)
		ps = append(ps, validateLifecycle(c)...)
		ps = append(ps, validateEvents(c)...)
		ps = append(ps, validateTelemetry(c)...)
		ps = append(ps, validateTokens(c)...)
	}
	if p := c.Vault.KEK.Provider; p != "local" && p != "transit" {
		add("vault.kek.provider", "must be local or transit")
	}
	if purpose == PurposeServe {
		ps = append(ps, validateTransit(c)...)
	}
	if n := c.Limits.MaxRequestBodyBytes; n < 1 || n > 104857600 {
		add("limits.max_request_body_bytes", "must be between 1 and 104857600")
	}
	if n := c.Limits.DefaultOutputTokens; n < 1 || n > 1000000 {
		add("limits.default_output_tokens", "must be between 1 and 1000000")
	}

	ps = append(ps, validateLimits(c)...)
	ps = append(ps, validateStore(c, purpose, roles)...)
	if purpose == PurposeServe {
		ps = append(ps, validateRoles(c, roles)...)
	}
	if d := time.Duration(c.Shutdown.ReadinessDelay); d < 0 || d > time.Minute {
		add("shutdown.readiness_delay", "must be between 0s and 60s")
	}
	ps = append(ps, validateAuth(c)...)
	ps = append(ps, validateDatabase(c)...)
	ps = append(ps, validateTenancy(c)...)

	return ps
}

// validateRoles applies V1 of sprint 8.2, section 5.2: what a process of these roles cannot do without.
func validateRoles(c *Config, roles Roles) []Problem {
	var ps []Problem
	if roles.Has(RoleGateway) && !roles.Has(RoleWorker) && c.Limits.Store.Kind == "memory" {
		ps = append(ps, Problem{Key: "limits.store.kind", Message: "a gateway without the worker role needs the shared counter store"})
	}
	return ps
}

// rolesWarnings is V2 and V3 of sprint 8.2, section 5.2.
func rolesWarnings(c *Config, roles Roles) []Warning {
	var ws []Warning
	if roles.Has(RoleWorker) && !roles.Has(RoleGateway) && c.Limits.Store.Kind == "memory" {
		ws = append(ws, Warning{Key: "limits.store.kind", Message: "this worker reconciles no counters"})
	}
	if !roles.Has(RoleGateway) && !roles.Has(RoleAdmin) && c.Listeners.Health.Address == "" {
		ws = append(ws, Warning{Key: "listeners.health.address", Message: "this process has no listener and cannot be probed"})
	}
	return ws
}

// minHealthTokenBytes is the shortest bearer token of the health listener's /metrics (V4).
const minHealthTokenBytes = 32

// loadHealthToken reads the bearer token of the health listener's /metrics (V4). No message quotes content.
func loadHealthToken(c *Config) []Problem {
	const key = "listeners.health.metrics_token_file"
	h := &c.Listeners.Health
	if h.MetricsTokenFile == "" {
		return nil
	}
	s, err := secret.ReadFile(h.MetricsTokenFile)
	if err != nil {
		return []Problem{{Key: key, Message: err.Error()}}
	}
	if len(s.Reveal()) < minHealthTokenBytes {
		return []Problem{{Key: key, Message: "the token must be at least 32 bytes"}}
	}
	h.MetricsToken = s
	return nil
}

// validateLimits checks the keys of quotas and budgets (sprint 5.2, section 5.14) and parses the
// time zone into c.Limits.Location.
func validateLimits(c *Config) []Problem {
	var ps []Problem
	add := func(key, msg string) { ps = append(ps, Problem{Key: key, Message: msg}) }
	l := &c.Limits
	if loc, msg := parseZone(l.TimeZone); msg != "" {
		add("limits.time_zone", msg)
	} else {
		l.Location = loc
	}
	switch l.OnUnknownPrice {
	case "refuse", "allow":
	default:
		add("limits.on_unknown_price", "must be refuse or allow")
	}
	switch l.OnStoreFailure {
	case "refuse", "allow":
	default:
		add("limits.on_store_failure", "must be refuse or allow")
	}
	if d := time.Duration(l.ReconcileInterval); d < 10*time.Second || d > time.Hour {
		add("limits.reconcile_interval", "must be between 10s and 1h")
	}
	return ps
}

// addressList splits a list of host:port separated by commas, ignoring the spaces around each.
func addressList(v string) []string {
	out := strings.Split(v, ",")
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	return out
}

var reKeyPrefix = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// validateStore checks the keys of the counter store (sprint 8.1, section 5.18). The keys under
// limits.store.valkey are checked for what they are whatever the kind, so that a typo is found before
// the kind is switched; what makes the store usable (an address, a password file) is required of a
// process that serves.
func validateStore(c *Config, purpose Purpose, roles Roles) []Problem {
	var ps []Problem
	add := func(key, msg string) { ps = append(ps, Problem{Key: key, Message: msg}) }
	s := &c.Limits.Store
	v := &s.Valkey
	switch s.Kind {
	case "memory", "valkey":
	default:
		add("limits.store.kind", "must be memory or valkey")
	}
	if !reKeyPrefix.MatchString(v.KeyPrefix) {
		add("limits.store.valkey.key_prefix", "must be a lower-case letter followed by up to 31 lower-case letters, digits or hyphens")
	}
	if d := time.Duration(v.Timeout); d < 10*time.Millisecond || d > 5*time.Second {
		add("limits.store.valkey.timeout", "must be between 10ms and 5s")
	}
	if d := time.Duration(v.ConnectTimeout); d < 100*time.Millisecond || d > 30*time.Second {
		add("limits.store.valkey.connect_timeout", "must be between 100ms and 30s")
	}
	switch v.TLS.Mode {
	case "verify-full", "disable":
	default:
		add("limits.store.valkey.tls.mode", "must be verify-full or disable")
	}
	for _, a := range v.Addresses {
		if _, _, msg := checkHostPort(a); msg != "" {
			add("limits.store.valkey.addresses", msg)
			break
		}
	}
	if s.Kind != "valkey" || purpose != PurposeServe || !roles.usesStore() {
		return ps
	}
	if len(v.Addresses) == 0 {
		add("limits.store.valkey.addresses", "must be set when limits.store.kind is valkey")
	}
	if v.Sentinel.MasterName != "" && len(v.Addresses) < 1 {
		add("limits.store.valkey.sentinel.master_name", "needs at least one Sentinel address in limits.store.valkey.addresses")
	}
	if v.PasswordFile == "" {
		add("limits.store.valkey.password_file", "must be set when limits.store.kind is valkey")
	}
	return ps
}

// loadStoreSecrets reads the password of the counter store, and of its Sentinels, from their files.
// A problem names the key and the reason the file could not be read, never a content.
func loadStoreSecrets(c *Config, purpose Purpose, roles Roles) []Problem {
	s := &c.Limits.Store
	if purpose != PurposeServe || s.Kind != "valkey" || !roles.usesStore() {
		return nil
	}
	var ps []Problem
	v := &s.Valkey
	if v.PasswordFile != "" {
		if pw, err := secret.ReadFile(v.PasswordFile); err != nil {
			ps = append(ps, Problem{Key: "limits.store.valkey.password_file", Message: err.Error()})
		} else {
			v.Password = pw
		}
	}
	if v.Sentinel.PasswordFile != "" {
		if pw, err := secret.ReadFile(v.Sentinel.PasswordFile); err != nil {
			ps = append(ps, Problem{Key: "limits.store.valkey.sentinel.password_file", Message: err.Error()})
		} else {
			v.SentinelPassword = pw
		}
	}
	return ps
}

// storeWarnings warns about a key of the Valkey store that is set while the counters live in the process.
func storeWarnings(c *Config) []Warning {
	if c.Limits.Store.Kind != "memory" {
		return nil
	}
	have, def := map[string]string{}, map[string]string{}
	flatten(reflect.ValueOf(c), "", have)
	flatten(reflect.ValueOf(Defaults()), "", def)
	var names []string
	for n, val := range have {
		if strings.HasPrefix(n, "limits.store.valkey.") && val != def[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	var ws []Warning
	for _, n := range names {
		ws = append(ws, Warning{Key: n, Message: "is set but unused: limits.store.kind is memory, so the counters live in this process; set limits.store.kind to valkey to use it"})
	}
	return ws
}

// parseZone loads an IANA zone and checks that every offset it uses is a whole number of
// minutes between 2020 and 2040, as the minute buckets of the period counters require (the same
// walk as limits.NewCalendar; earlier local mean times have offsets with seconds).
func parseZone(name string) (*time.Location, string) {
	const msg = "must be the name of an IANA time zone, such as UTC or Europe/Rome, whose offsets are whole minutes"
	if name == "" || name == "Local" {
		return nil, msg
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, msg
	}
	t := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 10000 && t.Year() < 2040; i++ {
		if _, off := t.In(loc).Zone(); off%60 != 0 {
			return nil, msg
		}
		_, end := t.In(loc).ZoneBounds()
		if end.IsZero() {
			break
		}
		t = end
	}
	return loc, ""
}

const maxCAFileBytes = 1048576

var databaseName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,62}$`)

// validateDatabase applies the rules of sprint 1.2, section 5.2, in the order of the key table.
func validateDatabase(c *Config) []Problem {
	var ps []Problem
	add := func(key, msg string) { ps = append(ps, Problem{Key: key, Message: msg}) }
	d := &c.Database

	if msg := checkDatabaseAddress(d); msg != "" {
		add("database.address", msg)
	}
	if d.DirectAddress == "" {
		d.DirectHost, d.DirectPort = d.Host, d.Port
	} else if host, port, msg := checkHostPort(d.DirectAddress); msg != "" {
		add("database.direct_address", msg)
	} else {
		d.DirectHost, d.DirectPort = host, port
	}
	const nameMsg = "must be 1 to 63 characters: letters, digits, underscore, dot, hyphen"
	if !databaseName.MatchString(d.Name) {
		add("database.name", nameMsg)
	}
	switch d.TLS.Mode {
	case "verify-full", "disable":
	default:
		add("database.tls.mode", "must be verify-full or disable")
	}
	switch {
	case d.TLS.CAFile == "":
	case d.TLS.Mode != "verify-full":
		add("database.tls.ca_file", "is only used when database.tls.mode is verify-full")
	default:
		if msg := checkCAFile(d.TLS.CAFile); msg != "" {
			add("database.tls.ca_file", msg)
		}
	}
	users := []struct{ key, user string }{
		{"database.gateway.user", d.Gateway.User},
		{"database.admin.user", d.Admin.User},
		{"database.worker.user", d.Worker.User},
		{"database.owner.user", d.Owner.User},
	}
	for i, u := range users {
		if !databaseName.MatchString(u.user) {
			add(u.key, nameMsg)
		}
		for _, earlier := range users[:i] {
			if u.user == earlier.user {
				add(u.key, "must differ from "+earlier.key+": each role needs its own database user")
			}
		}
	}
	for _, m := range []struct {
		key string
		n   int
	}{
		{"database.gateway.max_connections", d.Gateway.MaxConnections},
		{"database.admin.max_connections", d.Admin.MaxConnections},
		{"database.worker.max_connections", d.Worker.MaxConnections},
	} {
		if m.n < 1 || m.n > 1000 {
			add(m.key, "must be between 1 and 1000")
		}
	}
	return ps
}

// checkDatabaseAddress validates database.address and fills Host and Port.
func checkDatabaseAddress(d *Database) string {
	if d.Address == "" {
		return "must be set"
	}
	host, port, msg := checkHostPort(d.Address)
	if msg != "" {
		return msg
	}
	d.Host, d.Port = host, port
	return ""
}

// checkHostPort applies the three address rules of the database addresses.
func checkHostPort(addr string) (host string, port int, msg string) {
	host, ps, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, "must be host:port"
	}
	n, err := strconv.Atoi(ps)
	if err != nil || n < 1 || n > 65535 {
		return "", 0, "the port must be an integer between 1 and 65535"
	}
	if host == "" || (net.ParseIP(host) == nil && !hostName.MatchString(host)) {
		return "", 0, "the host must be an IP address or a host name"
	}
	return host, n, ""
}

// validateAdmin applies the rules of the administration listener.
func validateAdmin(c *Config) []Problem {
	var ps []Problem
	a := &c.Listeners.Admin
	if msg := checkAddress(a.Address); msg != "" {
		ps = append(ps, Problem{"listeners.admin.address", msg})
		return ps
	}
	host, port, _ := net.SplitHostPort(a.Address) //nolint:errcheck // checkAddress accepted it
	if a.Address == c.Listeners.Inference.Address && port != "0" {
		ps = append(ps, Problem{"listeners.admin.address", "must differ from listeners.inference.address"})
	}
	tlsOn := a.TLS.CertFile != "" && a.TLS.KeyFile != ""
	if !isLoopback(host) && !tlsOn && !a.AllowPlaintext {
		ps = append(ps, Problem{"listeners.admin.address", "the administration API must not be served without TLS on a non-loopback address: set listeners.admin.tls.cert_file and key_file, or set listeners.admin.allow_plaintext when TLS ends in front of it"})
	}
	return ps
}

const (
	minTLS12 = "TLS1.2"
	minTLS13 = "TLS1.3"
)

// validateTLS applies the TLS rules of one listener. With load, the files are read and the
// certificate is checked and loaded into t.Certificate.
func validateTLS(name string, t *ListenerTLS, load bool) []Problem {
	var ps []Problem
	pre := "listeners." + name + ".tls."
	add := func(key, msg string) { ps = append(ps, Problem{Key: pre + key, Message: msg}) }
	if t.MinVersion != minTLS12 && t.MinVersion != minTLS13 {
		add("min_version", "must be TLS1.2 or TLS1.3")
	}
	ps = append(ps, validateClientAuth(name, t, load)...)
	switch {
	case t.CertFile != "" && t.KeyFile == "":
		add("key_file", "must be set when "+pre+"cert_file is set")
		return ps
	case t.CertFile == "" && t.KeyFile != "":
		add("cert_file", "must be set when "+pre+"key_file is set")
		return ps
	case t.CertFile == "" || !load:
		return ps
	}
	certPEM, msg := readLimited(t.CertFile)
	if msg != "" {
		add("cert_file", msg)
	}
	keyPEM, msg := readLimited(t.KeyFile)
	if msg != "" {
		add("key_file", msg)
	}
	if certPEM == nil || keyPEM == nil {
		return ps
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		add("cert_file", "the certificate and the key are not a valid pair")
		return ps
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		add("cert_file", "the certificate and the key are not a valid pair")
		return ps
	}
	pair.Leaf = leaf
	now := time.Now()
	switch {
	case now.Before(leaf.NotBefore):
		add("cert_file", "the certificate is not valid before "+leaf.NotBefore.UTC().Format(time.RFC3339))
	case now.After(leaf.NotAfter):
		add("cert_file", "the certificate expired on "+leaf.NotAfter.UTC().Format(time.RFC3339))
	default:
		t.Certificate = &pair
	}
	return ps
}

// The bounds of listeners.inference.tls.client_max_lifetime (section 5.9): none, or between a minute and a year.
const (
	minClientLifetime = time.Minute
	maxClientLifetime = 8760 * time.Hour
)

// validateClientAuth applies the rules of section 5.9 to the keys of client certificates: they belong to
// the inference listener, which then needs its own certificate and key; the bundle is read by a process that
// serves the listener, must hold at least one certificate and only authorities valid now. No message holds
// the content of the file.
func validateClientAuth(name string, t *ListenerTLS, load bool) []Problem {
	var ps []Problem
	pre := "listeners." + name + ".tls."
	add := func(key, msg string) { ps = append(ps, Problem{Key: pre + key, Message: msg}) }
	if name != "inference" {
		if t.ClientCAFile != "" {
			add("client_ca_file", "is accepted on listeners.inference only: the administration listener asks for no client certificate")
		}
		if t.ClientMaxLifetime != 0 {
			add("client_max_lifetime", "is accepted on listeners.inference only")
		}
		return ps
	}
	if d := time.Duration(t.ClientMaxLifetime); d != 0 && (d < minClientLifetime || d > maxClientLifetime) {
		add("client_max_lifetime", "must be 0 or between 1m and 8760h")
	}
	if t.ClientCAFile == "" {
		return ps
	}
	if t.CertFile == "" || t.KeyFile == "" {
		add("client_ca_file", "needs "+pre+"cert_file and "+pre+"key_file: client certificates are asked for on a TLS listener")
		return ps
	}
	if !load {
		return ps
	}
	data, msg := readLimited(t.ClientCAFile)
	if msg != "" {
		add("client_ca_file", msg)
		return ps
	}
	pool, count, notAfter, msg := parseAuthorities(data, time.Now())
	if msg != "" {
		add("client_ca_file", msg)
		return ps
	}
	t.ClientCAs, t.ClientCACount, t.ClientCANotAfter = pool, count, notAfter
	return ps
}

// parseAuthorities reads the PEM certificates of a bundle of client authorities: at least one, each a
// certificate authority (IsCA) valid at now. It returns the pool and the earliest NotAfter, or a message that
// says which condition failed and quotes nothing of the file.
func parseAuthorities(data []byte, now time.Time) (*x509.CertPool, int, time.Time, string) {
	pool := x509.NewCertPool()
	var first time.Time
	n := 0
	for rest := data; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		n++
		c, err := x509.ParseCertificate(block.Bytes)
		switch {
		case err != nil:
			return nil, 0, time.Time{}, "certificate " + strconv.Itoa(n) + " of the file cannot be parsed"
		case !c.IsCA:
			return nil, 0, time.Time{}, "certificate " + strconv.Itoa(n) + " of the file is not a certificate authority"
		case now.Before(c.NotBefore):
			return nil, 0, time.Time{}, "certificate " + strconv.Itoa(n) + " of the file is not valid before " + c.NotBefore.UTC().Format(time.RFC3339)
		case !now.Before(c.NotAfter):
			return nil, 0, time.Time{}, "certificate " + strconv.Itoa(n) + " of the file expired on " + c.NotAfter.UTC().Format(time.RFC3339)
		}
		pool.AddCert(c)
		if first.IsZero() || c.NotAfter.Before(first) {
			first = c.NotAfter
		}
	}
	if n == 0 {
		return nil, 0, time.Time{}, "the file contains no PEM certificate"
	}
	return pool, n, first, ""
}

// readLimited reads a file of at most maxCAFileBytes; the message never holds file content.
func readLimited(path string) ([]byte, string) {
	f, err := os.Open(path) //nolint:gosec // the path is operator configuration
	if err != nil {
		return nil, "cannot read the file: " + err.Error()
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxCAFileBytes+1))
	if err != nil {
		return nil, "cannot read the file: " + err.Error()
	}
	if len(b) > maxCAFileBytes {
		return nil, "the file is larger than 1048576 bytes"
	}
	return b, ""
}

func checkCAFile(path string) string {
	f, err := os.Open(path) //nolint:gosec // the path is operator configuration
	if err != nil {
		return "cannot read the file: " + err.Error()
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxCAFileBytes+1))
	if err != nil {
		return "cannot read the file: " + err.Error()
	}
	if len(b) > maxCAFileBytes {
		return "the file is larger than 1048576 bytes"
	}
	if !x509.NewCertPool().AppendCertsFromPEM(b) {
		return "the file contains no PEM certificate"
	}
	return ""
}

// loadDatabaseSecrets reads the password files the purpose needs: the three runtime passwords
// for serve, the owner's for migrate. A file that the purpose does not need is not read and
// need not exist.
func loadDatabaseSecrets(c *Config, purpose Purpose, roles Roles) []Problem {
	var ps []Problem
	read := func(key, path string) secret.Secret {
		if path == "" {
			ps = append(ps, Problem{Key: key, Message: "must be set"})
			return secret.Secret{}
		}
		s, err := secret.ReadFile(path)
		if err != nil {
			ps = append(ps, Problem{Key: key, Message: err.Error()})
			return secret.Secret{}
		}
		return s
	}
	d := &c.Database
	switch purpose {
	case PurposeMigrate:
		d.Owner.Password = read("database.owner.password_file", d.Owner.PasswordFile)
		return ps
	case PurposeInit:
		d.Admin.Password = read("database.admin.password_file", d.Admin.PasswordFile)
		return ps
	}
	if roles.Has(RoleGateway) {
		d.Gateway.Password = read("database.gateway.password_file", d.Gateway.PasswordFile)
	}
	if roles.Has(RoleAdmin) {
		d.Admin.Password = read("database.admin.password_file", d.Admin.PasswordFile)
	}
	if roles.Has(RoleWorker) {
		d.Worker.Password = read("database.worker.password_file", d.Worker.PasswordFile)
	}
	return ps
}

func checkAddress(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "must be host:port"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return "the port must be an integer between 0 and 65535"
	}
	if host != "" && net.ParseIP(host) == nil && !hostName.MatchString(host) {
		return "the host must be empty, an IP address or a host name"
	}
	return ""
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func listenerAndURLWarnings(c *Config) []Warning {
	var ws []Warning
	if host, _, err := net.SplitHostPort(c.Listeners.Inference.Address); err == nil && !isLoopback(host) && (c.Listeners.Inference.TLS.CertFile == "" || c.Listeners.Inference.TLS.KeyFile == "") {
		ws = append(ws, Warning{Key: "listeners.inference.address", Message: "the listener serves plain HTTP; set listeners.inference.tls.cert_file and key_file, or terminate TLS in front of it"})
	}
	a := c.Listeners.Admin
	if host, _, err := net.SplitHostPort(a.Address); err == nil {
		tlsOn := a.TLS.CertFile != "" && a.TLS.KeyFile != ""
		if !isLoopback(host) && !tlsOn && a.AllowPlaintext {
			ws = append(ws, Warning{Key: "listeners.admin.address", Message: "the administration API is served without TLS; keys travel in clear text unless TLS ends in front of it"})
		}
		if a.AllowPlaintext && (tlsOn || isLoopback(host)) {
			ws = append(ws, Warning{Key: "listeners.admin.allow_plaintext", Message: "has no effect"})
		}
	}
	for _, l := range []struct {
		name string
		tls  ListenerTLS
	}{{"inference", c.Listeners.Inference.TLS}, {"admin", c.Listeners.Admin.TLS}} {
		if l.tls.Certificate != nil && l.tls.Certificate.Leaf != nil && time.Until(l.tls.Certificate.Leaf.NotAfter) < 14*24*time.Hour {
			ws = append(ws, Warning{Key: "listeners." + l.name + ".tls.cert_file", Message: "the certificate expires on " + l.tls.Certificate.Leaf.NotAfter.UTC().Format(time.RFC3339)})
		}
	}
	if t := c.Listeners.Inference.TLS; t.ClientCAs != nil && !t.ClientCANotAfter.IsZero() && time.Until(t.ClientCANotAfter) < 14*24*time.Hour {
		ws = append(ws, Warning{Key: "listeners.inference.tls.client_ca_file", Message: "client certificate authority expires soon: on " + t.ClientCANotAfter.UTC().Format(time.RFC3339) + "; add its successor to the bundle and restart"})
	}
	if c.Database.TLS.Mode == "disable" && c.Database.Host != "" && !isLoopback(c.Database.Host) {
		ws = append(ws, Warning{Key: "database.tls.mode", Message: "the database connection is not encrypted"})
	}
	ws = append(ws, keyFileWarning(c)...)
	return append(ws, transitWarnings(c)...)
}

// loadSecrets reads the key-encryption key and, for serve, the earlier keys that still unwrap.
func loadSecrets(c *Config, purpose Purpose) []Problem {
	var ps []Problem
	if c.Vault.KEK.Provider == "transit" {
		if c.Vault.KEK.Local.KeyFile != "" {
			ps = append(ps, Problem{Key: "vault.kek.local.key_file", Message: "must be empty when vault.kek.provider is transit; list the file in vault.kek.local.unwrap_key_files while data keys are re-wrapped"})
		}
	} else {
		ps = loadKEK(c)
	}
	if purpose == PurposeServe {
		ps = append(ps, loadUnwrapKEKs(c)...)
		ps = append(ps, loadTransitSecrets(c)...)
	}
	return ps
}

// readKEKFile reads one key file and checks that it holds 32 bytes in standard base64. No message
// quotes any of the content.
func readKEKFile(key, path string) (secret.Secret, *Problem) {
	s, err := secret.ReadFile(path)
	if err != nil {
		return secret.Secret{}, &Problem{Key: key, Message: err.Error()}
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(s.Reveal())
	if err != nil || len(raw) != 32 {
		clear(raw)
		return secret.Secret{}, &Problem{Key: key, Message: "must hold 32 bytes in standard base64 (44 characters); create one with pandokos kek generate"}
	}
	clear(raw)
	return s, nil
}

// loadKEK reads the key file.
func loadKEK(c *Config) []Problem {
	const key = "vault.kek.local.key_file"
	path := c.Vault.KEK.Local.KeyFile
	if path == "" {
		return []Problem{{Key: key, Message: "must be set"}}
	}
	s, p := readKEKFile(key, path)
	if p != nil {
		return []Problem{*p}
	}
	c.Vault.KEK.Local.Key = s
	return nil
}

// loadUnwrapKEKs reads the files of vault.kek.local.unwrap_key_files. A key equal to the key file
// or to another entry is an error, whatever its path.
func loadUnwrapKEKs(c *Config) []Problem {
	const key = "vault.kek.local.unwrap_key_files"
	l := &c.Vault.KEK.Local
	var ps []Problem
	var keys []secret.Secret
	for _, path := range l.UnwrapKeyFiles {
		s, p := readKEKFile(key, path)
		if p != nil {
			ps = append(ps, *p)
			continue
		}
		dup := !l.Key.IsZero() && l.Key.Reveal() == s.Reveal()
		for _, k := range keys {
			dup = dup || k.Reveal() == s.Reveal()
		}
		if dup {
			ps = append(ps, Problem{Key: key, Message: "must not hold the same key twice or the key of vault.kek.local.key_file"})
			continue
		}
		keys = append(keys, s)
	}
	if len(ps) == 0 {
		l.UnwrapKeys = keys
	}
	return ps
}

// keyFileWarning says when the key file or an unwrap key file can be accessed by users other than
// its owner and group.
func keyFileWarning(c *Config) []Warning {
	if runtime.GOOS == "windows" {
		return nil
	}
	var ws []Warning
	check := func(key, path string) {
		fi, err := os.Stat(path) // follows links: the mode of the target counts
		if err != nil || fi.Mode().Perm()&0o007 == 0 {
			return
		}
		ws = append(ws, Warning{Key: key, Message: "the file can be accessed by other users; restrict it to the service user (chmod 600)"})
	}
	l := c.Vault.KEK.Local
	if !l.Key.IsZero() {
		check("vault.kek.local.key_file", l.KeyFile)
	}
	if len(l.UnwrapKeys) == len(l.UnwrapKeyFiles) {
		for _, f := range l.UnwrapKeyFiles {
			check("vault.kek.local.unwrap_key_files", f)
		}
	}
	return ws
}

// validatePricing applies the rules of the download settings; only serve reads them. No message
// quotes the URL: it may hold a token in its path or query.
func validatePricing(c *Config) []Problem {
	var ps []Problem
	if !reCurrencyCode.MatchString(c.Pricing.DefaultCurrency) {
		ps = append(ps, Problem{"pricing.default_currency", "must be three capital letters"})
	}
	r := &c.Pricing.Refresh
	if d := time.Duration(r.Interval); d < time.Hour || d > 720*time.Hour {
		ps = append(ps, Problem{"pricing.refresh.interval", "must be between 1h and 720h"})
	}
	u, err := url.Parse(r.URL)
	switch {
	case err != nil || strings.ContainsAny(r.URL, " \t\r\n"):
		ps = append(ps, Problem{"pricing.refresh.url", "must be a valid URL"})
	case u.Scheme != "https":
		ps = append(ps, Problem{"pricing.refresh.url", "must be an https URL"})
	case u.Host == "" || u.Hostname() == "":
		ps = append(ps, Problem{"pricing.refresh.url", "must have a host"})
	case u.User != nil:
		ps = append(ps, Problem{"pricing.refresh.url", "must not contain user information"})
	default:
		r.ParsedURL = u
	}
	return ps
}

// validateUpstream applies the rules of upstream.tls.ca_file and upstream.proxy.url; only serve
// reads them. No message quotes the content of the file or the URL.
func validateUpstream(c *Config) []Problem {
	var ps []Problem
	if file := c.Upstream.TLS.CAFile; file != "" {
		const key = "upstream.tls.ca_file"
		b, err := readCAFile(file)
		switch {
		case err != nil:
			ps = append(ps, Problem{key, "the file cannot be read"})
		default:
			pool, perr := x509.SystemCertPool()
			if perr != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			if !pool.AppendCertsFromPEM(b) {
				ps = append(ps, Problem{key, "the file holds no certificate"})
			} else {
				c.Upstream.TLS.RootCAs = pool
			}
		}
	}
	if raw := c.Upstream.Proxy.URL; raw != "" {
		const key = "upstream.proxy.url"
		u, err := url.Parse(raw)
		switch {
		case err != nil || strings.ContainsAny(raw, " \t\r\n"):
			ps = append(ps, Problem{key, "must be a valid URL"})
		case u.Scheme != "http" && u.Scheme != "https":
			ps = append(ps, Problem{key, "the scheme must be http or https"})
		case u.Host == "" || u.Hostname() == "":
			ps = append(ps, Problem{key, "must have a host"})
		case u.User != nil:
			ps = append(ps, Problem{key, "must not contain user information"})
		case u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "?"):
			ps = append(ps, Problem{key, "must not contain a query"})
		case u.Fragment != "" || strings.Contains(raw, "#"):
			ps = append(ps, Problem{key, "must not contain a fragment"})
		case u.Path != "" && u.Path != "/":
			ps = append(ps, Problem{key, "must not contain a path"})
		default:
			c.Upstream.Proxy.ParsedURL = u
		}
	}
	return ps
}

// readCAFile reads at most maxCAFileBytes of a regular file.
func readCAFile(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the path is operator configuration
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxCAFileBytes))
	if err != nil {
		return nil, err
	}
	return b, nil
}

// proxyEnvVars are the environment variables that name a proxy and that Pandokos never uses.
var proxyEnvVars = []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"}

// proxyEnvironmentWarnings names each proxy variable set in the environment, never its value.
func proxyEnvironmentWarnings(c *Config, environ []string) []Warning {
	if c.Upstream.Proxy.URL != "" {
		return nil
	}
	set := map[string]bool{}
	for _, e := range environ {
		if name, v, ok := strings.Cut(e, "="); ok && v != "" {
			set[name] = true
		}
	}
	var ws []Warning
	for _, name := range proxyEnvVars {
		if set[name] {
			ws = append(ws, Warning{Key: "upstream.proxy.url", Message: name + " is set in the environment and is not used; set upstream.proxy.url to send provider traffic through a proxy"})
		}
	}
	return ws
}
