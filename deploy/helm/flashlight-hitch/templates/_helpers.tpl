{{- define "flashlight.labels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end }}

{{- define "flashlight.storeHost" -}}
{{- printf "%s-store-%d-0.%s-peer.%s.svc.%s" .root.Release.Name .id .root.Release.Name .root.Release.Namespace .root.Values.clusterDomain -}}
{{- end }}

{{- define "flashlight.seeds" -}}
{{- $seeds := list -}}
{{- range $id := list 1 2 3 -}}
{{- $host := include "flashlight.storeHost" (dict "root" $ "id" $id) -}}
{{- $seeds = append $seeds (printf "%d=https://%s:8443" $id $host) -}}
{{- end -}}
{{- join "," $seeds -}}
{{- end }}

{{- define "flashlight.hitchEnv" -}}
- name: FLASHLIGHT_HITCH_SEEDS
  value: {{ include "flashlight.seeds" . | quote }}
- name: FLASHLIGHT_HITCH_KEYSPACE
  value: {{ .Values.keyspace | quote }}
- {name: FLASHLIGHT_HITCH_CERT_FILE, value: /tls/coordinator/cert.pem}
- {name: FLASHLIGHT_HITCH_KEY_FILE, value: /tls/coordinator/key.pem}
- {name: FLASHLIGHT_HITCH_CA_FILE, value: /tls/coordinator/ca.pem}
{{- end }}

{{- define "flashlight.podSecurity" -}}
automountServiceAccountToken: false
securityContext:
  runAsNonRoot: true
  runAsUser: 65532
  runAsGroup: 65532
  fsGroup: 65532
  seccompProfile:
    type: RuntimeDefault
{{- end }}

{{- define "flashlight.containerSecurity" -}}
securityContext:
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true
  capabilities:
    drop: ["ALL"]
{{- end }}
