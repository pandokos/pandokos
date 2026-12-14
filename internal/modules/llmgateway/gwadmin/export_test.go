package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// SetMaxLimitRules lowers the number of limit rules a tenant may have and returns the function that
// restores it (T-675 creates rules under concurrency against a bound of a few).
func SetMaxLimitRules(n int) (restore func()) {
	old := maxLimitRules
	maxLimitRules = n
	return func() { maxLimitRules = old }
}

// SetAfterTenantPriceInsert sets the seam that fails a transaction after a tenant price version and its
// rates are inserted (T-751) and returns the function that clears it.
func SetAfterTenantPriceInsert(f func() error) (restore func()) {
	old := afterTenantPriceInsert
	afterTenantPriceInsert = f
	return func() { afterTenantPriceInsert = old }
}

// SetAfterActiveCurrencySet sets the seam that fails a transaction after the active currency of the
// tenant is written (T-751) and returns the function that clears it.
func SetAfterActiveCurrencySet(f func() error) (restore func()) {
	old := afterActiveCurrencySet
	afterActiveCurrencySet = f
	return func() { afterActiveCurrencySet = old }
}

// SetMaxTenantPriceVersions lowers the number of price versions a tenant may have and returns the
// function that restores it (T-749).
func SetMaxTenantPriceVersions(n int) (restore func()) {
	old := maxTenantPriceVersions
	maxTenantPriceVersions = n
	return func() { maxTenantPriceVersions = old }
}

// SetAfterRuleDeletion sets the seam that fails a transaction after the rules of a subject are
// deleted (T-714) and returns the function that clears it. The seam is the kit's (admin.AfterRuleDeletion):
// the kernel's platform-issuer delete and the gateway's hook both read it.
func SetAfterRuleDeletion(f func() error) (restore func()) {
	old := admin.AfterRuleDeletion
	admin.AfterRuleDeletion = f
	return func() { admin.AfterRuleDeletion = old }
}

// ListCredentials calls the handler of listCredentials as the router does, with the context the test gives it.
func (h *Handlers) ListCredentials(ctx context.Context, in adminapi.ListCredentialsInput) (*adminapi.CredentialList, error) {
	return h.s.ListCredentials(ctx, in)
}
