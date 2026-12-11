[![](https://img.shields.io/badge/license-AGPL_3.0-blue.svg)](https://opensource.org/license/agpl-v3)
[![CodeQL](https://github.com/butlergroup/caddy-gateway/actions/workflows/github-code-scanning/codeql/badge.svg)](https://github.com/butlergroup/caddy-gateway/actions/workflows/github-code-scanning/codeql)
[![Build & Release Gateway](https://github.com/butlergroup/caddy-gateway/actions/workflows/release.yaml/badge.svg)](https://github.com/butlergroup/caddy-gateway/actions/workflows/release.yaml)
[![Tests/CI](https://github.com/butlergroup/caddy-gateway/actions/workflows/ci.yaml/badge.svg)](https://github.com/butlergroup/caddy-gateway/actions/workflows/ci.yaml)
[![Dependabot Updates](https://github.com/butlergroup/caddy-gateway/actions/workflows/dependabot/dependabot-updates/badge.svg)](https://github.com/butlergroup/caddy-gateway/actions/workflows/dependabot/dependabot-updates)
[![Go Report Card](https://goreportcard.com/badge/github.com/butlergroup/caddy-gateway)](https://goreportcard.com/report/github.com/butlergroup/caddy-gateway)
[![OSV-Scanner](https://github.com/butlergroup/caddy-gateway/actions/workflows/osv-scanner.yml/badge.svg)](https://github.com/butlergroup/caddy-gateway/actions/workflows/osv-scanner.yml)
[![Snyk Security-Monitored](https://img.shields.io/badge/Snyk%20Security-Monitored-purple)](https://app.snyk.io/share/784f6fef-6aaf-47ed-81ba-99e05b854665)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/12894/badge)](https://www.bestpractices.dev/projects/12894)
[![Scorecard supply-chain security](https://github.com/butlergroup/caddy-gateway/actions/workflows/scorecard.yml/badge.svg)](https://github.com/butlergroup/caddy-gateway/actions/workflows/scorecard.yml)
[![Microsoft Defender For Devops](https://github.com/butlergroup/caddy-gateway/actions/workflows/defender-for-devops.yml/badge.svg)](https://github.com/butlergroup/caddy-gateway/actions/workflows/defender-for-devops.yml)
[![Coverage Status](https://coveralls.io/repos/github/butlergroup/caddy-gateway/badge.svg?branch=master)](https://coveralls.io/github/butlergroup/caddy-gateway?branch=master)
[![Feature Requests](https://img.shields.io/github/issues/butlergroup/caddy-gateway/feature-request.svg)](https://github.com/butlergroup/caddy-gateway/issues?q=is%3Aopen+is%3Aissue+label%3Aenhancement)
[![Bugs](https://img.shields.io/github/issues/butlergroup/caddy-gateway/bug.svg)](https://github.com/butlergroup/caddy-gateway/issues?utf8=✓&q=is%3Aissue+is%3Aopen+label%3Abug)

# Caddy Gateway

Implementation of the [Kubernetes](https://kubernetes.io) [Gateway API](https://gateway-api.sigs.k8s.io/)
utilizing [Caddy](https://caddyserver.com/) as the underlying web server.

## Notes on this fork

- Created to update dependencies and include the latest version of Caddy during builds
- Several security scanners have been added to the repo to ensure any issues are found quickly
- Will be maintained (dependencies/packages updated & CVEs addressed in a timely manner, etc.)

### What this fork adds

Besides the upstream controller, this fork programs and advertises the Gateway API features below and
ships a Helm chart that installs the controller together with a Caddy data plane wired for it.

**Routing**

- `GRPCRoute`, including `h2c` on a cleartext listener and `sessionPersistence` (cookie and header)
- `TCPRoute`, `UDPRoute` and `TLSRoute` (`Terminate`, `Passthrough` and mixed listeners on one port)
- `BackendTLSPolicy` and `ReferenceGrant`, including its enforcement for cross-namespace backends
- `ListenerSet`, attached to a `Gateway` in the same or in a granted namespace

**HTTPRoute filters and matching**

- CORS, `RequestMirror`, per-`backendRef` request header modification
- `URLRewrite.Hostname`, `ReplacePrefixMatch`, named rules
- Redirects with `301`, `302`, `303`, `307` and `308`, keeping `requestRedirect.port`
- Query parameter and method matches
- Retries with `retry_match`, backend request timeouts and backend traffic weights

**TLS**

- Frontend client certificate validation (`Gateway.spec.tls.frontend`), both `AllowValidOnly` and
  `AllowInsecureFallback`
- Listener TLS options mapped onto the Caddy connection policy, one policy per listener
- TLS terminated on listeners without a hostname

**Gateway behaviour**

- `Gateway.spec.addresses` is honoured and an empty address list is allowed
- Per-listener status in `Gateway.status.listeners`; `Programmed=False` when Caddy cannot be
  configured, and the listener status is still published in that case
- Route hostnames are intersected with the listener hostname instead of overwriting it, listeners
  sharing a port stay isolated, and stale parent references are dropped
- The `GatewayClass` `supportedFeatures` status is refreshed when the build changes

### Helm chart

`chart/` installs the controller and, optionally, a Caddy data plane: the admin API sits behind
`kube-rbac-proxy` with a cert-manager issued serving certificate, and the data plane Service and
Deployment ports follow `gateway.listeners`. The chart can also run the data plane alone in a
namespace programmed by a controller installed elsewhere. The optional `referenceGrants` values
render as `gateway.networking.k8s.io/v1`, the version `ReferenceGrant` has been served from since
Gateway API v1.0. See [chart/README.md](./chart/README.md).

### Data plane image

The chart defaults to `ghcr.io/brdelphus/caddy-gateway-dataplane:caddy-2.11.9`, a Caddy build
with `caddy-l4` (TCP/UDP listeners), Coraza (WAF) and `caddy-request-mirror`, which a stock Caddy
image cannot serve. The image is public and published as a multi-arch manifest (`linux/amd64` and
`linux/arm64`) by `.github/workflows/caddy.yaml` from `caddy.Containerfile`.

The three tags in the private `ghcr.io/brdelphus/caddy-waf` repository are multi-arch too, and
differ only in modules: `2.11.9-mirror-r1` (l4 + Coraza + mirror), `2.11.9-mirror-arm64` (same
binary) and `2.11.9-coraza-arm64` (l4 + Coraza, no mirror). Despite the `-arm64` suffix they carry
both `linux/amd64` and `linux/arm64`.

Each multi-arch image occupies **one tagged version plus one untagged version per platform** in
the GHCR package. Those untagged versions are the children of the manifest list: deleting them
leaves `latest` resolving to manifests that no longer exist and pulls fail with
`manifest unknown`. When pruning a package, keep the tagged version and every digest listed by
`podman manifest inspect <image>:<tag>`.

## Sponsorship/Donation

Sponsorships/Donations are happily accepted via Github Sponsors, or via Storj at 0x6E86f2734372ee559E62e6AB04Edc2b0455A86bF

## Description

By using the [Caddy Admin API](https://caddyserver.com/docs/api) we can dynamically program
Caddy with any configuration we want on the fly, without downtime. Instead of requiring sidecar
containers or custom Caddy modules.

### Differences from Ingress

For those unaware the Gateway API is a Kubernetes SIG project being built to improve upon current
standards like the built-in [Ingress](https://kubernetes.io/docs/concepts/services-networking/ingress/)
resource. See <https://gateway-api.sigs.k8s.io/#whats-the-difference-between-gateway-api-and-an-api-gateway>
for more details.

There is an Kubernetes Ingress controller implementation that also utilizes Caddy as the underlying
webserver that can be found at <https://github.com/butlergroup/caddy-ingress>. This project differs in
a few ways.

1. This project only implements support for the Gateway API resources and not the Ingress resource.
2. This project is solely a Kubernetes controller, it uses Caddy's Admin REST API instead of being
   wrapping or being directly integrated with Caddy, meaning you can bring your own Caddy deployments
   and manage multiple separate Caddy deployments with a single controller deployment.

## Architecture

There are two core components, the Controller (this repository) and Caddy (the webserver).

The Controller watches for changes to any Gateway API resources (and referenced resources).
Whenever a watched resource is updated, a reconciliation cycle runs that will collect all the
Gateway API resources for a given `Gateway` and generate a JSON configuration for Caddy. Once the
configuration is generated, the Controller will find all Caddy pods associated with the `Gateway`
and send a request to the pod's Caddy Admin API.

Caddy is the webserver running as either a Deployment or DaemonSet. It serves as the ingress point
for any Route resources and is where your requests will be processed.

## Gateway API Support

Requires Gateway API v1.7.0 CRDs. The controller reads whichever version of each CRD the API server serves, so older bundles keep working.

Since Gateway API v1.7.0 every kind the controller programs — including `ListenerSet`, `BackendTLSPolicy`, `TLSRoute`, `TCPRoute` and `UDPRoute` — is served from the **standard** channel, so `standard-install.yaml` is enough. The experimental bundle only adds the `gateway.networking.x-k8s.io` mesh CRDs (`xmeshes`, `xbackends`, `xbackendtrafficpolicies`, `xtelemetrypolicies`), which this controller does not program. Installing both channels side by side makes the controller log `Multiple Gateway API channels are installed on the cluster`.

### Resource Support

These are the Gateway API resources the controller reconciles and reports status on.

- [x] [GatewayClass](https://gateway-api.sigs.k8s.io/references/spec/#gatewayclass)
- [x] [Gateway](https://gateway-api.sigs.k8s.io/references/spec/#gateway)
- [x] [ReferenceGrant](https://gateway-api.sigs.k8s.io/references/spec/#referencegrant)
- [x] [HTTPRoute](https://gateway-api.sigs.k8s.io/references/spec/#httproute)
- [x] [GRPCRoute](https://gateway-api.sigs.k8s.io/references/spec/#grpcroute)
- [x] [TLSRoute](https://gateway-api.sigs.k8s.io/references/spec/#tlsroute)
- [x] [TCPRoute](https://gateway-api.sigs.k8s.io/references/spec/#tcproute)
- [x] [UDPRoute](https://gateway-api.sigs.k8s.io/references/spec/#udproute)
- [x] [BackendTLSPolicy](https://gateway-api.sigs.k8s.io/references/spec/#backendtlspolicy)
- [x] [ListenerSet](https://gateway-api.sigs.k8s.io/references/spec/#listenerset)
- [ ] [BackendLBPolicy](https://gateway-api.sigs.k8s.io/geps/gep-1619/) _not implemented_

All of the above ship in `standard-install.yaml` for Gateway API v1.7.0. On an older bundle
where they only exist in `experimental-install.yaml`, the controller keeps running but the routes
and policies simply do not exist in the cluster.

The [Ingress](https://kubernetes.io/docs/concepts/services-networking/ingress/) resource is not
supported and support is not planned, sorry.

### Feature Support

The controller reports every feature it programs in `GatewayClass.status.supportedFeatures`; that is
the list conformance tooling reads. Names follow the
[Gateway API feature list](https://gateway-api.sigs.k8s.io/docs/conformance/).

**Gateway**

- `Gateway`, `GatewayPort8080`, `GatewayStaticAddresses`, `GatewayAddressEmpty`,
  `GatewayHTTPListenerIsolation`
- `GatewayFrontendClientCertificateValidation`,
  `GatewayFrontendClientCertificateValidationInsecureFallback`

**HTTPRoute**

- `HTTPRoute`, `HTTPRouteMethodMatching`, `HTTPRouteQueryParamMatching`,
  `HTTPRouteNamedRouteRule`, `HTTPRouteParentRefPort`
- `HTTPRouteHostRewrite`, `HTTPRoutePathRewrite`, `HTTPRoutePathRedirect`,
  `HTTPRoutePortRedirect`, `HTTPRouteSchemeRedirect`, `HTTPRoute303RedirectStatusCode`,
  `HTTPRoute307RedirectStatusCode`, `HTTPRoute308RedirectStatusCode`
- `HTTPRouteResponseHeaderModification`, `HTTPRouteBackendRequestHeaderModification`,
  `HTTPRouteCORS`, `HTTPRouteRequestMirror`
- `HTTPRouteRetry`, `HTTPRouteRetryConnectionError`, `HTTPRouteBackendTimeout`
- `HTTPRouteBackendProtocolH2C`, `HTTPRouteBackendProtocolWebSocket`

**GRPCRoute** - `GRPCRoute`, `GRPCRouteNamedRouteRule`

`GRPCRouteRule.sessionPersistence` (cookie and header affinity) is programmed but not in the
list above: the API has no published feature name for it yet. The cookie variant carries
`absoluteTimeout` as the cookie's `max_age`; a header without `sessionName`, and an
`absoluteTimeout` together with `type: Header`, are rejected as unsupported values instead of
being accepted and ignored.

**TLSRoute** - `TLSRoute`, `TLSRouteModeTerminate`, `TLSRouteModeMixed`

**TCPRoute** - `TCPRoute`

**UDPRoute** - `UDPRoute`

**BackendTLSPolicy** - `BackendTLSPolicy`

**ListenerSet** - `ListenerSet`

**ReferenceGrant** - `ReferenceGrant`

#### Not advertised

Advertised features are only listed once the behaviour is programmed and tested, so these stay off
the list until they work:

- `HTTPRouteRequestTimeout` - Caddy has no per-route total request deadline
- `HTTPRouteRequestMultipleMirrors`, `HTTPRouteRequestPercentageMirror`
- `HTTPRouteDestinationPortMatching`, `GatewayInfrastructurePropagation`
- `Mesh`, `MeshClusterIPMatching`, `MeshConsumerRoute` - the controller is not a mesh

A route that asks for something the controller cannot express is rejected with a status condition
instead of being programmed partially, so unsupported features show up on the resource rather than
as missing traffic.

## Installation

The following steps assume you already have a Kubernetes cluster setup and configured with core
components like networking and DNS.

### Installing CRDs

This repository doesn't contain any CRDs, instead it relies on the standardized Kubernetes Gateway
API resources. See <https://gateway-api.sigs.k8s.io/guides/#installing-gateway-api> for more details.

Install the **standard** bundle. In Gateway API v1.7.0 it already carries every kind the controller
programs, `TLSRoute`, `TCPRoute`, `UDPRoute` and `ListenerSet` included.

```bash
# Install Gateway API CRDs (standard channel — enough for every supported resource)
kubectl apply -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/standard-install.yaml

# Install Gateway API CRDs (experimental channel)
# NOTE: **Do not use this command if you already ran the `standard-install`**
# It adds only the gateway.networking.x-k8s.io mesh CRDs, which this controller
# does not program, and makes the controller log "Multiple Gateway API channels
# are installed on the cluster".
kubectl apply -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/experimental-install.yaml
```

### Installing the Controller and Caddy

The Controller requires you to provide your own Caddy instance. In the future, we may provide a CRD
that will allow us to automatically deploy and manage Caddy for you, but for now you can use our
pre-made deployment templates (or bring your own).

#### Helm chart

`chart/` deploys the controller and, optionally, the Caddy data plane it programs, including the
RBAC the `kube-rbac-proxy` in front of the admin API needs:

```sh
helm install caddy-gateway ./chart -n caddy-system --create-namespace \
  --set gateway.create=true \
  --set 'gateway.listeners[0].name=http'  --set 'gateway.listeners[0].port=80'  --set 'gateway.listeners[0].protocol=HTTP' \
  --set 'gateway.listeners[1].name=https' --set 'gateway.listeners[1].port=443' --set 'gateway.listeners[1].protocol=HTTPS' \
  --set 'gateway.listeners[1].tls.mode=Terminate' \
  --set 'gateway.listeners[1].tls.certificateRefs[0].name=wildcard-tls'
```

`service.exposure` decides how clients reach the data plane — `loadBalancer` (default),
`nodePort` (with `service.nodePorts` pinning a port per listener), `clusterIP` (in-cluster only)
or `hostPort` (ClusterIP plus host ports bound on the node, which needs
`dataPlane.replicaCount: 1` and a PodSecurity level that allows host ports). Delegated
listeners work through `gateway.allowedListeners` plus `listenerSets`.

See [chart/README.md](./chart/README.md) for every value, for the ListenerSet shape and for
running the data plane alone in a namespace programmed by a controller installed elsewhere.

#### Pitfalls

- **Rule order matters.** Rules are programmed in the order the API declares them and a
  `reverse_proxy` is terminal, so a catch-all rule that matches every request shadows every
  rule after it. Keep the widest rule last.
- **`appProtocol` picks the upstream pool.** Backends are pooled by protocol, so the same pods
  reached through `kubernetes.io/ws` and through plain HTTP are two pools. A weighted rule
  whose backends span two pools is rejected rather than programmed, because Caddy would send
  every request to the first upstream and the split would never happen.
- **The cert-manager `Issuer` must live in the controller namespace.** The CSI volume
  attributes carry no namespace, so `Issuer/caddy` is resolved where the controller runs.
- **The Gateway needs a Service address.** `Programmed=True` waits for
  `status.loadBalancer.ingress` on the data plane Service; without a load balancer controller,
  use the `nodePort` or `hostPort` exposure instead of patching status by hand.
- **Pod security.** The data plane needs `ip_unprivileged_port_start=0` to bind 80/443 as a
  non-root user and the chart's `fsGroup` so the CSI files are readable; `hostPort` needs a
  `privileged` PodSecurity level, since even `baseline` rejects it.

#### Deploying Caddy yourself

Before deploying Caddy however, there are a few things you need to consider.

1. Due to the way we program Caddy, we send an HTTP request to each Caddy pod. If your Caddy instances
   do _not_ use TLS on the Admin API, any certificates programmed into Caddy will be sent over an
   insecure connection and may be visible to malicious actors.
2. Enforce strict NetworkPolicies on who can access the Caddy Admin API. Your Caddy instance will
   likely be exposed to the public internet and access the Caddy Admin API is extremely dangerous for
   security.

The following example will get you up and running with the Controller and Caddy in a secure way.

See the [example](./example).

## License

Copyright (C) 2025 The Butler Group LLC <dev@butlergroup.net>
[AGPL 3.0](LICENSE)

Copyright 2024 Matthew Penner

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

<http://www.apache.org/licenses/LICENSE-2.0>

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

## Credit

This project is in no way affiliated or associated with any of the following listed projects.

Parts of this controller would not be possible without the surrounding Kubernetes community and
open-source projects.

I'd like to thank the [Cilium](https://github.com/cilium/cilium/) maintainers and community
contributors for building the base logic for the controller implementation, allowing me to focus
on Caddy integration rather than Gateway API semantics.

### Contribution

Learn how to start contributing on the [Contributing Guidline](CONTRIBUTING.md).

## Terms of Service

Please read our [Terms of Service](https://github.com/butlergroup/caddy-gateway/blob/master/terms-of-service.md) before using our software. Violators of these Terms are not supported by the community or contributors.

## Privacy Policy

Please also read our [Privacy Policy](https://github.com/butlergroup/caddy-gateway/blob/master/privacy-policy.md) to understand how we handle your personal information.

## Contact

Have questions or suggestions? Reach out to us at dev@butlergroup.net. Thank you and happy coding! :)

## Star History

[![Star History Chart](https://api.star-history.com/chart?repos=butlergroup/caddy-gateway&type=date&legend=top-left&sealed_token=Cfh-tC0M8aFxFCXQi09XXJSk_Gtht8OsT1aIXNO0qxwyG7kGIqKGS9YrCYVoaN3W0lSMf1PAzwF_oWAjN0mGlycjUJ9McTxvRRElPYpytcD07ZwuL-qCrQ)](https://www.star-history.com/?type=date&repos=butlergroup%2Fcaddy-gateway)
