// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// TestGetHTTPServerRewritesBackendHostname covers URLRewrite.Hostname, which
// used to be a "// TODO: implement" and made the whole filter be rejected.
//
// The Gateway API says the hostname replaces the Host header *when forwarding
// to the upstream*, so it has to be programmed on the reverse_proxy handler
// (headers.request.set.Host) and not as a request rewrite: the route keeps
// matching on the client's Host.
func TestGetHTTPServerRewritesBackendHostname(t *testing.T) {
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Filters: []gatewayv1.HTTPRouteFilter{{
				Type: gatewayv1.HTTPRouteFilterURLRewrite,
				URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
					Hostname: prefixPtr(gatewayv1.PreciseHostname("interno.svc")),
				},
			}},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"handler":"reverse_proxy"`) {
		t.Fatalf("expected a reverse_proxy handler, got:\n%s", out)
	}
	if !strings.Contains(out, `"request":{"set":{"Host":["interno.svc"]}}`) {
		t.Fatalf("expected the upstream Host to be rewritten, got:\n%s", out)
	}
	// The matcher must keep the client Host, otherwise the route stops
	// matching the hostnames it declares.
	if strings.Contains(out, `"match":{"host":["interno.svc"]`) {
		t.Fatalf("the hostname rewrite leaked into the route matcher:\n%s", out)
	}
}

// TestGetHTTPServerHostnameRewriteWithoutBackends makes sure a rule that only
// rewrites the hostname and has no backends does not program a dangling handler.
func TestGetHTTPServerHostnameRewriteDoesNotLeakBetweenRules(t *testing.T) {
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Filters: []gatewayv1.HTTPRouteFilter{{
				Type: gatewayv1.HTTPRouteFilterURLRewrite,
				URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
					Hostname: prefixPtr(gatewayv1.PreciseHostname("primeiro.svc")),
				},
			}},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	// A second rule with no filters must not inherit the previous rewrite.
	route := &i.HTTPRoutes[0]
	route.Spec.Rules = append(route.Spec.Rules, gatewayv1.HTTPRouteRule{
		BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
	})

	out := serverRoutes(t, i)

	if strings.Count(out, `"Host":["primeiro.svc"]`) != 1 {
		t.Fatalf("hostname rewrite must belong to its own rule only, got:\n%s", out)
	}
}

// TestGetHTTPServerHeaderFilterKeepsHandlerName is the counterpart of the
// hostname rewrite: the same headers.Handler type serves both purposes, and
// the standalone one must still marshal its "handler" key or Caddy cannot
// decode the route at all.
func TestGetHTTPServerHeaderFilterKeepsHandlerName(t *testing.T) {
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Filters: []gatewayv1.HTTPRouteFilter{{
				Type: gatewayv1.HTTPRouteFilterRequestHeaderModifier,
				RequestHeaderModifier: &gatewayv1.HTTPHeaderFilter{
					Set: []gatewayv1.HTTPHeader{{Name: "X-From", Value: "gateway"}},
				},
			}},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	if !strings.Contains(out, `{"handler":"headers"`) {
		t.Fatalf("the standalone headers handler lost its handler name:\n%s", out)
	}
	if strings.Contains(out, `"headers":{"handler":"headers"`) {
		t.Fatalf("a nested headers handler must not carry a handler name:\n%s", out)
	}
}
