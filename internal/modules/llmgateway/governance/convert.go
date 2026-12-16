// Package governance is the gateway's conversion of the v0.4 grants and ceilings into grants and ceilings by
// level (sprint 13.3, section 5.1): the call of the database function that does it, the job of the worker that
// repeats it until it is complete and then purges what belongs to deleted organizations, and the reads of
// `pandokos upgrade status`.
package governance

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kernelqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// ActionConvert is the platform audit action written once, when the conversion completes.
const ActionConvert = "governance.convert"

// Conversion is what one call of the conversion did.
type Conversion struct {
	// Complete says that nothing is left to convert: the conversion is recorded as final.
	Complete bool `json:"complete"`
	// Grants, Limits and TimeZones are the rows the call wrote.
	Grants    int `json:"grants"`
	Limits    int `json:"limits"`
	TimeZones int `json:"time_zones"`
}

// Convert runs the conversion in platform scope. When the call is the one that completes it, the platform audit
// log records it, with the counts of that call.
func Convert(ctx context.Context, tx store.Tx) (Conversion, error) {
	q := queries.New(tx)
	was, err := q.GovernanceConverted(ctx)
	if err != nil {
		return Conversion{}, err
	}
	raw, err := q.ConvertGovernance(ctx)
	if err != nil {
		return Conversion{}, err
	}
	var c Conversion
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return Conversion{}, fmt.Errorf("governance: cannot read the result of the conversion: %w", err)
	}
	if c.Complete && !was {
		if err := audit.RecordPlatform(ctx, tx, audit.Event{
			Actor: audit.Actor{Type: audit.ActorHost, Name: "governance conversion"}, Action: ActionConvert,
			ResourceType: "governance", Outcome: "success",
			Detail: map[string]any{"grants": c.Grants, "limits": c.Limits, "time_zones": c.TimeZones},
		}); err != nil {
			return Conversion{}, err
		}
	}
	return c, nil
}

// Converted reports whether the conversion is recorded as final.
func Converted(ctx context.Context, db *store.DB) (bool, error) {
	var done bool
	err := db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		done, err = queries.New(tx).GovernanceConverted(c)
		return err
	})
	return done, err
}

// Summary describes what a call did, for the output of `pandokos upgrade complete`; empty when it did nothing.
func (c Conversion) Summary() string {
	if c.Grants+c.Limits+c.TimeZones == 0 {
		return ""
	}
	return fmt.Sprintf("%d organization grants, %d ceilings, %d time zones", c.Grants, c.Limits, c.TimeZones)
}

// zeroID starts a keyset page: the statements cast the cursor to a UUID even when they do not use it.
const zeroID = "00000000-0000-0000-0000-000000000000"

// CurrencyMismatches counts the ceilings of the platform on organizations that are in a currency other than the
// billing currency of their organization (R-9): they keep working but cannot be created again through the API.
func CurrencyMismatches(ctx context.Context, db *store.DB) (int, error) {
	const page = 500
	billing := map[string]string{}
	var n int
	err := db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		kq := kernelqueries.New(tx)
		after := zeroID
		for {
			rows, err := kq.ListOrganizations(c, kernelqueries.ListOrganizationsParams{Sort: "created_at", After: after != zeroID, AfterID: after, PageSize: page})
			if err != nil {
				return err
			}
			for _, o := range rows {
				billing[o.ID] = o.BillingCurrency
				after = o.ID
			}
			if len(rows) < page {
				break
			}
		}
		q := queries.New(tx)
		after = zeroID
		for {
			rows, err := q.ListPlatformOrganizationLimitsPage(c, queries.ListPlatformOrganizationLimitsPageParams{Sort: "created_at", After: after != zeroID, AfterID: after, PageSize: page})
			if err != nil {
				return err
			}
			for _, r := range rows {
				after = r.ID
				if r.OrganizationID != nil && r.Currency != "" && !strings.EqualFold(r.Currency, billing[*r.OrganizationID]) {
					n++
				}
			}
			if len(rows) < page {
				break
			}
		}
		return nil
	})
	return n, err
}
