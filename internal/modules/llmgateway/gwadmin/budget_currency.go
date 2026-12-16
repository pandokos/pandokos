package gwadmin

import (
	"context"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// budgetScope is the scope of a cost rule: a nil ProviderID is every model, a nil ModelID is every model of
// the provider. TenantCurrencies is, for a ceiling of one tenant, its active and pending currency, resolved.
type budgetScope struct {
	ProviderID, ModelID *string
	TenantCurrencies    []string
}

// tenantBudgetCurrencies is the set of a tenant's own rule: the currencies of the catalogue's prices and of
// the tenant's own price lists that can be in force for the scope, for the models the tenant can be given.
// It runs in the session of the tenant and is called only from the handlers of its rules, inside the session
// (T-R52); they refuse with refuseCurrency.
func tenantBudgetCurrencies(ctx context.Context, q *queries.Queries, s budgetScope) ([]string, error) {
	return q.ListBudgetCurrenciesForTenantScope(ctx, queries.ListBudgetCurrenciesForTenantScopeParams{ProviderID: s.ProviderID, ModelID: s.ModelID})
}

// refuseCurrency is nil when currency is in set; its two messages are those of sprint 5.3.
func refuseCurrency(set []string, currency string) error {
	for _, c := range set {
		if c == currency {
			return nil
		}
	}
	if len(set) == 0 {
		return admin.Invalid("currency", "no model of this scope has a price")
	}
	return admin.Invalid("currency", "must be a currency the prices of this scope use: "+strings.Join(set, ", "))
}
