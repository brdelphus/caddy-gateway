# caddy-gateway — protocol validation (insight k3s)

Date: 2026-12-07
Cluster: k3s v1.37.3+k3s1 single-node (`insight`), Gateway API **v1.7.0** (experimental)
Controller image: `ghcr.io/brdelphus/caddy-gateway:v0.2.73-waf5`
(crdfix + header fix + ReferenceGrant enforcement + observedGeneration + WAF)
Data plane: `ghcr.io/brdelphus/caddy-waf:2.11.3-coraza` (caddy 2.11.3 + caddy-l4 + coraza-caddy v2.5.0, CRS 4.25.0)
Gateway `caddy` in ns `caddy-system`, MetalLB L2 VIP **192.168.0.240**, private CA `/tmp/ca.crt`

Every protocol below was validated **through the gateway** (VIP or node IP), and each one
had a direct-to-backend control run first to prove the backend itself worked.

## Results

| Protocol | Listener | Route | Result | Evidence |
| --- | --- | --- | --- | --- |
| HTTP/1.1 | `http` 80/TCP | HTTPRoute | PASS | `200`, whoami `Hostname:` echoed |
| HTTPS (TLS terminate) | `https` 443/TCP | HTTPRoute | PASS | `200`, `ssl_verify_result=0`, TLSv1.3, cert from `caddy-tls` |
| HTTP/2 (h2) | `https` 443/TCP | HTTPRoute | PASS | `curl` negotiates h2 on the TLS listener |
| **HTTP/3 (QUIC)** | `https` 443/UDP | HTTPRoute | **PASS** | `curl --http3-only` → `200`, `http_version=3` |
| WebSocket | `http` 80/TCP | HTTPRoute | **PASS** | handshake `101 Switching Protocols`, echo frame returned |
| gRPC (h2c) | `http` 80/TCP | HTTPRoute + `appProtocol: kubernetes.io/h2c` | **PASS** | `grpcurl` → `{"reply":"hello via h2c gateway"}` |
| SSE / streaming | — | — | not tested | same path as HTTP/1.1 chunked, expect pass |
| TCP (layer4) | `tcp-echo` 9300/TCP | TCPRoute | PASS | `socat` echo via VIP |
| UDP (layer4) | `udp-echo2` 9301/UDP | UDPRoute | **PASS** | UDP echo via VIP **and** ClusterIP |
| TLS passthrough | `tls-passthrough` 9443/TLS | TLSRoute | PASS | `openssl s_client` returns the backend cert (`CN=tlsecho.protos.svc`) |
| Backend TLS (policy) | — | BackendTLSPolicy | PASS **with workaround** | upstream transport gets inline CA, `200` without `-k` |
| RequestHeaderModifier | `http` | HTTPRoute filter | PASS | `X-Injetado: valeria`, `X-Extra: filtro` reached the backend |
| URLRewrite | `http` | HTTPRoute filter | PASS | backend saw `GET /destino-final` |
| RequestRedirect | `http` | HTTPRoute filter | PASS | `302` + `Location: https://filtros.insight.local/redireciona` |
| Certificate rotation | `https` | cert-manager Secret | **PASS** | new serial served on the first probe, pod restarts `0` |
| GRPCRoute | — | GRPCRoute | **NOT IMPLEMENTED** | reconciler commented out in `main.go`; route status stays empty |
| **WAF (Coraza + OWASP CRS)** | `http` 80/TCP | HTTPRoute + `gateway.caddyserver.com/waf` on the Gateway | **PASS** | SQLi/XSS/traversal/cmd-injection → `403`, normal traffic `200`, all protocols above still pass |

## WAF

Enabled once on the class through `GatewayClass.spec.parametersRef` pointing at a
`WAFConfig` (`caddyserver.com/v1alpha1`), which carries `enabled`, `engineMode`
(`On`/`DetectionOnly`/`Off`), `disableCRS` and `extraDirectives`. The per-Gateway
annotation `gateway.caddyserver.com/waf` still works as an override. The controller
prepends `http.handlers.waf` to every HTTP rule it owns, before any rewrite, header op or
proxy handler.

Proven A/B with the same payload `?id=1' OR '1'='1`:

- `engineMode: DetectionOnly` → `SecRuleEngine DetectionOnly` in the Caddy config, request **200**
- `engineMode: On` → request **403**
- `extraDirectives: SecRuleRemoveById 942100` → request **200** while `<script>alert(1)</script>` stays **403**

The ClusterRole needs `get/list/watch` on `wafconfigs`; without it the cache logs
`cannot list resource "wafconfigs" ... at the cluster scope` and the WAF silently stays at
whatever the annotation said. The CRS ships inside the binary (`load_owasp_crs` plus
`@`-prefixed includes), so the data plane mounts nothing.

Blocked payloads (all `403`, CRS 4.25.0, anomaly threshold reached → `949110`):

- `?id=1' OR '1'='1`
- `?q=<script>alert(1)</script>`
- `/../../etc/passwd` (needs `--path-as-is`, otherwise curl normalises it away)
- `?c=;cat /etc/passwd`

Untouched: normal traffic, HTTPS, HTTP/3, TCP/UDP layer4, TLS passthrough.

**Streaming backends are deliberately not wrapped.** Coraza buffers the response, so a
route to `appProtocol: kubernetes.io/ws` or `kubernetes.io/h2c` loses the `101` of the
upgrade and gRPC clients time out waiting for the trailer. Turning the engine off with
`ctl:ruleEngine=Off` for those transactions does not help — the middleware still
intercepts the writer. The generated config now skips the WAF for those rules:
WebSocket stays `101`, gRPC returns `{"reply":"hello com waf"}`.

## Bugs found (with PRs)

1. **CRD detection breaks on Gateway API ≥ v1.5** — `checkCRDs()` used only
   `crd.Spec.Versions[0].Name`, so a CRD that lists `v1` first and serves `v1beta1`
   too was reported missing. Fixed in PR #229 (`fix/gateway-api-crds`).
2. **ReferenceGrant is never enforced** — cross-namespace `backendRefs` were
   programmed regardless of a grant while the route status claimed
   `ResolvedRefs=False`. Namespace isolation bypass on multi-tenant clusters.
   Fixed in PR #234 (`fix/referencegrant-enforcement`); verified A/B: without grant
   → `421` and no upstream, with grant → `200`.
3. **BackendTLSPolicy reads its CA from the Gateway namespace, not the backend's** —
   `getCAPool()` uses `i.Gateway.Namespace`. A policy in `protos` referencing
   ConfigMap `ca-para-backend` fails with `ConfigMap "ca-para-backend" not found`
   and, worse, **aborts the whole Gateway reconcile** (the data plane freezes on the
   previous config). Workaround: create the ConfigMap in the Gateway namespace.
   Not fixed yet.
4. **Chart had zero templates** — `helm install` created nothing. PRs #231.
5. **Example manifests did not deploy** — PR #230; prerequisites documented in PR #232.
6. **`getHeaderReplacements` panics on a route with header filters** — it wrote into a
   nil `HeaderOps.Add`, `assignment to entry in nil map`, and the controller died
   mid-reconcile so the data plane kept the previous config. PR #233.
7. **Conditions carried no `observedGeneration`** — the conformance suite never accepts
   a Gateway/GatewayClass and dies in setup
   (`expected observedGeneration to be updated to 1 ... stale conditions are: Accepted
   (generation 0)`). Fixed in PR #235 (`fix/observed-generation`).
8. **The WAF breaks every streaming route** — see the WAF section: rules backed by
   `appProtocol: kubernetes.io/ws`/`h2c` must be left unwrapped. Fixed in PR #235.

## Notes / gotchas

- `appProtocol: kubernetes.io/h2c` on the backend Service port is what enables
  end-to-end gRPC. Without it the transport stays HTTP/1.1 and gRPC dies with
  `DeadlineExceeded` / `421`.
- BackendTLSPolicy and `appProtocol` are only picked up after the Gateway is
  re-reconciled (a Service update alone does not re-enqueue it reliably) —
  touch the Gateway (`kubectl annotate gateway caddy poke=$(date +%s)`).
- A `socat UDP-RECVFROM:9000,fork EXEC:/bin/cat` backend is a **bad** UDP echo
  probe: it answers the first peers and then stops. Use a real UDP echo loop
  (Python/Go) before blaming the gateway.
- `hostPort` needs `pod-security.kubernetes.io/enforce=privileged` on the namespace;
  `restricted` and `baseline` both reject it.
- Earlier "filters return 421" was a timing artifact: the host was not yet in the
  Caddy config. All three filters work once the route is programmed.
- No public IP on this host → ACME HTTP-01 untested; TLS validated with a private
  CA and `--cacert` / `--resolve`.
- The data plane of the Caddy Gateway is an instance the controller programs through
  the admin API, so the image has to contain every module the generated config uses.
  A config referencing an unknown module (`http.handlers.waf`) is rejected and the
  instance silently stays on the previous config — check
  `kubectl logs deploy/caddy` and `wget -qO- localhost:2019/config/` before blaming the
  controller.
- WAF directives are ordered: rules placed before `Include @owasp_crs/*.conf` run first
  in phase 1.

## Not tested today

- ACME / DNS-01 with a real public domain.
- Multi-node behavior (MetalLB failover, leader election, hostPort per node).
- Load / reload storm, `kill -9` of the data plane, upgrade path.
- IPv6 (dual-stack listeners).
- GRPCRoute (the reconciler does not exist upstream).
