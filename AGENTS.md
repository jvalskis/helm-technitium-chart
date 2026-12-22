# helm-technitium-chart

This repository contains the Helm chart for Technitium DNS Server on Kubernetes.
Use working branches and keep changes scoped to the task.

## Checks

Run the relevant checks from the repository root:

```bash
helm lint technitium --values technitium/ci/required-values.yaml
helm unittest technitium
python3 -B -m unittest discover -s technitium/tests -p 'managed_*_test.py'
helm template technitium-test-release technitium --values technitium/ci/cluster-managed.yaml > /tmp/technitium-rendered.yaml
helm package technitium --destination /tmp
gitleaks detect --source . --redact --no-banner --config .gitleaks.toml
```

The Helm unit tests require the `helm-unittest` plugin. CI pins its version and
checksum in `action-test.yaml`. The install smoke test creates a one-member native cluster in disposable kind
and checks initialization, primary routing and UDP/TCP DNS answers. Chart tests and secret scanning cover pull requests to any branch,
including drafts and stacked changes. Release publishing calls the chart tests
before uploading packages.

## Deployment model

All DNS members run in one StatefulSet, including a one-member native cluster
when cluster.secondaries is zero. Keep member/Service/PVC identities stable and
retain the initialization, expansion and primary-observer safeguards. Required
site inputs are cluster.domain and cluster.podNetworks; native APIs require HTTPS.

Run the kind smoke step from action-test.yaml against a disposable cluster.
It uses the synthetic cluster-managed.yaml fixture with secondaries=0 and
executes tests/integration/smoke.py inside the observer. Broader lifecycle CI
coverage remains separate from this install check.

## Releases

Run the **Prepare Release** workflow from the branch to release (normally
`main`). Enter a new chart `version`; leave `app_version` blank for chart-only
changes, or set it deliberately when upgrading Technitium DNS Server. The
workflow creates or updates a `prepare-release-v<version>` pull request against
the selected branch.

Preparation requires a repository secret named `RELEASE_TOKEN`, with contents
and pull-request write access to this repository, so the resulting PR runs CI.
Use the same token setup as the Mealie chart repository.

Merge the preparation PR after its checks pass. From the merged commit, create
and push a `v<version>` tag. The **Release** workflow checks the tag against
`technitium/Chart.yaml`, runs chart tests, and publishes the same package to GHCR
and the GitHub Release. Use a new version for every release.

The StatefulSet-only change requires chart 2.0.0. Apply that version through
Prepare Release after merging; do not change appVersion for this refactoring.
