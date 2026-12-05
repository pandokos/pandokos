{{/*
Secrets by reference (sprint 8.2, section 5.10). The chart never renders a Secret: each reference below is the
name of a Secret the operator created, mounted read-only under /run/pandokos/secrets/<volume>/<key>, and a
pod gets only the references of its role. A role is gateway, admin, worker, single (a process with every role)
or migrate (the job).

pandokos.secretRefs: call with (dict "root" $ "role" "gateway"); returns a YAML list of
  {vol, kind (secret|configMap), name, files: [{key, cfg, list}]}
where cfg is the configuration key that names the file and list marks a key that takes a list of files.
*/}}
{{- define "pandokos.secretRefs" -}}
{{- $v := .root.Values -}}
{{- $role := .role -}}
{{- $all := eq $role "single" -}}
{{- $out := list -}}
{{- if eq $role "migrate" -}}
{{- $p := $v.database.passwords.owner -}}
{{- $_ := required "database.passwords.owner.secret is required" $p.secret -}}
{{- $out = append $out (dict "vol" "db-owner" "kind" "secret" "name" $p.secret "files" (list (dict "key" $p.key "cfg" "database.owner.password_file"))) -}}
{{- else -}}
{{- range $r := list "gateway" "admin" "worker" -}}
{{- if or $all (eq $role $r) -}}
{{- $p := get $v.database.passwords $r -}}
{{- $_ := required (printf "database.passwords.%s.secret is required" $r) $p.secret -}}
{{- $out = append $out (dict "vol" (printf "db-%s" $r) "kind" "secret" "name" $p.secret "files" (list (dict "key" $p.key "cfg" (printf "database.%s.password_file" $r)))) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- /* The CA of the database, for every role and for the job. */ -}}
{{- with $v.database.ca -}}
{{- if .secret -}}
{{- $out = append $out (dict "vol" "db-ca" "kind" "secret" "name" .secret "files" (list (dict "key" .key "cfg" "database.tls.ca_file"))) -}}
{{- else if .configMap -}}
{{- $out = append $out (dict "vol" "db-ca" "kind" "configMap" "name" .configMap "files" (list (dict "key" .key "cfg" "database.tls.ca_file"))) -}}
{{- end -}}
{{- end -}}
{{- if ne $role "migrate" -}}
{{- /* The key-encryption key: the common values, replaced by the role's own where given. */ -}}
{{- $kek := deepCopy (omit $v.kek "perRole") -}}
{{- if and (not $all) (hasKey $v.kek.perRole $role) -}}
{{- $kek = mergeOverwrite $kek (deepCopy (get $v.kek.perRole $role)) -}}
{{- end -}}
{{- with $kek.local -}}
{{- if .secret -}}
{{- $out = append $out (dict "vol" "kek-local" "kind" "secret" "name" .secret "files" (list (dict "key" .key "cfg" "vault.kek.local.key_file"))) -}}
{{- end -}}
{{- range $i, $u := .unwrapKeys -}}
{{- $out = append $out (dict "vol" (printf "kek-unwrap-%d" $i) "kind" "secret" "name" $u.secret "files" (list (dict "key" $u.key "cfg" "vault.kek.local.unwrap_key_files" "list" true))) -}}
{{- end -}}
{{- end -}}
{{- with $kek.transit -}}
{{- if .token.secret -}}
{{- $out = append $out (dict "vol" "kek-transit-token" "kind" "secret" "name" .token.secret "files" (list (dict "key" .token.key "cfg" "vault.kek.transit.auth.token_file"))) -}}
{{- end -}}
{{- if .approle.roleId.secret -}}
{{- $out = append $out (dict "vol" "kek-transit-role-id" "kind" "secret" "name" .approle.roleId.secret "files" (list (dict "key" .approle.roleId.key "cfg" "vault.kek.transit.auth.approle.role_id_file"))) -}}
{{- end -}}
{{- if .approle.secretId.secret -}}
{{- $out = append $out (dict "vol" "kek-transit-secret-id" "kind" "secret" "name" .approle.secretId.secret "files" (list (dict "key" .approle.secretId.key "cfg" "vault.kek.transit.auth.approle.secret_id_file"))) -}}
{{- end -}}
{{- if .ca.secret -}}
{{- $out = append $out (dict "vol" "kek-transit-ca" "kind" "secret" "name" .ca.secret "files" (list (dict "key" .ca.key "cfg" "vault.kek.transit.tls.ca_file"))) -}}
{{- end -}}
{{- end -}}
{{- /* The counter store: the gateway and the worker only. */ -}}
{{- if or $all (eq $role "gateway") (eq $role "worker") -}}
{{- with $v.counterStore -}}
{{- if .password.secret -}}
{{- $out = append $out (dict "vol" "counter-store" "kind" "secret" "name" .password.secret "files" (list (dict "key" .password.key "cfg" "limits.store.valkey.password_file"))) -}}
{{- end -}}
{{- if .sentinelPassword.secret -}}
{{- $out = append $out (dict "vol" "counter-store-sentinel" "kind" "secret" "name" .sentinelPassword.secret "files" (list (dict "key" .sentinelPassword.key "cfg" "limits.store.valkey.sentinel.password_file"))) -}}
{{- end -}}
{{- if .ca.secret -}}
{{- $out = append $out (dict "vol" "counter-store-ca" "kind" "secret" "name" .ca.secret "files" (list (dict "key" .ca.key "cfg" "limits.store.valkey.tls.ca_file"))) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- /* Native TLS of the listeners that a role serves. */ -}}
{{- if and (or $all (eq $role "gateway")) $v.tls.inference.secret -}}
{{- $out = append $out (dict "vol" "tls-inference" "kind" "secret" "name" $v.tls.inference.secret "files" (list (dict "key" "tls.crt" "cfg" "listeners.inference.tls.cert_file") (dict "key" "tls.key" "cfg" "listeners.inference.tls.key_file"))) -}}
{{- end -}}
{{- /* The authorities that sign client certificates: the inference listener only (sprint 8.3, section 5.13). */ -}}
{{- if and (or $all (eq $role "gateway")) $v.tls.inference.secret -}}
{{- with $v.tls.inference.clientCA -}}
{{- if .secret -}}
{{- $out = append $out (dict "vol" "tls-inference-client-ca" "kind" "secret" "name" .secret "files" (list (dict "key" .key "cfg" "listeners.inference.tls.client_ca_file"))) -}}
{{- else if .configMap -}}
{{- $out = append $out (dict "vol" "tls-inference-client-ca" "kind" "configMap" "name" .configMap "files" (list (dict "key" .key "cfg" "listeners.inference.tls.client_ca_file"))) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and (or $all (eq $role "admin")) $v.tls.admin.secret -}}
{{- $out = append $out (dict "vol" "tls-admin" "kind" "secret" "name" $v.tls.admin.secret "files" (list (dict "key" "tls.crt" "cfg" "listeners.admin.tls.cert_file") (dict "key" "tls.key" "cfg" "listeners.admin.tls.key_file"))) -}}
{{- end -}}
{{- if and (or $all (eq $role "admin")) $v.auth.oidcClientSecret.secret -}}
{{- $out = append $out (dict "vol" "oidc-client" "kind" "secret" "name" $v.auth.oidcClientSecret.secret "files" (list (dict "key" $v.auth.oidcClientSecret.key "cfg" "auth.oidc.client_secret_file"))) -}}
{{- end -}}
{{- if $v.telemetry.otlpHeaders.secret -}}
{{- $out = append $out (dict "vol" "otlp-headers" "kind" "secret" "name" $v.telemetry.otlpHeaders.secret "files" (list (dict "key" $v.telemetry.otlpHeaders.key "cfg" "telemetry.otlp.headers_file"))) -}}
{{- end -}}
{{- if $v.telemetry.scrapeToken.secret -}}
{{- $out = append $out (dict "vol" "scrape-token" "kind" "secret" "name" $v.telemetry.scrapeToken.secret "files" (list (dict "key" $v.telemetry.scrapeToken.key "cfg" "listeners.health.metrics_token_file"))) -}}
{{- end -}}
{{- end -}}
{{- toYaml $out -}}
{{- end -}}

{{/* The volumes of a role's references: call with (dict "root" $ "role" "gateway"). */}}
{{- define "pandokos.secretVolumes" -}}
{{- range $r := include "pandokos.secretRefs" . | fromYamlArray }}
- name: {{ $r.vol }}
  {{- if eq $r.kind "configMap" }}
  configMap:
    name: {{ $r.name | quote }}
    defaultMode: 288
    items:
    {{- range $r.files }}
      - key: {{ .key | quote }}
        path: {{ .key | quote }}
    {{- end }}
  {{- else }}
  secret:
    secretName: {{ $r.name | quote }}
    # 0440: readable by the group the pod's fsGroup gives, by nobody else.
    defaultMode: 288
    items:
    {{- range $r.files }}
      - key: {{ .key | quote }}
        path: {{ .key | quote }}
    {{- end }}
  {{- end }}
{{- end }}
{{- end -}}

{{/* The mounts of a role's references. */}}
{{- define "pandokos.secretMounts" -}}
{{- range $r := include "pandokos.secretRefs" . | fromYamlArray }}
- name: {{ $r.vol }}
  mountPath: /run/pandokos/secrets/{{ $r.vol }}
  readOnly: true
{{- end }}
{{- end -}}
