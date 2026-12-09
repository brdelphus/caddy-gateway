// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/headers"
)

// lbTestInput builds a Gateway with one HTTPRoute whose single rule points at
// the given backends, plus the Services those backends resolve to.
func lbTestInput(rule gatewayv1.HTTPRouteRule, services ...corev1.Service) *Input {
	i := prefixTestInput("lb.delphus.org", rule)
	i.Services = services
	return i
}

func lbTestService(name, clusterIP string, appProtocol *string) corev1.Service {
	return corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: corev1.ServiceSpec{
			ClusterIP: clusterIP,
			Ports: []corev1.ServicePort{{
				Port:        8080,
				AppProtocol: appProtocol,
			}},
		},
	}
}

func lbBackendRef(name string, weight *int32) gatewayv1.HTTPBackendRef {
	return gatewayv1.HTTPBackendRef{
		BackendRef: gatewayv1.BackendRef{
			BackendObjectReference: gatewayv1.BackendObjectReference{
				Name: gatewayv1.ObjectName(name),
				Port: prefixPtr(gatewayv1.PortNumber(8080)),
			},
			Weight: weight,
		},
	}
}

// TestGetHTTPServerPoolsBackends covers the bug that made weights pointless:
// one reverse_proxy handler per backendRef means the first backend answers
// everything.
func TestGetHTTPServerPoolsBackends(t *testing.T) {
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			BackendRefs: []gatewayv1.HTTPBackendRef{
				lbBackendRef("app-a", nil),
				lbBackendRef("app-b", nil),
			},
		},
		lbTestService("app-a", "10.43.0.10", nil),
		lbTestService("app-b", "10.43.0.11", nil),
	)

	out := serverRoutes(t, i)

	if strings.Count(out, `"handler":"reverse_proxy"`) != 1 {
		t.Fatalf("expected a single reverse_proxy with both upstreams, got:\n%s", out)
	}
	if !strings.Contains(out, `"dial":"10.43.0.10:8080"`) || !strings.Contains(out, `"dial":"10.43.0.11:8080"`) {
		t.Fatalf("expected both upstreams in the pool, got:\n%s", out)
	}
	// No weights were asked for, so Caddy's default selection stays in place.
	if strings.Contains(out, "weighted_round_robin") {
		t.Fatalf("expected no selection policy without weights, got:\n%s", out)
	}
}

func TestGetHTTPServerWeightedBackends(t *testing.T) {
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			BackendRefs: []gatewayv1.HTTPBackendRef{
				lbBackendRef("app-a", prefixPtr(int32(9))),
				lbBackendRef("app-b", prefixPtr(int32(1))),
			},
		},
		lbTestService("app-a", "10.43.0.10", nil),
		lbTestService("app-b", "10.43.0.11", nil),
	)

	out := serverRoutes(t, i)

	if strings.Count(out, `"handler":"reverse_proxy"`) != 1 {
		t.Fatalf("expected a single reverse_proxy, got:\n%s", out)
	}
	if !strings.Contains(out, `"policy":"weighted_round_robin"`) {
		t.Fatalf("expected the weighted round-robin policy, got:\n%s", out)
	}
	if !strings.Contains(out, `"weights":[9,1]`) {
		t.Fatalf("expected the weights in upstream order, got:\n%s", out)
	}
}

// TestGetHTTPServerSeparatesTransportPools covers backends that cannot share an
// upstream pool: a reverse_proxy has one transport.
func TestGetHTTPServerSeparatesTransportPools(t *testing.T) {
	h2c := "kubernetes.io/h2c"

	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			BackendRefs: []gatewayv1.HTTPBackendRef{
				lbBackendRef("app-a", nil),
				lbBackendRef("app-h2c", nil),
			},
		},
		lbTestService("app-a", "10.43.0.10", nil),
		lbTestService("app-h2c", "10.43.0.11", &h2c),
	)

	out := serverRoutes(t, i)

	if strings.Count(out, `"handler":"reverse_proxy"`) != 2 {
		t.Fatalf("expected one reverse_proxy per transport, got:\n%s", out)
	}
	if !strings.Contains(out, `"versions":["h2c"]`) {
		t.Fatalf("expected the h2c transport to be kept, got:\n%s", out)
	}
}

// TestGetHTTPServerRejectsWeightsAcrossPools: weights live inside one
// reverse_proxy, so a weighted rule that spans pools cannot be expressed.
// Silently rendering two handlers would send every request to the first
// upstream, which looks like a working route with a broken split.
func TestGetHTTPServerRejectsWeightsAcrossPools(t *testing.T) {
	h2c := "kubernetes.io/h2c"

	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			BackendRefs: []gatewayv1.HTTPBackendRef{
				lbBackendRef("app-a", prefixPtr(int32(9))),
				lbBackendRef("app-h2c", prefixPtr(int32(1))),
			},
		},
		lbTestService("app-a", "10.43.0.10", nil),
		lbTestService("app-h2c", "10.43.0.11", &h2c),
	)

	_, err := i.getHTTPServer(&caddyhttp.Server{}, i.Gateway.Spec.Listeners[0])
	if err == nil {
		t.Fatal("expected an error for weights spanning backend pools")
	}
	if !strings.Contains(err.Error(), "weights require") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBackendPoolKey(t *testing.T) {
	h2c := "kubernetes.io/h2c"

	if got, want := backendPoolKey("", nil, nil), "||"; got != want {
		t.Fatalf("backendPoolKey(\"\", nil, nil) = %q, want %q", got, want)
	}
	if got, want := backendPoolKey("policy", &h2c, nil), "policy|kubernetes.io/h2c|"; got != want {
		t.Fatalf("backendPoolKey = %q, want %q", got, want)
	}
	if backendPoolKey("", nil, nil) == backendPoolKey("", &h2c, nil) {
		t.Fatal("backends with different appProtocols must not share a pool")
	}

	withHeader := &headers.HeaderOps{Set: http.Header{"X-Backend": {"a"}}}
	if backendPoolKey("", nil, nil) == backendPoolKey("", nil, withHeader) {
		t.Fatal("backends with different request headers must not share a pool")
	}
	sameHeader := &headers.HeaderOps{Set: http.Header{"x-backend": {"a"}}}
	if backendPoolKey("", nil, withHeader) != backendPoolKey("", nil, sameHeader) {
		t.Fatal("header matching has to ignore case and key order")
	}
}

var _ = json.Marshal
