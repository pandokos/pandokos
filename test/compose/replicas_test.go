//go:build compose

package compose

// The Compose reference with three replicas behind each load balancer (sprint 8.1, T-1207 to T-1213),
// against deploy/compose/replicas and a built image (PANDOKOS_TEST_IMAGE). CI only, like the rest of
// this package. Scaffolding: the cases are written in part B, and run once part D2 has made the files.
//
// The cases, for each of HAProxy and Traefik:
//
//	T-1207 TestReplicasReference   setup.sh, up, three replicas healthy, a call through the load balancer,
//	                               hardened containers, Valkey with TLS and the ACL user, loopback ports
//	T-1208 .. T-1213               the requirements of the load balancer's contract (section 5.16)
var replicasCases = []string{"T-1207", "T-1208", "T-1209", "T-1210", "T-1211", "T-1212", "T-1213"}
