package admin

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestFailDeadlock is that a transaction the database ended to resolve a deadlock is answered 503 unavailable, which
// the caller may repeat, and leaves a line with its SQLSTATE and nothing of the message.
func TestFailDeadlock(t *testing.T) {
	t.Parallel()
	const canary = "synthetic-canary"
	db := dbtest.NewMigrated(t).Open(t, store.RoleAdmin)
	err := db.Platform(context.Background(), func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `DO $$ BEGIN RAISE EXCEPTION 'deadlock detected' USING ERRCODE = 'deadlock_detected', DETAIL = '`+canary+`'; END $$`)
		return err
	})
	if err == nil {
		t.Fatal("no error")
	}
	var buf bytes.Buffer
	s := &server{Base: &Base{log: slog.New(slog.NewJSONHandler(&buf, nil))}}
	w := httptest.NewRecorder()
	s.fail(w, httptest.NewRequest("POST", "/x", nil), nil, err)
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"unavailable"`) {
		t.Errorf("%d %s, want 503 unavailable", w.Code, w.Body)
	}
	if !strings.Contains(buf.String(), `"sqlstate":"40P01"`) || strings.Contains(buf.String()+w.Body.String(), canary) {
		t.Errorf("log %s", buf.String())
	}
}
