// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/reverseproxy"
)

func ptr[T any](v T) *T { return &v }

func grpcTestGateway(listeners ...gatewayv1.Listener) *gatewayv1.Gateway {
	return &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec:       gatewayv1.GatewaySpec{Listeners: listeners},
	}
}

func grpcTestService(name, clusterIP string, port int32) corev1.Service {
	return corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "demo"},
		Spec: corev1.ServiceSpec{
			ClusterIP: clusterIP,
			Ports:     []corev1.ServicePort{{Name: "grpc", Port: port}},
		},
	}
}

// grpcTestRoute builds a GRPCRoute attached to the given Gateway listener with
// an Accepted status written by this controller.
func grpcTestRoute(section gatewayv1.SectionName, rules []gatewayv1.GRPCRouteRule) gatewayv1.GRPCRoute {
	return gatewayv1.GRPCRoute{
		ObjectMeta: metav1.ObjectMeta{Name: "whoami-grpc", Namespace: "demo"},
		Spec: gatewayv1.GRPCRouteSpec{
			CommonRouteSpec: gatewayv1.CommonRouteSpec{
				ParentRefs: []gatewayv1.ParentReference{{
					Name:        "caddy",
					Namespace:   ptr(gatewayv1.Namespace("caddy-system")),
					SectionName: ptr(section),
				}},
			},
			Hostnames: []gatewayv1.Hostname{"grpc.delphus.org"},
			Rules:     rules,
		},
		Status: gatewayv1.GRPCRouteStatus{
			RouteStatus: gatewayv1.RouteStatus{
				Parents: []gatewayv1.RouteParentStatus{{
					ParentRef: gatewayv1.ParentReference{
						Name:        "caddy",
						Namespace:   ptr(gatewayv1.Namespace("caddy-system")),
						SectionName: ptr(section),
					},
					ControllerName: gateway.ControllerName,
					Conditions: []metav1.Condition{{
						Type:   string(gatewayv1.RouteConditionAccepted),
						Status: metav1.ConditionTrue,
					}},
				}},
			},
		},
	}
}

func TestGetGRPCRoutesMethodMatch(t *testing.T) {
	listener := gatewayv1.Listener{
		Name:     "http",
		Port:     80,
		Protocol: gatewayv1.HTTPProtocolType,
	}
	gw := grpcTestGateway(listener)

	i := &Input{
		Gateway: gw,
		Services: []corev1.Service{
			grpcTestService("whoami-grpc", "10.43.57.28", 9000),
		},
		GRPCRoutes: []gatewayv1.GRPCRoute{grpcTestRoute("http", []gatewayv1.GRPCRouteRule{{
			Matches: []gatewayv1.GRPCRouteMatch{{
				Method: &gatewayv1.GRPCMethodMatch{
					Type:    ptr(gatewayv1.GRPCMethodMatchExact),
					Service: ptr("api.v1.Users"),
					Method:  ptr("Get"),
				},
			}},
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
	if len(routes) != 1 {
		t.Fatalf("expected 1 route, got %d", len(routes))
	}

	route := routes[0]
	if len(route.MatcherSets) != 1 || len(route.MatcherSets[0].Host) != 1 || route.MatcherSets[0].Host[0] != "grpc.delphus.org" {
		t.Fatalf("expected a host matcher for grpc.delphus.org, got %+v", route.MatcherSets)
	}
	if len(route.Handlers) != 1 {
		t.Fatalf("expected 1 handler (the rule subroute), got %d", len(route.Handlers))
	}

	subroute, ok := route.Handlers[0].(*caddyhttp.Subroute)
	if !ok {
		t.Fatalf("expected a *caddyhttp.Subroute, got %T", route.Handlers[0])
	}
	if len(subroute.Routes) != 1 {
		t.Fatalf("expected 1 subroute rule, got %d", len(subroute.Routes))
	}

	rule := subroute.Routes[0]
	if len(rule.MatcherSets) != 1 {
		t.Fatalf("expected 1 matcher set, got %d", len(rule.MatcherSets))
	}
	matcher := rule.MatcherSets[0]
	if len(matcher.Path) != 1 || matcher.Path[0] != "/api.v1.Users/Get" {
		t.Fatalf("expected path match /api.v1.Users/Get, got %+v", matcher.Path)
	}
	if matcher.Protocol != caddyhttp.MatchProtocol("grpc") {
		t.Fatalf("expected protocol match grpc, got %q", matcher.Protocol)
	}

	if len(rule.Handlers) != 1 {
		t.Fatalf("expected 1 handler, got %d", len(rule.Handlers))
	}
	proxy, ok := rule.Handlers[0].(*reverseproxy.Handler)
	if !ok {
		t.Fatalf("expected a *reverseproxy.Handler, got %T", rule.Handlers[0])
	}
	if len(proxy.Upstreams) != 1 || proxy.Upstreams[0].Dial != "10.43.57.28:9000" {
		t.Fatalf("expected upstream 10.43.57.28:9000, got %+v", proxy.Upstreams)
	}
	transport, ok := proxy.Transport.(*reverseproxy.HTTPTransport)
	if !ok {
		t.Fatalf("expected an *HTTPTransport, got %T", proxy.Transport)
	}
	if len(transport.Versions) != 1 || transport.Versions[0] != "h2c" {
		t.Fatalf("expected h2c transport, got %+v", transport.Versions)
	}
}

func TestGetGRPCRoutesServiceOnlyMatch(t *testing.T) {
	listener := gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}
	gw := grpcTestGateway(listener)

	i := &Input{
		Gateway:  gw,
		Services: []corev1.Service{grpcTestService("whoami-grpc", "10.43.57.28", 9000)},
		GRPCRoutes: []gatewayv1.GRPCRoute{grpcTestRoute("http", []gatewayv1.GRPCRouteRule{{
			Matches: []gatewayv1.GRPCRouteMatch{{
				Method: &gatewayv1.GRPCMethodMatch{Service: ptr("api.v1.Users")},
			}},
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
	subroute, ok := routes[0].Handlers[0].(*caddyhttp.Subroute)
	if !ok {
		t.Fatalf("expected a *caddyhttp.Subroute, got %T", routes[0].Handlers[0])
	}
	matcher := subroute.Routes[0].MatcherSets[0]
	if len(matcher.Path) != 1 || matcher.Path[0] != "/api.v1.Users/*" {
		t.Fatalf("expected prefix path /api.v1.Users/*, got %+v", matcher.Path)
	}
}

func TestGetGRPCRoutesNoMatchesIsCatchAll(t *testing.T) {
	listener := gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}
	gw := grpcTestGateway(listener)

	i := &Input{
		Gateway:  gw,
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
	if len(routes) != 1 {
		t.Fatalf("expected 1 route, got %d", len(routes))
	}
	// A rule without matches has no subroute: the handler sits on the route.
	if _, ok := routes[0].Handlers[0].(*reverseproxy.Handler); !ok {
		t.Fatalf("expected the reverse_proxy on the route, got %T", routes[0].Handlers[0])
	}
}

func TestGetGRPCRoutesSkipsOtherListener(t *testing.T) {
	httpListener := gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}
	httpsListener := gatewayv1.Listener{Name: "https", Port: 443, Protocol: gatewayv1.HTTPSProtocolType}
	gw := grpcTestGateway(httpListener, httpsListener)

	i := &Input{
		Gateway:  gw,
		Services: []corev1.Service{grpcTestService("whoami-grpc", "10.43.57.28", 9000)},
		GRPCRoutes: []gatewayv1.GRPCRoute{grpcTestRoute("https", []gatewayv1.GRPCRouteRule{{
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

	routes, err := i.getGRPCRoutes(httpListener)
	if err != nil {
		t.Fatalf("getGRPCRoutes: %v", err)
	}
	if len(routes) != 0 {
		t.Fatalf("expected no routes on the http listener, got %d", len(routes))
	}
}

func TestGetGRPCRoutesMissingBackend(t *testing.T) {
	listener := gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}
	gw := grpcTestGateway(listener)

	i := &Input{
		Gateway: gw,
		// The Service referenced by the route does not exist in the cache.
		GRPCRoutes: []gatewayv1.GRPCRoute{grpcTestRoute("http", []gatewayv1.GRPCRouteRule{{
			BackendRefs: []gatewayv1.GRPCBackendRef{{
				BackendRef: gatewayv1.BackendRef{
					BackendObjectReference: gatewayv1.BackendObjectReference{
						Name: "does-not-exist",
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
	if len(routes) != 0 {
		t.Fatalf("expected the route to be skipped, got %d routes", len(routes))
	}
}

func TestGetHTTPServerEnablesH2CForCleartextGRPC(t *testing.T) {
	listener := gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}
	gw := grpcTestGateway(listener)

	i := &Input{
		Gateway:  gw,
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

	server, err := i.getHTTPServer(&caddyhttp.Server{}, listener)
	if err != nil {
		t.Fatalf("getHTTPServer: %v", err)
	}

	// A cleartext listener carrying a gRPC route has to offer h2c, gRPC does
	// not exist on HTTP/1.1.
	hasH2C := false
	for _, p := range server.Protocols {
		if p == "h2c" {
			hasH2C = true
		}
	}
	if !hasH2C {
		t.Fatalf("expected h2c in the cleartext listener protocols, got %+v", server.Protocols)
	}
}

func TestGetHTTPServerKeepsDefaultProtocolsWithoutGRPCRoutes(t *testing.T) {
	listener := gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}
	gw := grpcTestGateway(listener)

	i := &Input{Gateway: gw}

	server, err := i.getHTTPServer(&caddyhttp.Server{}, listener)
	if err != nil {
		t.Fatalf("getHTTPServer: %v", err)
	}
	if len(server.Protocols) != 0 {
		t.Fatalf("expected the default protocols to be left untouched, got %+v", server.Protocols)
	}
}
