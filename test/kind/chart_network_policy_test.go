//go:build kind

package kind

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var probes atomic.Int64

// reachable runs a throwaway pod of the image in the namespace and reports whether a TCP connection to
// host:port opens within three seconds.
func (s *site) reachable(namespace, image, host, port string) bool {
	s.t.Helper()
	name := fmt.Sprintf("probe-%d", probes.Add(1))
	// A new namespace has no default ServiceAccount for a moment, and a pod cannot be created without it.
	WaitFor(s.t, 30*time.Second, "the default ServiceAccount of "+namespace, func() bool {
		_, err := s.c.run("", "kubectl", "get", "serviceaccount", "default", "-n", namespace)
		return err == nil
	})
	// The image is the Alpine one of the database: busybox sh and nc, no bash.
	out := s.c.Kubectl("run", name, "-n", namespace, "--rm", "-i", "--restart=Never", "--quiet", "--image="+image, "--image-pull-policy=IfNotPresent",
		"--command", "--", "sh", "-c", "if nc -w 3 "+host+" "+port+" </dev/null >/dev/null 2>&1; then echo open; else echo closed; fi")
	return strings.Contains(out, "open") && !strings.Contains(out, "closed")
}

// TestChartNetworkPolicy is T-1282: from another namespace the admin port and the health port refuse and the
// inference port answers the ingress's namespace only. It runs when the cluster's CNI enforces policies, which a
// control establishes first (a deny-all policy on the database must make it unreachable from another
// namespace); else it is recorded as not run.
func TestChartNetworkPolicy(t *testing.T) {
	s := newSite(t)
	image := s.c.thirdParty(t, "test/db/latest/compose.yaml") // Alpine (sh, nc), already on the node
	s.c.Kubectl("create", "namespace", "outsider")
	s.c.Kubectl("create", "namespace", "other-ingress")

	// The control.
	s.c.KubectlStdin("apiVersion: networking.k8s.io/v1\nkind: NetworkPolicy\nmetadata: {name: control-deny}\nspec:\n  podSelector: {}\n  policyTypes: [Ingress]\n", "apply", "-n", s.ns, "-f", "-")
	enforced := !s.reachable("outsider", image, "postgres."+s.ns+".svc", "5432")
	s.c.Kubectl("delete", "networkpolicy", "control-deny", "-n", s.ns)
	if !enforced {
		t.Skip("not run: the cluster's CNI does not enforce NetworkPolicy (the control policy did not close the database)")
	}

	s.install(s.values("split", inferenceValues+`networkPolicy:
  enabled: true
  inferenceFrom:
    - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: traefik}}
  egress:
    database: [{to: [{ipBlock: {cidr: 10.0.0.0/8}}], ports: [5432]}]
    counterStore: [{to: [{ipBlock: {cidr: 10.0.0.0/8}}], ports: [6379]}]
`))
	adminHost := release + "-admin." + s.ns + ".svc"
	inferenceHost := release + "-inference." + s.ns + ".svc"
	pod := s.pods("app.kubernetes.io/component=gateway")[0]
	podIP := strings.TrimSpace(s.c.Kubectl("get", "pod", pod, "-n", s.ns, "-o", "jsonpath={.status.podIP}"))

	if s.reachable("outsider", image, adminHost, "8081") {
		t.Error("the admin port answers a pod of another namespace")
	}
	if s.reachable("outsider", image, podIP, "8082") {
		t.Error("the health port answers a pod of another namespace")
	}
	if s.reachable("outsider", image, inferenceHost, "8080") {
		t.Error("the inference port answers a namespace that is not the ingress's")
	}
	if !s.reachable("traefik", image, inferenceHost, "8080") {
		t.Error("the inference port refuses the ingress's namespace")
	}
}
