// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/reverseproxy"
)

func TestSessionSelectionPolicy(t *testing.T) {
	cases := map[string]struct {
		in   *gatewayv1.SessionPersistence
		want any
	}{
		"no session persistence": {
			in:   nil,
			want: nil,
		},
		"cookie with the defaults": {
			in: &gatewayv1.SessionPersistence{},
			want: cookieHashSelection{
				Policy: "cookie",
			},
		},
		"cookie with a name": {
			in: &gatewayv1.SessionPersistence{
				SessionName: ptr("sessao"),
			},
			want: cookieHashSelection{
				Policy: "cookie",
				Name:   "sessao",
			},
		},
		"cookie with an absolute timeout": {
			in: &gatewayv1.SessionPersistence{
				SessionName:     ptr("sessao"),
				AbsoluteTimeout: ptr(gatewayv1.Duration("1h")),
				CookieConfig: &gatewayv1.CookieConfig{
					LifetimeType: ptr(gatewayv1.PermanentCookieLifetimeType),
				},
			},
			want: cookieHashSelection{
				Policy: "cookie",
				Name:   "sessao",
				MaxAge: 3600 * 1000000000,
			},
		},
		"header": {
			in: &gatewayv1.SessionPersistence{
				Type:        ptr(gatewayv1.HeaderBasedSessionPersistence),
				SessionName: ptr("X-Sessao"),
			},
			want: headerHashSelection{
				Policy: "header",
				Field:  "X-Sessao",
			},
		},
		"header without a name cannot be programmed": {
			in: &gatewayv1.SessionPersistence{
				Type: ptr(gatewayv1.HeaderBasedSessionPersistence),
			},
			want: nil,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := sessionSelectionPolicy(tc.in)
			if got != tc.want {
				t.Fatalf("expected %+v, got %+v", tc.want, got)
			}
		})
	}
}

// TestGetGRPCRoutesSessionPersistence makes sure the policy reaches the
// generated config, on the reverse_proxy that carries the upstream pool.
func TestGetGRPCRoutesSessionPersistence(t *testing.T) {
	listener := gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}

	i := &Input{
		Gateway:  grpcTestGateway(listener),
		Services: []corev1.Service{grpcTestService("whoami-grpc", "10.43.57.28", 9000)},
		GRPCRoutes: []gatewayv1.GRPCRoute{grpcTestRoute("http", []gatewayv1.GRPCRouteRule{{
			BackendRefs: []gatewayv1.GRPCBackendRef{{
				BackendRef: gatewayv1.BackendRef{
					BackendObjectReference: gatewayv1.BackendObjectReference{
						Name: "whoami-grpc",
						Port: ptr(gatewayv1.PortNumber(9000)),
					},
				},
			}},
			SessionPersistence: &gatewayv1.SessionPersistence{
				SessionName:     ptr("sessao"),
				AbsoluteTimeout: ptr(gatewayv1.Duration("30m")),
			},
		}})},
	}

	routes, err := i.getGRPCRoutes(listener)
	if err != nil {
		t.Fatalf("getGRPCRoutes: %v", err)
	}
	if len(routes) != 1 || len(routes[0].Handlers) != 1 {
		t.Fatalf("expected 1 route with 1 handler, got %+v", routes)
	}

	// The rule has no matches, so its handler is emitted straight into the
	// route instead of inside a subroute.
	proxy, ok := routes[0].Handlers[0].(*reverseproxy.Handler)
	if !ok {
		t.Fatalf("expected a *reverseproxy.Handler, got %T", routes[0].Handlers[0])
	}
	if proxy.LoadBalancing == nil {
		t.Fatal("expected a load balancing config carrying the session policy")
	}

	// What matters is the JSON Caddy receives, not the Go struct.
	raw, err := json.Marshal(proxy.LoadBalancing.SelectionPolicy)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded struct {
		Policy string `json:"policy"`
		Name   string `json:"name"`
		MaxAge int64  `json:"max_age"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	if decoded.Policy != "cookie" {
		t.Fatalf("expected the cookie selection policy, got %q", decoded.Policy)
	}
	if decoded.Name != "sessao" {
		t.Fatalf("expected cookie name sessao, got %q", decoded.Name)
	}
	if decoded.MaxAge != int64(30*60*1000000000) {
		t.Fatalf("expected a 30m max_age, got %d", decoded.MaxAge)
	}
}

// TestGetGRPCRoutesWithoutSessionPersistence keeps the default selection in
// place: a route that does not ask for affinity must not get a policy.
func TestGetGRPCRoutesWithoutSessionPersistence(t *testing.T) {
	listener := gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}

	i := &Input{
		Gateway:  grpcTestGateway(listener),
		Services: []corev1.Service{grpcTestService("whoami-grpc", "10.43.57.28", 9000)},
		GRPCRoutes: []gatewayv1.GRPCRoute{grpcTestRoute("http", []gatewayv1.GRPCRouteRule{{
			BackendRefs: []gatewayv1.GRPCBackendRef{{
				BackendRef: gatewayv1.BackendRef{
					BackendObjectReference: gatewayv1.BackendObjectReference{
						Name: "whoami-grpc",
						Port: ptr(gatewayv1.PortNumber(9000)),
					},
				},
			}},
		}})},
	}

	routes, err := i.getGRPCRoutes(listener)
	if err != nil {
		t.Fatalf("getGRPCRoutes: %v", err)
	}
	if len(routes) != 1 || len(routes[0].Handlers) != 1 {
		t.Fatalf("expected 1 route with 1 handler, got %+v", routes)
	}
	proxy, ok := routes[0].Handlers[0].(*reverseproxy.Handler)
	if !ok {
		t.Fatalf("expected a *reverseproxy.Handler, got %T", routes[0].Handlers[0])
	}
	if proxy.LoadBalancing != nil {
		t.Fatalf("expected no load balancing config, got %+v", *proxy.LoadBalancing)
	}

	var _ caddyhttp.Handler = proxy
}
