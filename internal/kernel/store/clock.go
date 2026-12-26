package store

import (
	"context"
	"errors"
	"time"
)

// ErrClockDiffers says that the clock of the database and the clock of the process are too far apart.
var ErrClockDiffers = errors.New("store: the clock of the database and the clock of the process differ by more than a day")

// maxClockDifference is what CheckClock lets pass. The jobs that ask count in months.
const maxClockDifference = 24 * time.Hour

// CheckClock compares the clock of the database with now, the clock of the process (nil is time.Now), and returns
// ErrClockDiffers when they are more than a day apart, in either direction: one of the two is wrong and nothing
// here can tell which. A job that removes for good what is old by the database's clock asks first.
func (db *DB) CheckClock(ctx context.Context, now func() time.Time) error {
	if now == nil {
		now = time.Now
	}
	var at time.Time
	if err := db.Platform(ctx, func(ctx context.Context, tx Tx) error {
		return tx.QueryRow(ctx, "SELECT pg_catalog.clock_timestamp()").Scan(&at)
	}); err != nil {
		return err
	}
	if now().Sub(at).Abs() > maxClockDifference {
		return ErrClockDiffers
	}
	return nil
}
