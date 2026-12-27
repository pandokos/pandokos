# Pandokos chart

Helm chart of Pandokos: the gateway, administration and worker processes (or one process with every role),
the migration job, the Services, optional Ingress objects, network policies and budgets. The chart creates no
Secret: every secret is a reference to a Secret you created.

The guide is [docs/operations/kubernetes.md](https://github.com/pandokos/pandokos/blob/main/docs/operations/kubernetes.md); every value is
commented in `values.yaml`. In the repository, `ci/` holds values files that render a complete release.

The chart has the version of the release of Pandokos that it runs. It is published at
`oci://ghcr.io/pandokos/charts/pandokos`, signed, with its digest on the release page; how to verify it is in the
[container guide](https://github.com/pandokos/pandokos/blob/main/docs/operations/container.md#verifying-a-release).

The names and the meaning of the values, the names of the objects and the selectors are stable within 1.x:
[what 1.x keeps stable](https://github.com/pandokos/pandokos/blob/main/docs/reference/stability.md).

The chart sets `config.security.strict_secret_files` to `true`: a process does not start when users other than the owner and
the group of a secret file can access it. The Secrets that the chart mounts have mode `0440`; give one that you mount with
`extraVolumes` `defaultMode: 0440`, or set the key to `false`.

The chart does not set how long usage and audit rows are kept: the default of 24 months applies. To keep everything, set
`config.retention.usage_months` and `config.retention.audit_months` to `0`.

Brokered calls through connections (`config.credential-broker.call.enabled`,
[connections guide](https://github.com/pandokos/pandokos/blob/main/docs/operations/connections.md#10-calling-through-a-connection)) leave from the gateway
pods, so the egress of the gateway role must allow every destination, the private networks included: the internet rule
opens port 443 outside the private ranges only, and anything else goes in `networkPolicy.egress.extra.gateway`.

The recognizer of personal data (`recognizer.enabled`, off by default) is a sidecar of the pods that serve the
gateway or the administration API (`gateway` and `admin`, or `single`; never the `worker`), reached on the loopback
address: it adds no flow that leaves the pod, so the network policies are the same. It needs 600 MiB of memory and,
by default, requests 1 CPU in each of those pods: with topology `split` the `admin` pods too, because the direct API
of pseudonymization runs there. A recognizer elsewhere is
`config.pseudonymization.recognizer` with an `https` address and a client certificate mounted with `extraVolumes`;
it is allowed for in `networkPolicy.egress.extra`.

With the sidecar, `config.pseudonymization.recognizer.address` is refused: the chart sets it. With topology `split`,
`model_digest` and `request_timeout` of the same section are given to the containers beside the sidecar as environment variables
and left out of the file that every role reads; its other keys are refused there. See the
[recognizer guide](https://github.com/pandokos/pandokos/blob/main/docs/operations/recognizer.md).

The sidecar has no readiness probe, so a recognizer that loads or is slow never takes the gateway out of service. A
pod is still not ready while one of its containers is stopped: if the recognizer is killed, for example for memory, the
pod leaves the service until Kubernetes has started it again.
