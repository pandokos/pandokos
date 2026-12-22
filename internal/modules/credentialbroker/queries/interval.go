// Package queries holds the statements of the module. This file is written by hand: the value of an interval
// parameter, so that only this package names the database driver.
package queries

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Interval is d as the parameter of a statement.
func Interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}
