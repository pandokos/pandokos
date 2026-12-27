package cli

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

func init() { commands = append(commands, governanceCommands...) }

// governanceCommands are the commands of sprint 13.3: what an organization holds and sets on its tenants, the usage
// totals, the events of its log and its webhook, and the time zone of the ceilings the platform sets.
var governanceCommands = []command{
	{[]string{"organization", "grants", "list"}, "listOrganizationModelGrants", func(a *app, args []string) error {
		fs := a.flags("organization grants list")
		var l listFlags
		l.registerPaging(fs)
		org := fs.String("organization", "", orgFlagUsage)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationModelGrants(a.ctx, adminapi.ListOrganizationModelGrantsInput{Organization: oid, Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization", "grants", "grant"}, "grantOrganizationModel", func(a *app, args []string) error {
		return organizationGrant(a, "organization grants grant", args, func(org, model, tenant string) (any, error) {
			return a.client.GrantOrganizationModel(a.ctx, adminapi.GrantOrganizationModelInput{Organization: org, Model: model, Tenant: tenant})
		})
	}},

	{[]string{"organization", "grants", "revoke"}, "revokeOrganizationModel", func(a *app, args []string) error {
		return organizationGrant(a, "organization grants revoke", args, func(org, model, tenant string) (any, error) {
			return a.client.RevokeOrganizationModel(a.ctx, adminapi.RevokeOrganizationModelInput{Organization: org, Model: model, Tenant: tenant})
		})
	}},

	{[]string{"organization", "limits", "list"}, "listOrganizationLimits", func(a *app, args []string) error {
		fs := a.flags("organization limits list")
		var l listFlags
		l.registerSorted(fs)
		org := fs.String("organization", "", orgFlagUsage)
		appliesTo := fs.String("applies-to", "", `only the defaults ("default") or the rows of this tenant ID`)
		metric := fs.String("metric", "", "only rules of this metric")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		m, err := listMetric(*metric)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationLimits(a.ctx, adminapi.ListOrganizationLimitsInput{Organization: oid, Limit: l.limit, Cursor: cursor,
				Sort: adminapi.Sort(l.sort), AppliesTo: *appliesTo, Metric: m})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization", "limits", "create"}, "createOrganizationLimit", func(a *app, args []string) error {
		fs := a.flags("organization limits create")
		var r ruleFlags
		r.register(fs)
		org := fs.String("organization", "", orgFlagUsage)
		tenant := fs.String("tenant", "", "the tenant the ceiling is for: ID or name (absent: the default of every tenant)")
		reason := fs.String("reason", "", "recorded in the audit logs")
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		if err := r.value(fs); err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		out, err := a.client.CreateOrganizationLimit(a.ctx, adminapi.CreateOrganizationLimitInput{Organization: oid, Body: adminapi.OrganizationLimitCreate{
			Tenant: *tenant, Reason: *reason, Provider: r.provider, Model: r.model, Metric: adminapi.LimitMetric(r.metric), Limit: r.limit, Amount: r.amount,
			Currency: r.currency, Enforce: !r.soft, Thresholds: r.thresholds.values}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization", "limits", "get"}, "getOrganizationLimit", func(a *app, args []string) error {
		fs := a.flags("organization limits get")
		org := fs.String("organization", "", orgFlagUsage)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		out, err := a.client.GetOrganizationLimit(a.ctx, adminapi.GetOrganizationLimitInput{Organization: oid, Rule: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization", "limits", "update"}, "updateOrganizationLimit", func(a *app, args []string) error {
		fs := a.flags("organization limits update")
		org := fs.String("organization", "", orgFlagUsage)
		limit := fs.Int("limit", 0, "requests or tokens")
		amount := fs.String("amount", "", "the budget as a decimal")
		soft := fs.Bool("soft", false, "never refuse: only record the thresholds")
		enforce := fs.Bool("enforce", false, "refuse at the limit")
		noThresholds := fs.Bool("no-thresholds", false, "remove every threshold")
		var thresholds intList
		fs.Var(&thresholds, "threshold", "percent of the limit at which an event is recorded (repeatable; replaces the set)")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		body, err := updateBody(fs, *limit, *amount, *soft, *enforce, *noThresholds, thresholds)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		out, err := a.client.UpdateOrganizationLimit(a.ctx, adminapi.UpdateOrganizationLimitInput{Organization: oid, Rule: pos[0], Body: body})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization", "limits", "delete"}, "deleteOrganizationLimit", func(a *app, args []string) error {
		fs := a.flags("organization limits delete")
		org := fs.String("organization", "", orgFlagUsage)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		out, err := a.client.DeleteOrganizationLimit(a.ctx, adminapi.DeleteOrganizationLimitInput{Organization: oid, Rule: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization", "platform-limits", "list"}, "listOrganizationPlatformLimits", func(a *app, args []string) error {
		fs := a.flags("organization platform-limits list")
		var l listFlags
		l.registerPaging(fs)
		org := fs.String("organization", "", orgFlagUsage)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationPlatformLimits(a.ctx, adminapi.ListOrganizationPlatformLimitsInput{Organization: oid, Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization", "usage", "report"}, "getOrganizationUsageReport", func(a *app, args []string) error {
		fs := a.flags("organization usage report")
		org := fs.String("organization", "", orgFlagUsage)
		var w totalsWindow
		w.register(fs)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if err := w.check(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		rep, err := a.client.GetOrganizationUsageReport(a.ctx, adminapi.GetOrganizationUsageReportInput{Organization: oid, From: w.from, To: w.to,
			Period: adminapi.UsageTotalPeriod(w.period)})
		if err != nil {
			return err
		}
		if a.output == "json" {
			return a.printJSON(rep)
		}
		fmt.Fprintf(a.stdout, "from: %s\nto: %s\nperiod: %s\n", rep.From.Format(time.RFC3339), rep.To.Format(time.RFC3339), visible(string(rep.Period)))
		a.printTable(toAny(rep.Rows))
		return nil
	}},

	{[]string{"organization", "usage", "export"}, "exportOrganizationUsage", func(a *app, args []string) error {
		fs := a.flags("organization usage export")
		org := fs.String("organization", "", orgFlagUsage)
		var w totalsWindow
		w.register(fs)
		format := fs.String("format", "", "ndjson or csv")
		out := fs.String("out", "", "write to this file (through FILE.partial) instead of standard output")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if err := w.check(); err != nil {
			return err
		}
		if *format != "" && !adminapi.ExportFormat(*format).Valid() {
			return usagef("--format must be ndjson or csv")
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		return a.writeExport(*out, func(wr io.Writer) error {
			body, err := a.client.ExportOrganizationUsage(a.ctx, adminapi.ExportOrganizationUsageInput{Organization: oid, From: w.from, To: w.to,
				Period: adminapi.UsageTotalPeriod(w.period), Format: adminapi.ExportFormat(*format)})
			if err != nil {
				return err
			}
			defer body.Body.Close()
			_, err = io.Copy(wr, body.Body)
			return err
		})
	}},

	{[]string{"organization", "events", "export"}, "exportOrganizationEvents", func(a *app, args []string) error {
		fs := a.flags("organization events export")
		org := fs.String("organization", "", orgFlagUsage)
		after := fs.Int("after", 0, "only events with a greater sequence number")
		limit := fs.Int("limit", 0, "maximum number of events (1 to 1000)")
		out := fs.String("out", "", "write to this file (through FILE.partial) instead of standard output")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if *after < 0 || *limit < 0 {
			return usagef("--after and --limit must be positive")
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		return a.writeExport(*out, func(w io.Writer) error {
			body, err := a.client.ExportOrganizationEvents(a.ctx, adminapi.ExportOrganizationEventsInput{Organization: oid, After: *after, Limit: *limit})
			if err != nil {
				return err
			}
			defer body.Body.Close()
			_, err = io.Copy(w, body.Body)
			return err
		})
	}},

	{[]string{"organization", "webhook", "show"}, "getOrganizationEventWebhook", func(a *app, args []string) error {
		fs := a.flags("organization webhook show")
		org := fs.String("organization", "", orgFlagUsage)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		out, err := a.client.GetOrganizationEventWebhook(a.ctx, adminapi.GetOrganizationEventWebhookInput{Organization: oid})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization", "webhook", "set"}, "putOrganizationEventWebhook", func(a *app, args []string) error {
		fs := a.flags("organization webhook set")
		org := fs.String("organization", "", orgFlagUsage)
		url := fs.String("url", "", "the address that receives the events (required)")
		disabled := fs.Bool("disabled", false, "keep the webhook but stop delivering")
		secretFile := fs.String("secret-out", "", "write the signing secret to this new file (the first call returns it once)")
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		if *url == "" {
			return usagef("organization webhook set needs --url")
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		out, err := openSecretOut(*secretFile, "secret")
		if err != nil {
			return err
		}
		res, err := a.client.PutOrganizationEventWebhook(a.ctx, adminapi.PutOrganizationEventWebhookInput{Organization: oid,
			Body: adminapi.OrganizationEventWebhookPut{URL: *url, Enabled: !*disabled}})
		if err != nil {
			out.abandon()
			return err
		}
		return a.printWebhookSecret(res, out)
	}},

	{[]string{"organization", "webhook", "rotate-secret"}, "rotateOrganizationEventWebhookSecret", func(a *app, args []string) error {
		fs := a.flags("organization webhook rotate-secret")
		org := fs.String("organization", "", orgFlagUsage)
		validFor := fs.Int("previous-valid-for", 0, "seconds the replaced secret keeps signing beside the new one")
		secretFile := fs.String("secret-out", "", "write the new signing secret to this new file")
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		if *validFor < 0 {
			return usagef("--previous-valid-for must be positive")
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		var body adminapi.OrganizationEventWebhookRotate
		if given(fs, "previous-valid-for") {
			body.PreviousValidForSeconds = adminapi.Some(*validFor)
		}
		out, err := openSecretOut(*secretFile, "secret")
		if err != nil {
			return err
		}
		res, err := a.client.RotateOrganizationEventWebhookSecret(a.ctx, adminapi.RotateOrganizationEventWebhookSecretInput{Organization: oid, Body: body})
		if err != nil {
			out.abandon()
			return err
		}
		return a.printWebhookSecret(res, out)
	}},

	{[]string{"organization", "webhook", "delete"}, "deleteOrganizationEventWebhook", func(a *app, args []string) error {
		fs := a.flags("organization webhook delete")
		org := fs.String("organization", "", orgFlagUsage)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		out, err := a.client.DeleteOrganizationEventWebhook(a.ctx, adminapi.DeleteOrganizationEventWebhookInput{Organization: oid})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"platform", "usage", "report"}, "getPlatformUsageReport", func(a *app, args []string) error {
		fs := a.flags("platform usage report")
		org := fs.String("organization", "", "only this organization: ID or name")
		var w totalsWindow
		w.register(fs)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if err := w.check(); err != nil {
			return err
		}
		rep, err := a.client.GetPlatformUsageReport(a.ctx, adminapi.GetPlatformUsageReportInput{Organization: *org, From: w.from, To: w.to,
			Period: adminapi.UsageTotalPeriod(w.period)})
		if err != nil {
			return err
		}
		if a.output == "json" {
			return a.printJSON(rep)
		}
		fmt.Fprintf(a.stdout, "from: %s\nto: %s\nperiod: %s\n", rep.From.Format(time.RFC3339), rep.To.Format(time.RFC3339), visible(string(rep.Period)))
		a.printTable(toAny(rep.Rows))
		return nil
	}},

	{[]string{"platform", "usage", "export"}, "exportPlatformUsage", func(a *app, args []string) error {
		fs := a.flags("platform usage export")
		org := fs.String("organization", "", "only this organization: ID or name")
		var w totalsWindow
		w.register(fs)
		format := fs.String("format", "", "ndjson or csv")
		out := fs.String("out", "", "write to this file (through FILE.partial) instead of standard output")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if err := w.check(); err != nil {
			return err
		}
		if *format != "" && !adminapi.ExportFormat(*format).Valid() {
			return usagef("--format must be ndjson or csv")
		}
		return a.writeExport(*out, func(wr io.Writer) error {
			body, err := a.client.ExportPlatformUsage(a.ctx, adminapi.ExportPlatformUsageInput{Organization: *org, From: w.from, To: w.to,
				Period: adminapi.UsageTotalPeriod(w.period), Format: adminapi.ExportFormat(*format)})
			if err != nil {
				return err
			}
			defer body.Body.Close()
			_, err = io.Copy(wr, body.Body)
			return err
		})
	}},

	{[]string{"platform-limit", "time-zone", "show"}, "getOrganizationLimitTimeZone", func(a *app, args []string) error {
		fs := a.flags("platform-limit time-zone show")
		org := fs.String("organization", "", "organization ID or name (required)")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if *org == "" {
			return usagef("platform-limit time-zone show needs --organization")
		}
		out, err := a.client.GetOrganizationLimitTimeZone(a.ctx, adminapi.GetOrganizationLimitTimeZoneInput{Organization: *org})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"platform-limit", "time-zone", "set"}, "setOrganizationLimitTimeZone", func(a *app, args []string) error {
		fs := a.flags("platform-limit time-zone set")
		org := fs.String("organization", "", "organization ID or name (required)")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		if *org == "" {
			return usagef("platform-limit time-zone set needs --organization")
		}
		out, err := a.client.SetOrganizationLimitTimeZone(a.ctx, adminapi.SetOrganizationLimitTimeZoneInput{Organization: *org,
			Body: adminapi.OrganizationLimitTimeZone{TimeZone: pos[0]}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},
}

// organizationGrant runs a command that takes a model and a tenant of an organization.
func organizationGrant(a *app, name string, args []string, call func(org, model, tenant string) (any, error)) error {
	fs := a.flags(name)
	org := fs.String("organization", "", orgFlagUsage)
	tenant := fs.String("tenant", "", "the tenant: ID or name (required)")
	pos, err := a.begin(fs, args, 1)
	if err != nil {
		return err
	}
	if *tenant == "" {
		return usagef("%s needs --tenant", name)
	}
	oid, tid, err := a.organizationTenant(*org, *tenant)
	if err != nil {
		return err
	}
	mid, err := a.resolveHeldModel(oid, pos[0])
	if err != nil {
		return err
	}
	g, err := call(oid, mid, tid)
	if err != nil {
		return err
	}
	return a.printResource(g)
}

// resolveHeldModel is resolveModel for the administrator of an organization, who cannot list the catalogue: a reference
// provider/name is looked for among the models the organization holds.
func (a *app) resolveHeldModel(org, v string) (string, error) {
	if reUUID.MatchString(v) {
		return v, nil
	}
	p, n, ok := splitRef(v)
	if !ok {
		return "", usagef("a model is an ID or a reference provider/name")
	}
	cursor := ""
	for {
		l, err := a.client.ListOrganizationModelGrants(a.ctx, adminapi.ListOrganizationModelGrantsInput{Organization: org, Limit: 200, Cursor: cursor})
		if err != nil {
			return "", err
		}
		for _, m := range l.Items {
			if m.Provider == p && m.Model == n {
				return m.ModelID, nil
			}
		}
		if l.NextCursor == "" {
			return "", fmt.Errorf("the organization holds no model %q", v)
		}
		cursor = l.NextCursor
	}
}

// totalsWindow are the flags of the window of a usage report or export of totals.
type totalsWindow struct{ from, to, period string }

func (w *totalsWindow) register(fs *flag.FlagSet) {
	fs.StringVar(&w.from, "from", "", "start of the window, a whole hour (RFC 3339; required)")
	fs.StringVar(&w.to, "to", "", "end of the window, excluded, a whole hour (RFC 3339; required)")
	fs.StringVar(&w.period, "period", "", "hour, day, month or total")
}

func (w *totalsWindow) check() error {
	if w.period != "" && !adminapi.UsageTotalPeriod(w.period).Valid() {
		return usagef("--period must be hour, day, month or total")
	}
	from, err := parseTime("--from", w.from)
	if err != nil {
		return err
	}
	to, err := parseTime("--to", w.to)
	if err != nil {
		return err
	}
	if from != nil && to != nil && !to.After(*from) {
		return usagef("--from must be before --to")
	}
	return nil
}

// printWebhookSecret prints a webhook, then the signing secret once, or where it was written.
func (a *app) printWebhookSecret(res *adminapi.OrganizationEventWebhookCreated, out *keyOut) error {
	secret := res.Secret
	if secret == "" {
		out.abandon()
		return a.printResource(res)
	}
	return a.printSecretCreated("secret", func() error {
		res.Secret = ""
		return a.printResource(res)
	}, res, secret, out, func() { res.Secret = "" })
}
