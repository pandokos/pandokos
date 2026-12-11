//go:build !contract

package repo

// contractOperationOwners maps each operation of adminapi.Operations to its owner. The operations carry no
// owner until part C4; this stand-in answers nothing, and every test that reads it is skipped until then.
// Part C4 deletes this file and removes the tag of contract_operations_test.go.
func contractOperationOwners() map[string]string { return nil }
