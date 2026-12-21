# helm-technitium-chart

This repository contains the Helm chart for Technitium DNS Server on Kubernetes.
Use working branches and keep changes scoped to the task.

## Checks

Run the relevant checks from the repository root:

```bash
helm lint technitium
helm unittest technitium
python3 -B -m unittest discover -s technitium/tests -p 'managed_*_test.py'
helm template technitium-test-release technitium --values technitium/ci/cluster-managed.yaml > /tmp/technitium-rendered.yaml
helm package technitium --destination /tmp
gitleaks detect --source . --redact --no-banner --config .gitleaks.toml
```

The Helm unit tests require the `helm-unittest` plugin. CI pins its version and
checksum in `action-test.yaml`. The install smoke test runs on a disposable kind
cluster. Chart tests and secret scanning cover pull requests to any branch,
including drafts and stacked changes. Release publishing calls the chart tests
before uploading packages.