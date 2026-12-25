package pseudonymization

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// The values of the vault are read with their own limit on silence, not with that of the client.
func TestValuesSilenceLimit(t *testing.T) {
	const client = 200 * time.Millisecond
	run := func(t *testing.T, own time.Duration, values http.HandlerFunc) error {
		t.Helper()
		old := valuesIdleLimit
		valuesIdleLimit = own
		defer func() { valuesIdleLimit = old }()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.HasSuffix(r.URL.Path, "/values/export"):
				_, _ = io.ReadAll(r.Body) // so that the server sees a client that gives up
				values(w, r)
			case strings.HasSuffix(r.URL.Path, "/audit-head"):
				_, _ = io.WriteString(w, `{"seq":0,"hash":"","anchor_seq":0,"anchor_hash":""}`)
			case strings.HasSuffix(r.URL.Path, "/audit-events/export"), strings.HasSuffix(r.URL.Path, "/usage-records/export"):
			case strings.HasSuffix(r.URL.Path, "/scopes"):
				_, _ = io.WriteString(w, `{"items":[{"name":"s"}]}`)
			default:
				_, _ = io.WriteString(w, `{"items":[]}`)
			}
		}))
		defer srv.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c := &adminapi.Client{BaseURL: srv.URL, HTTP: srv.Client(), Key: func() string { return "k" }, StreamIdle: client}
		_, err := tenantexport.Write(ctx, c, "t", filepath.Join(t.TempDir(), "export"), tenantexport.Options{
			Kinds: append(slices.Clone(tenantexport.Kinds), exportKinds...), With: []string{vaultOption}})
		return err
	}
	line := func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, "{}\n")
		w.(http.Flusher).Flush()
	}
	t.Run("a silence longer than the client's", func(t *testing.T) {
		if err := run(t, 30*time.Second, func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(2 * client)
			line(w)
			time.Sleep(2 * client)
			line(w)
		}); err != nil {
			t.Error(err)
		}
	})
	t.Run("silent past its own", func(t *testing.T) {
		err := run(t, 3*client, func(w http.ResponseWriter, r *http.Request) {
			line(w)
			<-r.Context().Done()
		})
		if err == nil || !strings.Contains(err.Error(), "nothing was received for 600ms") {
			t.Errorf("err: %v", err)
		}
	})
	t.Run("cut", func(t *testing.T) {
		err := run(t, 30*time.Second, func(w http.ResponseWriter, _ *http.Request) {
			line(w)
			panic(http.ErrAbortHandler)
		})
		if !errors.Is(err, adminapi.ErrStreamCut) {
			t.Errorf("err: %v", err)
		}
	})
}
