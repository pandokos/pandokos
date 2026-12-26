{{/*
The configuration file: the user's `config` under the keys the chart manages. Order of precedence, lowest first:
the two defaults the chart derives, the user's config, the managed keys. A managed key in the user's config
fails the render before anything is merged.
*/}}

{{/* Seconds of a duration such as 45s, 1m30s or 500ms, rounded up. */}}
{{- define "pandokos.seconds" -}}
{{- $total := 0.0 -}}
{{- range $part := regexFindAll "[0-9]+(?:\\.[0-9]+)?(?:ms|s|m|h)" (toString .) -1 -}}
{{- $n := float64 (regexFind "^[0-9.]+" $part) -}}
{{- $unit := regexFind "(ms|s|m|h)$" $part -}}
{{- if eq $unit "ms" -}}{{- $total = addf $total (mulf $n 0.001) -}}
{{- else if eq $unit "s" -}}{{- $total = addf $total $n -}}
{{- else if eq $unit "m" -}}{{- $total = addf $total (mulf $n 60.0) -}}
{{- else -}}{{- $total = addf $total (mulf $n 3600.0) -}}
{{- end -}}
{{- end -}}
{{- int (ceil $total) -}}
{{- end -}}

{{/* The managed keys and the value that sets each. */}}
{{- define "pandokos.managedKeyHints" -}}
database.gateway.password_file: database.passwords.gateway
database.admin.password_file: database.passwords.admin
database.worker.password_file: database.passwords.worker
database.owner.password_file: database.passwords.owner
database.tls.ca_file: database.ca
vault.kek.local.key_file: kek.local
vault.kek.local.unwrap_key_files: kek.local.unwrapKeys
vault.kek.transit.auth.token_file: kek.transit.token
vault.kek.transit.auth.approle.role_id_file: kek.transit.approle.roleId
vault.kek.transit.auth.approle.secret_id_file: kek.transit.approle.secretId
vault.kek.transit.tls.ca_file: kek.transit.ca
limits.store.valkey.password_file: counterStore.password
limits.store.valkey.sentinel.password_file: counterStore.sentinelPassword
limits.store.valkey.tls.ca_file: counterStore.ca
listeners.inference.tls.cert_file: tls.inference
listeners.inference.tls.key_file: tls.inference
listeners.inference.tls.request_client_certificate: tls.inference.requestClientCertificate
listeners.admin.tls.cert_file: tls.admin
listeners.admin.tls.key_file: tls.admin
listeners.admin.tls.request_client_certificate: tls.admin.requestClientCertificate
auth.oidc.client_secret_file: auth.oidcClientSecret
telemetry.otlp.headers_file: telemetry.otlpHeaders
listeners.health.metrics_token_file: telemetry.scrapeToken
listeners.inference.address: nothing, the chart fixes the address at 0.0.0.0:8080 and the Service maps its port
listeners.admin.address: nothing, the chart fixes the address at 0.0.0.0:8081 and the Service maps its port
listeners.health.address: nothing, the chart fixes the address at 0.0.0.0:8082
shutdown.readiness_delay: shutdown.readinessDelay
{{- end -}}

{{/* Fails the render when the user's config sets a key the chart manages. */}}
{{- define "pandokos.checkManagedKeys" -}}
{{- $cfg := .Values.config -}}
{{- range $key, $use := include "pandokos.managedKeyHints" . | fromYaml -}}
{{- $cur := $cfg -}}
{{- $set := true -}}
{{- range $seg := splitList "." $key -}}
{{- if and $set (kindIs "map" $cur) (hasKey $cur $seg) -}}
{{- $cur = get $cur $seg -}}
{{- else -}}
{{- $set = false -}}
{{- end -}}
{{- end -}}
{{- if $set -}}
{{- fail (printf "config.%s is set by the chart: use %s" $key $use) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Fails the render when the config sets a key that an earlier version had, naming what replaces it. The value schema lets
the keys that start with pinned_t through to here: its own refusal would name no replacement.
*/}}
{{- define "pandokos.checkRemovedKeys" -}}
{{- range $key, $_ := dig "tenancy" (dict) .Values.config -}}
{{- if hasPrefix "pinned_t" $key -}}
{{- fail "config.tenancy.pinned_tenant: removed in v1.0.0: set tenancy.pinned_organization to the organization of the tenant" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
With the recognizer's sidecar its address is an environment variable of the container that has the sidecar. In
topology split the model's digest and the time of a request are variables of that container too, and left out of the
file every role reads; the other keys of the recognizer are refused, because the worker has no address and does not
start with them.
*/}}
{{- define "pandokos.checkRecognizerKeys" -}}
{{- if .Values.recognizer.enabled -}}
{{- range $key, $_ := dig "pseudonymization" "recognizer" (dict) .Values.config -}}
{{- if eq $key "address" -}}
{{- fail "config.pseudonymization.recognizer.address is set by the chart: use recognizer.enabled" -}}
{{- else if and (eq $.Values.topology "split") (not (has $key (list "model_digest" "request_timeout"))) -}}
{{- fail (printf "config.pseudonymization.recognizer.%s cannot be set with recognizer.enabled and topology split: the worker pods have no address" $key) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The configuration of a process: call with (dict "root" $ "roles" (list "gateway" "admin" "worker")) for the
Deployments (the roles whose references the shared file names) or (dict "root" $ "roles" (list "migrate")) for
the job. Returns the YAML of the file.
*/}}
{{- define "pandokos.config" -}}
{{- $root := .root -}}
{{- $v := $root.Values -}}
{{- include "pandokos.checkManagedKeys" $root -}}
{{- include "pandokos.checkRemovedKeys" $root -}}
{{- include "pandokos.checkRecognizerKeys" $root -}}
{{- $managed := dict -}}
{{- $lists := dict -}}
{{- $seen := dict -}}
{{- range $role := .roles -}}
{{- range $ref := include "pandokos.secretRefs" (dict "root" $root "role" $role) | fromYamlArray -}}
{{- range $f := $ref.files -}}
{{- $path := printf "/run/pandokos/secrets/%s/%s" $ref.vol $f.key -}}
{{- if $f.list -}}
{{- $_ := set $lists $f.cfg (append (default (list) (get $lists $f.cfg)) $path | uniq) -}}
{{- else if not (hasKey $seen $f.cfg) -}}
{{- $_ := set $seen $f.cfg true -}}
{{- $nest := $path -}}
{{- range $seg := reverse (splitList "." $f.cfg) -}}{{- $nest = dict $seg $nest -}}{{- end -}}
{{- $managed = mergeOverwrite $managed $nest -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- range $cfg, $paths := $lists -}}
{{- $nest := $paths -}}
{{- range $seg := reverse (splitList "." $cfg) -}}{{- $nest = dict $seg $nest -}}{{- end -}}
{{- $managed = mergeOverwrite $managed $nest -}}
{{- end -}}
{{- $managed = mergeOverwrite $managed (dict "shutdown" (dict "readiness_delay" $v.shutdown.readinessDelay)) -}}
{{- if not (has "migrate" .roles) -}}
{{- $managed = mergeOverwrite $managed (dict "listeners" (dict "inference" (dict "address" "0.0.0.0:8080") "admin" (dict "address" "0.0.0.0:8081") "health" (dict "address" "0.0.0.0:8082"))) -}}
{{- end -}}
{{- /* Defaults the chart derives; the user's config wins over all of them. */ -}}
{{- /* Every Secret is mounted 0440, so a secret file that others can access is a mistake of the values. */ -}}
{{- $derived := dict "security" (dict "strict_secret_files" true) -}}
{{- if and $v.ingress.admin.enabled $v.ingress.admin.hosts -}}
{{- $derived = mergeOverwrite $derived (dict "auth" (dict "public_origin" (printf "https://%s" (first $v.ingress.admin.hosts).host))) -}}
{{- end -}}
{{- /* Certificate-bound tokens (sprint 8.4): the handshake only asks for a certificate; the gateway never lists the authorities. */ -}}
{{- if and $v.tls.inference.requestClientCertificate (not (has "migrate" .roles)) -}}
{{- $managed = mergeOverwrite $managed (dict "listeners" (dict "inference" (dict "tls" (dict "request_client_certificate" true)))) -}}
{{- end -}}
{{- if and $v.tls.admin.requestClientCertificate (not (has "migrate" .roles)) -}}
{{- $managed = mergeOverwrite $managed (dict "listeners" (dict "admin" (dict "tls" (dict "request_client_certificate" true)))) -}}
{{- end -}}
{{- if and (not $v.tls.admin.secret) (not (has "migrate" .roles)) -}}
{{- $derived = mergeOverwrite $derived (dict "listeners" (dict "admin" (dict "allow_plaintext" true))) -}}
{{- end -}}
{{- /* A scrape token without the Prometheus handler would make /metrics of the health listener answer 404. */ -}}
{{- if and $v.telemetry.scrapeToken.secret (not (has "migrate" .roles)) -}}
{{- $derived = mergeOverwrite $derived (dict "telemetry" (dict "metrics" (dict "prometheus" true))) -}}
{{- end -}}
{{- $file := mergeOverwrite (dict) $derived (deepCopy $v.config) $managed -}}
{{- if and $v.recognizer.enabled (eq $v.topology "split") -}}
{{- with dig "pseudonymization" "recognizer" (dict) $file -}}
{{- $_ := unset . "model_digest" -}}
{{- $_ := unset . "request_timeout" -}}
{{- end -}}
{{- end -}}
{{- toYaml $file -}}
{{- end -}}
