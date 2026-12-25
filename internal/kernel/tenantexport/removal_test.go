package tenantexport_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// TestTenantExportWithoutPlatformIssuers is T-2110 for the tenant export: no file and no kind of platform issuers,
// and a manifest that has the form the schema gives it. The lines of the files of a real export are validated
// against the schema by the suite of test/sdk.
func TestTenantExportWithoutPlatformIssuers(t *testing.T) {
	f := newFakeAPI(t)
	dir := filepath.Join(t.TempDir(), "export")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := tenantexport.Write(ctx, f.client(), tenantID, dir, tenantexport.Options{
		Now: func() time.Time { return fixedNow }, UsageFrom: fixedNow.AddDate(0, 0, -1), Kinds: allKinds(), PandokosVersion: "v1.0.0-test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "platform_issuers.ndjson")); err == nil {
		t.Error("platform_issuers.ndjson is written")
	}

	var schema struct {
		Required   []string `json:"required"`
		Properties struct {
			Files struct {
				Items struct {
					Required   []string       `json:"required"`
					Properties map[string]any `json:"properties"`
				} `json:"items"`
			} `json:"files"`
		} `json:"properties"`
		Defs map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(tenantexport.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	kinds, _ := schema.Properties.Files.Items.Properties["kind"].(map[string]any)
	enum, _ := kinds["enum"].([]any)
	if len(enum) == 0 || slices.Contains(enum, any("platform_issuer")) {
		t.Errorf("the kinds of the schema are %v", enum)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, m := range schema.Required {
		if _, ok := manifest[m]; !ok {
			t.Errorf("the manifest lacks %s", m)
		}
	}
	files, _ := manifest["files"].([]any)
	if len(files) == 0 {
		t.Fatal("the manifest lists no file")
	}
	for _, x := range files {
		file, _ := x.(map[string]any)
		name, _ := file["name"].(string)
		if strings.HasPrefix(name, "platform_issuers") || !slices.Contains(enum, file["kind"]) {
			t.Errorf("the manifest lists %s of the kind %v", name, file["kind"])
		}
		for _, m := range schema.Properties.Files.Items.Required {
			if _, ok := file[m]; !ok {
				t.Errorf("the entry of %s lacks %s", name, m)
			}
		}
	}
}
