// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// TestGetHTTPServerProgramsRetryCodes covers rules[].retry.codes. Caddy has no
// status-code matcher, so the codes have to reach the config as a CEL
// retry_match expression against the failed attempt; before that the codes were
// rejected outright and never reached the config.
func TestGetHTTPServerProgramsRetryCodes(t *testing.T) {
	input := lbTestInput(
		gatewayv1.HTTPRouteRule{
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
			Retry: &gatewayv1.HTTPRouteRetry{
				Backoff: ptr(gatewayv1.Duration("100ms")),
				Codes:   []gatewayv1.HTTPRouteRetryStatusCode{500, 503},
			},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, input)

	if !strings.Contains(out, "retry_match") {
		t.Fatalf("retry.codes did not reach the config as a retry_match: %s", out)
	}
	if !strings.Contains(out, "500") || !strings.Contains(out, "503") {
		t.Fatalf("both status codes should be in the expression: %s", out)
	}
	if !strings.Contains(out, "{http.reverse_proxy.status_code}") {
		t.Fatalf("the expression has to inspect the failed attempt status: %s", out)
	}
}
