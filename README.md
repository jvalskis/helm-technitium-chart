# Technitium DNS Server Helm Chart

A community Helm chart for [Technitium DNS Server](https://github.com/TechnitiumSoftware/DnsServer)
on Kubernetes, running a native cluster from one Helm release.

Originally created by Shane ([Bugs5382](https://github.com/Bugs5382)) in
[Bugs5382/helm-technitium-chart](https://github.com/Bugs5382/helm-technitium-chart).

## Install

Configure the cluster domain, Pod CIDRs, HTTPS certificates and trust using the
[clustering guide](docs/managed-clustering.md#configure). Each member requires
persistent storage.

```bash
helm install technitium oci://ghcr.io/jvalskis/helm-technitium-chart/technitium \
  --namespace technitium --create-namespace --values my-values.yaml \
  --set cluster.initialize=true --wait
```

Keep `cluster.initialize: false` in saved values; enable it only for the first
install. Use `--version <chart-version>` to pin a
[published release](https://github.com/jvalskis/helm-technitium-chart/releases).

`cluster.secondaries: 0` runs a one-member native cluster in a StatefulSet.
Increase it to add members. Every member has stable peer Services and a retained
PVC. The observer routes management and DNS updates to the current primary;
DNS queries can use all ready members. Primary promotion remains an operator
action.

## Configuration and operation

- [Administrator access](docs/configuration.md#administrator-access)
- [Configuration reference and examples](docs/configuration.md)
- [Default values](technitium/values.yaml)
- [Initialization, expansion, updates and recovery](docs/managed-clustering.md)
- [Upgrade an existing native 1.x cluster](CHANGELOG.md#upgrade-from-1x)
