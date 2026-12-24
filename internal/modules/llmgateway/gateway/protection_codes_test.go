package gateway_test

import "github.com/pandokos/pandokos/internal/modules/llmgateway/family"

// codesNotRaisedYet are the codes of a protected call. The gateway declares its port and does not call it yet, so
// no request can raise them: the change that connects the step gives each a scenario in the two sweeps of the
// error contract and removes this list.
var codesNotRaisedYet = []family.ErrorCode{
	family.CodeScopeRequired, family.CodeContentNotProtectable, family.CodeProtectionLimit,
	family.CodeProtectionUnavailable, family.CodeRestorationFailed,
}
