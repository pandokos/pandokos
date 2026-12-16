package dbtest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The helpers of sprint 13.3: the grants and the ceilings of the three levels, written through the admin role in the
// scope that owns each of them, so that every test that uses them also exercises the grants and the policies.

// SeedSelectedModel inserts a model that only the organizations and tenants holding a grant reach, and returns its ID.
func (d *Database) SeedSelectedModel(tb testing.TB, provider, name string) string {
	tb.Helper()
	return d.seedScalar(tb, "seed selected model", `INSERT INTO pandokos.model (provider_id, name, upstream_id, availability)
		SELECT id, $2, $2, 'selected' FROM pandokos.provider WHERE name = $1 RETURNING id::text`, provider, name)
}

// GrantToOrganization gives an organization a model, as the platform does.
func (d *Database) GrantToOrganization(tb testing.TB, org organization.ID, modelID string) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	err := d.Open(tb, store.RoleAdmin).Platform(ctx, func(c context.Context, tx store.Tx) error {
		_, err := tx.Exec(c, `INSERT INTO pandokos.model_organization_grant (model_id, organization_id)
			VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, modelID, org.String())
		return err
	})
	if err != nil {
		tb.Fatalf("grant a model to an organization: %v", err)
	}
}

// SeedOrganizationCeiling sets the ceiling of the platform on an organization: on the organization, or, when org is
// nil, the default of every organization. A ceiling of the same scope and metric that exists is changed. It returns the
// identifier of the rule.
func (d *Database) SeedOrganizationCeiling(tb testing.TB, org *organization.ID, metric string, value int64, opts ...LimitOptions) string {
	tb.Helper()
	o := firstOptions(opts)
	ctx, cancel := ctx30()
	defer cancel()
	var id string
	err := d.Open(tb, store.RoleAdmin).Platform(ctx, func(c context.Context, tx store.Tx) error {
		var arg any
		if org != nil {
			arg = org.String()
		}
		prov, mod, err := resolveScope(c, tx, o.Provider, o.Model)
		if err != nil {
			return err
		}
		err = tx.QueryRow(c, `UPDATE pandokos.platform_organization_limit SET limit_value = $3, enforce = $7, thresholds = $8::smallint[]
			WHERE organization_id IS NOT DISTINCT FROM $1::uuid AND metric = $2 AND provider_id IS NOT DISTINCT FROM $4::uuid
			  AND model_id IS NOT DISTINCT FROM $5::uuid AND currency = $6 RETURNING id::text`,
			arg, metric, value, prov, mod, o.Currency, !o.NoEnforce, o.thresholds()).Scan(&id)
		if err == nil {
			return nil
		}
		return tx.QueryRow(c, `INSERT INTO pandokos.platform_organization_limit (organization_id, metric, limit_value, provider_id, model_id, currency, enforce, thresholds)
			VALUES ($1::uuid, $2, $3, $4::uuid, $5::uuid, $6, $7, $8::smallint[]) RETURNING id::text`,
			arg, metric, value, prov, mod, o.Currency, !o.NoEnforce, o.thresholds()).Scan(&id)
	})
	if err != nil {
		tb.Fatalf("seed organization ceiling: %v", err)
	}
	return id
}

// SeedOrganizationLimit sets the ceiling of an organization on one of its tenants, or, when tn is nil, the default of
// every tenant of the organization, in the organization's session. It returns the identifier of the rule.
func (d *Database) SeedOrganizationLimit(tb testing.TB, org organization.ID, tn *tenant.ID, metric string, value int64, opts ...LimitOptions) string {
	tb.Helper()
	o := firstOptions(opts)
	ctx, cancel := ctx30()
	defer cancel()
	var id string
	err := d.Open(tb, store.RoleAdmin).WithOrganization(ctx, org, func(c context.Context, tx store.Tx) error {
		var arg any
		if tn != nil {
			arg = tn.String()
		}
		prov, mod, err := resolveScope(c, tx, o.Provider, o.Model)
		if err != nil {
			return err
		}
		err = tx.QueryRow(c, `UPDATE pandokos.organization_limit_rule SET limit_value = $3, enforce = $7, thresholds = $8::smallint[]
			WHERE tenant_id IS NOT DISTINCT FROM $1::uuid AND metric = $2 AND provider_id IS NOT DISTINCT FROM $4::uuid
			  AND model_id IS NOT DISTINCT FROM $5::uuid AND currency = $6 RETURNING id::text`,
			arg, metric, value, prov, mod, o.Currency, !o.NoEnforce, o.thresholds()).Scan(&id)
		if err == nil {
			return nil
		}
		return tx.QueryRow(c, `INSERT INTO pandokos.organization_limit_rule (organization_id, tenant_id, metric, limit_value, provider_id, model_id, currency, enforce, thresholds)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5::uuid, $6::uuid, $7, $8, $9::smallint[]) RETURNING id::text`,
			org.String(), arg, metric, value, prov, mod, o.Currency, !o.NoEnforce, o.thresholds()).Scan(&id)
	})
	if err != nil {
		tb.Fatalf("seed organization limit: %v", err)
	}
	return id
}

// SetOrganizationLimitTimeZone sets the time zone of the counters of an organization, as the platform does.
func (d *Database) SetOrganizationLimitTimeZone(tb testing.TB, org organization.ID, zone string) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	err := d.Open(tb, store.RoleAdmin).Platform(ctx, func(c context.Context, tx store.Tx) error {
		_, err := tx.Exec(c, `INSERT INTO pandokos.organization_limit_setting (organization_id, time_zone) VALUES ($1::uuid, $2)
			ON CONFLICT (organization_id) DO UPDATE SET time_zone = EXCLUDED.time_zone, updated_at = now()`, org.String(), zone)
		return err
	})
	if err != nil {
		tb.Fatalf("set the time zone of an organization: %v", err)
	}
}

// Delivery is one request that an OrganizationWebhookReceiver got.
type Delivery struct {
	ID, Timestamp, Signature string
	Body                     []byte
	Verified                 bool // one of the signatures verifies against one of the receiver's secrets
	Header                   http.Header
}

// OrganizationWebhookReceiver is an httptest server that verifies the signatures of Standard Webhooks with the secrets
// the test made (more than one while a secret rotates), records every request and answers with the status Status gives.
type OrganizationWebhookReceiver struct {
	URL string
	// Status is the answer to the next request; nil answers 200.
	Status func(n int) int

	mu         sync.Mutex
	secrets    []string
	deliveries []Delivery
	srv        *httptest.Server
}

// NewOrganizationWebhookReceiver starts a receiver that accepts the secrets (text form "whsec_" and base64).
func NewOrganizationWebhookReceiver(tb testing.TB, secrets ...string) *OrganizationWebhookReceiver {
	tb.Helper()
	r := &OrganizationWebhookReceiver{secrets: secrets}
	r.srv = httptest.NewServer(http.HandlerFunc(r.serve))
	r.URL = r.srv.URL + "/events"
	tb.Cleanup(r.srv.Close)
	return r
}

// NewOrganizationWebhookReceiverOn is NewOrganizationWebhookReceiver listening on addr (for a receiver that a
// container reaches through the host: "0.0.0.0:0"); URL then names the port on the loopback address, and Port
// gives the port for the address the sender uses.
func NewOrganizationWebhookReceiverOn(tb testing.TB, addr string, secrets ...string) *OrganizationWebhookReceiver {
	tb.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		tb.Fatalf("listen for the webhook receiver: %v", err)
	}
	r := &OrganizationWebhookReceiver{secrets: secrets}
	r.srv = httptest.NewUnstartedServer(http.HandlerFunc(r.serve))
	r.srv.Listener = ln
	r.srv.Start()
	r.URL = "http://127.0.0.1:" + strconv.Itoa(r.Port()) + "/events"
	tb.Cleanup(r.srv.Close)
	return r
}

// Port is the port the receiver listens on.
func (r *OrganizationWebhookReceiver) Port() int {
	return r.srv.Listener.Addr().(*net.TCPAddr).Port
}

// Accept adds a secret to the ones that verify.
func (r *OrganizationWebhookReceiver) Accept(secret string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.secrets = append(r.secrets, secret)
}

// Deliveries is what the receiver got, in order.
func (r *OrganizationWebhookReceiver) Deliveries() []Delivery {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Delivery(nil), r.deliveries...)
}

func (r *OrganizationWebhookReceiver) serve(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	d := Delivery{ID: req.Header.Get("webhook-id"), Timestamp: req.Header.Get("webhook-timestamp"),
		Signature: req.Header.Get("webhook-signature"), Body: body, Header: req.Header.Clone()}
	r.mu.Lock()
	d.Verified = r.verify(d)
	r.deliveries = append(r.deliveries, d)
	n := len(r.deliveries)
	status := r.Status
	r.mu.Unlock()
	code := http.StatusOK
	if status != nil {
		code = status(n)
	}
	w.WriteHeader(code)
}

func (r *OrganizationWebhookReceiver) verify(d Delivery) bool {
	if _, err := strconv.ParseInt(d.Timestamp, 10, 64); err != nil {
		return false
	}
	for _, s := range r.secrets {
		key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "whsec_"))
		if err != nil {
			continue
		}
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(d.ID + "." + d.Timestamp + "."))
		mac.Write(d.Body)
		want := "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
		for _, got := range strings.Fields(d.Signature) {
			if hmac.Equal([]byte(got), []byte(want)) {
				return true
			}
		}
	}
	return false
}

// Signatures is the number of signatures a delivery carries (two while a secret rotates).
func (d Delivery) Signatures() int { return len(strings.Fields(d.Signature)) }

// WaitDeliveries waits until the receiver got n requests or the time ends, and returns what it got.
func (r *OrganizationWebhookReceiver) WaitDeliveries(tb testing.TB, n int, within time.Duration) []Delivery {
	tb.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if got := r.Deliveries(); len(got) >= n {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	return r.Deliveries()
}

// GrantModelToTenant writes the grant of a model to a tenant, as the tenant's grants were before the organization's: the
// way a test makes a selected model visible to one tenant while the grants of governance answer through their own tests.
func (d *Database) GrantModelToTenant(tb testing.TB, model, tenantID string) {
	tb.Helper()
	d.superExec(tb, "grant a model to a tenant", `INSERT INTO pandokos.model_tenant_grant (model_id, tenant_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, model, tenantID)
}

// ConvertGovernance runs the conversion of grants and ceilings as `pandokos upgrade complete` does after the upgrade is
// complete, in platform scope: it adopts the tenants that have no organization first, so that nothing keeps it open.
func (d *Database) ConvertGovernance(tb testing.TB) {
	tb.Helper()
	d.AdoptTenants(tb)
	ctx, cancel := ctx30()
	defer cancel()
	err := d.admin(tb).Platform(ctx, func(c context.Context, tx store.Tx) error {
		var out string
		return tx.QueryRow(c, `SELECT pandokos.governance_convert()::text`).Scan(&out)
	})
	if err != nil {
		tb.Fatalf("convert governance: %v", err)
	}
}
