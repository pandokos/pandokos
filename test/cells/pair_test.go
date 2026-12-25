package cells

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// get sends a request for host through the edge.
func get(t *testing.T, p *Pair, host, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, p.Edge.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestPairRoutesByHost(t *testing.T) {
	p := NewPair(t)
	id := organization.ID{1}
	p.StartSilo(id)
	if p.Pool.DB.Name == p.Silo.DB.Name {
		t.Fatal("the cells share a database")
	}
	if p.Pool.DB.KEKFile(t) == p.Silo.DB.KEKFile(t) {
		t.Fatal("the cells share a key-encryption key")
	}
	if p.Pool.Valkey.Prefix() == p.Silo.Valkey.Prefix() {
		t.Fatal("the cells share a counter-store prefix")
	}
	if p.Pool.Provider != p.Silo.Provider {
		t.Fatal("the cells do not share the provider")
	}
	for _, host := range []string{PoolHost, SiloHost} {
		// A call with no credential reaches the inference listener of the cell and is refused there.
		req, _ := http.NewRequest(http.MethodPost, p.Edge.URL+"/openai/v1/chat/completions", strings.NewReader(`{}`))
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: inference status %d, want 401", host, resp.StatusCode)
		}
		// The administration listener answers too.
		if code, _ := get(t, p, host, "/v1/me"); code != http.StatusUnauthorized {
			t.Errorf("%s: administration status %d, want 401", host, code)
		}
	}
	if code, _ := get(t, p, "unknown.test", "/v1/me"); code != http.StatusBadGateway {
		t.Errorf("unknown host: status %d, want 502", code)
	}
	p.SetRoute("silo.test", p.Pool)
	if p.Route("silo.test") != p.Pool {
		t.Error("SetRoute did not change the route")
	}
}

func TestConfigFileAndTransferUser(t *testing.T) {
	p := NewPair(t)
	f := p.Silo.ConfigFile()
	if f == "" || f != p.Silo.ConfigFile() {
		t.Fatalf("ConfigFile %q is not stable", f)
	}
	if !strings.Contains(p.Silo.DirectAddress(), ":") {
		t.Errorf("DirectAddress %q", p.Silo.DirectAddress())
	}
	code, out, errs := p.Pool.Command(nil, "config", "check", "--config", p.Pool.ConfigFile())
	if code != 0 {
		t.Errorf("config check against the world's file: exit %d\n%s\n%s", code, out, errs)
	}
}
