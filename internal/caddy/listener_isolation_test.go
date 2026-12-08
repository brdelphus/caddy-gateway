// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
)

// isolatedRoute builds a route attached to a single listener, pointing at one
// backend, already accepted by this controller.
func isolatedRoute(name, listener, backend string) gatewayv1.HTTPRoute {
	return gatewayv1.HTTPRoute{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "caddy-system"},
		Spec: gatewayv1.HTTPRouteSpec{
			CommonRouteSpec: gatewayv1.CommonRouteSpec{
				ParentRefs: []gatewayv1.ParentReference{{
					Name:        "caddy",
					SectionName: prefixPtr(gatewayv1.SectionName(listener)),
				}},
			},
			Rules: []gatewayv1.HTTPRouteRule{{BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef(backend, nil)}}},
		},
		Status: gatewayv1.HTTPRouteStatus{
			RouteStatus: gatewayv1.RouteStatus{
				Parents: []gatewayv1.RouteParentStatus{{
					ParentRef: gatewayv1.ParentReference{
						Name:        "caddy",
						SectionName: prefixPtr(gatewayv1.SectionName(listener)),
					},
					ControllerName: gateway.ControllerName,
				}},
			},
		},
	}
}

// isolationTestInput builds a Gateway with two listeners that share port 80:
// "wide" has no hostname (so its route is a catch-all) and "narrow" claims
// iso.delphus.org. Each listener has its own route pointing at a distinct
// backend, so the generated config shows which route answers what.
func isolationTestService(name, clusterIP string) corev1.Service {
	svc := lbTestService(name, clusterIP, nil)
	svc.Namespace = "caddy-system"
	return svc
}

func isolationTestInput() *Input {
	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{
			Listeners: []gatewayv1.Listener{
				{Name: "wide", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
				{
					Name:     "narrow",
					Port:     80,
					Protocol: gatewayv1.HTTPProtocolType,
					Hostname: prefixPtr(gatewayv1.Hostname("iso.delphus.org")),
				},
			},
		},
	}

	return &Input{
		Gateway: gw,
		HTTPRoutes: []gatewayv1.HTTPRoute{
			isolatedRoute("rota-wide", "wide", "wide"),
			isolatedRoute("rota-narrow", "narrow", "narrow"),
		},
		Services: []corev1.Service{
			isolationTestService("wide", "10.43.0.10"),
			isolationTestService("narrow", "10.43.0.11"),
		},
	}
}

// TestGetHTTPServerIsolatesListenersOnTheSamePort covers GatewayHTTPListenerIsolation.
//
// Two listeners can share a port — Caddy binds one server per address, so both
// sets of routes land in the same server. The listener without a hostname
// produces a catch-all route, and if that route is programmed first it answers
// traffic that belongs to the listener claiming the hostname.
func TestGetHTTPServerIsolatesListenersOnTheSamePort(t *testing.T) {
	i := isolationTestInput()

	s, err := i.getHTTPServer(&caddyhttp.Server{}, i.Gateway.Spec.Listeners[0])
	if err != nil {
		t.Fatalf("listener wide: %v", err)
	}
	s, err = i.getHTTPServer(s, i.Gateway.Spec.Listeners[1])
	if err != nil {
		t.Fatalf("listener narrow: %v", err)
	}

	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	cfg := string(out)

	narrow := strings.Index(cfg, `"10.43.0.11:8080"`)
	wide := strings.Index(cfg, `"10.43.0.10:8080"`)
	if narrow < 0 || wide < 0 {
		t.Fatalf("both routes should be programmed, got:\n%s", cfg)
	}
	if narrow > wide {
		t.Fatalf("the catch-all route is programmed before the route that claims its hostname, so it swallows iso.delphus.org:\n%s", cfg)
	}
}

// TestGetHTTPServerKeepsRouteOrderWithinAListener makes sure the isolation
// ordering does not reorder rules that belong to the same listener: rule order
// inside a listener is meaningful to the API.
func TestGetHTTPServerKeepsRouteOrderWithinAListener(t *testing.T) {
	i := isolationTestInput()
	route := &i.HTTPRoutes[0]
	route.Spec.Rules = []gatewayv1.HTTPRouteRule{
		{
			Matches: []gatewayv1.HTTPRouteMatch{{
				Path: &gatewayv1.HTTPPathMatch{
					Type:  prefixPtr(gatewayv1.PathMatchPathPrefix),
					Value: prefixPtr("/api"),
				},
			}},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("api", nil)},
		},
		{BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("resto", nil)}},
	}
	i.Services = append(i.Services,
		isolationTestService("api", "10.43.0.20"),
		isolationTestService("resto", "10.43.0.21"),
	)

	s, err := i.getHTTPServer(&caddyhttp.Server{}, i.Gateway.Spec.Listeners[0])
	if err != nil {
		t.Fatalf("listener wide: %v", err)
	}
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	cfg := string(out)

	if api, resto := strings.Index(cfg, `"10.43.0.20:8080"`), strings.Index(cfg, `"10.43.0.21:8080"`); api > resto {
		t.Fatalf("rules inside a listener must keep their declared order:\n%s", cfg)
	}
}
