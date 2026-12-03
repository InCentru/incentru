{{- define "incentru.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "incentru.labels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end -}}

{{- define "incentru.selector" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "incentru.secretName" -}}
{{- default (include "incentru.fullname" .) .Values.existingSecret -}}
{{- end -}}

{{/* NetworkPolicy ports from a list whose items are a port number (TCP) or a map. */}}
{{- define "incentru.networkPolicyPorts" -}}
{{- range . }}
{{- if kindIs "map" . }}
- port: {{ .port | int }}
  protocol: {{ .protocol | default "TCP" }}
  {{- with .endPort }}
  endPort: {{ . | int }}
  {{- end }}
{{- else }}
- port: {{ . | int }}
  protocol: TCP
{{- end }}
{{- end }}
{{- end -}}
