// Package cli implements the API commands of the pandokos binary: clients of the administration
// API that only call the generated adminapi.Client (API-03). It imports nothing that reaches the
// database, the handlers or the configuration.
package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// usageError is a mistake of the caller: exit code 2.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error { return &usageError{fmt.Sprintf(format, args...)} }

type command struct {
	words     []string
	operation string
	run       func(a *app, args []string) error
}

// app is one run of a command.
type app struct {
	ctx            context.Context
	stdout, stderr io.Writer
	environ        []string
	// eventSchemas are the JSON Schemas of the event types, by type name: Options.EventSchemas.
	eventSchemas map[string][]byte
	// sections are the members of a declarative document, and kinds those of a tenant export.
	sections []declare.Section
	kinds    []tenantexport.Kind

	server, keyFile, caFile, output string
	warnedBootstrap                 bool
	// orgKey is whether the key is an organization key (pdk_o…): the commands on tenants then use the routes
	// of the organization.
	orgKey bool
	client *adminapi.Client
}

func (a *app) env(name string) string {
	v := ""
	for _, e := range a.environ {
		if n, val, ok := strings.Cut(e, "="); ok && n == name {
			v = val
		}
	}
	return v
}

// Options are what the process that runs the client gives it.
type Options struct {
	// EventSchemas are the JSON Schemas of the event types of the binary, by type name: the kernel's and
	// those of its modules. "event schema" prints them without a server.
	EventSchemas map[string][]byte
	// Sections are the members of a declarative document: the kernel's and those of its modules.
	Sections []declare.Section
	// ExportKinds are the kinds of a tenant export: the kernel's and those of its modules.
	ExportKinds []tenantexport.Kind
}

// Run runs an API command. args start with the command words ("tenant", "list", ...). It returns
// the exit code: 0 success, 1 a problem of the API or an unreachable server, 2 a usage error.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string, o Options) int {
	a := &app{ctx: ctx, stdout: stdout, stderr: stderr, environ: environ, eventSchemas: o.EventSchemas, sections: o.Sections, kinds: o.ExportKinds}
	err := a.dispatch(args)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	}
	if errors.Is(err, errBreaks) {
		return 1
	}
	var ue *usageError
	if errors.As(err, &ue) {
		fmt.Fprintf(stderr, "pandokos: %s\n", visibleLines(ue.msg))
		return 2
	}
	var pe *adminapi.ProblemError
	if errors.As(err, &pe) {
		fmt.Fprintf(stderr, "error: %s: %s (request %s)\n", visible(string(pe.Problem.Code)), visible(pe.Problem.Detail), visible(pe.Problem.RequestID))
		for _, f := range pe.Problem.Errors {
			fmt.Fprintf(stderr, "  %s: %s\n", visible(f.Field), visible(f.Message))
		}
		// The one member of a problem that a program goes on with: the scope that a retired one gave way to.
		if pe.Problem.Successor != "" {
			fmt.Fprintf(stdout, "successor: %s\n", visible(pe.Problem.Successor))
		}
		return 1
	}
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "adminapi: ")
	fmt.Fprintf(stderr, "error: %s\n", visibleLines(msg))
	return 1
}

func (a *app) dispatch(args []string) error {
	if len(args) == 0 {
		return usagef("a command is needed")
	}
	var matched *command
	for _, table := range [][]command{composites, commands} {
		for i := range table {
			c := &table[i]
			if matched == nil && len(args) >= len(c.words) && equalWords(args[:len(c.words)], c.words) {
				matched = c
			}
		}
	}
	if matched == nil {
		if hint := removedHint(args); hint != "" {
			return usagef("%s", hint)
		}
		if args[0] == "whoami" {
			return usagef("whoami takes no sub-command")
		}
		return usagef("%s needs a sub-command: %s", args[0], strings.Join(subcommands(args[0]), ", "))
	}
	return matched.run(a, args[len(matched.words):])
}

func equalWords(a, b []string) bool {
	for i := range b {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func subcommands(group string) []string {
	var out []string
	for _, c := range append(slices.Clone(commands), composites...) {
		if len(c.words) > 1 && c.words[0] == group && !slices.Contains(out, c.words[1]) {
			out = append(out, c.words[1])
		}
	}
	return out
}

// flags creates the flag set of a command with the connection flags.
func (a *app) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	fs.StringVar(&a.server, "server", a.env("PANDOKOS_CLI_SERVER"), "base URL of the administration API (PANDOKOS_CLI_SERVER)")
	fs.StringVar(&a.keyFile, "key-file", a.env("PANDOKOS_CLI_KEY_FILE"), "file with the key (PANDOKOS_CLI_KEY_FILE)")
	fs.StringVar(&a.caFile, "ca-file", a.env("PANDOKOS_CLI_CA_FILE"), "PEM file with the authorities to trust (PANDOKOS_CLI_CA_FILE)")
	fs.StringVar(&a.output, "o", "text", "output: text or json")
	return fs
}

// parse parses flags that may come before and after the positional arguments.
func parse(fs *flag.FlagSet, args []string, wantArgs int) ([]string, error) {
	return parseRange(fs, args, wantArgs, wantArgs)
}

// parseRange is parse for a command that takes between lo and hi positional arguments.
func parseRange(fs *flag.FlagSet, args []string, lo, hi int) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, &usageError{err.Error()}
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(pos) < lo || len(pos) > hi {
		if lo != hi {
			return nil, usagef("%s takes %d to %d argument(s), got %d", fs.Name(), lo, hi, len(pos))
		}
		return nil, usagef("%s takes %d argument(s), got %d", fs.Name(), lo, len(pos))
	}
	return pos, nil
}

var reUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// The bounds of the client. Both are above the 60 seconds that the server gives itself to answer a plain call
// (internal/server/server.go) and to send the next bytes of a stream (adminapi.streamWriteExtend).
var (
	connectTimeout = 10 * time.Second
	requestTimeout = 70 * time.Second
	streamIdle     = 90 * time.Second
)

// newDialer opens the connections of the client.
func newDialer() *net.Dialer { return &net.Dialer{Timeout: connectTimeout} }

// connect builds the client from the connection flags.
func (a *app) connect() error {
	if a.output != "text" && a.output != "json" {
		return usagef("-o must be text or json")
	}
	if a.keyFile == "" {
		return usagef("the key file is required: use --key-file or PANDOKOS_CLI_KEY_FILE")
	}
	server := a.server
	if server == "" {
		server = "http://127.0.0.1:8081"
	}
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || strings.Contains(server, "?") {
		return usagef("the server must be a URL with the scheme http or https and no path, query or user information")
	}
	key, err := secret.ReadFile(a.keyFile)
	if err != nil {
		return fmt.Errorf("the key file cannot be used: %w", err)
	}
	a.orgKey = strings.HasPrefix(key.Reveal(), "pdk_o")
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if a.caFile != "" {
		pem, err := os.ReadFile(a.caFile) //nolint:gosec // the path is a flag of the operator
		if err != nil {
			return fmt.Errorf("cannot read the CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return errors.New("the CA file contains no PEM certificate")
		}
		tlsCfg.RootCAs = pool
	}
	if u.Scheme == "http" && !isLoopback(u.Hostname()) {
		fmt.Fprintln(a.stderr, "warning: the key is sent without TLS")
	}
	// No limit of the whole exchange here: it would count the body of a stream, which the server may send for
	// 15 minutes. The bounds are those of the API client; these two are of a connection.
	transport := &http.Transport{Proxy: nil, TLSClientConfig: tlsCfg,
		DialContext: newDialer().DialContext, TLSHandshakeTimeout: connectTimeout}
	a.client = &adminapi.Client{
		BaseURL: strings.TrimSuffix(u.String(), "/"),
		// The key and the body go to the address that was given, never to one that an answer names.
		HTTP: &http.Client{Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		Timeout:    requestTimeout,
		StreamIdle: streamIdle,
		Key:        key.Reveal, // the one place where the key leaves its type: the Authorization header
		UserAgent:  "pandokos-cli/" + buildinfo.Version,
		OnResponse: func(r *http.Response) {
			if strings.Contains(r.Header.Get("X-Pandokos-Warning"), "bootstrap-key-active") && !a.warnedBootstrap {
				a.warnedBootstrap = true
				fmt.Fprintln(a.stderr, "warning: you are using the bootstrap key; create a platform key and revoke this one")
			}
		},
	}
	return nil
}

// resolveTenant turns a tenant ID or name into an ID; an empty value is the tenant of the key.
func (a *app) resolveTenant(v string) (string, error) {
	switch {
	case v == "":
		me, err := a.client.GetMe(a.ctx, adminapi.GetMeInput{})
		if err != nil {
			return "", err
		}
		if me.Tenant == nil {
			return "", usagef("--tenant is required with a platform key")
		}
		return me.Tenant.ID, nil
	case reUUID.MatchString(v):
		return v, nil
	}
	// A deleted tenant keeps its name and a new tenant may take it again: a name that more than one
	// tenant holds is refused, with their IDs and states, rather than resolved to one of them.
	var matches []adminapi.Tenant
	in := adminapi.ListTenantsInput{Name: v}
	for page := 0; page < maxNamePages; page++ {
		l, err := a.client.ListTenants(a.ctx, in)
		if err != nil {
			return "", err
		}
		for _, t := range l.Items {
			if t.Name == v {
				matches = append(matches, t)
			}
		}
		if l.NextCursor == "" {
			break
		}
		in.Cursor = l.NextCursor
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no tenant named %q", v)
	case 1:
		return matches[0].ID, nil
	}
	held := make([]string, len(matches))
	for i, t := range matches {
		held[i] = fmt.Sprintf("%s (%s)", t.ID, t.State)
	}
	return "", fmt.Errorf("%d tenants are named %q: %s; give the ID of the one you mean", len(matches), v, strings.Join(held, ", "))
}

// maxNamePages bounds the pages of tenants read to resolve a name.
const maxNamePages = 20

func (a *app) resolveServiceAccount(tenantID, v string) (string, error) {
	if reUUID.MatchString(v) {
		return v, nil
	}
	l, err := a.client.ListServiceAccounts(a.ctx, adminapi.ListServiceAccountsInput{Tenant: tenantID, Name: v})
	if err != nil {
		return "", err
	}
	for _, s := range l.Items {
		if s.Name == v {
			return s.ID, nil
		}
	}
	return "", fmt.Errorf("no service account named %q", v)
}

// ---- output

type pair struct{ k, v string }

// visible writes each control character of a text as an escape (\n, \x1b, \u009b): a value that the server sends is one
// value on its line or in its cell, and moves nothing on a terminal.
func visible(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// visibleLines is visible for a message that may have several lines.
func visibleLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = visible(l)
	}
	return strings.Join(lines, "\n")
}

// fields returns the members of a JSON object in document order, scalars as text.
func fields(v any) []pair {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []pair
	for dec.More() {
		kt, _ := dec.Token()
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			break
		}
		if kt.(string) == "client_certificate_authorities" || kt.(string) == "client_certificate_authority_info" {
			continue // a bundle is not a value for a line or a cell: printResource describes each authority
		}
		out = append(out, pair{kt.(string), scalar(raw)})
	}
	return out
}

// scalar is a value as the text output writes it.
func scalar(raw json.RawMessage) string { return visible(plain(raw)) }

func plain(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []any
	if json.Unmarshal(raw, &list) == nil {
		parts := make([]string, len(list))
		for i, e := range list {
			parts[i] = fmt.Sprint(e)
		}
		return strings.Join(parts, ",")
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		var parts []string
		for _, p := range fields(obj) {
			parts = append(parts, p.k+"="+p.v)
		}
		return strings.Join(parts, " ")
	}
	return string(raw)
}

var reHighControl = regexp.MustCompile(`[\x{7f}-\x{9f}]`)

// WriteJSON writes the value as indented JSON and a line break, with every control character as an escape.
func WriteJSON(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	// The encoder escapes the control characters below U+0020 and leaves the others, which only a string can hold.
	text := reHighControl.ReplaceAllStringFunc(string(b), func(s string) string {
		r, _ := utf8.DecodeRuneInString(s)
		return fmt.Sprintf(`\u%04x`, r)
	})
	_, err = fmt.Fprintf(w, "%s\n", text)
	return err
}

func (a *app) printJSON(v any) error { return WriteJSON(a.stdout, v) }

// printResource prints a resource as name: value lines, or as JSON.
func (a *app) printResource(v any) error {
	if a.output == "json" {
		return a.printJSON(v)
	}
	for _, p := range fields(v) {
		fmt.Fprintf(a.stdout, "%s: %s\n", p.k, p.v)
	}
	var info []adminapi.ClientCertificateAuthorityInfo
	switch r := v.(type) {
	case *adminapi.OrganizationIssuer:
		info = r.ClientCertificateAuthorityInfo
	case *adminapi.PlatformIssuer:
		info = r.ClientCertificateAuthorityInfo
	}
	for _, i := range info { // one line per authority: who, which certificate, until when
		fmt.Fprintf(a.stdout, "client_certificate_authority: %s sha256=%s not_after=%s\n", visible(i.Subject), visible(i.Sha256), i.NotAfter.UTC().Format(time.RFC3339))
	}
	return nil
}

// printTable prints items as a table with a header.
// columnName is the heading of a member in a table: the long names keep tables narrow.
func columnName(k string) string {
	if k == "limit_state" {
		return "limits"
	}
	return k
}

func (a *app) printTable(items []any) {
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	rows := make([][]pair, len(items))
	var cols []pair
	for i, it := range items {
		rows[i] = fields(it)
		if len(rows[i]) > len(cols) {
			cols = rows[i]
		}
	}
	if len(items) > 0 {
		var head []string
		for _, p := range cols {
			head = append(head, strings.ToUpper(columnName(p.k)))
		}
		fmt.Fprintln(tw, strings.Join(head, "\t"))
	}
	for _, r := range rows {
		var row []string
		for _, c := range cols {
			row = append(row, cell(r, c.k))
		}
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	_ = tw.Flush()
}

// cell is the value of a member in a row of a table. A member that a row lacks is empty.
func cell(row []pair, key string) string {
	for _, p := range row {
		if p.k == key {
			return p.v
		}
	}
	return ""
}

// keyOut creates the file for a new key or password before it exists, so that an existing file is an
// error before anything is issued.
type keyOut struct{ path string }

func openKeyOut(path string) (*keyOut, error) { return openSecretOut(path, "key") }

// openSecretOut creates the out-file of a secret of the kind named (key, password).
func openSecretOut(path, what string) (*keyOut, error) {
	if path == "" {
		return nil, nil //nolint:nilnil // no out-file was asked for
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the path is a flag of the operator
	if err != nil {
		return nil, fmt.Errorf("cannot create the %s file: %w", what, err)
	}
	_ = f.Close()
	return &keyOut{path}, nil
}

func (k *keyOut) abandon() {
	if k != nil {
		_ = os.Remove(k.path)
	}
}

func (k *keyOut) write(key string) error {
	return os.WriteFile(k.path, []byte(key+"\n"), 0o600)
}

// printCreated prints what a create command returned: with -o json the whole response (the
// secret blanked when it went to an out-file), else the resource through text and then the key or
// a note that it was written to the out-file.
func (a *app) printCreated(text func() error, full any, secretText string, out *keyOut, blank func()) error {
	return a.printSecretCreated("key", text, full, secretText, out, blank)
}

// printSecretCreated is printCreated for a secret of the kind named: a key shows as "key:", a
// password as "password:".
func (a *app) printSecretCreated(what string, text func() error, full any, secretText string, out *keyOut, blank func()) error {
	if out != nil {
		if err := out.write(secretText); err != nil {
			return err
		}
		blank()
	}
	if a.output == "json" {
		return a.printJSON(full)
	}
	if err := text(); err != nil {
		return err
	}
	if out != nil {
		fmt.Fprintf(a.stdout, "%s written to %s\n", what, out.path)
	} else if what == "key" {
		fmt.Fprintf(a.stdout, "key:     %s\n", secretText)
	} else {
		fmt.Fprintf(a.stdout, "%s: %s\n", what, secretText)
	}
	return nil
}

// Commands returns the words of every command, joined by spaces and sorted: what the help, the guides and the
// list of stable names are held to.
func Commands() []string {
	var out []string
	for _, c := range append(slices.Clone(commands), composites...) {
		out = append(out, strings.Join(c.words, " "))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Groups returns the first word of every command, sorted and once each: the words the binary must
// hand to Run.
func Groups() []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range append(slices.Clone(commands), composites...) {
		if w := c.words[0]; !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	slices.Sort(out)
	return out
}
