{{/* Chart name, overridable with nameOverride. */}}
{{- define "caddy-gateway.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* Fully qualified app name. */}}
{{- define "caddy-gateway.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := include "caddy-gateway.name" . -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* Namespace the controller runs in. */}}
{{- define "caddy-gateway.namespace" -}}
{{- default .Release.Namespace .Values.namespace.name -}}
{{- end -}}

{{/* Namespaced object names used by the upstream example manifests. */}}
{{- define "caddy-gateway.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default "caddy-gateway" .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "caddy-gateway.clusterRoleName" -}}
{{- printf "%s:%s" (include "caddy-gateway.namespace" .) (include "caddy-gateway.serviceAccountName" .) -}}
{{- end -}}

{{/* Image reference: registry/repository:tag. */}}
{{- define "caddy-gateway.image" -}}
{{- $tag := default .Chart.AppVersion .Values.image.tag -}}
{{- printf "%s/%s:%s" .Values.image.registry .Values.image.repository $tag -}}
{{- end -}}

{{- define "caddy-gateway.labels" -}}
app.kubernetes.io/name: {{ include "caddy-gateway.serviceAccountName" . }}
app.kubernetes.io/component: operator
app.kubernetes.io/instance: {{ include "caddy-gateway.namespace" . }}
app.kubernetes.io/part-of: {{ include "caddy-gateway.namespace" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end -}}

{{- define "caddy-gateway.selectorLabels" -}}
app.kubernetes.io/name: {{ include "caddy-gateway.serviceAccountName" . }}
app.kubernetes.io/component: operator
app.kubernetes.io/instance: {{ include "caddy-gateway.namespace" . }}
app.kubernetes.io/part-of: {{ include "caddy-gateway.namespace" . }}
{{- end -}}

{{/* Name of the data plane Deployment/Service the Gateway programs. */}}
{{- define "caddy-gateway.dataPlaneName" -}}
{{- default "caddy" .Values.dataPlane.name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "caddy-gateway.dataPlaneImage" -}}
{{- $tag := default .Chart.AppVersion .Values.dataPlane.image.tag -}}
{{- printf "%s/%s:%s" .Values.dataPlane.image.registry .Values.dataPlane.image.repository $tag -}}
{{- end -}}

{{- define "caddy-gateway.dataPlaneSelectorLabels" -}}
app.kubernetes.io/name: {{ include "caddy-gateway.dataPlaneName" . }}
app.kubernetes.io/component: caddy
app.kubernetes.io/instance: {{ include "caddy-gateway.dataPlaneName" . }}
app.kubernetes.io/part-of: {{ include "caddy-gateway.dataPlaneName" . }}
{{- end -}}

{{- define "caddy-gateway.dataPlaneLabels" -}}
{{ include "caddy-gateway.dataPlaneSelectorLabels" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end -}}

{{/*
The controller finds the data plane through this label on the Service (and, by
inheritance, on its EndpointSlices) and on the Deployment. Without it the
Gateway reports "no data plane is associated with this Gateway".
*/}}
{{- define "caddy-gateway.owningGatewayLabels" -}}
{{ include "caddy-gateway.dataPlaneLabels" . }}
gateway.caddyserver.com/owning-gateway: {{ .Values.gateway.name }}
{{- end -}}

{{/*
Service ports. When service.ports is empty they are derived from the Gateway
listeners, so a listener added to values.yaml is reachable without touching the
Service: UDP listeners get a UDP port, everything else TCP, and the port keeps
the listener name so the controller can map it back.
*/}}
{{- define "caddy-gateway.servicePorts" -}}
{{- if .Values.service.ports -}}
{{- toYaml .Values.service.ports -}}
{{- else -}}
{{- $ports := list -}}
{{- $seen := dict -}}
{{- /* Listeners live on the Gateway and, with ListenerSets, in objects of their
       own: both have to reach the Service or the delegated listener is dead. */ -}}
{{- $all := list -}}
{{- range .Values.gateway.listeners }}{{- $all = append $all . }}{{- end -}}
{{- range .Values.listenerSets }}{{- range .listeners }}{{- $all = append $all . }}{{- end }}{{- end -}}
{{- range $all }}
{{- $protocol := "TCP" -}}
{{- $appProtocol := "tcp" -}}
{{- if eq (upper .protocol) "UDP" }}{{ $protocol = "UDP" }}{{ $appProtocol = "udp" }}{{ end -}}
{{- if eq (upper .protocol) "HTTP" }}{{ $appProtocol = "http" }}{{ end -}}
{{- if eq (upper .protocol) "HTTPS" }}{{ $appProtocol = "https" }}{{ end -}}
{{- if eq (upper .protocol) "TLS" }}{{ $appProtocol = "tls" }}{{ end -}}
{{- /* Two listeners may share a port (TLSRouteModeMixed: Terminate + Passthrough
       on 8443), and a Service cannot carry two entries for the same port/protocol. */ -}}
{{- $key := printf "%d/%s" (int .port) $protocol -}}
{{- if not (hasKey $seen $key) -}}
{{- $_ := set $seen $key .name -}}
{{- $lname := .name -}}
{{- $nodePort := "" -}}
{{- if eq (include "caddy-gateway.serviceType" $) "NodePort" -}}
{{- with $.Values.service.nodePorts -}}
{{- if hasKey . $lname -}}
{{- $nodePort = printf "\n  nodePort: %d" (int (get . $lname)) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $ports = append $ports (printf "- name: %s\n  port: %d\n  targetPort: %d\n  protocol: %s\n  appProtocol: %s%s" $lname (int .port) (int .port) $protocol $appProtocol $nodePort) -}}
{{- end -}}
{{- end -}}
{{- join "\n" $ports -}}
{{- end -}}
{{- end }}

{{/*
Container ports for the Caddy container: one entry per listener, deduplicated on
port/protocol because two listeners can share a port (TLSRouteModeMixed).
*/}}
{{/*
How clients reach the data plane: loadBalancer | nodePort | clusterIP | hostPort.
Single source of truth for the Service type and for the hostPort on the pods.
*/}}
{{- define "caddy-gateway.exposure" -}}
{{- default "loadBalancer" .Values.service.exposure -}}
{{- end }}

{{- define "caddy-gateway.serviceType" -}}
{{- $e := include "caddy-gateway.exposure" . -}}
{{- if eq $e "loadBalancer" -}}
LoadBalancer
{{- else if eq $e "nodePort" -}}
NodePort
{{- else if or (eq $e "clusterIP") (eq $e "hostPort") -}}
ClusterIP
{{- else -}}
{{- fail (printf "service.exposure=%q is not supported (loadBalancer | nodePort | clusterIP | hostPort)" $e) -}}
{{- end -}}
{{- end }}

{{- define "caddy-gateway.hostPortsEnabled" -}}
{{- if eq (include "caddy-gateway.exposure" .) "hostPort" -}}true{{- else -}}false{{- end -}}
{{- end }}

{{- define "caddy-gateway.listenerPorts" -}}
{{- $out := list -}}
{{- $seen := dict -}}
{{- $all := list -}}
{{- range .Values.gateway.listeners }}{{- $all = append $all . }}{{- end -}}
{{- range .Values.listenerSets }}{{- range .listeners }}{{- $all = append $all . }}{{- end }}{{- end -}}
{{- range $all }}
{{- $protocol := "TCP" -}}
{{- if eq (upper .protocol) "UDP" }}{{ $protocol = "UDP" }}{{ end -}}
{{- $key := printf "%d/%s" (int .port) $protocol -}}
{{- if not (hasKey $seen $key) -}}
{{- $_ := set $seen $key .name -}}
{{- $out = append $out (printf "- name: %s\n  containerPort: %d\n  protocol: %s%s" .name (int .port) $protocol (ternary (printf "\n  hostPort: %d" (int .port)) "" (eq (include "caddy-gateway.hostPortsEnabled" $) "true"))) -}}
{{- end -}}
{{- end -}}
{{- join "\n" $out -}}
{{- end }}
{{/*
ServiceAccount used by the data plane pods. Falls back to the data plane name.
*/}}
{{- define "caddy-gateway.dataPlaneServiceAccountName" -}}
{{- $sa := .Values.dataPlane.serviceAccount | default dict -}}
{{- default (include "caddy-gateway.dataPlaneName" .) $sa.name -}}
{{- end }}
