// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
)

func prefixPtr[T any](v T) *T { return &v }

// prefixTestInput builds a single-listener Gateway with one HTTPRoute attached.
func prefixTestInput(host string, rule gatewayv1.HTTPRouteRule) *Input {
	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{
			Listeners: []gatewayv1.Listener{{
				Name:     "http",
				Port:     80,
				Protocol: gatewayv1.HTTPProtocolType,
			}},
		},
	}

	var hostnames []gatewayv1.Hostname
	if host != "" {
		hostnames = []gatewayv1.Hostname{gatewayv1.Hostname(host)}
	}

	route := gatewayv1.HTTPRoute{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
		Spec: gatewayv1.HTTPRouteSpec{
			Hostnames: hostnames,
			Rules:     []gatewayv1.HTTPRouteRule{rule},
		},
		Status: gatewayv1.HTTPRouteStatus{
			RouteStatus: gatewayv1.RouteStatus{
				Parents: []gatewayv1.RouteParentStatus{{
					ParentRef: gatewayv1.ParentReference{
						Name:        "caddy",
						Namespace:   prefixPtr(gatewayv1.Namespace("caddy-system")),
						SectionName: prefixPtr(gatewayv1.SectionName("http")),
					},
					ControllerName: gateway.ControllerName,
				}},
			},
		},
	}

	return &Input{
		Gateway:    gw,
		HTTPRoutes: []gatewayv1.HTTPRoute{route},
	}
}

// serverRoutes renders the HTTP server for the Gateway's first listener as JSON
// so tests can assert on the generated config without depending on Go types.
func serverRoutes(t *testing.T, i *Input) string {
	t.Helper()

	s, err := i.getHTTPServer(&caddyhttp.Server{}, i.Gateway.Spec.Listeners[0])
	if err != nil {
		t.Fatalf("getHTTPServer: %v", err)
	}
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(out)
}
