# TODO — open work

Open items for the controller, the chart and the lab fixture set, ordered by how
much damage they do if forgotten.

## P0 — controller (Go)

- [ ] **ListenerSet changes do not re-trigger route reconciliation.** Editing a
      ListenerSet — adding a listener, changing `hostname` or `allowedRoutes` —
      leaves already-attached routes stuck at `NotAllowedByListeners` until the
      controller restarts. The Gateway reconciler lists ListenerSets on demand, but
      nothing enqueues on their events: add a `Watches(&gatewayv1.ListenerSet{}, …)`
      mapping to the owning Gateway, in the Gateway reconciler and in the
      HTTPRoute/GRPCRoute/TLSRoute/TCPRoute/UDPRoute reconcilers.
- [ ] **`ListenerSet.status.listeners` is never populated.** Accepted and
      Programmed are reported on the object, but the per-listener status list stays
      empty, so a delegated listener has no per-port condition to read.
- [ ] **The weights guard is not in a released image.** `637bb94` rejects a
      weighted rule whose backends land in different pools, but no image carries it
      yet. Rebuild, then confirm at runtime that a rule mixing a plain backend and
      an `appProtocol` backend with weights makes the route report the error instead
      of silently sending every request to the first upstream.
- [ ] **Admin API certificate rotation is unverified.** Listener certificates
      were proven to rotate (Secret update → new `load_pem` in the runtime config in
      ~30s, zero restarts), but the admin channel — a short-lived certificate
      delivered through a CSI volume — was not exercised: neither the data plane's
      reload of a rotated file nor the controller's cached `tls.Config` has been
      observed across a real rotation.

## P1 — chart

- [ ] **`chart/README.md` is behind the templates.** Missing:
      `gateway.allowedListeners`, per-listener `hostname`/`allowedRoutes`/`tls`
      inside `listenerSets[]`, and the fact that ListenerSet listeners now reach the
      data plane Service and container ports — without that they were accepted and
      dead.
- [ ] **The internal CA is still a manifest.** The `selfsigned` Issuer →
      `caddy-selfsigned-ca` Certificate → `caddy` Issuer chain that the data plane's
      CSI volume needs lives in `example/` as raw YAML. Either express it as chart
      values or state cert-manager plus that chain as a documented prerequisite.
- [ ] **Default images do not exist publicly.** Installing with the chart
      defaults leaves both data plane and controller in ImagePullBackOff. The
      install section should say so and show the registry/repository/tag override.
- [ ] **`service.exposure: loadBalancer` untested at runtime.** Renders, but it
      needs an environment that actually implements a load balancer; otherwise
      `EXTERNAL-IP` stays pending and the mode looks broken rather than unsupported.
- [ ] **`service.exposure: hostPort` untested at runtime.** Render-tested only.
      It needs a `privileged` namespace (hostPort is rejected even under `baseline`)
      and `dataPlane.replicaCount: 1`; getting either wrong fails in a way that does
      not point at the value that caused it.

## P2 — lab fixture set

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
