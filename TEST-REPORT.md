# caddy-gateway on the local k3s test node (insight)

Test run of <https://github.com/butlergroup/caddy-gateway> — a Kubernetes Gateway API
implementation that programs Caddy through its Admin REST API — on the throwaway
single-node k3s in `insight`.

**Result: works, but only after four fixes.** The upstream `example/` manifests do not
deploy cleanly against a current cluster.

## Environment

- k3s v1.37.3+k3s1, Void Linux, single node `insight` (192.168.0.20)
- Traefik and ServiceLB disabled; pod/service CIDRs 10.142/10.143
- cert-manager v1.21.3 + cert-manager-csi-driver v0.16.1 (Helm, jetstack repo)
- Gateway API CRDs **v1.4.1** (experimental bundle) — see fix 2
- controller image `ghcr.io/butlergroup/caddy-gateway:latest`, caddy `caddy-2.11.3`

## Fixes needed (the interesting part)

### 1. RBAC is incomplete in `example/operator.yaml`

Two permissions the controller actually needs are missing, and both are fatal:

- `apiextensions.k8s.io/customresourcedefinitions`: role grants `get` only, but `main.go:294`
  calls **List** → `CrashLoopBackOff` at startup.
- `discovery.k8s.io/endpointslices`: not present at all; the controller-runtime cache
  loops on `Failed to watch ... cannot list resource "endpointslices"`.

Applied by `test/01-fix-rbac.sh`. **Re-run it after every `kubectl apply -f example/operator.yaml`** —
the apply reverts the ClusterRole.

### 2. It only boots with Gateway API CRDs v1.4.x

`checkCRDs()` compares each CRD's `spec.versions[0].name` against a hard-coded list
(`ReferenceGrant` is expected at **v1beta1**). Gateway API v1.5+ lists `v1` first, so the
controller reports `missing crd: gateway.networking.k8s.io/v1beta1 ReferenceGrant` and dies.

- The k3s addon `gateway-api-crd` ships v1.7.x → incompatible.
- Downgrading in place is refused by the API server (`v1` was a storage version for
  tcp/udp/tlsroutes), so the CRDs have to be deleted and re-created:

```sh
sudo -n bash -c 'sed -i "s/^  - servicelb$/  - servicelb\n  - gateway-api-crd/" /etc/rancher/k3s/config.yaml'
kubectl delete helmchart gateway-api-crd -n kube-system
kubectl delete crd $(kubectl get crd -o name | grep gateway.networking | cut -d/ -f2)
kubectl apply --server-side=true -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.4.1/experimental-install.yaml
```

`--server-side=true` is mandatory: the HTTPRoute CRD exceeds the 262144-byte
`last-applied-configuration` annotation limit.

### 3. `example/caddy.yaml` points at images/args that do not exist

- `ghcr.io/butlergroup/caddy-gateway:caddy-2.8.4` → **not found**; the only caddy tag
  published is `caddy-2.11.3`.
- that image is the stock Caddy image with **no ENTRYPOINT**, so `args: [run]` makes the
  kubelet exec a binary called `run` → `StartError: exec: "run": executable file not found`.
  It needs `args: [caddy, run]`.
- chart values point at `docker.io/butlergroup/caddy-gateway`, which does not exist —
  images live on GHCR.

`test/caddy.yaml` is the patched copy: 1 replica (single node), the fixed image and args.

### 4. No LoadBalancer ⇒ Gateway never becomes Programmed

`setAddressStatus()` reads `svc.Status.LoadBalancer.Ingress` of the Caddy Service. With
ServiceLB disabled that stays empty → `Programmed=False`.

The API server refuses to set `status.loadBalancer.ingress` unless `spec.type=LoadBalancer`,
so the workaround is: keep the Service of type LoadBalancer (NodePorts are still
allocated) and write the status by hand:

```sh
kubectl -n caddy-system patch svc caddy --type=merge -p '{"spec":{"type":"LoadBalancer"}}'
kubectl -n caddy-system patch svc caddy --subresource=status --type=merge \
  -p '{"status":{"loadBalancer":{"ingress":[{"ip":"192.168.0.20"}]}}}'
```

Any real load-balancer implementation (ServiceLB, MetalLB) makes this unnecessary.

## Smoke test

```sh
kubectl apply -f test/00-issuer.yaml      # selfSigned→CA Issuer chain, all in caddy-system
kubectl apply -f example/operator.yaml
bash test/01-fix-rbac.sh
kubectl apply -f test/caddy.yaml
kubectl apply -f test/app.yaml            # Gateway + whoami + HTTPRoute (host demo.local)

curl -H 'Host: demo.local' http://192.168.0.20:31993/    # 200, whoami response, Via: 1.1 Caddy
curl -o /dev/null -w '%{http_code}\n' -H 'Host: nope' http://192.168.0.20:31993/  # 421
```

Live reconciliation (the point of the project) — patching the HTTPRoute hostname flips the
response with **zero pod restarts**:

```
demo2.local -> 200
demo.local  -> 421
```

## Also note

- `example/internal-issuer.yaml` puts the CA `Certificate` in namespace `cert-manager`
  while the `selfsigned` Issuer lives in `caddy-system`; `issuerRef` has no namespace field,
  so the Certificate never becomes Ready. `test/00-issuer.yaml` moves everything into
  `caddy-system`.
- HTTPS/Gateway-TLS was not exercised: the example's ACME path needs public DNS and the
  cert-manager Gateway shim. The mTLS channel controller↔Caddy (CSI driver + kube-rbac-proxy
  on 2021) does work as designed.

## Teardown

```sh
kubectl delete -f test/app.yaml
kubectl delete -f test/caddy.yaml
kubectl delete -f example/operator.yaml
helm -n cert-manager uninstall csi-driver cert-manager
kubectl delete ns demo caddy-system
kubectl delete clusterrole caddy-system:caddy caddy-system:caddy-gateway \
  clusterrolebinding caddy-system:caddy caddy-system:caddy-gateway
```
