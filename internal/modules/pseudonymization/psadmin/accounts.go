package psadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// The operations on the bindings of the service accounts. Each of those about one account looks it up first: an
// account that is not of the tenant is not found, whatever else the request says.

// The resource and the actions of the audit rows of the bindings.
const (
	resourceAccount    = "service_account"
	actionBindingSet   = "pseudonymization_binding.set"
	actionBindingClear = "pseudonymization_binding.clear"
)

// ListPolicyBindings serves listPolicyBindings.
func (s *Server) ListPolicyBindings(ctx context.Context, in adminapi.ListPolicyBindingsInput) (*adminapi.PseudonymizationBindingList, error) {
	return runPolicy(ctx, s, "list_policy_bindings", in.Tenant, reads, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationBindingList, error) {
		if _, err := tenant.ParseID(in.Cursor); in.Cursor != "" && err != nil {
			return nil, invalid("cursor", "is not a cursor of this collection")
		}
		limit, ask := admin.LimitOf(in.Limit)
		rows, err := s.o.Store.Bindings(ctx, t, in.Cursor, int(ask))
		if err != nil {
			return nil, err
		}
		out := &adminapi.PseudonymizationBindingList{Items: []adminapi.PseudonymizationBinding{}}
		if len(rows) > limit {
			rows = rows[:limit]
			out.NextCursor = rows[limit-1].Account
		}
		for _, r := range rows {
			out.Items = append(out.Items, adminapi.PseudonymizationBinding{ServiceAccount: r.Account, Name: r.AccountName,
				Policy: r.Policy, Exempt: r.Exempt, UpdatedAt: r.UpdatedAt.UTC()})
		}
		return out, nil
	})
}

// GetAccountPolicy serves getAccountPolicy.
func (s *Server) GetAccountPolicy(ctx context.Context, in adminapi.GetAccountPolicyInput) (*adminapi.AccountPolicy, error) {
	return runPolicy(ctx, s, "get_account_policy", in.Tenant, reads, func(ctx context.Context, t tenant.ID) (*adminapi.AccountPolicy, error) {
		if err := s.o.Store.ServiceAccount(ctx, t, in.ServiceAccount); err != nil {
			return nil, err
		}
		return s.accountPolicy(ctx, t, in.ServiceAccount)
	})
}

// SetAccountPolicy serves setAccountPolicy.
func (s *Server) SetAccountPolicy(ctx context.Context, in adminapi.SetAccountPolicyInput) (*adminapi.AccountPolicy, error) {
	return runPolicy(ctx, s, "set_account_policy", in.Tenant, writes, func(ctx context.Context, t tenant.ID) (*adminapi.AccountPolicy, error) {
		if err := s.o.Store.ServiceAccount(ctx, t, in.ServiceAccount); err != nil {
			return nil, err
		}
		to := psstore.Target{Policy: in.Body.Policy, Exempt: in.Body.Exempt}
		if (to.Policy != "") == to.Exempt {
			return nil, invalid("policy", "must be given, or exempt be true, and not both")
		}
		if err := s.setBinding(ctx, t, "set_account_policy", actionBindingSet, in.ServiceAccount, to); err != nil {
			return nil, err
		}
		return s.accountPolicy(ctx, t, in.ServiceAccount)
	})
}

// ClearAccountPolicy serves clearAccountPolicy.
func (s *Server) ClearAccountPolicy(ctx context.Context, in adminapi.ClearAccountPolicyInput) (*adminapi.NoContent, error) {
	return runPolicy(ctx, s, "clear_account_policy", in.Tenant, writes, func(ctx context.Context, t tenant.ID) (*adminapi.NoContent, error) {
		if err := s.o.Store.ServiceAccount(ctx, t, in.ServiceAccount); err != nil {
			return nil, err
		}
		if err := s.setBinding(ctx, t, "clear_account_policy", actionBindingClear, in.ServiceAccount, psstore.Target{}); err != nil {
			return nil, err
		}
		return &adminapi.NoContent{}, nil
	})
}

// setBinding changes the binding of an account and writes the row and the line of the change.
func (s *Server) setBinding(ctx context.Context, t tenant.ID, operation, action, account string, to psstore.Target) error {
	c, err := s.o.Store.SetBinding(ctx, t, account, to, mayWeaken(ctx, t), func(ctx context.Context, tx store.Tx, c psstore.Change) error {
		detail := map[string]any{"from": c.From, "to": c.To}
		if len(c.Weakened) > 0 {
			detail["weakened"] = c.Weakened
		}
		return s.record(ctx, tx, t, action, resourceAccount, account, detail)
	})
	if err != nil {
		return err
	}
	s.weakened(ctx, operation, c)
	return nil
}

func (s *Server) accountPolicy(ctx context.Context, t tenant.ID, account string) (*adminapi.AccountPolicy, error) {
	a, err := s.o.Store.Account(ctx, t, account)
	if err != nil {
		return nil, err
	}
	binding := "none"
	switch {
	case a.Exempt:
		binding = "exempt"
	case a.Bound != "":
		binding = "policy"
	}
	return &adminapi.AccountPolicy{Binding: adminapi.PseudonymizationBindingKind(binding), Policy: a.Bound,
		Applies: adminapi.PseudonymizationAppliedPolicy{Source: adminapi.PseudonymizationPolicySource(a.Source), Policy: a.Applies}}, nil
}
