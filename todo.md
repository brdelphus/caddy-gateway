# TODO — open work

Open items for the controller, the chart and the lab fixture set, ordered by how
much damage they do if forgotten.

## P0 — controller (Go)

- [x] **ListenerSet changes re-trigger route reconciliation.** All five route
      reconcilers (HTTP, GRPC, TLS, TCP, UDP) now watch `ListenerSet` and re-enqueue
      every route whose parentRef points at the Gateway that owns the set. Verified
      at runtime with `v0.2.76-listenerset-arm64`: a route held at
      `Accepted=False / NotAllowedByListeners` by
      `allowedRoutes.namespaces.from: Same` flipped to `Accepted=True / Accepted`
      within 2s of patching the set to `All`, and back to `NotAllowedByListeners`
      within 2s of reverting — controller restarts: 0.
      Caveat kept: a route names the Gateway as its parent, never the set
      (`GetGateway` fetches a Gateway by `parentRef.Name`), so a parentRef with
      `kind: ListenerSet` reports "gateway does not exist" instead of attaching.
      Picking a delegated listener works through `sectionName`/`port`.
- [x] **`ListenerSet.status.listeners` is populated.** Each entry carries
      `attachedRoutes`, `supportedKinds` and the four conditions (Accepted,
      ResolvedRefs, Conflicted, Programmed). `allowedRoutes.kinds` wins over the
      protocol default; certificate refs resolve in the set's namespace; conflicts
      compare port and overlapping hostnames against both the parent Gateway's
      listeners and the set's siblings; Programmed mirrors the set-level condition.
      The write is skipped when the status does not change, and an unchanged
      condition keeps its transition time — otherwise the new watch would re-enqueue
      every route on every pass. Verified at runtime: `rv` stable for 20s and zero
      Gateway reconciles per minute while idle.
- [x] **The weights guard is verified at runtime.** `637bb94` rejects a weighted
      rule whose backends land in different pools. `v0.2.75-weights-arm64` carries
      it: a rule mixing a plain Service and an `appProtocol` Service with weights
      keeps the config untouched (the previous one stays programmed), the Gateway
      reports `Programmed=False / Invalid / Failed to generate the Caddy config`,
      and the controller logs the pools. The same rule against
      `v0.2.74-master-arm64` rendered two `reverse_proxy` handlers — the second
      unreachable — with the Gateway reporting `Programmed=True`.
- [ ] **The guard fails the Gateway, not the route.** A rejected rule leaves the
      HTTPRoute at `Accepted=True / ResolvedRefs=True`; the only surfaces are the
      Gateway condition and the controller log, so a tenant who cannot read the
      Gateway sees a healthy route that never takes effect. Reporting it per route
      needs the config generator to return per-route errors instead of aborting the
      whole document.
- [ ] **Admin API certificate rotation is unverified.** Listener certificates
      were proven to rotate (Secret update → new `load_pem` in the runtime config in
      ~30s, zero restarts), but the admin channel — a short-lived certificate
      delivered through a CSI volume — was not exercised: neither the data plane's
      reload of a rotated file nor the controller's cached `tls.Config` has been
      observed across a real rotation.

## P1 — chart

- [x] **The chart can build its own internal CA.** `internalCA.enabled=true` renders
      the `selfSigned` Issuer → CA Certificate (`isCA: true`) → `ca` Issuer chain
      that the controller and data plane CSI volumes point at, so a fresh namespace
      no longer sits in `ContainerCreating` waiting for an Issuer nobody created.
      Off by default: a namespace that already has `certManager.issuerName` must
      not grow a second authority. Verified on k3s-v3 with a clean release in its
      own namespace — Issuer and CA `Ready` in 13s, both pods `Running`.
      Public certificates remain a cluster `ClusterIssuer` outside this chart.
- [x] **The controller reads the whole route family from `gatewayv1`.** TCPRoute,
      UDPRoute, TLSRoute, BackendTLSPolicy, ReferenceGrant and the rest are consumed
      as `gateway.networking.k8s.io/v1`; no `v1alpha2`/`v1alpha3`/`v1beta1` import
      is left anywhere in the tree (they are served in the standard channel of
      Gateway API v1.7, so the experimental bundle is no longer a prerequisite).
      The `experimental-install.yaml` workaround goes away with it — keeping both
      channels installed is what made the controller log
      `Multiple Gateway API channels are installed on the cluster`.
- [ ] **Default images do not exist publicly.** Installing with the chart
      defaults leaves both data plane and controller in ImagePullBackOff. The
      install section should say so and show the registry/repository/tag override.
- [ ] **`service.exposure: loadBalancer` untested at runtime.** Renders, but it
      needs an environment that actually implements a load balancer; otherwise
      `EXTERNAL-IP` stays pending and the mode looks broken rather than unsupported.
      Observed on a cluster without ServiceLB: the Service sits at `<pending>`, the
      Gateway never reaches `Programmed`, and the status has to be patched by hand
      (`--subresource=status`, allowed only because the type is `LoadBalancer` — on
      `NodePort` the API server rejects it).
- [ ] **`service.exposure: hostPort` untested at runtime.** Render-tested only.
      It needs a `privileged` namespace (hostPort is rejected even under `baseline`)
      and `dataPlane.replicaCount: 1`; getting either wrong fails in a way that does
      not point at the value that caused it.

## P2 — lab fixture set

- [ ] **Exposure of the data plane is still undefined.** Measured on k3s-v3
      (11/dez/2026): the Gateway's `PROGRAMMED=True` and
      `status.loadBalancer.ingress: 10.2.1.3` are fiction — the cluster runs no
      servicelb/klipper, no MetalLB, no kube-vip, so nothing programmed that VIP
      (the chart README lists it as prerequisite #3). What actually answers:
      ClusterIP `:80`/`:8099` inside the cluster (421 for an unknown host) and
      the nodePorts **only on the node holding the pod** (rmaster-02), because
      the Service is `externalTrafficPolicy: Local`. `10.2.1.3:80` is served by
      the ingress Caddy (hostPort), not by the gateway. Options, in cost order:
      MetalLB L2 with an address from the VCN subnet (private-only: OCI cannot
      announce a public IP by ARP, and the VNIC needs
      `--skip-source-dest-check true`); the OCI Cloud Controller Manager with
      the Always Free Flexible LB (10 Mbps, one per tenancy — but k3s needs
      `--disable-cloud-controller` plus `cloud-provider=external` on all four
      nodes); or leave it as is (ingress on hostPort 80/443, gateway by NodePort
      `Local`). Not started, deliberately.

- [ ] **The lab is not a git repository.** `charts/lab-stack/` (chart, `files/`
      with the probe script and the fixture certificates) and `gateway-values.yaml`
      exist only on one machine. `git init` + commit so the fixture set survives.
- [ ] **Battery gaps worth closing.** No coverage yet for: `sessionPersistence`
      actually reaching the reverse proxy selection policy (the cookie policy is
      absent from the rendered config for the GRPCRoute rule); `BackendProtocolH2C`
      against a plain HTTP backend on the same Service; `allowedRoutes: Same`
      denying a route from another namespace; a backendRef whose ReferenceGrant is
      missing (negative test); `GatewayStaticAddresses` / `GatewayAddressEmpty`.

## Known-good (do not re-litigate without a reason)

- Helm-only deployment: the `caddy-gateway` chart installs Gateway, data plane,
  controller and WAF; the lab chart renders backends, routes, certificates and
  the probe Job. No manifests applied by hand.
- 32 runtime checks green: routing, URLRewrite, method and query matching, CORS
  (actual request and preflight), redirect, host rewrite, request header
  modifier, request mirror, 90/10 traffic split over 200 requests, retry,
  cross-namespace reference grant, BackendTLSPolicy, TLS terminate and
  passthrough, mTLS valid-only and insecure-fallback, ListenerSet listener, port
  isolation, TCPRoute, UDPRoute, WebSocket upgrade, WAF (SQLi, XSS, clean
  traffic, CRS content-type policy) and gRPC health over h2c.
- Certificate rotation through the Secret watch.
- `service.exposure` renders correctly in `nodePort`, `loadBalancer` and
  `clusterIP` (only `nodePort` exercised at runtime).
