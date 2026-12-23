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

{{/* The roles whose references the shared configuration names: the three, or "single". */}}
{{- define "pandokos.roles" -}}
{{- if eq .Values.topology "single" -}}
- single
{{- else -}}
- gateway
- admin
- worker
{{- end -}}
{{- end -}}

{{/* The replicas of the gateway the budget counts: minReplicas when the autoscaler owns them. */}}
{{- define "pandokos.gatewayReplicas" -}}
{{- if .Values.gateway.autoscaling.enabled }}{{ .Values.gateway.autoscaling.minReplicas }}{{ else }}{{ .Values.gateway.replicas }}{{ end -}}
{{- end -}}

{{/* The components of the topology, as a YAML list of {name, role, replicas}. */}}
{{- define "pandokos.components" -}}
{{- if eq .Values.topology "single" -}}
- {name: single, replicas: {{ .Values.single.replicas }}}
{{- else -}}
- {name: gateway, replicas: {{ include "pandokos.gatewayReplicas" . }}}
- {name: admin, replicas: {{ .Values.admin.replicas }}}
- {name: worker, replicas: {{ .Values.worker.replicas }}}
{{- end -}}
{{- end -}}

{{/* The name of the Deployment of a component: the release name itself for "single". */}}
{{- define "pandokos.deploymentName" -}}
{{- if eq .component "single" -}}{{ include "pandokos.fullname" .root }}{{- else -}}{{ include "pandokos.componentName" . }}{{- end -}}
{{- end -}}

{{/* The image reference: the digest wins over the tag, which defaults to the app version. */}}
{{- define "pandokos.image" -}}
{{- if .Values.image.digest -}}
{{ .Values.image.repository }}@{{ .Values.image.digest }}
{{- else -}}
{{ .Values.image.repository }}:{{ default .Chart.AppVersion .Values.image.tag }}
{{- end -}}
{{- end -}}

{{/* The image of the recognizer, chosen as the image is. */}}
{{- define "pandokos.recognizerImage" -}}
{{- with .Values.recognizer.image -}}
{{- if .digest -}}
{{ .repository }}@{{ .digest }}
{{- else -}}
{{ .repository }}:{{ default $.Chart.AppVersion .tag }}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* The security context of every container: nothing weaker is configurable. */}}
{{- define "pandokos.containerSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
readOnlyRootFilesystem: true
allowPrivilegeEscalation: false
capabilities:
  drop: [ALL]
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{/* The security context of every pod; fsGroup lets the process read the secrets, mounted 0440. */}}
{{- define "pandokos.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
fsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{/*
The labels of the migration job's pod and the selector of its policy. The pod does not carry the instance label of
the Deployments' pods: a job that failed is kept for its log, and "the pods of the release" are the serving ones.
*/}}
{{- define "pandokos.jobSelectorLabels" -}}
app.kubernetes.io/name: pandokos
app.kubernetes.io/component: migrate
pandokos.io/release: {{ .Release.Name }}
{{- end -}}
