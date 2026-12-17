package config

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// Auth configures sign-in of people on the administration listener (sprint 4.2): local accounts,
// sessions and the OpenID Connect relying party. Only the keys of Local are read by every
// command that hashes a password (init, user reset-password); the rest is read by serve.
type Auth struct {
	// PublicOrigin is the origin that browsers use to reach the administration API
	// (https://host[:port], or http:// with a loopback host); empty: derived from the request.
	PublicOrigin string      `yaml:"public_origin"`
	Local        AuthLocal   `yaml:"local"`
	Session      AuthSession `yaml:"session"`
	OIDC         AuthOIDC    `yaml:"oidc"`

	OrganizationOIDC AuthOrganizationOIDC `yaml:"organization_oidc"`
}

// AuthOrganizationOIDC configures the sign-in providers that organizations register for their own people.
type AuthOrganizationOIDC struct {
	Enabled      bool     `yaml:"enabled"`
	PrivateHosts []string `yaml:"private_hosts"` // lower-cased by Load
}

// OrganizationOIDCActive reports whether organizations may register a sign-in provider and their people sign in through
// it: the key is on and auth.public_origin names the address of the callback.
func (c *Config) OrganizationOIDCActive() bool {
	return c.Auth.OrganizationOIDC.Enabled && c.Auth.PublicOrigin != ""
}

// AuthLocal configures local accounts: password policy, throttling and the Argon2id parameters.
type AuthLocal struct {
	Enabled              bool       `yaml:"enabled"`
	PasswordMinLength    int        `yaml:"password_min_length"`
	GeneratedPasswordTTL Duration   `yaml:"generated_password_ttl"`
	MaxFailures          int        `yaml:"max_failures"`
	FailureWindow        Duration   `yaml:"failure_window"`
	LockDuration         Duration   `yaml:"lock_duration"`
	SourceMaxFailures    int        `yaml:"source_max_failures"`
	Argon2               AuthArgon2 `yaml:"argon2"`
	MaxConcurrentHashes  int        `yaml:"max_concurrent_hashes"`
}

// AuthArgon2 holds the Argon2id parameters used for new hashes.
type AuthArgon2 struct {
	MemoryKiB   int `yaml:"memory_kib"`
	Iterations  int `yaml:"iterations"`
	Parallelism int `yaml:"parallelism"`
}

// AuthSession configures the lifetime of sessions.
type AuthSession struct {
	IdleTimeout      Duration `yaml:"idle_timeout"`
	AbsoluteLifetime Duration `yaml:"absolute_lifetime"`
	MaxPerUser       int      `yaml:"max_per_user"`
}

// AuthOIDC configures the OpenID Connect relying party.
type AuthOIDC struct {
	Enabled          bool     `yaml:"enabled"`
	Issuer           string   `yaml:"issuer"`
	ClientID         string   `yaml:"client_id"`
	ClientSecretFile string   `yaml:"client_secret_file"`
	ClientAuth       string   `yaml:"client_auth"`
	Scopes           []string `yaml:"scopes"`
	Algorithms       []string `yaml:"algorithms"`
	DisplayName      string   `yaml:"display_name"`
	NameClaim        string   `yaml:"name_claim"`
	EmailClaim       string   `yaml:"email_claim"`
	GroupsClaim      string   `yaml:"groups_claim"`
	GroupMappings    []string `yaml:"group_mappings"`
	AutoProvision    bool     `yaml:"auto_provision"`
	PrivateHosts     []string `yaml:"private_hosts"`
	PostSignInPath   string   `yaml:"post_sign_in_path"`

	ClientSecret secret.Secret `yaml:"-"` // read from ClientSecretFile when the purpose is serve and OIDC is enabled
}

// Support configures the support actions of the platform inside a tenant (sprint 4.3).
type Support struct {
	Enabled     bool     `yaml:"enabled"`
	MaxDuration Duration `yaml:"max_duration"`
}

// Idempotency configures the retention of idempotency keys.
type Idempotency struct {
	Retention Duration `yaml:"retention"`
}

func authDefaults() Auth {
	return Auth{
		Local: AuthLocal{
			Enabled:              true,
			PasswordMinLength:    12,
			GeneratedPasswordTTL: Duration(72 * time.Hour),
			MaxFailures:          10,
			FailureWindow:        Duration(15 * time.Minute),
			LockDuration:         Duration(15 * time.Minute),
			SourceMaxFailures:    50,
			Argon2:               AuthArgon2{MemoryKiB: 65536, Iterations: 3, Parallelism: 1},
			MaxConcurrentHashes:  4,
		},
		Session: AuthSession{IdleTimeout: Duration(30 * time.Minute), AbsoluteLifetime: Duration(12 * time.Hour), MaxPerUser: 10},
		OIDC: AuthOIDC{
			ClientAuth:     "basic",
			Scopes:         []string{"openid", "profile", "email"},
			Algorithms:     []string{"RS256", "ES256"},
			DisplayName:    "Single sign-on",
			NameClaim:      "name",
			EmailClaim:     "email",
			GroupsClaim:    "groups",
			GroupMappings:  []string{},
			PrivateHosts:   []string{},
			PostSignInPath: "/",
		},
		OrganizationOIDC: AuthOrganizationOIDC{Enabled: true, PrivateHosts: []string{}},
	}
}

// listValue splits a list given in the environment: entries are separated by commas.
func listValue(v string) []string { return strings.Split(v, ",") }

// mappingList splits a list of group mappings given in the environment. Entries are separated by
// commas, but a group may contain one (cn=admins,ou=x), so a comma separates only when what follows
// starts a new target, platform: or tenant:.
func mappingList(v string) []string {
	var out []string
	start := 0
	for i := 0; i < len(v); i++ {
		if v[i] == ',' && (strings.HasPrefix(v[i+1:], "platform:") || strings.HasPrefix(v[i+1:], "tenant:")) {
			out = append(out, v[start:i])
			start = i + 1
		}
	}
	return append(out, v[start:])
}

// wordList splits a list whose entries are single words (scopes, algorithms): commas or spaces.
func wordList(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
}

// authKeys returns the keys of sprint 4.2, in the order of the fields of Config.
func authKeys() []keyDef {
	return []keyDef{
		serveDef("auth.public_origin", "URL", "", "Origin that browsers use to reach the administration API: https://host[:port], or http:// with a loopback host; required with auth.oidc.enabled",
			setString(func(c *Config) *string { return &c.Auth.PublicOrigin })),
		def("auth.local.enabled", "boolean", "true", "Allow sign-in with a local account; false is refused unless auth.oidc.enabled",
			setBool(func(c *Config) *bool { return &c.Auth.Local.Enabled })),
		def("auth.local.password_min_length", "integer", "12", "Shortest password accepted, 8 to 128; below 12 warns",
			setInt(func(c *Config) *int { return &c.Auth.Local.PasswordMinLength })),
		def("auth.local.generated_password_ttl", "duration", "72h", "Time a generated password stays valid until it is changed; 1h to 30d",
			setDuration(func(c *Config) *Duration { return &c.Auth.Local.GeneratedPasswordTTL })),
		serveDef("auth.local.max_failures", "integer", "10", "Failed sign-ins of one username in auth.local.failure_window that lock it; 3 to 100",
			setInt(func(c *Config) *int { return &c.Auth.Local.MaxFailures })),
		serveDef("auth.local.failure_window", "duration", "15m", "Window in which failed sign-ins are counted; 1m to 24h",
			setDuration(func(c *Config) *Duration { return &c.Auth.Local.FailureWindow })),
		serveDef("auth.local.lock_duration", "duration", "15m", "Time a username stays locked; 1m to 24h",
			setDuration(func(c *Config) *Duration { return &c.Auth.Local.LockDuration })),
		serveDef("auth.local.source_max_failures", "integer", "50", "Failed sign-ins from one source address prefix in the window that delay it; at least auth.local.max_failures",
			setInt(func(c *Config) *int { return &c.Auth.Local.SourceMaxFailures })),
		def("auth.local.argon2.memory_kib", "integer", "65536", "Argon2id memory cost of new password hashes, in KiB",
			setInt(func(c *Config) *int { return &c.Auth.Local.Argon2.MemoryKiB })),
		def("auth.local.argon2.iterations", "integer", "3", "Argon2id time cost of new password hashes",
			setInt(func(c *Config) *int { return &c.Auth.Local.Argon2.Iterations })),
		def("auth.local.argon2.parallelism", "integer", "1", "Argon2id parallelism of new password hashes",
			setInt(func(c *Config) *int { return &c.Auth.Local.Argon2.Parallelism })),
		serveDef("auth.local.max_concurrent_hashes", "integer", "4", "Password hashes computed at the same time; more are answered 503; 1 to 64",
			setInt(func(c *Config) *int { return &c.Auth.Local.MaxConcurrentHashes })),
		serveDef("auth.session.idle_timeout", "duration", "30m", "Time without use after which a session ends; 1m to 24h, at most auth.session.absolute_lifetime",
			setDuration(func(c *Config) *Duration { return &c.Auth.Session.IdleTimeout })),
		serveDef("auth.session.absolute_lifetime", "duration", "12h", "Longest life of a session; at most 168h",
			setDuration(func(c *Config) *Duration { return &c.Auth.Session.AbsoluteLifetime })),
		serveDef("auth.session.max_per_user", "integer", "10", "Sessions a user may hold; the oldest end first; 1 to 100",
			setInt(func(c *Config) *int { return &c.Auth.Session.MaxPerUser })),
		serveDef("auth.oidc.enabled", "boolean", "false", "Allow sign-in through an OpenID Connect identity provider; needs issuer, client_id, client_secret_file and auth.public_origin",
			setBool(func(c *Config) *bool { return &c.Auth.OIDC.Enabled })),
		serveDef("auth.oidc.issuer", "URL", "", "Issuer of the identity provider; https",
			setString(func(c *Config) *string { return &c.Auth.OIDC.Issuer })),
		serveDef("auth.oidc.client_id", "string", "", "Client ID registered at the identity provider",
			setString(func(c *Config) *string { return &c.Auth.OIDC.ClientID })),
		serveDef("auth.oidc.client_secret_file", "path", "", "File with the client secret (at least 16 bytes); the value is a secret",
			setString(func(c *Config) *string { return &c.Auth.OIDC.ClientSecretFile })),
		serveDef("auth.oidc.client_auth", "basic, post", "basic", "How the client authenticates at the token endpoint",
			setString(func(c *Config) *string { return &c.Auth.OIDC.ClientAuth })),
		serveDef("auth.oidc.scopes", "list", "openid profile email", "Scopes requested, separated by commas in the environment; contains openid",
			func(c *Config, v string) error { c.Auth.OIDC.Scopes = wordList(v); return nil }),
		serveDef("auth.oidc.algorithms", "list", "RS256 ES256", "Signature algorithms accepted for the ID token, separated by commas in the environment",
			func(c *Config, v string) error { c.Auth.OIDC.Algorithms = wordList(v); return nil }),
		serveDef("auth.oidc.display_name", "string", "Single sign-on", "Name of the identity provider shown by the sign-in page",
			setString(func(c *Config) *string { return &c.Auth.OIDC.DisplayName })),
		serveDef("auth.oidc.name_claim", "string", "name", "Claim of the ID token that gives the display name",
			setString(func(c *Config) *string { return &c.Auth.OIDC.NameClaim })),
		serveDef("auth.oidc.email_claim", "string", "email", "Claim of the ID token that gives the e-mail address",
			setString(func(c *Config) *string { return &c.Auth.OIDC.EmailClaim })),
		serveDef("auth.oidc.groups_claim", "string", "groups", "Claim of the ID token that gives the groups; a dotted path of at most four members",
			setString(func(c *Config) *string { return &c.Auth.OIDC.GroupsClaim })),
		serveDef("auth.oidc.group_mappings", "list", "", "Rules <target>=<group>, separated by commas in the environment; the target is platform:<role> or tenant:<tenant name>:<role>; tenant: targets are deprecated and give roles to federated users only, never to a local user",
			func(c *Config, v string) error { c.Auth.OIDC.GroupMappings = mappingList(v); return nil }),
		serveDef("auth.oidc.auto_provision", "boolean", "false", "Create a user at the first sign-in of an unknown subject that the group rules give a role; refused without auth.oidc.group_mappings",
			setBool(func(c *Config) *bool { return &c.Auth.OIDC.AutoProvision })),
		serveDef("auth.oidc.private_hosts", "list", "", "Host names, separated by commas in the environment, whose URLs may resolve to private addresses, as tokens.private_hosts",
			func(c *Config, v string) error { c.Auth.OIDC.PrivateHosts = listValue(v); return nil }),
		serveDef("auth.oidc.post_sign_in_path", "path", "/", "Where the browser goes after sign-in through the identity provider: starts with one /, no //, no \\, no control character",
			setString(func(c *Config) *string { return &c.Auth.OIDC.PostSignInPath })),
		serveDef("auth.organization_oidc.enabled", "boolean", "true", "Allow organizations to register a sign-in provider for their own people, and those people to sign in through it; needs auth.public_origin, without which it reads as false; serve and config check warn about it when the key is on and the origin is not set, other commands do not",
			setBool(func(c *Config) *bool { return &c.Auth.OrganizationOIDC.Enabled })),
		serveDef("auth.organization_oidc.private_hosts", "list", "", "Host names, separated by commas in the environment, whose URLs may resolve to private addresses for the providers of organizations, as auth.oidc.private_hosts; at most 32 lower-case DNS names, no address literal, no wildcard",
			func(c *Config, v string) error { c.Auth.OrganizationOIDC.PrivateHosts = listValue(v); return nil }),
		serveDef("idempotency.retention", "duration", "24h", "Time an idempotency key is kept; 1h to 7d",
			setDuration(func(c *Config) *Duration { return &c.Idempotency.Retention })),
		serveDef("support.enabled", "boolean", "true", "Allow the platform to open support actions inside a tenant ; false: none can be opened and none is honoured",
			setBool(func(c *Config) *bool { return &c.Support.Enabled })),
		serveDef("support.max_duration", "duration", "1h", "Default and longest life of a support action; 1m to 24h",
			setDuration(func(c *Config) *Duration { return &c.Support.MaxDuration })),
	}
}

// loadOIDCSecret reads the client secret of the identity provider. No message quotes content.
func loadOIDCSecret(c *Config) []Problem {
	const key = "auth.oidc.client_secret_file"
	if c.Auth.OIDC.ClientSecretFile == "" {
		return []Problem{{Key: key, Message: "must be set when auth.oidc.enabled is true"}}
	}
	s, err := secret.ReadFile(c.Auth.OIDC.ClientSecretFile)
	if err != nil {
		return []Problem{{Key: key, Message: err.Error()}}
	}
	if len(s.Reveal()) < minClientSecretBytes {
		return []Problem{{Key: key, Message: "the client secret must be at least 16 bytes"}}
	}
	c.Auth.OIDC.ClientSecret = s
	return nil
}

const minClientSecretBytes = 16

// validateOIDC applies the rules of section 5.15 to the identity provider; they hold when it is on.
func validateOIDC(c *Config) []Problem {
	o := &c.Auth.OIDC
	if !o.Enabled {
		return nil
	}
	var ps []Problem
	add := func(key, msg string) { ps = append(ps, Problem{Key: key, Message: msg}) }
	if u, err := url.Parse(o.Issuer); o.Issuer == "" {
		add("auth.oidc.issuer", "must be set when auth.oidc.enabled is true")
	} else if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Contains(o.Issuer, "#") || strings.Contains(o.Issuer, "?") {
		add("auth.oidc.issuer", "must be an https URL with a host, without user information, query or fragment")
	}
	if o.ClientID == "" {
		add("auth.oidc.client_id", "must be set when auth.oidc.enabled is true")
	}
	if c.Auth.PublicOrigin == "" {
		add("auth.public_origin", "must be set when auth.oidc.enabled is true")
	}
	if o.ClientAuth != "basic" && o.ClientAuth != "post" {
		add("auth.oidc.client_auth", "must be basic or post")
	}
	if !slices.Contains(o.Scopes, "openid") {
		add("auth.oidc.scopes", "must contain openid")
	}
	allowed := []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512", "EdDSA"}
	bad := len(o.Algorithms) == 0
	for _, a := range o.Algorithms {
		bad = bad || !slices.Contains(allowed, a)
	}
	if bad {
		add("auth.oidc.algorithms", "must be one or more of "+strings.Join(allowed, ", "))
	}
	if msg := checkPostSignInPath(o.PostSignInPath); msg != "" {
		add("auth.oidc.post_sign_in_path", msg)
	}
	if o.AutoProvision && len(o.GroupMappings) == 0 {
		add("auth.oidc.auto_provision", "needs auth.oidc.group_mappings")
	}
	if len(o.GroupMappings) > 0 {
		rules, err := parseGroupMappings(o.GroupMappings)
		if err != nil {
			add("auth.oidc.group_mappings", err.Error())
		}
		for i, r := range rules {
			if !ruleRoleAllowed(r) {
				add("auth.oidc.group_mappings", fmt.Sprintf("rule %d names a role that a user cannot hold in that scope", i+1))
			}
		}
	}
	return ps
}

// roleNameFormat is the format of a role name: a custom role is known to the database, not to the
// configuration, so a tenant target is checked for it only.
var roleNameFormat = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// ruleRoleAllowed says whether the role of a rule can be held in its scope: a platform target must
// name a platform role a person can hold; a tenant target a tenant role a person can hold or the
// name of a custom role.
func ruleRoleAllowed(r mappingRule) bool {
	scope := authz.ScopeTenant
	if r.platform {
		scope = authz.ScopePlatform
	}
	if def, ok := authz.RoleByName(r.role); ok {
		return def.Scope == scope && def.Members
	}
	return !r.platform && roleNameFormat.MatchString(r.role)
}

// mappingRule is the part of a group rule that the configuration checks: its scope and role. The
// package of the identity provider parses the same syntax for the sign-in (internal/kernel/oidc), but only
// internal/kernel/admin and cmd/pandokos may import it, so the check is made here on its own.
type mappingRule struct {
	platform bool
	role     string
}

// parseGroupMappings checks the syntax of auth.oidc.group_mappings: "<target>=<group>", the target
// being platform:<role> or tenant:<tenant name>:<role>.
func parseGroupMappings(mappings []string) ([]mappingRule, error) {
	rules := make([]mappingRule, 0, len(mappings))
	for i, m := range mappings {
		target, group, ok := strings.Cut(m, "=")
		if !ok || target == "" || group == "" {
			return nil, fmt.Errorf("group mapping %d: want <target>=<group>", i+1)
		}
		parts := strings.Split(target, ":")
		for _, p := range parts {
			if p == "" {
				return nil, fmt.Errorf("group mapping %d: an empty part in the target", i+1)
			}
		}
		switch {
		case parts[0] == "platform" && len(parts) == 2:
			rules = append(rules, mappingRule{platform: true, role: parts[1]})
		case parts[0] == "tenant" && len(parts) == 3:
			rules = append(rules, mappingRule{role: parts[2]})
		default:
			return nil, fmt.Errorf("group mapping %d: the target is platform:<role> or tenant:<tenant>:<role>", i+1)
		}
	}
	return rules, nil
}

// checkPostSignInPath returns what is wrong with a path of the same origin: one leading /, no //,
// no backslash, no control character.
func checkPostSignInPath(v string) string {
	switch {
	case !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") || strings.Contains(v, "//") || strings.Contains(v, `\`):
		return "must start with one / and contain no // and no backslash"
	case strings.ContainsFunc(v, unicode.IsControl):
		return "must not contain a control character"
	}
	return ""
}

const (
	hoursPerDay = 24 * time.Hour
	maxSessionH = 168 * time.Hour
)

// validateAuth applies the rules of section 5.15 of sprint 4.2 that do not depend on the
// identity provider.
func validateAuth(c *Config) []Problem {
	var ps []Problem
	add := func(key, msg string) { ps = append(ps, Problem{Key: key, Message: msg}) }
	inRange := func(key string, d Duration, lo, hi time.Duration, text string) {
		if v := time.Duration(d); v < lo || v > hi {
			add(key, "must be between "+text)
		}
	}
	if c.Tokens.AdminListener && !c.Tokens.Enabled {
		add("tokens.admin_listener", "needs tokens.enabled")
	}
	if r := time.Duration(c.Idempotency.Retention); r < time.Hour || r > 7*hoursPerDay {
		add("idempotency.retention", "must be between 1h and 168h")
	}
	inRange("support.max_duration", c.Support.MaxDuration, time.Minute, hoursPerDay, "1m and 24h")
	a := &c.Auth
	l := &a.Local
	if l.PasswordMinLength < 8 || l.PasswordMinLength > 128 {
		add("auth.local.password_min_length", "must be between 8 and 128")
	}
	inRange("auth.local.generated_password_ttl", l.GeneratedPasswordTTL, time.Hour, 30*hoursPerDay, "1h and 720h")
	if l.MaxFailures < 3 || l.MaxFailures > 100 {
		add("auth.local.max_failures", "must be between 3 and 100")
	}
	inRange("auth.local.failure_window", l.FailureWindow, time.Minute, hoursPerDay, "1m and 24h")
	inRange("auth.local.lock_duration", l.LockDuration, time.Minute, hoursPerDay, "1m and 24h")
	if l.SourceMaxFailures < 10 || l.SourceMaxFailures < l.MaxFailures {
		add("auth.local.source_max_failures", "must be at least 10 and at least auth.local.max_failures")
	}
	if l.Argon2.MemoryKiB < 19456 || l.Argon2.MemoryKiB > 1048576 {
		add("auth.local.argon2.memory_kib", "must be between 19456 and 1048576")
	}
	if l.Argon2.Iterations < 2 || l.Argon2.Iterations > 10 {
		add("auth.local.argon2.iterations", "must be between 2 and 10")
	}
	if l.Argon2.Parallelism < 1 || l.Argon2.Parallelism > 4 {
		add("auth.local.argon2.parallelism", "must be between 1 and 4")
	}
	if l.MaxConcurrentHashes < 1 || l.MaxConcurrentHashes > 64 {
		add("auth.local.max_concurrent_hashes", "must be between 1 and 64")
	}
	s := &a.Session
	inRange("auth.session.idle_timeout", s.IdleTimeout, time.Minute, hoursPerDay, "1m and 24h")
	inRange("auth.session.absolute_lifetime", s.AbsoluteLifetime, time.Minute, maxSessionH, "1m and 168h")
	if time.Duration(s.IdleTimeout) > time.Duration(s.AbsoluteLifetime) {
		add("auth.session.absolute_lifetime", "must not be shorter than auth.session.idle_timeout")
	}
	if s.MaxPerUser < 1 || s.MaxPerUser > 100 {
		add("auth.session.max_per_user", "must be between 1 and 100")
	}
	if a.PublicOrigin != "" {
		if msg := checkPublicOrigin(a.PublicOrigin); msg != "" {
			add("auth.public_origin", msg)
		}
	}
	for _, e := range c.Listeners.Admin.TrustedProxies {
		if _, err := netip.ParsePrefix(e); err != nil {
			add("listeners.admin.trusted_proxies", "every entry must be a CIDR prefix such as 10.0.0.0/8")
			break
		}
	}
	ps = append(ps, validateOIDC(c)...)
	a.OrganizationOIDC.PrivateHosts = validatePrivateHosts("auth.organization_oidc.private_hosts", a.OrganizationOIDC.PrivateHosts, add)
	if !l.Enabled && !a.OIDC.Enabled {
		add("auth.local.enabled", "local accounts cannot be switched off unless auth.oidc.enabled is true: nobody could sign in")
	}
	return ps
}

// authWarnings returns the warnings of sprint 4.2 that the configuration alone decides.
func authWarnings(c *Config) []Warning {
	var ws []Warning
	if c.Auth.Local.PasswordMinLength < 12 {
		ws = append(ws, Warning{Key: "auth.local.password_min_length", Message: "a minimum below 12 characters weakens local passwords"})
	}
	a := c.Listeners.Admin
	if host, _, err := net.SplitHostPort(a.Address); err == nil && a.AllowPlaintext && !isLoopback(host) && (a.TLS.CertFile == "" || a.TLS.KeyFile == "") && c.Auth.PublicOrigin == "" {
		ws = append(ws, Warning{Key: "auth.public_origin", Message: "the administration listener is served without TLS and no HTTPS origin is named: nobody can sign in; set auth.public_origin to the origin that browsers use"})
	}
	if !c.Support.Enabled {
		ws = append(ws, Warning{Key: "support.enabled", Message: "support actions are off: a tenant that loses its administrators cannot be recovered through the API"})
	}
	if o := c.Auth.OIDC; o.Enabled && len(o.GroupMappings) == 0 && !o.AutoProvision {
		ws = append(ws, Warning{Key: "auth.oidc.group_mappings", Message: "no group mappings and no auto_provision: every user of the identity provider must be linked by hand"})
	}
	if o := c.Auth.OIDC; o.Enabled {
		for _, m := range o.GroupMappings {
			if strings.HasPrefix(strings.TrimSpace(m), "tenant:") {
				ws = append(ws, Warning{Key: "auth.oidc.group_mappings", Message: "tenant: targets are deprecated: they give roles to federated users only, and an organization sets the roles of its own people; they are removed in v1.0.0"})
				break
			}
		}
	}
	return ws
}

// checkPublicOrigin returns what is wrong with an origin: https://host[:port], or http:// with a
// loopback host; lower case, no path, query, fragment or user information, and no default port
// (a browser never writes one, so the value could not be equal to its Origin header).
func checkPublicOrigin(v string) string {
	const form = "must be https://host[:port], or http:// with a loopback host"
	var scheme, rest string
	switch {
	case strings.HasPrefix(v, "https://"):
		scheme, rest = "https", v[len("https://"):]
	case strings.HasPrefix(v, "http://"):
		scheme, rest = "http", v[len("http://"):]
	default:
		return form
	}
	if rest == "" || rest != strings.ToLower(rest) || strings.ContainsAny(rest, "/?#@\\ \t\r\n%") {
		return form + ", in lower case, without path, query, fragment or user information"
	}
	host, port := rest, ""
	if strings.HasPrefix(rest, "[") {
		end := strings.Index(rest, "]")
		if end < 0 {
			return form
		}
		host, port = rest[:end+1], rest[end+1:]
		if port != "" && !strings.HasPrefix(port, ":") {
			return form
		}
		if ip, err := netip.ParseAddr(host[1 : len(host)-1]); err != nil || !ip.Is6() {
			return form
		}
	} else {
		if i := strings.LastIndex(rest, ":"); i >= 0 {
			host, port = rest[:i], rest[i:]
		}
		if host == "" || !hostName.MatchString(host) {
			return form
		}
	}
	if port != "" {
		n, err := strconv.Atoi(port[1:])
		if err != nil || port[1:] != strconv.Itoa(n) || n < 1 || n > 65535 {
			return "the port must be between 1 and 65535"
		}
		if (scheme == "https" && n == 443) || (scheme == "http" && n == 80) {
			return "must not name the default port of the scheme"
		}
	}
	if scheme == "http" && host != "localhost" && host != "127.0.0.1" && host != "[::1]" {
		return "http is allowed for a loopback host only (localhost, 127.0.0.1, [::1])"
	}
	return ""
}

// organizationSigninWarnings says that organization sign-in, on by default, is off because the callback address of a
// provider is built from auth.public_origin. It concerns the process that serves the administration API, so only
// serve and config check say it; the other commands do not warn about a default.
func organizationSigninWarnings(c *Config, src Source) []Warning {
	if src.Purpose != PurposeServe || !src.Roles.Has(RoleAdmin) || !c.Auth.OrganizationOIDC.Enabled || c.Auth.PublicOrigin != "" {
		return nil
	}
	return []Warning{{Key: "auth.organization_oidc.enabled", Message: "organization sign-in is off until auth.public_origin is set: the callback address of a provider is built from it"}}
}
