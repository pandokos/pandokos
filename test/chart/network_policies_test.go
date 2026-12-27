//go:build chart

package chart

import (
	"slices"
	"testing"
)

// ports lists the ports of the rules of a network policy section ("ingress" or "egress"), 0 for a rule without
// ports.
func rulePorts(rule any) []int {
	var out []int
	for _, p := range list(rule, "ports") {
		n, _ := num(p, "port")
		out = append(out, n)
	}
	return out
}

// TestNetworkPolicies is T-1272 (section 5.10): the table of ingress and egress per component, nothing reaches a
// port that is not listed, empty "from" lists allow nobody, and networkPolicy.enabled false renders none.
func TestNetworkPolicies(t *testing.T) {
	t.Parallel()
	peers := []string{
		"networkPolicy.inferenceFrom[0].namespaceSelector.matchLabels.team=edge",
		"networkPolicy.adminFrom[0].namespaceSelector.matchLabels.team=ops",
		"networkPolicy.metricsFrom[0].namespaceSelector.matchLabels.team=monitoring",
	}
	t.Run("one per component and one for the job", func(t *testing.T) {
		objs := Render(t, "split.yaml", peers...)
		for _, n := range []string{"pandokos-gateway", "pandokos-admin", "pandokos-worker", "pandokos-migrate"} {
			np := find(t, objs, "NetworkPolicy", n)
			types := list(np.Doc, "spec", "policyTypes")
			if !slices.Contains(types, any("Ingress")) || !slices.Contains(types, any("Egress")) {
				t.Errorf("%s: policyTypes %v, want Ingress and Egress", n, types)
			}
		}
		if n := len(of(objs, "NetworkPolicy")); n != 4 {
			t.Errorf("%d policies, want 4: %s", n, describe(of(objs, "NetworkPolicy")))
		}
		if n := len(of(Render(t, "single.yaml", peers...), "NetworkPolicy")); n != 2 {
			t.Errorf("%d policies for single, want 2 (the pods and the job)", n)
		}
	})

	t.Run("ingress", func(t *testing.T) {
		objs := Render(t, "split.yaml", peers...)
		allowed := map[string][]int{"pandokos-gateway": {8080, 8082}, "pandokos-admin": {8081, 8082}, "pandokos-worker": {8082}}
		for name, want := range allowed {
			np := find(t, objs, "NetworkPolicy", name)
			var got []int
			for _, r := range list(np.Doc, "spec", "ingress") {
				if len(list(r, "from")) == 0 {
					t.Errorf("%s: an ingress rule with no peers allows everybody: %v", name, r)
				}
				got = append(got, rulePorts(r)...)
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s: ingress ports %v, want %v", name, got, want)
			}
		}
		job := find(t, objs, "NetworkPolicy", "pandokos-migrate")
		if n := len(list(job.Doc, "spec", "ingress")); n != 0 {
			t.Errorf("the job's policy has %d ingress rules, want none", n)
		}
	})

	t.Run("empty from lists allow nobody", func(t *testing.T) {
		objs := Render(t, "split.yaml")
		for _, name := range []string{"pandokos-gateway", "pandokos-admin", "pandokos-worker"} {
			np := find(t, objs, "NetworkPolicy", name)
			if n := len(list(np.Doc, "spec", "ingress")); n != 0 {
				t.Errorf("%s: %d ingress rules with no peers given, want none", name, n)
			}
		}
	})

	t.Run("egress", func(t *testing.T) {
		objs := Render(t, "split.yaml", append(peers,
			"networkPolicy.egress.database[0].to[0].ipBlock.cidr=10.1.0.0/16", "networkPolicy.egress.database[0].ports[0]=5432",
			"networkPolicy.egress.counterStore[0].to[0].ipBlock.cidr=10.2.0.0/16", "networkPolicy.egress.counterStore[0].ports[0]=6379")...)
		dnsPorts := func(np Object) bool {
			for _, r := range list(np.Doc, "spec", "egress") {
				if slices.Contains(rulePorts(r), 53) {
					return true
				}
			}
			return false
		}
		internet := func(np Object) (open bool, except []any) {
			for _, r := range list(np.Doc, "spec", "egress") {
				if slices.Contains(rulePorts(r), 443) {
					for _, to := range list(r, "to") {
						if str(to, "ipBlock", "cidr") == "0.0.0.0/0" {
							return true, list(to, "ipBlock", "except")
						}
					}
				}
			}
			return false, nil
		}
		for name, wantInternet := range map[string]bool{"pandokos-gateway": true, "pandokos-admin": true, "pandokos-worker": true, "pandokos-migrate": false} {
			np := find(t, objs, "NetworkPolicy", name)
			if !dnsPorts(np) {
				t.Errorf("%s: no egress to DNS", name)
			}
			open, except := internet(np)
			if open != wantInternet {
				t.Errorf("%s: egress to the internet on 443 is %v, want %v", name, open, wantInternet)
			}
			for _, private := range []any{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16"} {
				if open && !slices.Contains(except, private) {
					t.Errorf("%s: the internet rule excepts %v, want %v among them", name, except, private)
				}
			}
		}
		// Nothing reaches a port that is not listed: the ports of every egress rule are 53, 443, or given.
		for _, np := range of(objs, "NetworkPolicy") {
			for _, r := range list(np.Doc, "spec", "egress") {
				for _, p := range rulePorts(r) {
					if !slices.Contains([]int{53, 443, 5432, 6379}, p) {
						t.Errorf("%s: egress to port %d, which no value asked for", np.Name, p)
					}
				}
			}
		}
		// A destination in an excepted range is opened by a rule that names it, as the Kubernetes guide writes it.
		named := Render(t, "split.yaml", append(peers,
			"networkPolicy.egress.extra.gateway[0].to[0].ipBlock.cidr=100.64.10.0/24", "networkPolicy.egress.extra.gateway[0].ports[0]=443")...)
		if !slices.ContainsFunc(list(find(t, named, "NetworkPolicy", "pandokos-gateway").Doc, "spec", "egress"), func(r any) bool {
			return slices.Equal(rulePorts(r), []int{443}) && slices.ContainsFunc(list(r, "to"), func(to any) bool { return str(to, "ipBlock", "cidr") == "100.64.10.0/24" })
		}) {
			t.Error("pandokos-gateway: no egress on 443 to the network that extra.gateway names")
		}
		job := find(t, objs, "NetworkPolicy", "pandokos-migrate")
		for _, r := range list(job.Doc, "spec", "egress") {
			for _, p := range rulePorts(r) {
				if p != 53 && p != 5432 {
					t.Errorf("the job may reach port %d: DNS and the database only", p)
				}
			}
		}
		worker := find(t, objs, "NetworkPolicy", "pandokos-worker")
		var workerPorts []int
		for _, r := range list(worker.Doc, "spec", "egress") {
			workerPorts = append(workerPorts, rulePorts(r)...)
		}
		if !slices.Contains(workerPorts, 6379) {
			t.Errorf("the worker has no egress to the counter store: %v", workerPorts)
		}
		adminPorts := []int{}
		for _, r := range list(find(t, objs, "NetworkPolicy", "pandokos-admin").Doc, "spec", "egress") {
			adminPorts = append(adminPorts, rulePorts(r)...)
		}
		if slices.Contains(adminPorts, 6379) {
			t.Errorf("the admin process may reach the counter store: %v", adminPorts)
		}
	})

	t.Run("disabled", func(t *testing.T) {
		if n := len(of(Render(t, "split.yaml", "networkPolicy.enabled=false"), "NetworkPolicy")); n != 0 {
			t.Errorf("%d policies with networkPolicy.enabled false", n)
		}
		if n := len(of(Render(t, "no-policies.yaml"), "NetworkPolicy")); n != 0 {
			t.Errorf("%d policies with ci/no-policies.yaml", n)
		}
	})
}
