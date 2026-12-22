# Helm Technitium Chart

## v2.0.0 (unreleased)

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

## v0.6.1 - 2026-11-07

### What Changed

#### Bug Fixes

- fix(tracker): file an issue for new Technitium versions and open no PR @Bugs5382 (#74)

#### Changes

- fix(tracker): file an issue for new Technitium versions and open no PR @Bugs5382 (#74)

#### Dependency Updates

- chore(deps): bump Technitium DNS Server to 15.6.2 @Bugs5382 (#77)

### Extra

**Full Changelog**: https://github.com/Bugs5382/helm-technitium-chart/compare/v0.6.0...v0.6.1

## v0.6.0 - 2026-10-28

### What Changed

#### Features

- feat: expose DNS and service-account settings @jvalskis (#66)

### Extra

**Full Changelog**: https://github.com/Bugs5382/helm-technitium-chart/compare/v0.5.0...v0.6.0

## v0.5.0 - 2026-10-26

### What Changed

#### Features

- feat(cluster): support native Deployment affinity @jvalskis (#64)

### Extra

**Full Changelog**: https://github.com/Bugs5382/helm-technitium-chart/compare/v0.4.1...v0.5.0

## v0.4.1 - 2026-10-24

### What Changed

#### Bug Fixes

- fix(cluster): match primary service naming to the chart fullname @jvalskis (#62)

### Extra

**Full Changelog**: https://github.com/Bugs5382/helm-technitium-chart/compare/v0.4.0...v0.4.1

## v0.4.0 - 2026-10-08

### What Changed

#### Features

- feat(secrets): support externally managed admin secrets @jvalskis (#57)
- feat(publish): push the chart to ghcr.io as an OCI artifact on release @Bugs5382 (#55)

#### Dependency Updates

- chore(deps): bump Technitium DNS Server to 15.6.0 @Bugs5382 (#58)

### Extra

**Full Changelog**: https://github.com/Bugs5382/helm-technitium-chart/compare/v0.3.0...v0.4.0

## v0.3.0 - 2026-09-26

### What Changed

#### Features

- feat: register cluster nodes at stable ClusterIPs and allow pod networks @Bugs5382 (#48)
- feat: run without a PVC, with zone bootstrap on every start @Bugs5382 (#47)
- feat: add service labels passthrough to the Service templates @Bugs5382 (#40)
- feat: enforce Recreate update strategy (reject RollingUpdate) @Bugs5382 (#31)

#### Bug Fixes

- fix(ci-values): use hash license headers in the example values files @Bugs5382 (#45)
- fix(cluster-join): resolve pod IPs through EndpointSlices @Bugs5382 (#39)

#### Documentation

- docs(readme): apply the lite emoji treatment @Bugs5382 (#36)

#### Dependency Updates

- chore(deps): bump Technitium DNS Server to 15.5.1 @Bugs5382 (#46)

### Extra

**Full Changelog**: https://github.com/Bugs5382/helm-technitium-chart/compare/v0.2.0...v0.3.0

## v0.2.0 - 2026-06-13

### What Changed

#### Features

- feat: updates @Bugs5382 (#23)

### Extra

**Full Changelog**: https://github.com/Bugs5382/helm-technitium-chart/compare/v0.1.0...v0.2.0

## v0.1.0 - 2026-04-24

### What Changed

#### Features

- feat: added all env @Bugs5382 (#13)
- feat: helm chart creation @Bugs5382 (#2)

#### Bug Fixes

- fix: updated pvc vol mount @Bugs5382 (#11)

### Extra

**Full Changelog**: https://github.com/Bugs5382/helm-technitium-chart/compare/...v0.1.0
