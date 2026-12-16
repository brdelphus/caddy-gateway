# caddy-gateway Helm chart

Installs the caddy-gateway controller and, optionally, the Caddy data plane it
programs:

- **controller** (`controller.enabled`): ServiceAccount, ClusterRole/ClusterRoleBinding,
  Role with the `caddy/config` resource used by kube-rbac-proxy, leader-election
  lease, metrics Service, Deployment.
- **data plane** (`dataPlane.enabled`): Caddy Deployment with the container ports
  derived from `gateway.listeners`, `kube-rbac-proxy` in front of the admin API
  (`:2021`), its authorization ConfigMap, a ServiceAccount bound to
  `system:auth-delegator`, and a Service whose type/ports follow the values.
  Both the Deployment and the Service carry
  `gateway.caddyserver.com/owning-gateway`, which is how the controller finds
  them.
- **Gateway** (`gateway.create`, with `gateway.allowedListeners` deciding who
  may delegate listeners to it), **ListenerSet** (`listenerSets`, one object per
  entry with per-listener `hostname`, `allowedRoutes` and `tls`) and
  **ReferenceGrant** (`referenceGrants`).

## Prerequisites

1. **Gateway API CRDs, standard channel.** Every kind the controller programs —
   `HTTPRoute`, `GRPCRoute`, `TCPRoute`, `TLSRoute`, `UDPRoute`,
   `BackendTLSPolicy`, `ListenerSet` and `ReferenceGrant` — is served from
   `gateway.networking.k8s.io/v1` in Gateway API v1.7. The standard bundle is
   enough; the experimental channel is not required and installing both makes the
   controller log `Multiple Gateway API channels are installed on the cluster`:

   ```sh
   kubectl apply -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/standard-install.yaml
   ```

2. **cert-manager + csi-driver.** The controller reads its client certificate
   from `/var/run/secrets/tls` (`ca.crt`, `tls.crt`, `tls.key`) and exits with
   `error reading ca_path: open /var/run/secrets/tls/ca.crt: no such file or
directory` when the volume is missing. The referenced Issuer (default
   `Issuer/caddy`) must exist **in the same namespace as the controller** —
   the CSI volume attributes cannot express an issuer namespace.

   ```sh
   helm install cert-manager jetstack/cert-manager -n cert-manager --create-namespace --set crds.enabled=true
   helm install cert-manager-csi-driver jetstack/cert-manager-csi-driver -n cert-manager
   ```

   That Issuer is the only thing the chart does not create by itself, so a fresh
   namespace would sit in `ContainerCreating` forever. Set
   `internalCA.enabled=true` and the chart builds the chain instead — a
   `selfSigned` Issuer, a CA `Certificate` (`isCA: true`) and the `ca` Issuer
   that the controller and the data plane point at:

   ```
   Issuer <name>-selfsigned ──▶ Certificate <name>-ca ──▶ Issuer <name>
   ```

   This is the ingress-nginx arrangement: a throwaway internal authority for the
   controller ↔ admin-API channel, while public certificates keep coming from
   Let's Encrypt through a `ClusterIssuer` of your own. The CA lives for
   `internalCA.duration` (ten years by default) and cert-manager renews it
   `renewBefore` ahead; nothing in the chart rotates it by hand.

   Leave `internalCA.enabled=false` when the namespace already has an Issuer
   named `certManager.issuerName` — a second CA there only confuses operators.

   Only set `certManager.enabled=false` if you mount the certificate yourself
   through `extraVolumes`/`extraVolumeMounts`.

3. **A LoadBalancer status on the data plane Service.** The controller only
   marks a Gateway `PROGRAMMED` when the Caddy Service has
   `status.loadBalancer.ingress` populated. On a bare metal cluster without a
   load balancer controller, either install one (MetalLB, kube-vip, k3s
   servicelb) or patch the Service status by hand.

4. **Pull credentials for the images.** Both packages this fork publishes
   (`ghcr.io/brdelphus/caddy-gateway-controller` and
   `ghcr.io/brdelphus/caddy-gateway-dataplane`) are public, so an anonymous pull
   works and `imagePullSecrets` can stay empty. If you mirror them into a private
   registry, create the pull secret **in the release namespace** (a secret in
   another namespace does nothing) and pass it by name:

   ```sh
   kubectl create secret docker-registry ghcr -n caddy-system \
     --docker-server=ghcr.io \
     --docker-username=<github-user> \
     --docker-password=<PAT with read:packages>

   helm install caddy-gateway ./chart -n caddy-system \
     --set imagePullSecrets[0].name=ghcr
   ```

   The data plane reads the same top-level `imagePullSecrets` — there is no
   separate list for it. Credentials already cached by the kubelet bypass this,
   which is why a cluster that "always worked" still fails on a fresh node.

## Install

### From the chart repository

Every chart version bump is released to GitHub Pages:

```sh
helm repo add caddy-gateway https://brdelphus.github.io/caddy-gateway
helm repo update caddy-gateway
helm install caddy-gateway caddy-gateway/caddy-gateway -n caddy-system --create-namespace
```

The controller and data plane images are built by GitHub Actions from this fork
and published to GHCR (`ghcr.io/brdelphus/caddy-gateway-controller` and
`ghcr.io/brdelphus/caddy-gateway-dataplane`). The controller tag follows
`appVersion` (plus `sha-<commit>` and `latest`); the data plane tag carries the
`caddy.Containerfile` hash.

### From a local checkout

Controller plus data plane in a fresh namespace:

```sh
helm install caddy-gateway ./chart -n caddy-system --create-namespace \
  --set gateway.create=true \
  --set 'gateway.listeners[0].name=http'  --set 'gateway.listeners[0].port=80'  --set 'gateway.listeners[0].protocol=HTTP' \
  --set 'gateway.listeners[1].name=https' --set 'gateway.listeners[1].port=443' --set 'gateway.listeners[1].protocol=HTTPS' \
  --set 'gateway.listeners[1].tls.mode=Terminate' \
  --set 'gateway.listeners[1].tls.certificateRefs[0].name=wildcard-tls'
```

### Data plane only, programmed by a controller that already runs elsewhere

`controller.enabled=false` skips the controller. The namespace still needs the
`create` verb on `caddy/config`, otherwise kube-rbac-proxy answers the controller
with `403 Forbidden (user=system:serviceaccount:<ns>:<sa>, verb=create,
resource=caddy, subresource=config)`:

```sh
helm install caddy ./chart -n data-plane \
  --set namespace.create=false --set namespace.name=data-plane \
  --set controller.enabled=false --set gatewayClass.create=false \
  --set controller.dataPlaneAccess.serviceAccount.name=caddy-gateway \
  --set controller.dataPlaneAccess.serviceAccount.namespace=caddy-system \
  --set gateway.create=true ...
```

The Gateway's `spec.addresses` are taken from the data plane Service
`status.loadBalancer.ingress`, so a cluster without a load balancer controller
leaves the Gateway without addresses (traffic still works through the Service).

## Delegated listeners

A `ListenerSet` lets another team own listeners without editing the Gateway. Two
opt-ins are needed, and forgetting either one leaves the routes attached but
dead:

1. The Gateway must accept the delegation — `gateway.allowedListeners: All`
   (or `Same`). Empty omits the field, and no ListenerSet attaches.
2. The delegated listener must accept the route — its own `allowedRoutes`
   (or the one inherited from `gateway.allowedRoutesNamespaces`).

```yaml
gateway:
  create: true
  allowedListeners: All

listenerSets:
  - name: edge
    parentRef: caddy # empty means gateway.name
    hostname: edge.example.com # applied to listeners without their own
    listeners:
      - name: edge-http
        port: 8099
        protocol: HTTP
        allowedRoutes:
          namespaces: { from: All }
      - name: edge-https
        port: 9443
        protocol: HTTPS
        hostname: secure.example.com # overrides the set-wide hostname
        tls:
          mode: Terminate
          certificateRefs:
            - kind: Secret
              name: edge-tls
```

The data plane Service and the container ports are derived from
`gateway.listeners` **and** every `listenerSets[].listeners`, so a delegated
listener gets a port without touching the data plane values.

One caveat: a route names the Gateway as its parent, never the ListenerSet. The
route picks a delegated listener by `sectionName` or `port`, and the controller
re-evaluates the attachment whenever the set changes.

## Smoke test

`smokeTest.enabled=true` deploys a throwaway Caddy backend (`<dataPlane>-smoke`),
a ClusterIP Service and an HTTPRoute on the Gateway, so a fresh cluster or a newly
attached load balancer can be proven before real traffic lands.

`smokeTest.hostname` is **optional and empty by default**: with no
`spec.hostnames` the route matches any host on the listener, so a probe needs no
domain at all. Set it only when the listener restricts hostnames, or when several
routes share one listener and each must claim its own name — a Gateway holds as
many routes as it needs, one per hostname.

```sh
helm upgrade --install caddy-gateway ./chart -n caddy-system --create-namespace \
  --set smokeTest.enabled=true
helm test caddy-gateway -n caddy-system --logs
```

One consequence worth knowing: while the smoke test is enabled with an empty
hostname, its catch-all route answers **every** host, so a request that would
otherwise return `421` returns `200` instead. That is fine for proving the path
works, but it hides a missing route — leave a hostname set (or the smoke test
off) when the goal is to confirm that unmatched hosts are rejected.

The hook pod curls the **data plane** Service in-cluster with the `Host` header,
so it covers Gateway → HTTPRoute → backend and never depends on DNS or the load
balancer being ready:

```
GET http://caddy.caddy-system.svc.cluster.local:80/ (Host: edge.lab.example.com)
status: 200
body: caddy-gateway smoke test OK
PASS
```

It is deliberately not pointed at the backend Service: curling the backend
directly returns `200` even with no route attached, which is a false pass. Pointed
at the data plane, the same probe distinguishes the three failure modes:

| Result                   | Meaning                                                    |
| ------------------------ | ---------------------------------------------------------- |
| `200` + body             | the whole in-cluster path works                            |
| `421`                    | the data plane answered, but no route matches the hostname |
| connection error / `503` | the data plane itself is not serving                       |

The port is derived from the `gateway.listeners` entry named in
`smokeTest.listenerName`, so `http` (80), `https` (443) and custom ports all work
without a second value; `smokeTest.test.scheme: https` adds `curl -k`, since a
smoke run hits a certificate the client cannot verify yet.

To check the load balancer itself, curl its address with the same `Host`.

Two deliberate choices: the backend listens on `8080` so the pod needs no
capability (`NET_BIND_SERVICE`) and stays admissible under the restricted Pod
Security Standard, and the backend image is Caddy rather than a generic web
server, so the probe exercises the same software the data plane runs.

Leave it disabled in production — it is a probe, not a workload.

## Values

`values.yaml` is the annotated menu: every key is documented in place, with the shipped
value, an example of the alternative and why the option exists. Section 10 of that file
lists what the controller supports through Gateway API objects (HTTPRoute filters,
GRPCRoute, TLSRoute, TCPRoute, UDPRoute, BackendTLSPolicy), which are not chart values.

The table below is the quick reference.

| Key                                                                                   | Default                                                                           | Description                                                                                                                      |
| ------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `namespace.create`                                                                    | `true`                                                                            | Create the namespace.                                                                                                            |
| `namespace.name`                                                                      | `caddy-system`                                                                    | Namespace for everything; defaults to the release namespace.                                                                     |
| `serviceAccount.create`                                                               | `true`                                                                            | Create the controller ServiceAccount.                                                                                            |
| `controller.enabled`                                                                  | `true`                                                                            | Install the controller (Deployment, RBAC, metrics Service).                                                                      |
| `controller.dataPlaneAccess.serviceAccount.{name,namespace}`                          | empty                                                                             | When `controller.enabled=false`, bind that ServiceAccount to a Role granting `create` on `caddy/config` in this namespace.       |
| `gatewayClass.create` / `.name`                                                       | `true` / `caddy`                                                                  | GatewayClass toggle and name.                                                                                                    |
| `leaderElection.enabled` / `.leaseName`                                               | `true` / `657d83d7.caddyserver.com`                                               | `--leader-elect` and the lease granted in the Role.                                                                              |
| `image.registry` / `.repository` / `.tag`                                             | `ghcr.io` / `brdelphus/caddy-gateway-controller` / `v0.2.90`                      | Controller image (multi-arch, public).                                                                                           |
| `certManager.*`                                                                       | `enabled: true`, `issuerName: caddy`                                              | Client certificate for the controller (CSI volume).                                                                              |
| `internalCA.enabled` / `.issuerName`                                                  | `false` / `""` (= `certManager.issuerName`)                                       | Chart creates the `selfSigned` Issuer → CA Certificate → `ca` Issuer chain instead of expecting one.                             |
| `internalCA.duration` / `.renewBefore`                                                | `87600h` / `8760h`                                                                | Lifetime and renewal window of that internal CA.                                                                                 |
| `metrics.enabled` / `.port`                                                           | `true` / `8080`                                                                   | Metrics Service.                                                                                                                 |
| `metrics.serviceMonitor.*`                                                            | `enabled: false`, `namespace: monitoring`                                         | ServiceMonitor do controller (`job="caddy-gateway"`); ponha as labels que seu Prometheus seleciona.                              |
| `dataPlane.metrics.enabled`                                                           | `false`                                                                           | Service headless `<dataplane>-dataplane-metrics` (porta do kube-rbac-proxy) + Role `get` em `caddy/config`.                      |
| `dataPlane.metrics.serviceMonitor.*`                                                  | `enabled: false`, `namespace: monitoring`                                         | ServiceMonitor do data plane (`job="caddy-dataplane-metrics"`): https + bearer token + TLS skip-verify.                          |
| `dataPlane.metrics.prometheus.serviceAccount.*`                                       | `""` / `monitoring`                                                               | ServiceAccount cujo token o scrape usa; sem ela o kube-rbac-proxy devolve 403.                                                   |
| `grafanaDashboards.enabled` / `.namespace`                                            | `false` / `""`                                                                    | ConfigMap com o dashboard (`grafana_dashboard=1`); o sidecar do kps carrega em General.                                          |
| `dataPlane.enabled`                                                                   | `true`                                                                            | Install the Caddy data plane.                                                                                                    |
| `dataPlane.name`                                                                      | `caddy`                                                                           | Name of the data plane Deployment/Service.                                                                                       |
| `dataPlane.replicaCount` / `.strategy`                                                | `1` / `Recreate`                                                                  | `Recreate` because the listeners may use host ports.                                                                             |
| `dataPlane.image.{registry,repository,tag}`                                           | `ghcr.io/brdelphus/caddy-gateway-dataplane` / `caddy-2.11.9`                      | Image with caddy-l4, coraza and request-mirror.                                                                                  |
| `dataPlane.serviceAccount.{create,name}`                                              | `true` / empty (data plane name)                                                  | ServiceAccount for the pods; bound to `system:auth-delegator`.                                                                   |
| `dataPlane.podSecurityContext`                                                        | `runAsUser 1000`, `fsGroup 100`, `RuntimeDefault`, `ip_unprivileged_port_start=0` | Non-root ports 80/443 and readable CSI files (`ca.crt` is mode 0600, so the `fsGroup` matters).                                  |
| `dataPlane.admin.port` / `.rbacProxy.port`                                            | `2019` / `2021`                                                                   | Caddy admin API and the TLS proxy in front of it.                                                                                |
| `dataPlane.admin.rbacProxy.{enabled,image,certManager,tlsSecret,authorization}`       | enabled, cert from CSI, `caddy/config`                                            | The proxy is not optional: the admin API has no authentication of its own.                                                       |
| `service.exposure` / `.nodePorts`                                                     | `loadBalancer` / auto                                                             | How clients reach the data plane: `loadBalancer`, `nodePort`, `clusterIP` or `hostPort`.                                         |
| `gateway.create` / `.name` / `.className` / `.addresses` / `.allowedRoutesNamespaces` | `false` / `caddy` / `caddy`                                                       | Optional Gateway.                                                                                                                |
| `gateway.listeners[]`                                                                 | two entries (`http`, `https`)                                                     | `name`, `port`, `protocol`, `hostname`, `allowedRoutes`, `tls`.                                                                  |
| `gateway.listeners[].allowedRoutes`                                                   | inherited from `gateway.allowedRoutesNamespaces`                                  | Which namespaces may attach routes to this listener.                                                                             |
| `gateway.allowedListeners`                                                            | empty                                                                             | `All` / `Same` / empty: whether a ListenerSet may attach to this Gateway.                                                        |
| `gateway.tls.frontend.{default,perPort}`                                              | empty                                                                             | `AllowValidOnly` / `AllowInsecureFallback` for client-certificate validation.                                                    |
| `listenerSets[]`                                                                      | empty                                                                             | `name`, `parentRef`, set-wide `hostname`, and `listeners[]` with `name`, `port`, `protocol`, `hostname`, `allowedRoutes`, `tls`. |
| `referenceGrants[]`                                                                   | empty                                                                             | Optional ReferenceGrant objects.                                                                                                 |
| `smokeTest.enabled` / `.hostname` / `.listenerName`                                   | `false` / `""` (any host) / `http`                                                | Throwaway Caddy backend + Service + HTTPRoute on the Gateway, to prove the exposure path. See [Smoke test](#smoke-test).         |
| `smokeTest.backend.port` / `.body`                                                    | `8080` / `caddy-gateway smoke test OK`                                            | Unprivileged backend port, and the body it answers (also what the hook asserts).                                                 |
| `smokeTest.test.enabled` / `.scheme` / `.port`                                        | `true` / `http` / derived from the listener                                       | `helm test` pod that curls the **data plane** Service in-cluster with the right `Host` header.                                   |
| `smokeTest.test.expectedBody`                                                         | same as `smokeTest.body`                                                          | Body the hook asserts after checking for `200`.                                                                                  |

`service.exposure` decides how clients reach the data plane — one selector instead
of colouring `service.type` and the pod's host ports independently:

| `service.exposure`       | Service type   | host ports | when                                                                               |
| ------------------------ | -------------- | ---------- | ---------------------------------------------------------------------------------- |
| `loadBalancer` (default) | `LoadBalancer` | off        | a cloud CCM or a manually managed LB sits in front                                 |
| `nodePort`               | `NodePort`     | off        | the LB is created outside Kubernetes; `service.nodePorts` pins a port per listener |
| `clusterIP`              | `ClusterIP`    | off        | in-cluster only, reached through another proxy                                     |
| `hostPort`               | `ClusterIP`    | on         | bare metal: the CNI binds the node's ports directly                                |

Anything else fails the render.

`hostPort` is the one case that still renders a Service: the data plane Service
is how the controller discovers the pod's endpoints, so it stays as ClusterIP
while the ports are bound on the node. It also needs `dataPlane.replicaCount: 1`,
`strategy: Recreate` and a PodSecurity level that allows hostPort.

Note on image tags: `ghcr.io/brdelphus/caddy-gateway-controller` publishes
`latest`, the tag matching `appVersion` (`v0.2.90`) and `sha-<commit>`, all as
multi-arch manifests (`linux/amd64` + `linux/arm64`). The old `caddy-gateway`
package stopped at `v0.2.90` and is not written to any more (its versions were
created by a PAT login, and the Actions token is refused there with
`permission_denied: read_package`); the leftover `v0.2.7x-*-arm64` tags were
removed, so overriding `image.tag` with one of them leaves the pod in
`ImagePullBackOff`.

## Verified

`helm lint` and `helm template` are clean. The chart was installed twice in a
lab: controller plus data plane with a Gateway, and data plane alone in a second
namespace programmed by a controller installed elsewhere. In both cases the pod
reached `2/2 Running`, the client certificate was issued by the referenced
issuer, the Gateway reported `Programmed=True`, and requests through the Service
returned `200 OK` on the plain HTTP listener and on the TLS listener terminated
with the referenced Secret.

The smoke test was exercised on a 4-node arm64 cluster exposed through an OCI
Flexible Load Balancer: `helm test` returned `PASS` against the data plane, and
the same `Host` through the load balancer's public address returned the backend
body with `Via: 1.1 Caddy`.
