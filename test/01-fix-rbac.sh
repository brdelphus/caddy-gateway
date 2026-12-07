#!/bin/bash
# Correções de RBAC que o example/operator.yaml do upstream não traz e que o
# controller exige (descobertas no teste de 07/dez/2026, k3s v1.37.3):
#   1. CRDs: o ClusterRole dá só 'get', mas main.go:294 chama List -> CrashLoopBackOff.
#   2. EndpointSlices: o cache do controller-runtime não consegue listar/watch
#      discovery.k8s.io/endpointslices -> "Failed to watch" em loop.
set -eu
if ! kubectl get clusterrole caddy-system:caddy-gateway -o jsonpath='{.rules}' | grep -q '"list","watch"' ; then :; fi

kubectl patch clusterrole caddy-system:caddy-gateway --type=json -p='[
  {"op":"add","path":"/rules/1/verbs/-","value":"list"}
]' >/dev/null 2>&1 || true

kubectl patch clusterrole caddy-system:caddy-gateway --type=json -p='[
  {"op":"add","path":"/rules/-","value":{"apiGroups":["discovery.k8s.io"],"resources":["endpointslices"],"verbs":["get","list","watch"]}}
]' >/dev/null 2>&1 || true

echo "RBAC do caddy-gateway corrigido:"
kubectl get clusterrole caddy-system:caddy-gateway -o json | python3 -c 'import json,sys; [print(" ", r) for r in json.load(sys.stdin)["rules"] if r.get("resources") in (["customresourcedefinitions"],["endpointslices"])]'
