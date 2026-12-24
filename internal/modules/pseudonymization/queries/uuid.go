package queries

import "github.com/jackc/pgx/v5/pgtype"

// UUID is an identifier as the statements take and give it. It is not a string, so that the statements of the module
// have no parameter of that type but the listed ones; only this package and the kernel's store name the driver.
type UUID = pgtype.UUID
