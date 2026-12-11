//go:build !contract

package repo

// contractModule is what the repository tests of the contract read from a module of the binary's list.
type contractModule struct {
	Name, Package    string
	Tables           []string
	PermissionOwners []string
}

// The names this stand-in gives are empty: every test that reads them is skipped until part C1 (the
// module list) and part C4 (the owners of the operations). Part C1 deletes this file and removes the tag
// of contract_modules_test.go.
func contractModules() []contractModule           { return nil }
func contractPermissionOwners() map[string]string { return nil }
func contractOperationOwners() map[string]string  { return nil }
