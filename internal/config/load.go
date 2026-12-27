package config

import (
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

const envPrefix = "PANDOKOS_"

// FileFromEnviron returns the value of PANDOKOS_CONFIG, or "".
func FileFromEnviron(environ []string) string {
	return parseEnviron(environ)["PANDOKOS_CONFIG"]
}

// parseEnviron returns the variables whose name starts with PANDOKOS_ and whose value is not
// empty; a later entry wins.
func parseEnviron(environ []string) map[string]string {
	out := map[string]string{}
	for _, e := range environ {
		name, value, ok := strings.Cut(e, "=")
		if !ok || !strings.HasPrefix(name, envPrefix) {
			continue
		}
		if value == "" {
			delete(out, name)
			continue
		}
		out[name] = value
	}
	return out
}

// Load builds the configuration from defaults, the file and the environment, in that order,
// validates all of it and reads the secret files. The error, if any, is a *ValidationError that
// lists every problem found.
func Load(src Source) (*Config, []Warning, error) {
	cfg := Defaults()
	var problems []Problem

	var file []byte
	if src.File != "" {
		b, ps := loadFile(cfg, src.File)
		file, problems = b, append(problems, ps...)
	}

	env := parseEnviron(src.Environ)
	known := map[string]bool{"PANDOKOS_CONFIG": true, "PANDOKOS_TEST_REFRESH_DELAY": true} // the second is a test hook of serve, not a key
	for _, k := range keyTable {
		known[k.Env] = true
		if k.serveOnly && src.Purpose != PurposeServe {
			continue
		}
		if v, ok := env[k.Env]; ok {
			if err := k.set(cfg, v); err != nil {
				problems = append(problems, Problem{Key: k.Name, Message: err.Error()})
			}
		}
	}

	cfg.Retention.Unset = unsetRetention(file, env)

	problems = append(problems, removedProblems(cfg, src.Environ)...)
	problems = append(problems, validate(cfg, src.Purpose, src.Roles)...)
	switch src.Purpose {
	case PurposeMigrate, PurposeInit:
		problems = append(problems, loadDatabaseSecrets(cfg, src.Purpose, src.Roles)...)
	default:
		problems = append(problems, loadSecrets(cfg, src.Purpose)...)
		problems = append(problems, loadDatabaseSecrets(cfg, src.Purpose, src.Roles)...)
		problems = append(problems, loadStoreSecrets(cfg, src.Purpose, src.Roles)...)
	}

	if src.Purpose == PurposeServe && cfg.Auth.OIDC.Enabled && src.Roles.Has(RoleAdmin) {
		problems = append(problems, loadOIDCSecret(cfg)...)
	}
	if src.Purpose == PurposeServe {
		problems = append(problems, loadHealthToken(cfg)...)
	}
	if src.Purpose == PurposeServe && (src.Roles.Has(RoleGateway) || src.Roles.Has(RoleAdmin)) {
		problems = append(problems, loadRecognizerSecrets(cfg)...)
	}

	if len(problems) > 0 {
		return nil, nil, &ValidationError{Problems: problems}
	}
	return cfg, warnings(cfg, env, known, src), nil
}

// limitsWarnings warns that requests are admitted when their counters cannot be verified.
func limitsWarnings(c *Config) []Warning {
	if c.Limits.OnStoreFailure == "allow" {
		return []Warning{{Key: "limits.on_store_failure", Message: "requests are admitted when their quota and budget counters cannot be verified, because the ledger or the counter store is unavailable: a quota or budget can be exceeded while they are"}}
	}
	return nil
}

func warnings(cfg *Config, env map[string]string, known map[string]bool, src Source) []Warning {
	ws := listenerAndURLWarnings(cfg)
	ws = append(ws, authWarnings(cfg)...)
	ws = append(ws, brokerWarnings(cfg)...)
	ws = append(ws, forbiddenNetworkWarnings(cfg)...)
	if src.Purpose == PurposeServe {
		ws = append(ws, proxyEnvironmentWarnings(cfg, src.Environ)...)
		ws = append(ws, otelEnvironmentWarnings(cfg, src.Environ)...)
		ws = append(ws, collectorWarnings(cfg)...)
		ws = append(ws, organizationSigninWarnings(cfg, src)...)
		ws = append(ws, tokenWarnings(cfg)...)
		ws = append(ws, limitsWarnings(cfg)...)
		ws = append(ws, storeWarnings(cfg, src.Roles)...)
		ws = append(ws, rolesWarnings(cfg, src.Roles)...)
		ws = append(ws, retentionWarnings(cfg)...)
	}
	var unknown []string
	for name := range env {
		if known[name] || strings.HasPrefix(name, "PANDOKOS_CLI_") || strings.HasPrefix(name, "PANDOKOS_SERVICE_") || strings.HasPrefix(name, "PANDOKOS_PORT") || reServiceLink.MatchString(name) {
			continue
		}
		unknown = append(unknown, name)
	}
	sort.Strings(unknown)
	for _, name := range unknown {
		ws = append(ws, Warning{Key: "environment", Message: "unknown variable " + name + " ignored"})
	}
	return ws
}

// reServiceLink matches the variables Kubernetes injects for a Service whose name ends in a
// word of ours (a Service "pandokos-database" gives PANDOKOS_DATABASE_SERVICE_HOST and so on).
var reServiceLink = regexp.MustCompile(`^PANDOKOS_[A-Z0-9_]*(_SERVICE_HOST|_SERVICE_PORT(_[A-Z0-9_]+)?|_PORT|_PORT_[0-9]+_(TCP|UDP)(_(PROTO|PORT|ADDR))?)$`)

var (
	reUnknownField = regexp.MustCompile(`^line (\d+): field (\S+) not found in type `)
	reLine         = regexp.MustCompile(`^line (\d+): `)
)

// loadFile applies the file to the configuration and returns its bytes.
func loadFile(cfg *Config, path string) ([]byte, []Problem) {
	b, err := os.ReadFile(path) //nolint:gosec // the path is operator configuration
	if err != nil {
		return nil, []Problem{{Key: "file", Message: "cannot read the configuration file: " + err.Error()}}
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return b, nil // an empty file is valid
		}
		return b, yamlProblems(err)
	}
	var next yaml.Node
	if err := dec.Decode(&next); !errors.Is(err, io.EOF) {
		return b, []Problem{{Key: "file", Message: "the file must contain one YAML document"}}
	}
	return b, nil
}

// unsetRetention returns the names of the keys of retention that have no value in the file and no variable in env,
// sorted. A key written with no value is not set.
func unsetRetention(file []byte, env map[string]string) []string {
	var written struct {
		Retention struct {
			UsageMonths *int `yaml:"usage_months"`
			AuditMonths *int `yaml:"audit_months"`
		} `yaml:"retention"`
	}
	_ = yaml.Unmarshal(file, &written) // the strict decoding of loadFile reports what is wrong with the file
	var unset []string
	if written.Retention.AuditMonths == nil && env["PANDOKOS_RETENTION_AUDIT_MONTHS"] == "" {
		unset = append(unset, "retention.audit_months")
	}
	if written.Retention.UsageMonths == nil && env["PANDOKOS_RETENTION_USAGE_MONTHS"] == "" {
		unset = append(unset, "retention.usage_months")
	}
	return unset
}

// yamlProblems turns decoder errors into problems that never quote a value: type-mismatch
// messages quote the offending value, which could be a secret typed in the wrong place.
func yamlProblems(err error) []Problem {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		return []Problem{{Key: "file", Message: "invalid YAML"}}
	}
	var out []Problem
	for _, msg := range te.Errors {
		switch {
		case reUnknownField.MatchString(msg):
			m := reUnknownField.FindStringSubmatch(msg)
			out = append(out, Problem{Key: "file", Message: "line " + m[1] + ": unknown key " + m[2]})
		case reLine.MatchString(msg):
			m := reLine.FindStringSubmatch(msg)
			out = append(out, Problem{Key: "file", Message: "line " + m[1] + ": invalid value"})
		default:
			out = append(out, Problem{Key: "file", Message: "invalid YAML"})
		}
	}
	if len(out) == 0 {
		out = append(out, Problem{Key: "file", Message: "invalid YAML"})
	}
	return out
}
