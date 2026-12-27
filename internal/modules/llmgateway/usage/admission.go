package usage

import "errors"

// Why the ledger does not admit a request.
var (
	// ErrBufferFull: no request can be admitted now, whoever sends it.
	ErrBufferFull = errors.New("usage: no room for the record of a request")
	// ErrTenantShare: the tenant's own requests take all the room that one tenant can take. Others are admitted.
	ErrTenantShare = errors.New("usage: the tenant holds its share of the room for records")
)
