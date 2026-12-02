{{/*
Names and labels. Every object of the chart is named from the release name, so that two releases in one
namespace do not collide, and carries the recommended labels.
*/}}

{{/* The base name of every object: the release name, at most 63 characters. */}}
{{- define "pandokos.fullname" -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* The name of an object of a component: <release>-<component>, at most 63 characters. */}}
{{- define "pandokos.componentName" -}}
{{- printf "%s-%s" (include "pandokos.fullname" .root) .component | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* The version label: the image tag, or the app version. */}}
{{- define "pandokos.version" -}}
{{- default .Chart.AppVersion .Values.image.tag | toString | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* The labels every object carries. */}}
{{- define "pandokos.labels" -}}
app.kubernetes.io/name: pandokos
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ include "pandokos.version" . | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end -}}

{{/* The labels that select the pods of one component: call with (dict "root" . "component" "gateway"). */}}
{{- define "pandokos.selectorLabels" -}}
app.kubernetes.io/name: pandokos
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{/* The labels of an object of one component. */}}
{{- define "pandokos.componentLabels" -}}
{{ include "pandokos.labels" .root }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{/* The name of the service account. */}}
{{- define "pandokos.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "pandokos.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}
