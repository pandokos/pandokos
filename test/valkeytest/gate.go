// Package valkeytest gives tests a connection to the test Valkey, a key prefix of their own, and a
// fault-injecting proxy, and decides whether a test that needs Valkey runs, fails or is skipped.
package valkeytest

// Names of the environment variables that configure the test Valkey (sprint 8.1, section 7), written
// by test/valkey/up.sh into local/testvalkey/env.
const (
	EnvAddr              = "PANDOKOS_TEST_VALKEY_ADDR"
	EnvCAFile            = "PANDOKOS_TEST_VALKEY_CA_FILE"
	EnvUser              = "PANDOKOS_TEST_VALKEY_USER"
	EnvPasswordFile      = "PANDOKOS_TEST_VALKEY_PASSWORD_FILE"
	EnvAdminPasswordFile = "PANDOKOS_TEST_VALKEY_ADMIN_PASSWORD_FILE"
	// EnvNoValkey opts out of the tests that need Valkey, outside CI.
	EnvNoValkey = "PANDOKOS_TEST_NO_VALKEY"
)

type action int

const (
	run action = iota
	skip
	fail
)

// gate decides what a test that needs Valkey does: the decision table of test/dbtest (T-119), with the
// message of this resource. value is the value of PANDOKOS_TEST_VALKEY_ADDR, optOut the value of
// PANDOKOS_TEST_NO_VALKEY, ci the value of CI.
func gate(value, optOut, ci string) (action, string) {
	const name, optOutName = EnvAddr, EnvNoValkey
	inCI := ci != "" && ci != "false"
	switch {
	case optOut != "" && inCI:
		return fail, optOutName + " is set, but Valkey tests cannot be skipped in CI"
	case value != "":
		return run, ""
	case optOut != "":
		return skip, name + " is not set and " + optOutName + " is set: skipped"
	default:
		return fail, name + ` is not set: this test needs Valkey. Run "make valkey-up" and "make test", ` +
			"or set " + optOutName + "=1 to skip these tests locally (refused in CI)"
	}
}
