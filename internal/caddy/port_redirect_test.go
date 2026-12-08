// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// TestGetHTTPServerKeepsTheRedirectPort covers HTTPRoutePortRedirect: a
// redirect that only changes the port has to keep that port in the Location
// header.
//
// The generator used to compute the redirect port in two places — the explicit
// `requestRedirect.port` first, then, when no scheme was given, the Gateway
// listener port on top of it. A port redirect therefore redirected to the
// listener port it was already on: the same URL it came from.
func TestGetHTTPServerKeepsTheRedirectPort(t *testing.T) {
	code := 302
	port := gatewayv1.PortNumber(8080)

	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Filters: []gatewayv1.HTTPRouteFilter{{
				Type:            gatewayv1.HTTPRouteFilterRequestRedirect,
				RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{Port: &port, StatusCode: &code},
			}},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	const want = `"{http.request.scheme}://{http.request.host}:8080{http.request.uri}"`
	if out := serverRoutes(t, i); !strings.Contains(out, want) {
		t.Fatalf("expected the redirect to keep port 8080, want Location %s, got:\n%s", want, out)
	}
}

// TestGetHTTPServerFallsBackToTheListenerPort is the other half of the rule: a
// redirect that names neither a scheme nor a port stays on the listener port.
func TestGetHTTPServerFallsBackToTheListenerPort(t *testing.T) {
	code := 302

	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Filters: []gatewayv1.HTTPRouteFilter{{
				Type:            gatewayv1.HTTPRouteFilterRequestRedirect,
				RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{StatusCode: &code},
			}},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	const want = `"{http.request.scheme}://{http.request.host}:80{http.request.uri}"`
	if out := serverRoutes(t, i); !strings.Contains(out, want) {
		t.Fatalf("expected the redirect to stay on the listener port, want Location %s, got:\n%s", want, out)
	}
}
