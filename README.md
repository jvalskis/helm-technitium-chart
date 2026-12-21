# Technitium DNS Server Helm Chart

A community Helm chart for [Technitium DNS Server](https://github.com/TechnitiumSoftware/DnsServer)
on Kubernetes, supporting standalone servers and native clustering.

Originally created by Shane ([Bugs5382](https://github.com/Bugs5382)) in
[Bugs5382/helm-technitium-chart](https://github.com/Bugs5382/helm-technitium-chart).
This continuation is maintained by [jvalskis](https://github.com/jvalskis).

## Install

```bash
helm install technitium oci://ghcr.io/jvalskis/helm-technitium-chart/technitium \
  --namespace technitium --create-namespace
```

Use `--version <chart-version>` to pin a [published release](https://github.com/jvalskis/helm-technitium-chart/releases),
and `--values my-values.yaml` to supply overrides.

The default install runs one Deployment with persistent storage, a LoadBalancer
DNS Service and a ClusterIP management Service. See
[administrator access](docs/configuration.md#administrator-access) for credentials
and UI access.

## Clustering

Native clustering uses one StatefulSet with stable peer Services and retained
storage per member. Helm hooks initialize and expand the cluster; the observer
routes management and DNS updates to the current primary. DNS queries can use
all ready members. Promotion remains an operator action.

Clustering requires HTTPS, persistent storage, a cluster domain and Pod CIDRs.
Follow the [clustering guide](docs/managed-clustering.md) for setup, first-install
initialization, expansion and recovery.

## Configuration

- [Configuration reference and examples](docs/configuration.md)
- [Default values](technitium/values.yaml)
