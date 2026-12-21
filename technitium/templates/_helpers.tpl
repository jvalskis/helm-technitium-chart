{{/*
MIT License

Copyright (c) 2026 Shane & Contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
*/}}
{{/*
Expand the name of the chart.
*/}}
{{- define "technitium.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Effective administrator Secret name and password key. */}}
{{- define "technitium.adminSecretName" -}}
{{- $config := .Values.config | default dict -}}
{{- $existing := $config.existingSecret | default "" -}}
{{- if $existing -}}{{- $existing -}}{{- else -}}{{- printf "%s-admin" (include "technitium.fullname" .) -}}{{- end -}}
{{- end }}

{{- define "technitium.adminPasswordKey" -}}
{{- $config := .Values.config | default dict -}}
{{- $key := "password" -}}
{{- if $config.existingSecret -}}
{{- $key = required "config.passwordKey must not be empty when config.existingSecret is set" $config.passwordKey -}}
{{- if not (regexMatch "^[-._a-zA-Z0-9]+$" $key) -}}
{{- fail "config.passwordKey must contain only letters, numbers, dots, underscores, and hyphens" -}}
{{- end -}}
{{- end -}}
{{- $key -}}
{{- end }}

{{/*
Create a default fully qualified app name. Managed mode reserves room for
member resource suffixes and hashes long names to avoid collisions.
*/}}
{{- define "technitium.fullname" -}}
{{- $raw := "" -}}
{{- if .Values.fullnameOverride }}
{{- $raw = .Values.fullnameOverride -}}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- $raw = .Release.Name -}}
{{- else }}
{{- $raw = printf "%s-%s" .Release.Name $name -}}
{{- end }}
{{- end }}
{{- if and .Values.cluster.enabled (gt (len $raw) 44) -}}
{{- printf "%s-%s" ($raw | trunc 35 | trimSuffix "-") ($raw | sha256sum | trunc 8) -}}
{{- else -}}
{{- $raw | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{- define "technitium.managedValidate" -}}
{{- $m := .Values.cluster | default dict -}}
{{- if and (not $m.enabled) .Release.IsUpgrade -}}
{{- range (lookup "apps/v1" "StatefulSet" .Release.Namespace "").items -}}
{{- if eq (index (.metadata.labels | default dict) "app.kubernetes.io/instance") $.Release.Name -}}
{{- fail "managed clustering cannot be disabled while its StatefulSet exists; migrate members deliberately first" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if $m.enabled -}}
{{- if not .Values.config.webServiceEnableHttps -}}{{ fail "clustering requires config.webServiceEnableHttps=true" }}{{- end -}}
{{- $tls := $m.tls | default dict -}}
{{- if not (kindIs "map" $tls) -}}{{ fail "cluster.tls must be a map" }}{{- end -}}
{{- if and (hasKey $tls "verify") (not (kindIs "bool" $tls.verify)) -}}{{ fail "cluster.tls.verify must be a boolean" }}{{- end -}}
{{- if and $tls.caSecretName $tls.caConfigMapName -}}{{ fail "set only one of cluster.tls.caSecretName and caConfigMapName" }}{{- end -}}
{{- range $field := list "caSecretName" "caConfigMapName" -}}
{{- $value := get $tls $field -}}
{{- if and $value (not (regexMatch "^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$" (toString $value))) -}}{{ fail (printf "cluster.tls.%s must be a valid resource name" $field) }}{{- end -}}
{{- end -}}
{{- if or $tls.caSecretName $tls.caConfigMapName -}}
{{- if not (regexMatch "^[a-zA-Z0-9._-]+$" (toString ($tls.caKey | default "ca.crt"))) -}}{{ fail "cluster.tls.caKey must be a valid Secret key" }}{{- end -}}
{{- end -}}
{{- $cert := $tls.serverCertificate | default dict -}}
{{- if not (kindIs "map" $cert) -}}{{ fail "cluster.tls.serverCertificate must be a map" }}{{- end -}}
{{- range $field := list "secretName" "passwordSecretName" -}}
{{- $value := get $cert $field -}}
{{- if and $value (not (regexMatch "^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$" (toString $value))) -}}{{ fail (printf "cluster.tls.serverCertificate.%s must be a valid Secret name" $field) }}{{- end -}}
{{- end -}}
{{- if and $cert.passwordSecretName (not $cert.secretName) -}}{{ fail "serverCertificate.passwordSecretName requires serverCertificate.secretName" }}{{- end -}}
{{- if $cert.secretName -}}
{{- if .Values.config.webServiceUseSelfSignedCert -}}{{ fail "serverCertificate requires config.webServiceUseSelfSignedCert=false" }}{{- end -}}
{{- if not (regexMatch "^[a-zA-Z0-9._-]+$" (toString ($cert.key | default "keystore.p12"))) -}}{{ fail "serverCertificate.key must be a valid Secret key" }}{{- end -}}
{{- $_ := include "technitium.managedServerCertificateMount" . -}}
{{- if $cert.passwordSecretName -}}
{{- if .Values.config.webServiceTlsCertificatePassword -}}{{ fail "set only one of serverCertificate.passwordSecretName and config.webServiceTlsCertificatePassword" }}{{- end -}}
{{- if not (regexMatch "^[a-zA-Z0-9._-]+$" (toString ($cert.passwordKey | default "password"))) -}}{{ fail "serverCertificate.passwordKey must be a valid Secret key" }}{{- end -}}
{{- end -}}
{{- end -}}
{{- if and (hasKey $m "bootstrapHttp") (not (kindIs "bool" $m.bootstrapHttp)) -}}{{ fail "cluster.bootstrapHttp must be a boolean" }}{{- end -}}
{{- if and .Values.bootstrap.enabled (or .Values.bootstrap.zones .Values.bootstrap.reverseZones) -}}{{ fail "bootstrap zones are not supported in managed mode; enroll zones after the cluster is verified" }}{{- end -}}
{{- if ne (include "technitium.persistenceEnabled" .) "true" -}}{{ fail "cluster requires persistence.enabled=true" }}{{- end -}}
{{- if (.Values.persistence | default dict).existingClaim -}}{{ fail "cluster cannot use persistence.existingClaim; each StatefulSet member needs its own claim" }}{{- end -}}
{{- if not (regexMatch "^[0-9]$" (toString $m.secondaries)) -}}{{ fail "cluster.secondaries must be an integer from 0 to 9" }}{{- end -}}
{{- end -}}
{{- end -}}

{{- define "technitium.managedMemberName" -}}
{{- printf "%s-cluster" (include "technitium.fullname" .) -}}
{{- end -}}

{{- define "technitium.managedHookName" -}}
{{- printf "technitium-managed-%s-%s" (.Release.Name | trunc 24 | trimSuffix "-") (printf "%s/%s" .Release.Namespace .Release.Name | sha256sum | trunc 8) -}}
{{- end -}}

{{- define "technitium.managedTlsVerify" -}}
{{- $tls := .Values.cluster.tls | default dict -}}
{{- if hasKey $tls "verify" -}}{{ $tls.verify }}{{- else -}}true{{- end -}}
{{- end -}}

{{/* Mount two levels above the certificate so the final component is a regular
file after Secret projection. A flat projected file keeps its symlink timestamp
on renewal, while subPath mounts do not receive Secret updates at all. */}}
{{- define "technitium.managedServerCertificateMount" -}}
{{- $path := .Values.config.webServiceTlsCertificatePath -}}
{{- $error := "config.webServiceTlsCertificatePath must be an absolute file path with at least two directories (for example /peer-tls/server/keystore.p12)" -}}
{{- if not (kindIs "string" $path) -}}{{ fail $error }}{{- end -}}
{{- if or (not (hasPrefix "/" $path)) (hasSuffix "/" $path) (eq (last (splitList "/" $path)) ".") -}}{{ fail $error }}{{- end -}}
{{- if has ".." (splitList "/" $path) -}}{{ fail "config.webServiceTlsCertificatePath must not contain '..' components when projecting a Secret" }}{{- end -}}
{{- $mount := dir (dir $path) -}}
{{- if eq $mount "/" -}}{{ fail $error }}{{- end -}}
{{- if hasPrefix ".." (base (dir $path)) -}}{{ fail "config.webServiceTlsCertificatePath cannot project a directory beginning with '..' in a Secret volume" }}{{- end -}}
{{- $mount -}}
{{- end -}}

{{- define "technitium.managedTlsEnv" -}}
{{- $tls := .Values.cluster.tls | default dict -}}
- name: VERIFY_TLS
  value: {{ include "technitium.managedTlsVerify" . | quote }}
{{- if or $tls.caSecretName $tls.caConfigMapName }}
- name: CA_FILE
  value: /peer-ca/ca.crt
{{- end -}}
{{- end -}}

{{- define "technitium.managedCaMount" -}}
{{- $tls := .Values.cluster.tls | default dict -}}
{{- if or $tls.caSecretName $tls.caConfigMapName -}}
- name: managed-peer-ca
  mountPath: /peer-ca
  readOnly: true
{{- end -}}
{{- end -}}

{{- define "technitium.managedCaVolume" -}}
{{- $tls := .Values.cluster.tls | default dict -}}
{{- if or $tls.caSecretName $tls.caConfigMapName -}}
- name: managed-peer-ca
{{- if $tls.caSecretName }}
  secret:
    secretName: {{ $tls.caSecretName | quote }}
{{- else }}
  configMap:
    name: {{ $tls.caConfigMapName | quote }}
{{- end }}
    items:
      - key: {{ $tls.caKey | default "ca.crt" | quote }}
        path: ca.crt
{{- end -}}
{{- end -}}


{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "technitium.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "technitium.labels" -}}
helm.sh/chart: {{ include "technitium.chart" . }}
{{ include "technitium.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- $cluster := include "technitium.clusterLabels" . | trim -}}
{{- if $cluster }}
{{ $cluster }}
{{- end }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "technitium.selectorLabels" -}}
app.kubernetes.io/name: {{ include "technitium.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Cluster domain label. The observer owns the primary role label on member Pods.
*/}}
{{- define "technitium.clusterLabels" -}}
{{- if .Values.cluster.enabled }}
{{- $domain := required "cluster.domain is required when cluster.enabled" .Values.cluster.domain }}
technitium.io/cluster-domain: {{ $domain | replace "." "-" | trunc 63 | trimSuffix "-" | quote }}
{{- end }}
{{- end }}

{{/*
Persistence toggle (issue #43). `persistence` defaults to `{}`, so an unset
`enabled` means true; only an explicit `false` turns the PVC off. Returns
"true" or "".
*/}}
{{- define "technitium.persistenceEnabled" -}}
{{- $p := .Values.persistence | default dict -}}
{{- if or (not (hasKey $p "enabled")) $p.enabled -}}
true
{{- end -}}
{{- end }}

{{/*
Zone bootstrap sidecar toggle (issue #43): on when bootstrap.enabled and at
least one zone is listed, for standalone servers only. Returns "true" or "".
*/}}
{{- define "technitium.bootstrapEnabled" -}}
{{- $b := .Values.bootstrap | default dict -}}
{{- if and $b.enabled (or $b.zones $b.reverseZones) (not .Values.cluster.enabled) -}}
true
{{- end -}}
{{- end }}

{{/*
User-supplied Service labels (issue #32), for label-selecting controllers
such as Cilium LB-IPAM `serviceSelector`. Merges `service.labels` (every
Service) with the per-Service map passed as `labels` (per-Service wins).
Keys the chart already sets on the Service are rejected rather than
silently dropped or duplicated. Values are rendered as quoted strings,
since Kubernetes label values must be strings.
Call with: dict "root" $ "labels" .Values.service.<svc>.labels
*/}}
{{- define "technitium.serviceExtraLabels" -}}
{{- $root := .root -}}
{{- $reserved := include "technitium.labels" $root | fromYaml -}}
{{- $_ := set $reserved "app.kubernetes.io/component" "" -}}
{{- $extra := dict -}}
{{- range $k, $v := ($root.Values.service.labels | default dict) }}
{{- $_ := set $extra $k $v }}
{{- end }}
{{- range $k, $v := (.labels | default dict) }}
{{- $_ := set $extra $k $v }}
{{- end }}
{{- range $k, $v := $extra }}
{{- if hasKey $reserved $k }}
{{- fail (printf "service labels: %q is set by the chart and cannot be overridden" $k) }}
{{- end }}
{{ $k }}: {{ $v | toString | quote }}
{{- end }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "technitium.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "technitium.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}
