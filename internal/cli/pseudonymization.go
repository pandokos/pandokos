package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

func init() {
	commands = append(commands, pseudonymizationCommands...)
	commands = append(commands, organizationExportCommands...)
}

// maxRequestDocument is the largest body that the administration API reads.
const maxRequestDocument = 1 << 20

// readLimited reads a document of a request from a file, or from standard input with "-".
func readLimited(path string) ([]byte, error) {
	var r io.Reader = os.Stdin
	if path != "-" {
		f, err := os.Open(path) //nolint:gosec // the path is a flag of the operator
		if err != nil {
			return nil, fmt.Errorf("cannot read the document: %w", err)
		}
		defer f.Close()
		r = f
	}
	data, err := io.ReadAll(io.LimitReader(r, maxRequestDocument+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read the document: %w", err)
	}
	if len(data) > maxRequestDocument {
		return nil, usagef("the document is larger than %d bytes", maxRequestDocument)
	}
	return data, nil
}

// requestDocument reads the JSON body of a request. What is refused is never quoted: the document holds personal
// values, and so may the names of its members.
func requestDocument(path string, body any) error {
	data, err := readLimited(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(body); err != nil {
		return usagef("the document is not the JSON body of this request: see the API reference for its members")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return usagef("the document holds more than one JSON value")
	}
	return nil
}

// documentCommand is a command whose request is a document. Scopes, texts and people are never flags: an argument
// is visible to every process of the host.
func documentCommand[B, R any](words []string, operation string, name string,
	call func(a *app, tenantID string, body B) (R, error),
) command {
	return command{words, operation, func(a *app, args []string) error {
		fs := a.flags(name)
		file := fs.String("file", "-", `file with the JSON body of the request; "-" is standard input`)
		tenantID, err := a.tenantCommand(fs, args)
		if err != nil {
			return err
		}
		var body B
		if err := requestDocument(*file, &body); err != nil {
			return err
		}
		out, err := call(a, tenantID, body)
		if err != nil {
			return err
		}
		return a.printResource(out)
	}}
}

// tenantCommand parses the flags of a command of one tenant that takes no argument, connects and resolves it.
func (a *app) tenantCommand(fs *flag.FlagSet, args []string) (string, error) {
	tenantFlag := fs.String("tenant", "", "tenant ID or name")
	if _, err := a.begin(fs, args, 0); err != nil {
		return "", err
	}
	return a.resolveTenant(*tenantFlag)
}

var pseudonymizationCommands = []command{
	documentCommand([]string{"pseudonymization", "protect"}, "protectTexts", "pseudonymization protect",
		func(a *app, t string, b adminapi.ProtectRequest) (*adminapi.ProtectResponse, error) {
			return a.client.ProtectTexts(a.ctx, adminapi.ProtectTextsInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "restore"}, "restoreTexts", "pseudonymization restore",
		func(a *app, t string, b adminapi.RestoreRequest) (*adminapi.RestoreResponse, error) {
			return a.client.RestoreTexts(a.ctx, adminapi.RestoreTextsInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "check"}, "checkTexts", "pseudonymization check",
		func(a *app, t string, b adminapi.CheckRequest) (*adminapi.CheckResponse, error) {
			return a.client.CheckTexts(a.ctx, adminapi.CheckTextsInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "register"}, "registerPeople", "pseudonymization register",
		func(a *app, t string, b adminapi.RegisterRequest) (*adminapi.RegisterResponse, error) {
			return a.client.RegisterPeople(a.ctx, adminapi.RegisterPeopleInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "remove"}, "removePeople", "pseudonymization remove",
		func(a *app, t string, b adminapi.RemoveRequest) (*adminapi.RemoveResponse, error) {
			return a.client.RemovePeople(a.ctx, adminapi.RemovePeopleInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "erase"}, "eraseValues", "pseudonymization erase",
		func(a *app, t string, b adminapi.EraseRequest) (*adminapi.EraseResponse, error) {
			return a.client.EraseValues(a.ctx, adminapi.EraseValuesInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "retire"}, "retireScope", "pseudonymization retire",
		func(a *app, t string, b adminapi.RetireRequest) (*adminapi.PseudonymizationScope, error) {
			return a.client.RetireScope(a.ctx, adminapi.RetireScopeInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "scope", "describe"}, "describeScope", "pseudonymization scope describe",
		func(a *app, t string, b adminapi.ScopeRef) (*adminapi.PseudonymizationScope, error) {
			return a.client.DescribeScope(a.ctx, adminapi.DescribeScopeInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "scope", "configure"}, "configureScope", "pseudonymization scope configure",
		func(a *app, t string, b adminapi.ScopeConfigure) (*adminapi.PseudonymizationScope, error) {
			return a.client.ConfigureScope(a.ctx, adminapi.ConfigureScopeInput{Tenant: t, Body: b})
		}),
	documentCommand([]string{"pseudonymization", "settings", "update"}, "updatePseudonymizationSettings", "pseudonymization settings update",
		func(a *app, t string, b adminapi.PseudonymizationSettingsUpdate) (*adminapi.PseudonymizationSettings, error) {
			return a.client.UpdatePseudonymizationSettings(a.ctx, adminapi.UpdatePseudonymizationSettingsInput{Tenant: t, Body: b})
		}),
	{[]string{"pseudonymization", "settings", "get"}, "getPseudonymizationSettings", func(a *app, args []string) error {
		tid, err := a.tenantCommand(a.flags("pseudonymization settings get"), args)
		if err != nil {
			return err
		}
		out, err := a.client.GetPseudonymizationSettings(a.ctx, adminapi.GetPseudonymizationSettingsInput{Tenant: tid})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},
	{[]string{"pseudonymization", "kinds"}, "getPseudonymizationKinds", func(a *app, args []string) error {
		tid, err := a.tenantCommand(a.flags("pseudonymization kinds"), args)
		if err != nil {
			return err
		}
		out, err := a.client.GetPseudonymizationKinds(a.ctx, adminapi.GetPseudonymizationKindsInput{Tenant: tid})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},
	{[]string{"pseudonymization", "scope", "list"}, "listScopes", func(a *app, args []string) error {
		fs := a.flags("pseudonymization scope list")
		var l listFlags
		fs.StringVar(&l.cursor, "cursor", "", "the next_cursor of the previous page")
		fs.IntVar(&l.limit, "limit", 0, "page size")
		fs.BoolVar(&l.all, "all", false, "follow the cursors to the end")
		tid, err := a.tenantCommand(fs, args)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListScopes(a.ctx, adminapi.ListScopesInput{Tenant: tid, Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, func(items []any) any { return map[string]any{"items": items} })
	}},
}

// organizationExportCommand is a command of the destination of the text export of an organization.
func organizationExportCommand(word, operation string, run func(a *app, organizationID, file string) (any, error)) command {
	words := []string{"organization", "pseudonymization-export", word}
	return command{words, operation, func(a *app, args []string) error {
		fs := a.flags(strings.Join(words, " "))
		org := fs.String("organization", "", "organization ID; default the organization of the key")
		var file *string
		if word == "set" {
			file = fs.String("file", "-", `file with the JSON body of the request; "-" is standard input`)
		}
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		id, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		from := ""
		if file != nil {
			from = *file
		}
		out, err := run(a, id, from)
		if err != nil {
			return err
		}
		return a.printResource(out)
	}}
}

// The headers of a destination are secrets: they are read from the document, never from a flag.
var organizationExportCommands = []command{
	organizationExportCommand("get", "getOrganizationPseudonymizationExport", func(a *app, id, _ string) (any, error) {
		return a.client.GetOrganizationPseudonymizationExport(a.ctx, adminapi.GetOrganizationPseudonymizationExportInput{Organization: id})
	}),
	organizationExportCommand("set", "putOrganizationPseudonymizationExport", func(a *app, id, file string) (any, error) {
		var body adminapi.PseudonymizationOrganizationExportPut
		if err := requestDocument(file, &body); err != nil {
			return nil, err
		}
		return a.client.PutOrganizationPseudonymizationExport(a.ctx, adminapi.PutOrganizationPseudonymizationExportInput{Organization: id, Body: body})
	}),
	organizationExportCommand("delete", "deleteOrganizationPseudonymizationExport", func(a *app, id, _ string) (any, error) {
		return a.client.DeleteOrganizationPseudonymizationExport(a.ctx, adminapi.DeleteOrganizationPseudonymizationExportInput{Organization: id})
	}),
}
