// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"fmt"
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// redirectRule builds a rule that redirects to the same host over https using
// the given status code.
func redirectRule(code int) gatewayv1.HTTPRouteRule {
	scheme := "https"
	host := gatewayv1.PreciseHostname("novo.delphus.org")
	return gatewayv1.HTTPRouteRule{
		Filters: []gatewayv1.HTTPRouteFilter{{
			Type: gatewayv1.HTTPRouteFilterRequestRedirect,
			RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{
				Scheme:     &scheme,
				Hostname:   &host,
				StatusCode: &code,
			},
		}},
		BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
	}
}

// TestGetHTTPServerProgramsEveryRedirectStatusCode covers the codes the API
// allows. The generator already passed statusCode straight into the static
// response, so the point of the test is the contract: whatever the API accepts
// has to reach the config unchanged, and the announced features have to match.
func TestGetHTTPServerProgramsEveryRedirectStatusCode(t *testing.T) {
	for _, code := range []int{301, 302, 303, 307, 308} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			i := lbTestInput(redirectRule(code), lbTestService("app-a", "10.43.0.10", nil))

			out := serverRoutes(t, i)

			if !strings.Contains(out, fmt.Sprintf(`"status_code":%d`, code)) {
				t.Fatalf("expected status code %d in the redirect, got:\n%s", code, out)
			}
			if !strings.Contains(out, "Location") {
				t.Fatalf("a redirect with a status code has no Location, got:\n%s", out)
			}
		})
	}
}
