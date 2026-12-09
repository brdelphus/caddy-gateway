# TODO — open work on the fork

Everything below is either untested or broken as of the last validation round
(Helm-only deployment on k3s-v3: `lab` chart + `probe` Job = 32 checks, all
green). Items are ordered by how much damage they can do if forgotten.

## P0 — investigate

- [ ] **Namespace deletion with no audit trail.** At 11:39 -03 both
      `caddy-system` and `cert-manager` were deleted on k3s-v3; the data plane and
      controller pods received SIGTERM and exited 0, and the namespace finished
      terminating minutes later. No `kubectl delete namespace` was issued from the
      validation shell, and k3s runs without an audit policy, so the actor is
      unknown. Enable the API server audit log (or at least a watcher that alerts on
      namespace deletion) before this repeats on a cluster that carries real
      workloads.

## P1 — controller (Go)

- [ ] **ListenerSet changes do not re-trigger route reconciliation.** Editing a
      ListenerSet (new listener, `allowedRoutes`) leaves already-attached routes
      stuck at `NotAllowedByListeners` until the controller restarts. Reproduced:
      adding `allowedRoutes.namespaces.from: All` to the `edge` ListenerSet only
      took effect after `kubectl rollout restart deploy/caddy-gateway`. The Gateway
      reconciler lists ListenerSets on demand, but nothing enqueues on their
      events: add a `Watches(&gatewayv1.ListenerSet{}, ...)` mapping to the owning
      Gateway, in the Gateway reconciler and in the HTTPRoute/GRPCRoute/TLSRoute/
      TCPRoute/UDPRoute reconcilers.
- [ ] **`ListenerSet.status.listeners` is never populated.** Accepted and
      Programmed are reported on the object, but the per-listener status list stays
      empty, so a delegated listener has no per-port condition to read.
- [ ] **Weights guard is not live on the cluster.** `637bb94` rejects a weighted
      rule whose backends land in different pools, but the deployed image
      (`v0.2.74-master-arm64`) predates it. Rebuild the arm64 image from `master`,
      then verify that a rule mixing a plain backend and an `appProtocol` backend
      with weights makes the route report the error instead of splitting.
- [ ] **Admin API certificate rotation is unverified.** The controller↔Caddy
      admin channel uses a cert-manager CSI volume (`duration: 72h`). Public
      listener certs were proven to rotate (Secret update → new `load_pem` in the
      runtime config in ~30s, zero restarts), but the 72h admin cert path was not
      exercised: neither Caddy's reload of a rotated file nor the controller's
      cached `tls.Config` has been observed across a real rotation.

## P2 — chart

- [ ] **`chart/README.md` is behind the templates.** Missing: `gateway.allowedListeners`,
      per-listener `hostname`/`allowedRoutes`/`tls` inside `listenerSets[]`, and the
      fact that ListenerSet listeners now reach the data plane Service and container
      ports (without that they were accepted and dead).
- [ ] **The internal CA is still a manifest.** `example/internal-issuer.yaml`
      (and `caddy-gateway-test/v3/00-internal-ca.yaml`) create the Issuer
      `selfsigned` → Certificate `caddy-selfsigned-ca` → Issuer `caddy` chain that
      the data plane's CSI volume requires. Either express it as chart values or
      state cert-manager + that chain as a documented prerequisite.
- [ ] **Default images do not exist publicly.** Installing with the chart
      defaults leaves the data plane and controller in ImagePullBackOff; the README
      install section should say so and show the override (registry/repository/tag).
- [ ] **`service.exposure: loadBalancer` untested.** Renders, but k3s-v3 has no
      servicelb/MetalLB, so `EXTERNAL-IP` stays pending. Needs a cluster with a real
      LB implementation or a documented limitation.
- [ ] **`service.exposure: hostPort` untested at runtime.** Only render-tested.
      Requires a `privileged` namespace (hostPort is rejected even under `baseline`)
      and `dataPlane.replicaCount: 1`, which is easy to get wrong silently.

## P3 — lab (caddy-gateway-lab)

- [ ] **The lab is not a git repository.** `charts/lab-stack/` (chart, `files/`
      with probe script and fixtures certs) and `gateway-values.yaml` exist only on
      disk. `git init` + commit so a rebuild of the fixture set does not depend on
      this machine.
- [ ] **Battery gaps worth closing.** No coverage yet for: `sessionPersistence`
      actually reaching the reverse_proxy selection policy (cookie policy absent
      from the rendered config for the GRPCRoute rule); `BackendProtocolH2C` vs
      plain HTTP on the same Service; `allowedRoutes: Same` denying a foreign
      namespace; a route whose ReferenceGrant is missing (negative test);
      `GatewayStaticAddresses` / `GatewayAddressEmpty`.

## P4 — cluster housekeeping (k3s-v3)

- [ ] **`gateway-api-crd` addon release is `failed`** (chart `1.7.1`, revision
      33746). The CRDs serve `bundle-version v1.7.0` on the experimental channel, so
      TLSRoute/TCPRoute/UDPRoute/ListenerSet/BackendTLSPolicy exist, but a failed
      addon release will be retried by the k3s manifest controller on restart and
      can reset the CRDs. Reconcile it.
- [ ] **cert-manager and the CSI driver were installed by hand** (Helm, no
      values file kept) after the namespace loss. Record the exact install in the
      skill/README so a rebuild is reproducible.
- [ ] **Traefik removal aftermath**: verify no remaining workload expects 80/443
      as node host ports (Traefik held them with `hostNetwork` before removal).

## Known-good (do not re-litigate without a reason)

- Helm-only deployment: `caddy-gateway` chart installs the Gateway, data plane,
  controller and WAF; `lab-stack` renders backends, routes, certs and the probe
  Job. No manifests applied by hand.
- 32 runtime checks green: routing, URLRewrite, method/query matching, CORS
  (GET + preflight), redirect, host rewrite, request header modifier, mirror,
  90/10 split over 200 requests, retry, reference grant, BackendTLSPolicy,
  TLS terminate/passthrough, mTLS valid-only and insecure-fallback, ListenerSet
  listener, port isolation, TCPRoute, UDPRoute, WebSocket, WAF (SQLi, XSS, clean
  traffic, CRS content-type policy), gRPC health over h2c.
- Certificate rotation through the Secret watch.
- `service.exposure` in `nodePort`, `loadBalancer` and `clusterIP` render
  correctly (only `nodePort` exercised at runtime).
