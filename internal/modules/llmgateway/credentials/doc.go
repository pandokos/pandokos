// Package credentials holds the provider credentials of a tenant: the Opener resolves, opens
// and caches the credential a call is made with, and the Validator presents a credential to its provider.
// It keeps no key: sealed values are opened by the vault of the kernel.
package credentials
