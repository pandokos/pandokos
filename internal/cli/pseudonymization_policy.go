package cli

import (
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
)

func init() { commands = append(commands, policyCommands...) }

// policyFile is one policy in the shape of a member of pseudonymization.policies of a document, without the service
// accounts: bindings are made with "pseudonymization account".
type policyFile struct {
	Name          string                                 `yaml:"name"`
	Description   string                                 `yaml:"description"`
	Default       bool                                   `yaml:"default"`
	Kinds         []adminapi.PseudonymizationPolicyKind  `yaml:"kinds"`
	OrdinaryWords adminapi.PseudonymizationOrdinaryWords `yaml:"ordinary_words"`
	Labels        adminapi.PseudonymizationLabels        `yaml:"labels"`
	Unreadable    adminapi.PseudonymizationUnreadable    `yaml:"unreadable"`
	ExemptModels  []string                               `yaml:"exempt_models"`
	Analyse       adminapi.PseudonymizationAnalyse       `yaml:"analyse"`
	// ScopeRequired left out is true: a scope is turned off only by saying so.
	ScopeRequired *bool                              `yaml:"scope_required"`
	Patterns      []adminapi.PseudonymizationPattern `yaml:"patterns"`
	Terms         []adminapi.PseudonymizationTerms   `yaml:"terms"`
	Allow         []string                           `yaml:"allow"`
}

// readPolicy reads a policy from a file or from standard input. What is refused is never quoted: a policy holds the
// terms, allow values and expressions of the tenant.
func readPolicy(path string) (policyFile, error) {
	var p policyFile
	data, err := readLimited(path)
	if err != nil {
		return p, err
	}
	if declare.DecodeOne(data, &p) != nil {
		return p, usagef("the document is not one policy in YAML or JSON: see the guide for its members; service_accounts is not one of them")
	}
	if p.Name == "" {
		return p, usagef("the policy has no name")
	}
	return p, nil
}

// policyTarget parses the flags and the name of a command on one policy, and resolves the tenant.
func (a *app) policyTarget(name string, args []string) (tenantID, policy string, err error) {
	fs := a.flags(name)
	tenantFlag := fs.String("tenant", "", "tenant ID or name")
	pos, err := a.begin(fs, args, 1)
	if err != nil {
		return "", "", err
	}
	tid, err := a.resolveTenant(*tenantFlag)
	return tid, pos[0], err
}

// accountTarget parses the flags and the account, by ID or name, of a command on one account.
func (a *app) accountTarget(name string, args []string, policy *string) (tenantID, account string, err error) {
	fs := a.flags(name)
	tenantFlag := fs.String("tenant", "", "tenant ID or name")
	if policy != nil {
		fs.StringVar(policy, "policy", "", "name of the policy (required)")
	}
	pos, err := parse(fs, args, 1)
	if err != nil {
		return "", "", err
	}
	if policy != nil && *policy == "" {
		return "", "", usagef("--policy is required")
	}
	if err := a.connect(); err != nil {
		return "", "", err
	}
	tid, err := a.resolveTenant(*tenantFlag)
	if err != nil {
		return "", "", err
	}
	account, err = a.resolveServiceAccount(tid, pos[0])
	return tid, account, err
}

func (a *app) setAccountPolicy(tenantID, account string, body adminapi.AccountPolicyRequest) error {
	out, err := a.client.SetAccountPolicy(a.ctx, adminapi.SetAccountPolicyInput{Tenant: tenantID, ServiceAccount: account, Body: body})
	if err != nil {
		return err
	}
	return a.printResource(out)
}

// policyList is a list command of the policies or of the bindings.
func policyList(name string, fetch func(a *app, tenantID string, limit int, cursor string) ([]any, string, error)) func(*app, []string) error {
	return func(a *app, args []string) error {
		fs := a.flags(name)
		var l listFlags
		fs.StringVar(&l.cursor, "cursor", "", "the next_cursor of the previous page")
		fs.IntVar(&l.limit, "limit", 0, "page size")
		fs.BoolVar(&l.all, "all", false, "follow the cursors to the end")
		tid, err := a.tenantCommand(fs, args)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) { return fetch(a, tid, l.limit, cursor) },
			func(items []any) any { return map[string]any{"items": items} })
	}
}

var policyCommands = []command{
	{[]string{"pseudonymization", "policy", "list"}, "listPolicies", policyList("pseudonymization policy list",
		func(a *app, tid string, limit int, cursor string) ([]any, string, error) {
			out, err := a.client.ListPolicies(a.ctx, adminapi.ListPoliciesInput{Tenant: tid, Limit: limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		})},
	{[]string{"pseudonymization", "policy", "get"}, "getPolicy", func(a *app, args []string) error {
		tid, name, err := a.policyTarget("pseudonymization policy get", args)
		if err != nil {
			return err
		}
		out, err := a.client.GetPolicy(a.ctx, adminapi.GetPolicyInput{Tenant: tid, Policy: name})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},
	{[]string{"pseudonymization", "policy", "content"}, "getPolicyContent", func(a *app, args []string) error {
		tid, name, err := a.policyTarget("pseudonymization policy content", args)
		if err != nil {
			return err
		}
		out, err := a.client.GetPolicyContent(a.ctx, adminapi.GetPolicyContentInput{Tenant: tid, Policy: name})
		if err != nil {
			return err
		}
		return a.printJSON(out) // lists of objects: as text they could not be read back
	}},
	{[]string{"pseudonymization", "policy", "apply"}, "putPolicy", func(a *app, args []string) error {
		fs := a.flags("pseudonymization policy apply")
		file := fs.String("file", "-", `file with the policy in YAML or JSON; "-" is standard input`)
		tid, err := a.tenantCommand(fs, args)
		if err != nil {
			return err
		}
		p, err := readPolicy(*file)
		if err != nil {
			return err
		}
		out, err := a.client.PutPolicy(a.ctx, adminapi.PutPolicyInput{Tenant: tid, Policy: p.Name,
			Body: adminapi.PseudonymizationPolicyRequest{Description: p.Description, Default: p.Default, Kinds: p.Kinds,
				OrdinaryWords: p.OrdinaryWords, Labels: p.Labels, Unreadable: p.Unreadable, ExemptModels: p.ExemptModels,
				Patterns: p.Patterns, Terms: p.Terms, Allow: p.Allow, Analyse: p.Analyse,
				ScopeRequired: p.ScopeRequired == nil || *p.ScopeRequired}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},
	{[]string{"pseudonymization", "policy", "delete"}, "deletePolicy", func(a *app, args []string) error {
		tid, name, err := a.policyTarget("pseudonymization policy delete", args)
		if err != nil {
			return err
		}
		_, err = a.client.DeletePolicy(a.ctx, adminapi.DeletePolicyInput{Tenant: tid, Policy: name})
		return err
	}},
	{[]string{"pseudonymization", "account", "list"}, "listPolicyBindings", policyList("pseudonymization account list",
		func(a *app, tid string, limit int, cursor string) ([]any, string, error) {
			out, err := a.client.ListPolicyBindings(a.ctx, adminapi.ListPolicyBindingsInput{Tenant: tid, Limit: limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		})},
	{[]string{"pseudonymization", "account", "get"}, "getAccountPolicy", func(a *app, args []string) error {
		tid, account, err := a.accountTarget("pseudonymization account get", args, nil)
		if err != nil {
			return err
		}
		out, err := a.client.GetAccountPolicy(a.ctx, adminapi.GetAccountPolicyInput{Tenant: tid, ServiceAccount: account})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},
	{[]string{"pseudonymization", "account", "bind"}, "setAccountPolicy", func(a *app, args []string) error {
		var policy string
		tid, account, err := a.accountTarget("pseudonymization account bind", args, &policy)
		if err != nil {
			return err
		}
		return a.setAccountPolicy(tid, account, adminapi.AccountPolicyRequest{Policy: policy})
	}},
	{[]string{"pseudonymization", "account", "exempt"}, "setAccountPolicy", func(a *app, args []string) error {
		tid, account, err := a.accountTarget("pseudonymization account exempt", args, nil)
		if err != nil {
			return err
		}
		return a.setAccountPolicy(tid, account, adminapi.AccountPolicyRequest{Exempt: true})
	}},
	{[]string{"pseudonymization", "account", "clear"}, "clearAccountPolicy", func(a *app, args []string) error {
		tid, account, err := a.accountTarget("pseudonymization account clear", args, nil)
		if err != nil {
			return err
		}
		_, err = a.client.ClearAccountPolicy(a.ctx, adminapi.ClearAccountPolicyInput{Tenant: tid, ServiceAccount: account})
		return err
	}},
}
