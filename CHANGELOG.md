# Changelog

Compatibility and upgrade notes for chart releases. Routine features and
fixes are listed in [GitHub Releases](https://github.com/jvalskis/helm-technitium-chart/releases).

## Unreleased

Cluster hooks now use the Go agent image. Remove `cluster.jobImage` from saved
values; use `cluster.hookImage` for hook image overrides. Its default tag follows
the chart version. Observer image overrides remain in `cluster.roleObserver.image`.
Upgrade with `--reset-values` and the edited values file to avoid retaining the
removed key.

## v2.0.0 - 2026-12-22

All installations use a native StatefulSet cluster, including one-member
clusters with `cluster.secondaries: 0`. Standalone Deployments, zone-bootstrap
sidecars, ephemeral data storage and HTTP migration support are removed.

### Upgrade from 1.x

Existing native clusters retain their workload, member, Service and PVC names
when release naming and `cluster.domain` are unchanged.

Remove these obsolete values before upgrading:

- `cluster.enabled` and `cluster.bootstrapHttp`.
- `config.dnsDomain`.
- `updateStrategy` and the entire `bootstrap` map.
- `persistence.enabled`, `persistence.existingClaim` and `persistence.emptyDir`.

Remove the keys entirely, including disabled bootstrap configuration and
`enabled: true` settings. Supply the edited values with `--reset-values` so Helm
does not retain removed settings. For the README's release and namespace:

```bash
helm upgrade technitium oci://ghcr.io/jvalskis/helm-technitium-chart/technitium \
  --namespace technitium --version 2.0.0 \
  --reset-values --values my-values.yaml --wait
```

This release does not convert Deployment installs or copy/adopt their data.
Cluster initialization still requires explicit first-install authorization;
upgrading an uninitialized server does not initialize it.
