package psadmin

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// unopened is a vault whose policies have content that cannot be opened: the data key does not unwrap. gone, when not
// nil, ends the request as the content is read.
type unopened struct {
	stub
	gone context.CancelFunc
}

func (f *unopened) row(name string) psstore.PolicyRow {
	return psstore.PolicyRow{Policy: policy.Policy{Name: name}, Counts: psstore.Counts{Terms: 1}}
}

func (f *unopened) Policies(context.Context, tenant.ID, string, int) ([]psstore.PolicyRow, error) {
	return []psstore.PolicyRow{f.row("a"), f.row("b")}, nil
}

func (f *unopened) Policy(_ context.Context, _ tenant.ID, name string, content bool) (psstore.PolicyRow, error) {
	if !content {
		return f.row(name), nil
	}
	if f.gone != nil {
		f.gone()
		return psstore.PolicyRow{}, context.Canceled
	}
	return psstore.PolicyRow{}, errors.New("the data key does not unwrap")
}

func (f *unopened) Settings(context.Context, tenant.ID) (psstore.Settings, error) {
	return psstore.Settings{}, nil
}

// A policy whose content cannot be opened is listed and read as one that cannot be used, with no reason; a request
// that ends while the content is read is an error.
func TestPolicyThatCannotBeOpened(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	f := &unopened{}
	s := server(f, &logs)
	list, err := s.ListPolicies(caller(), adminapi.ListPoliciesInput{Tenant: aTenant})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("list: %v", err)
	}
	one, err := s.GetPolicy(caller(), adminapi.GetPolicyInput{Tenant: aTenant, Policy: "a"})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	for _, p := range append(list.Items, *one) {
		if p.Usable || p.UnusableReason != "" {
			t.Errorf("%s: usable %v, reason %q", p.Name, p.Usable, p.UnusableReason)
		}
	}
	ctx, cancel := context.WithCancel(caller())
	defer cancel()
	f.gone = cancel
	if _, err := s.GetPolicy(ctx, adminapi.GetPolicyInput{Tenant: aTenant, Policy: "a"}); err == nil {
		t.Error("a request that ended is answered")
	}
}
