# Configuration

Pass overrides with `--values my-values.yaml` on Helm commands. Annotated
values are in [values.yaml](../technitium/values.yaml). Tables below also
describe effective defaults supplied by the templates.

- [Parameter reference](#parameter-reference)
- [Administrator access](#administrator-access)
- [Running without persistence](#running-without-persistence)
- [Pod DNS and placement](#pod-dns-and-placement)
- [Ingress example](#ingress-example)
- [Cluster operations](managed-clustering.md)

## Parameter reference

### Image and naming

| Value | Default | Description |
| --- | --- | --- |
| `image.repository` | `technitium/dns-server` | Technitium DNS Server image repository. |
| `image.tag` | Chart `appVersion` | Server image tag. An unset or empty tag uses the chart appVersion. |
| `image.pullPolicy` | `IfNotPresent` | Image pull policy. |
| `nameOverride` | Unset | Override the chart-name portion of resource names. |
| `fullnameOverride` | Unset | Override the derived resource-name prefix. Keep names stable for existing clusters. |

### DNS server settings

Empty strings mean that the corresponding environment variable is omitted;
they are not explicit false values. For pass-through settings such as
`config.enableBlocking`, use the string `"false"` to send an explicit false
value; YAML `false` is omitted by the template. Use YAML booleans for
`config.webServiceEnableHttps` and `config.webServiceUseSelfSignedCert`, which
control HTTPS configuration in the chart.

| Value | Default | Description |
| --- | --- | --- |
| `config.dnsDomain` | `dns-server` | Nonempty server identity. Cluster members instead use their Pod name plus cluster.domain. |
| `config.adminPassword` | `""` | Initial chart-managed Secret password; an existing chart Secret is reused on upgrade. |
| `config.existingSecret` | `""` | Existing administrator Secret in the release namespace; skips chart Secret creation. |
| `config.passwordKey` | `password` | Password data key in config.existingSecret. Chart-generated Secrets always use password. |
| `config.webServiceLocalAddresses` | `""` | Comma-separated web-service bind addresses passed to the server. |
| `config.webServiceEnableHttps` | `""` | Use boolean true to expose/configure HTTPS. Required for clustering. |
| `config.webServiceUseSelfSignedCert` | `""` | Use boolean true to request a generated self-signed certificate. Incompatible with cluster.tls.serverCertificate.secretName. |
| `config.webServiceTlsCertificatePath` | `/etc/dns/tls/cert.pfx` | Server PKCS#12 path. With an existing cluster certificate Secret, choose a dedicated nested path such as /peer-tls/server/keystore.p12. |
| `config.webServiceTlsCertificatePassword` | `""` | PKCS#12 password. Cluster members can instead reference a password Secret. |
| `config.webServiceHttpToTlsRedirect` | `""` | HTTP-to-HTTPS redirect setting passed to the server. |
| `config.optionalProtocolDnsOverHttp` | `""` | Optional DNS-over-HTTP setting passed to the server. |
| `config.preferIpv6` | `""` | IPv6 preference passed to the server. |
| `config.recursion` | `""` | Recursion policy passed to the server. |
| `config.recursionAcl` | `""` | Recursion network ACL in the format accepted by Technitium. |
| `config.recursionDeniedNetworks` | `""` | Denied recursion networks passed to the server. |
| `config.recursionAllowedNetworks` | `""` | Allowed recursion networks passed to the server. |
| `config.enableBlocking` | `""` | Blocking setting passed to the server. |
| `config.allowTxtBlockingReport` | `""` | TXT blocking-report setting passed to the server. |
| `config.blockListUrls` | `""` | Block-list URLs passed to the server. |
| `config.forwarders` | `""` | Upstream forwarder addresses passed to the server. |
| `config.forwarderProtocol` | `""` | Forwarder transport passed to the server. |
| `config.logLocalTime` | `""` | Local-time logging setting passed to the server. |

### Ports and Services

Protocol port switches expose Kubernetes ports. Configure the corresponding
protocols and certificates in Technitium as well; opening a Service port does
not itself enable the server protocol. DHCP broadcasts may need additional CNI
or host-network configuration beyond this chart's port setting.

| Value | Default | Description |
| --- | --- | --- |
| `ports.webHttp` | `5380` | HTTP management port. |
| `ports.webHttps` | `53443` | HTTPS management port, exposed when config.webServiceEnableHttps is enabled. |
| `ports.doq.enabled` | `false` | Expose DNS-over-QUIC on UDP/853. |
| `ports.dot.enabled` | `false` | Expose DNS-over-TLS on TCP/853. |
| `ports.doh3.enabled` | `false` | Expose HTTP/3 DNS-over-HTTPS on UDP/443. |
| `ports.doh.enabled` | `false` | Expose DNS-over-HTTPS on TCP/443. |
| `ports.dohHttpProxy.enabled` | `false` | Expose the HTTP proxy port on TCP/80. |
| `ports.dohProxy.enabled` | `false` | Expose the DNS-over-HTTP proxy port on TCP/8053. |
| `ports.dhcp.enabled` | `false` | Expose DHCP on UDP/67; requires suitable network and security configuration. |
| `service.labels` | `{}` | Additional labels on both shared Services; chart-managed keys cannot be overridden. |
| `service.web.type` | `ClusterIP` | Management Service type; clustering routes this Service to the observed primary. |
| `service.web.labels` | `{}` | Management Service labels, merged over service.labels. |
| `service.web.annotations` | `{}` | Management Service annotations. |
| `service.dns.type` | `LoadBalancer` | Client DNS Service type; clustering selects all ready members. |
| `service.dns.labels` | `{}` | DNS Service labels, merged over service.labels. |
| `service.dns.annotations` | `{}` | DNS Service annotations. |
| `service.dns.externalTrafficPolicy` | `""` | Optional Kubernetes external traffic policy, when supported by the Service type. |

### Ingress

| Value | Default | Description |
| --- | --- | --- |
| `ingress.enabled` | `false` | Create an Ingress targeting the management Service. |
| `ingress.className` | `""` | IngressClass name. |
| `ingress.annotations` | `{}` | Ingress annotations. |
| `ingress.hosts` | One `technitium.example.local` host: `/`, `Prefix`, port `5380` | Host/path rules. Each path supports path, pathType and port. |
| `ingress.tls` | `[]` | Ingress TLS hosts and Secret references; separate from Technitium peer TLS. |

### Workload and ServiceAccount

These workload overrides apply to standalone DNS Pods and StatefulSet members.
Cluster hooks and the primary observer have their own DNS, security and
ServiceAccount settings. Helm merges maps with defaults: `{}` does not clear a
preset security context; use `null` to omit that context if needed.

| Value | Default | Description |
| --- | --- | --- |
| `updateStrategy.type` | `Recreate` | Standalone Deployment strategy; Recreate is enforced. Clustering always uses StatefulSet RollingUpdate. |
| `resources` | `{}` | DNS container resource requests and limits. |
| `automountServiceAccountToken` | `null` | Optional DNS-member Pod token mounting; null leaves Kubernetes defaults. |
| `enableServiceLinks` | `null` | Optional DNS-member Service environment injection; null leaves Kubernetes defaults. |
| `dnsPolicy` | `null` | Optional DNS-member Pod DNS policy. |
| `dnsConfig` | `{}` | DNS-member nameservers, searches and options. |
| `affinity` | `{}` | Native DNS-member affinity rules, evaluated as Helm templates. |
| `podSecurityContext` | [Non-root preset in values.yaml](../technitium/values.yaml) | DNS-member Pod context: UID/GID/fsGroup 1000, RuntimeDefault seccomp and port-53 sysctl. |
| `securityContext` | [Container preset in values.yaml](../technitium/values.yaml) | DNS container context: non-root UID 1000, no privilege escalation, drop ALL and add NET_BIND_SERVICE; writable root filesystem. |
| `serviceAccount.create` | `true` | Create the DNS workload ServiceAccount. |
| `serviceAccount.name` | `""` | Use this ServiceAccount name; otherwise derive one, or use default when creation is disabled. |
| `serviceAccount.annotations` | `{}` | Annotations on the chart-created ServiceAccount. |

### Storage

`persistence` is `{}` in the values file. The defaults below are effective
template defaults. Standalone installs create `<fullname>-config-pvc` unless an
existing claim is supplied. Clustering uses a retained claim per StatefulSet
member and rejects both `persistence.enabled: false` and `existingClaim`.

| Value | Default | Description |
| --- | --- | --- |
| `persistence.enabled` | `true` | Use persistent storage. Boolean false selects emptyDir for standalone installs. |
| `persistence.size` | `2Gi` | Requested PVC size. |
| `persistence.storageClass` | Unset; Kubernetes default StorageClass | StorageClass for new claims; empty or absent leaves storageClassName unset. |
| `persistence.accessModes` | `[ReadWriteOnce]` | Requested PVC access modes. |
| `persistence.existingClaim` | Unset | Use an existing PVC instead of creating one; standalone only. |
| `persistence.emptyDir.sizeLimit` | Unset | Optional emptyDir limit when persistence.enabled is false. |

### Zone bootstrap

The sidecar creates missing zones once per Pod start and then idles. Existing
zones are left unchanged. Bootstrap zone lists cannot be used with clustering;
enroll replicated zones in the Technitium cluster catalog instead.

| Value | Default | Description |
| --- | --- | --- |
| `bootstrap.enabled` | `true` | Allow the standalone zone-bootstrap sidecar when at least one zone is listed. |
| `bootstrap.zones` | `[]` | Zones to create: a name or {name, type}; type defaults to Primary. |
| `bootstrap.reverseZones` | `[]` | IPv4 CIDRs expanded at the next octet boundary, or explicit .arpa zone names; use explicit ip6.arpa names for IPv6. |
| `bootstrap.image.repository` | `curlimages/curl` | Bootstrap image, with curl and a non-root user. |
| `bootstrap.image.tag` | `8.10.1` | Bootstrap image tag. |
| `bootstrap.image.pullPolicy` | `IfNotPresent` | Bootstrap image pull policy. |
| `bootstrap.resources` | `5m/8Mi` requests; `100m/32Mi` limits | Bootstrap sidecar requests and limits. |

### Clustering

Enabling clustering also requires HTTPS, persistent storage and a nonempty
cluster domain. Member Service addresses must be IPv4. Primary promotion is
manual: the observer updates routing but does not elect or promote a member.
Follow [managed clustering](managed-clustering.md) for initial installation,
expansion, TLS, updates and recovery. Cluster installs/upgrades require Helm
hooks; a render-only deployment is insufficient.

| Value | Default | Description |
| --- | --- | --- |
| `cluster.enabled` | `false` | Use one StatefulSet, stable peer Services, lifecycle hooks and the primary observer. |
| `cluster.domain` | `""` | Shared cluster DNS zone; required when clustering is enabled. |
| `cluster.podNetworks` | `[]` | Pod CIDRs as a list or comma-separated string; required for cluster transfer/NOTIFY settings. |
| `cluster.initialize` | `false` | Permit fresh-cluster creation on the first install only; keep false in saved values. |
| `cluster.secondaries` | `0` | Additional members: 0 through 9, so total members are 1 through 10. |
| `cluster.bootstrapHttp` | `false` | Explicit temporary HTTP access to ordinal zero for migration; see the operations guide. |
| `cluster.adminUsername` | `admin` | API username for cluster hooks, observer fallback and the standalone bootstrap sidecar. |
| `cluster.primaryNodeTotp` | `""` | Short-lived TOTP for hook login/joins when required. |
| `cluster.tls.verify` | `true` | Validate managed API TLS certificates against member DNS names. |
| `cluster.tls.caSecretName` | `""` | Existing PEM CA-bundle Secret; mutually exclusive with caConfigMapName. |
| `cluster.tls.caConfigMapName` | `""` | Existing PEM CA-bundle ConfigMap; mutually exclusive with caSecretName. |
| `cluster.tls.caKey` | `ca.crt` | CA-bundle data key in the selected Secret or ConfigMap. |
| `cluster.tls.serverCertificate.secretName` | `""` | Existing PKCS#12 server-certificate Secret; requires a dedicated config.webServiceTlsCertificatePath. |
| `cluster.tls.serverCertificate.key` | `keystore.p12` | PKCS#12 data key in the server Secret. |
| `cluster.tls.serverCertificate.passwordSecretName` | `""` | Optional certificate-password Secret; cannot be combined with a literal certificate password. |
| `cluster.tls.serverCertificate.passwordKey` | `password` | Password data key in that Secret. |
| `cluster.roleObserver.pollSeconds` | `10` | Primary observation interval; integer from 5 through 300 seconds. |
| `cluster.roleObserver.secretName` | `""` | Observer credential Secret; empty reuses the administrator Secret. |
| `cluster.roleObserver.passwordKey` | `""` | Observer password key; empty reuses the administrator password key. |
| `cluster.roleObserver.username` | `""` | Observer username; empty uses cluster.adminUsername. |
| `cluster.roleObserver.tokenKey` | `""` | Optional bearer-token key in roleObserver.secretName; replaces password login. |
| `cluster.roleObserver.resources` | `10m/32Mi` requests; `100m/128Mi` limits | Observer requests and limits, independent of DNS container resources. |
| `cluster.jobImage.repository` | `python` | Image for Python hooks and the observer. |
| `cluster.jobImage.tag` | `3.12-alpine` | Python hook/observer image tag. |
| `cluster.jobImage.pullPolicy` | `IfNotPresent` | Hook/observer image pull policy. |

## Administrator access

Unless `config.existingSecret` is set, the chart creates `<fullname>-admin` with
a `password` key. It reuses that Secret on upgrades; when creating it, it uses
`config.adminPassword` or generates a random 16-character value.

For the README's release name `technitium`, namespace `technitium` and default
naming, retrieve the generated password with:

```bash
kubectl --namespace technitium get secret technitium-admin -o jsonpath='{.data.password}' | base64 --decode
```

The default management Service is `ClusterIP`. For the default HTTP setup:

```bash
kubectl --namespace technitium port-forward svc/technitium-web 5380:5380
```

Open `http://127.0.0.1:5380` and log in as `admin`. With clustering, the shared
management Service targets the observed primary and has no backend until one
is identified; see the [operations guide](managed-clustering.md).

To supply credentials externally, create the Secret in the release namespace
before installing, then configure its name and key:

```yaml
config:
  existingSecret: dns-admin-credentials
  passwordKey: password
```

Use that Secret/key instead of the generated-password command above. Keep the
Secret credentials aligned with any existing Technitium server credentials.

## Running without persistence

This mode is supported for standalone installs. Pod replacement discards all
contents of `/etc/dns`, including server settings, users, API tokens and zone
data. Creating zones does not restore their records; an external source must
restore the records and any other required state.

For example, create a missing primary zone and an IPv4 reverse zone at startup:

```yaml
persistence:
  enabled: false
  emptyDir:
    sizeLimit: 64Mi
bootstrap:
  zones:
    - home.example.com
  reverseZones:
    - 192.0.2.0/24
```

The reverse zone is `2.0.192.in-addr.arpa`. Bootstrap leaves existing zones alone
and does not continuously reconcile them. No sidecar is rendered when both zone
lists are empty. This mode cannot be combined with clustering.

## Pod DNS and placement

To make DNS-member Pods resolve through the server inside the same Pod:

```yaml
dnsPolicy: None
dnsConfig:
  nameservers:
    - 127.0.0.1
```

Kubernetes requires nameservers with `dnsPolicy: None`. The DNS server must be
able to start with its configured forwarders; a loopback resolver alone does
not establish that bootstrap resolution works. Hooks and the observer keep
their own DNS settings.

For clustered members, require placement on separate Kubernetes nodes:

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

Combine that override with the cluster values in the operations guide. Required
anti-affinity needs one eligible node per member. Preferred anti-affinity can
allow co-location. Workload affinity does not apply to hooks or the observer.

## Ingress example

Ingress targets the management Service, including its observed-primary routing
when clustering is enabled:

```yaml
ingress:
  enabled: true
  className: traefik
  hosts:
    - host: dns-admin.example.com
      paths:
        - path: /
          pathType: Prefix
          port: 5380
```

Set each path's `port` to the management Service port you intend to use. Omitted
path ports default to `5380`; omitted path types default to
`ImplementationSpecific`. Ingress TLS is configured separately from the DNS
server's HTTPS and peer certificates.

The chart does not create NetworkPolicy resources. Configure any CNI-enforced
DNS and API access restrictions separately; `cluster.podNetworks` configures
Technitium zone-transfer and NOTIFY permissions rather than Kubernetes policy.
