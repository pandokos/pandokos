{{/* Ports of a rule given as numbers become {port, protocol}; a map is passed through. */}}
{{- define "pandokos.npPorts" -}}
{{- range . }}
{{- if kindIs "map" . }}
- {{ toYaml . | nindent 2 | trim }}
{{- else }}
- port: {{ . }}
  protocol: TCP
{{- end }}
{{- end }}
{{- end -}}

{{/* Egress rules given as [{to, ports}], rendered as NetworkPolicyEgressRules. */}}
{{- define "pandokos.npRules" -}}
{{- range . }}
- {{- with .to }}
  to:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with .ports }}
  ports:
    {{- include "pandokos.npPorts" . | nindent 4 }}
  {{- end }}
{{- end }}
{{- end -}}
