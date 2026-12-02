//go:build chart

package chart

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestServiceMonitor is T-1277: off by default; on, it scrapes the health port with the scrape token's Secret,
// at the interval and with the labels of the values.
func TestServiceMonitor(t *testing.T) {
	t.Parallel()
	t.Run("off by default", func(t *testing.T) {
		if n := len(of(Render(t, "split.yaml"), "ServiceMonitor")); n != 0 {
			t.Errorf("%d ServiceMonitor objects by default", n)
		}
	})
	t.Run("on", func(t *testing.T) {
		objs := Render(t, "ingress.yaml", "telemetry.serviceMonitor.interval=45s")
		sm := find(t, objs, "ServiceMonitor", "pandokos")
		if str(sm.Doc, "apiVersion") != "monitoring.coreos.com/v1" {
			t.Errorf("apiVersion %q", str(sm.Doc, "apiVersion"))
		}
		ep := at(sm.Doc, "spec", "endpoints", 0)
		if p := at(ep, "port"); p != "health" && p != 8082 {
			t.Errorf("the endpoint scrapes %v, want the health port", p)
		}
		if str(ep, "path") != "/metrics" {
			t.Errorf("path %q, want /metrics", str(ep, "path"))
		}
		if str(ep, "interval") != "45s" {
			t.Errorf("interval %q, want 45s", str(ep, "interval"))
		}
		if str(ep, "bearerTokenSecret", "name") != "pandokos-scrape" || str(ep, "bearerTokenSecret", "key") != "token" {
			t.Errorf("bearerTokenSecret %v, want the Secret pandokos-scrape, key token", at(ep, "bearerTokenSecret"))
		}
		if str(sm.Doc, "metadata", "labels", "release") != "prometheus" {
			t.Errorf("the labels of the values are not on the object: %v", at(sm.Doc, "metadata", "labels"))
		}
		if len(of(objs, "Secret")) != 0 {
			t.Error("the chart rendered a Secret for the token")
		}
	})
	t.Run("on without a token Secret fails", func(t *testing.T) {
		if err := RenderErr(t, "split.yaml", "telemetry.serviceMonitor.enabled=true", "telemetry.scrapeToken.secret="); err == nil {
			t.Fatal("no error")
		}
	})
}

// TestScrapeTokenTurnsOnTheMetricsHandler: a scrape token without telemetry.metrics.prometheus leaves /metrics of
// the health listener answering 404, so the chart sets the key for the pods that get the token (not the
// migration job's configuration); a value of the user's own wins.
func TestScrapeTokenTurnsOnTheMetricsHandler(t *testing.T) {
	t.Parallel()
	prom := func(objs []Object, cm string) any {
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(str(find(t, objs, "ConfigMap", cm).Doc, "data", "config.yaml")), &doc); err != nil {
			t.Fatal(err)
		}
		return at(doc, "telemetry", "metrics", "prometheus")
	}
	t.Run("with the token", func(t *testing.T) {
		objs := Render(t, "split.yaml")
		if got := prom(objs, "pandokos-config"); got != true {
			t.Errorf("telemetry.metrics.prometheus = %v, want true", got)
		}
		if got := prom(objs, "pandokos-migrate-config"); got != nil {
			t.Errorf("the migration job's configuration sets telemetry.metrics.prometheus = %v", got)
		}
	})
	t.Run("without the token", func(t *testing.T) {
		if got := prom(Render(t, "split.yaml", "telemetry.scrapeToken.secret="), "pandokos-config"); got != nil {
			t.Errorf("telemetry.metrics.prometheus = %v without a token, want unset", got)
		}
	})
	t.Run("the user's value wins", func(t *testing.T) {
		if got := prom(Render(t, "split.yaml", "config.telemetry.metrics.prometheus=false"), "pandokos-config"); got != false {
			t.Errorf("telemetry.metrics.prometheus = %v, want the user's false", got)
		}
	})
}
