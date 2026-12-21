# Technitium DNS Server Helm Chart 🌐

> ☸️ This Helm chart simplifies the deployment of **Technitium DNS Server** on Kubernetes. Technitium is an open-source authoritative as well as recursive DNS server that is designed to be self-hosted and privacy-focused.

## 🚀 Quick Start

To install the chart with the release name `technitium` from the Helm repository on GitHub Pages:

```bash
helm install technitium ./technitium \
  --set config.dnsDomain="dns-server" \
  --namespace technitium --create-namespace
```

Published chart releases use the repository's GitHub Pages and OCI endpoints:

```bash
helm repo add technitium https://jvalskis.github.io/helm-technitium-chart
helm install technitium technitium/technitium --namespace technitium --create-namespace

# Or install a published version directly from OCI:
helm install technitium oci://ghcr.io/jvalskis/charts/technitium --version <version> \
  --namespace technitium --create-namespace
```

## ⚙️ Configuration

The following table lists the configurable parameters of the Technitium chart and their default values.

### Configuration Parameters

| Parameter | Description | Default | Required |
|:----------|:------------|:--------|:--------:|
| **Image Settings** | | | |
| image.repository | Container image repository. | `technitium/dns-server` | No |
| image.tag | Container image tag (falls back to the chart `appVersion`). | `.Chart.AppVersion` | No |
| image.pullPolicy | Kubernetes image pull policy. | `IfNotPresent` | No |
| **Core DNS Configuration** | | | |
| config.dnsDomain | Primary DNS domain the server identifies as. | `"dns-server"` | **YES** |
| config.adminPassword | Plain-text admin password (leave empty to auto-generate). | `""` | No |
| config.existingSecret | Use a pre-created administrator Secret and skip generating one. | `""` | No |
| config.passwordKey | Password key in `config.existingSecret`. | `password` | No |
| config.webServiceLocalAddresses | Comma-separated bind addresses for the web UI. | `""` | No |
| config.webServiceEnableHttps | Enables HTTPS for the web UI and cluster API. | `false` | If `cluster.enabled` |
| config.webServiceUseSelfSignedCert | Generates a self-signed cert for the UI when HTTPS is enabled. | `false` | No |
| config.webServiceTlsCertificatePath | Web/API PKCS#12 certificate path. With a managed server Secret, set a dedicated nested path such as `/peer-tls/server/keystore.p12`; the chart mounts the Secret at that path. | `/etc/dns/tls/cert.pfx` | No |
| config.webServiceTlsCertificatePassword | Password for the `.pfx` certificate. | `""` | No |
| config.webServiceHttpToTlsRedirect | Forces HTTP → HTTPS redirects for the UI. | `false` | No |
| config.optionalProtocolDnsOverHttp | Enables the DNS-over-HTTP helper protocol (port 8053). | `false` | No |
| config.recursionDeniedNetworks | Comma-separated CIDRs denied for recursion. | `""` | No |
| config.recursionAllowedNetworks | Comma-separated CIDRs allowed for recursion. | `""` | No |
| config.allowTxtBlockingReport | Respond with TXT records explaining blocked domains. | `false` | No |
| config.blockListUrls | Comma-separated block-list URLs. | `""` | No |
| config.preferIpv6 | Prefer IPv6 addresses when resolving names. | `""` | No |
| config.recursion | Recursion behavior: `Allow`, `Deny`, `AllowOnlyForPrivateNetworks`, `UseSpecifiedNetworks`. | `""` | No |
| config.recursionAcl | Comma-separated ACL rules controlling recursion. Example: `"allow 192.168.1.0/24, deny 0.0.0.0/0"`. | `""` | No |
| config.enableBlocking | Enables the domain blocking feature. | `""` | No |
| config.forwarders | Comma-separated upstream forwarder addresses. Example: `"1.1.1.1, 8.8.8.8"`. | `""` | No |
| config.forwarderProtocol | Protocol for upstream forwarders: `Udp`, `Tcp`, `Tls`, `Https`, `HttpsJson`. | `""` | No |
| config.logLocalTime | Log entries stamped with local server time instead of UTC. | `""` | No |
| **Ports & Services** | | | |
| ports.webHttp | HTTP port for the Web UI. | `5380` | No |
| ports.webHttps | HTTPS port for the Web UI. | `53443` | No |
| ports.doq.enabled | Enable DNS-over-QUIC (UDP/853). | `false` | No |
| ports.dot.enabled | Enable DNS-over-TLS (TCP/853). | `false` | No |
| ports.doh3.enabled | Enable DNS-over-HTTPS (UDP/443, HTTP/3). | `false` | No |
| ports.doh.enabled | Enable DNS-over-HTTPS (TCP/443, HTTP/1.1 or 2). | `false` | No |
| ports.dohHttpProxy.enabled | Enable DNS-over-HTTP proxy (TCP/80). | `false` | No |
| ports.dohProxy.enabled | Enable DNS-over-HTTP proxy (TCP/8053). | `false` | No |
| ports.dhcp.enabled | Enable DHCP server (UDP/67). | `false` | No |
| **Platform Services** | | | |
| serviceAccount.create | Create a dedicated ServiceAccount. | `true` | No |
| ingress.enabled | Enable ingress to `-web`, which selects the observed primary in a cluster. | `false` | No |
| ingress.className | IngressClass name (e.g. `"nginx"`, `"traefik"`). | `""` | No |
| ingress.annotations | Annotations to add to the ingress resource. | `{}` | No |
| service.labels | Extra labels on both Services (e.g. `lb-pool: aws` for a Cilium LB-IPAM `serviceSelector`). Chart-managed keys cannot be overridden. | `{}` | No |
| service.web.type | Service type for the web console Service. | `ClusterIP` | No |
| service.web.labels | Extra labels on the web Service only, merged over `service.labels`. | `{}` | No |
| service.web.annotations | Annotations on the web Service. | `{}` | No |
| service.dns.type | Service type for the DNS Service. | `LoadBalancer` | No |
| service.dns.labels | Extra labels on the DNS Service only, merged over `service.labels`. | `{}` | No |
| service.dns.annotations | Annotations on the DNS Service. | `{}` | No |
| service.dns.externalTrafficPolicy | Set to `Local` to preserve client source IPs. | `""` | No |
| **Workload** | | | |
| resources | Resource requests and limits for the container. | `{}` | No |
| automountServiceAccountToken | Mount each DNS member's ServiceAccount token (`true` or `false`); unset leaves the Kubernetes default. Does not affect cluster hooks or the observer. | `null` | No |
| enableServiceLinks | Inject environment variables for Services into each DNS member (`true` or `false`); unset leaves the Kubernetes default. | `null` | No |
| dnsPolicy | DNS policy for each DNS member, such as `None` with `dnsConfig`; unset leaves the Kubernetes default. Does not affect cluster hooks or the observer. | `null` | No |
| dnsConfig | Native DNS configuration for each DNS member (`nameservers`, `searches`, `options`); empty means unset. Does not affect cluster hooks or the observer. | `{}` | No |
| affinity | Native Kubernetes affinity rules for each DNS member. Supports Helm templates; does not apply to cluster hooks or the observer. | `{}` | No |
| securityContext | Security context for the container. | `{}` | No |
| **Persistence** | | | |
| persistence.enabled | Create/mount a PVC for `/etc/dns`. Set `false` to use an `emptyDir`: everything in `/etc/dns` is lost when the pod is replaced (see Running without persistence). | `true` | No |
| persistence.emptyDir.sizeLimit | Size limit for the `emptyDir` used when `persistence.enabled` is `false`. | unset | No |
| persistence.size | Size of the persistent volume claim. | `2Gi` | No |
| persistence.storageClass | StorageClass for the PVC (empty = cluster default). | `""` | No |
| persistence.accessModes | List of access modes for the PVC. | `[ReadWriteOnce]` | No |
| persistence.existingClaim | Use a pre-existing PVC instead of creating one (the chart then creates no PVC). | `""` | No |
| **Clustering** | | | |
| cluster.enabled | Deploy cluster members in one StatefulSet. | `false` | No |
| cluster.domain | Cluster DNS zone. | `""` | If `cluster.enabled` |
| cluster.initialize | Permit cluster creation on the first install only. | `false` | For a fresh cluster |
| cluster.secondaries | Additional members; total Pods = 1 + secondaries. | `0` | No |
| cluster.podNetworks | Pod CIDRs allowed for zone transfer and NOTIFY; list or comma-separated string. | `[]` | If `cluster.enabled` |
| cluster.bootstrapHttp | Temporary HTTP access to ordinal zero when migrating HTTP-only source data. | `false` | No |
| cluster.tls.verify | Validate peer API certificates against member DNS names. | `true` | No |
| cluster.tls.caSecretName / caConfigMapName | Existing PEM CA bundle; choose one source. | `""` | No |
| cluster.tls.caKey | Data key for the CA bundle. | `ca.crt` | No |
| cluster.tls.serverCertificate | PKCS#12 Secret and optional password Secret; see [clustering](docs/managed-clustering.md). | Disabled | No |
| cluster.adminUsername | Administrator username for cluster hooks. | `admin` | No |
| cluster.primaryNodeTotp | Short-lived TOTP for hook login and joins. | `""` | No |
| cluster.roleObserver | Observer credentials, polling interval and container resources; see [values.yaml](technitium/values.yaml). | Admin Secret, 10s polling | No |
| cluster.jobImage | Python image for hooks and the primary observer. | `python:3.12-alpine` | No |
| **Zone Bootstrap** | | | |
| bootstrap.enabled | Create the listed zones on every pod start if they are missing. | `true` | No |
| bootstrap.zones | Forward zones: a name, or `{name, type}` (type defaults to `Primary`). | `[]` | No |
| bootstrap.reverseZones | Reverse zones: IPv4 CIDRs (expanded at the next octet boundary) or explicit `.arpa` names. | `[]` | No |
| bootstrap.image.repository | Image for the bootstrap sidecar (must include `curl`, non-root). | `curlimages/curl` | No |
| bootstrap.image.tag | Tag for the bootstrap sidecar image. | `"8.10.1"` | No |
| bootstrap.resources | Resources for the bootstrap sidecar. | 5m/8Mi requests, 100m/32Mi limits | No |

> **Note:** If `ports.dhcp.enabled` is set to `true`, the pod may require `hostNetwork: true` or specific CNI configurations to broadcast DHCP discovery packets correctly.

### Pod DNS and ServiceAccount settings

These settings apply to DNS members in both standalone and clustered installs.
To resolve through the DNS server itself:

```yaml
dnsPolicy: None
dnsConfig:
  nameservers:
    - 127.0.0.1
```

`dnsPolicy: None` requires at least one `dnsConfig.nameservers` entry. The DNS
server must be able to start and resolve using its configured forwarders before
this loopback resolver is useful. Check that setup in your environment; this
chart setting alone does not establish that recursion works or prevent DNS
dependency cycles. You can also set native `dnsConfig.searches` and
`dnsConfig.options` when needed.

Cluster hooks and the observer use their own DNS and ServiceAccount settings.

## 💾 Running without persistence

`persistence.enabled: false` is a supported mode, not only a test setting. When external-dns owns your records, it writes them back on its next sync, so the PVC is optional. The pod mounts an `emptyDir` at `/etc/dns`, and every time the pod is replaced Technitium starts as a blank server. The chart puts back what external-dns needs before it can write:

- **Admin login.** On a blank start Technitium sets the `admin` password from the chart's `<release>-technitium-admin` Secret. That Secret keeps its value across upgrades, so the same password works after every restart.
- **Zones.** The `bootstrap` sidecar creates every zone in `bootstrap.zones` and `bootstrap.reverseZones` that doesn't exist yet, then idles. It runs on every pod start, leaves existing zones alone, and logs each zone as created or already there (`kubectl logs <pod> -c bootstrap`). An API error exits non-zero, so the sidecar restarts and the failure shows up in the logs and the restart count.

Point the external-dns webhook at the admin password, not an API token. Tokens created in the web UI live in `/etc/dns` and are gone after a restart. Technitium's `DNS_SERVER_AUTH_STATIC_SESSIONS` is also skipped on a blank start: it only loads once an `auth.config` already exists.

```yaml
# Webhook sidecar env (external-dns-technitium-webhook)
- name: TECHNITIUM_USER
  value: admin
- name: TECHNITIUM_PASSWORD
  valueFrom:
    secretKeyRef:
      name: <release>-technitium-admin
      key: password
```

Example values for a home-lab network where external-dns manages `local.therabbithole.com` and PTR records for `10.110.0.0/19`:

```yaml
persistence:
  enabled: false
  emptyDir:
    sizeLimit: 64Mi

bootstrap:
  zones:
    - local.therabbithole.com
  reverseZones:
    - 10.110.0.0/19   # becomes 0.110.10.in-addr.arpa through 31.110.10.in-addr.arpa
```

What does **not** come back after a restart, because external-dns doesn't manage it:

- Zones and records created by hand, unless they are listed under `bootstrap`. Records in bootstrap zones return only when external-dns writes them.
- Settings changed in the web UI: forwarders, blocklists, recursion, logging, users, groups, API tokens and DNS apps. Set what the chart exposes through `config.*` (`forwarders`, `blockListUrls`, `recursion`, and so on); those are applied on every start.
- Query logs, dashboard stats and the cache.

**Clustering requires persistence.** Membership and zone data survive Pod replacement on each member's retained PVC.

## 🔖 Versioning & Releases

The chart `appVersion` tracks the [Technitium DNS Server](https://github.com/TechnitiumSoftware/DnsServer) release it deploys, and the chart `version` follows semantic versioning for chart changes.

**Release cadence:** every upstream Technitium release gets a matching chart release. When Technitium publishes a new version, bump `appVersion` in `technitium/Chart.yaml` to it, bump the chart `version`, and publish a chart release so the Helm repository offers an installable version per upstream release. Chart-only changes (template fixes, new values) ship as their own chart `version` bump without an `appVersion` change.

## 🔐 Security & Admin Password

By default, this chart generates a random 16-character administrative password if `config.adminPassword` is left empty in your `values.yaml`. To use a Secret managed outside this Helm release:

```yaml
config:
  existingSecret: technitium-admin
  passwordKey: password
```

When configured, it takes precedence over `config.adminPassword`.

To retrieve your generated password after deployment, run:

```bash
kubectl get secret my-dns-admin -n technitium -o jsonpath="{.data.password}" | base64 --decode; echo
```

## 🧩 Clustering

`cluster.enabled: true` deploys all members in one StatefulSet, with stable peer
Services and retained per-member PVCs. Helm hooks initialize and expand the
cluster; the observer routes `-web` to the current primary. `-dns` serves queries
across ready members. Promotion remains an operator action. See
[clustering](docs/managed-clustering.md) for configuration and operations.

### Spread members across Kubernetes nodes

Set workload `affinity` to require a separate node for each member:

```yaml
affinity:
  podAntiAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      - topologyKey: kubernetes.io/hostname
        labelSelector:
          matchLabels:
            app.kubernetes.io/instance: '{{ .Release.Name }}'
            app.kubernetes.io/component: cluster-member
```

Required anti-affinity needs one eligible Kubernetes node per member. Use
preferred anti-affinity to allow co-location. Hooks and the observer do not
inherit workload affinity.

### NetworkPolicy

`cluster.podNetworks` permits zone transfer and NOTIFY from those Pod CIDRs.
Restrict DNS and API access with a CNI-enforced NetworkPolicy on shared clusters.

## 🌐 Ingress

To enable the Web UI via an Ingress controller (like Traefik), update your `values.yaml`:

```yaml
ingress:
  enabled: true
  hosts:
    - host: dns.your-domain.com
      paths:
        - path: /
          pathType: Prefix
 ```

## 🤝 Acknowledgments

### The Technitium Team

A huge thank you to the [Technitium](https://technitium.com/) team for building such a robust, high-performance, and feature-rich open-source DNS server. This Helm chart is a community-driven project intended to make running their excellent software easier on Kubernetes.

### Personal Thanks

Building and maintaining open-source tools takes time and focus. I want to give a special thanks to **my wife, my daughter, and my son**. Your support and patience allow me the space to be a "geek" and contribute back to the community. You are my greatest motivation\!

## ⚖️ Disclaimers & Licensing

### Not an Official Product

**I am not the author of Technitium.** This repository contains only the **Helm Chart** used to deploy the software. I am not affiliated with Technitium Software in any official capacity. For issues related to the DNS server software itself, please refer to the [official Technitium GitHub repository](https://github.com/TechnitiumSoftware/DnsServer).

### No Liability

This Helm chart is provided "as is", without warranty of any kind, express or implied, including but not limited to the warranties of merchantability, fitness for a particular purpose, and non-infringement.

In no event shall the authors or copyright holders be liable for any claim, damages, or other liability, whether in an action of contract, tort, or otherwise, arising from, out of, or in connection with the software or the use or other dealings in the software. **Use at your own risk.**

### License

This Helm chart is released under the [MIT License](https://opensource.org/licenses/MIT). Technitium DNS Server itself is released under its own respective license (GPLv3).
