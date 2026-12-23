package dbtest

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

// StoredBytes are the spellings of every value of the bytea columns of the tables that hold a row: the bytes as
// they are, in hexadecimal digits with and without the prefix of the server's text form, and in the two base64
// alphabets. A test searches an output for each of them.
func (d *Database) StoredBytes(tb testing.TB, tables ...string) (out []string) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	super := d.Super(tb)
	for _, table := range tables {
		var columns []string
		if err := super.QueryRow(ctx, `SELECT coalesce(array_agg(column_name::text), '{}') FROM information_schema.columns
			WHERE table_schema = 'pandokos' AND table_name = $1 AND data_type = 'bytea'`, table).Scan(&columns); err != nil {
			tb.Fatal(err)
		}
		for _, column := range columns {
			rows, err := super.Query(ctx, `SELECT `+column+` FROM pandokos."`+table+`" WHERE `+column+` IS NOT NULL`)
			if err != nil {
				tb.Fatal(err)
			}
			for rows.Next() {
				var v []byte
				if err := rows.Scan(&v); err != nil {
					tb.Fatal(err)
				}
				// A value of a few bytes is in any text by chance.
				if len(v) < 16 {
					continue
				}
				h := hex.EncodeToString(v)
				out = append(out, string(v), h, strings.ToUpper(h), `\x`+h,
					strings.TrimRight(base64.StdEncoding.EncodeToString(v), "="), strings.TrimRight(base64.URLEncoding.EncodeToString(v), "="))
			}
			if err := rows.Err(); err != nil {
				tb.Fatal(err)
			}
		}
	}
	return out
}
