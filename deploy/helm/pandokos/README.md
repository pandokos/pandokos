# Pandokos chart

Helm chart of Pandokos: the gateway, administration and worker processes (or one process with every role),
the migration job, the Services, optional Ingress objects, network policies and budgets. The chart creates no
Secret: every secret is a reference to a Secret you created.

The guide is [docs/operations/kubernetes.md](../../../docs/operations/kubernetes.md); every value is
commented in `values.yaml`, and `ci/` holds values files that render a complete release.
