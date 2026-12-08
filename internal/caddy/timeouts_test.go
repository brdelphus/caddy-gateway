// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// TestGetHTTPServerAppliesBackendRequestTimeout covers rules[].timeouts.backendRequest,
// which was ignored entirely before: no field in the generated config, no
// status, nothing.
func TestGetHTTPServerAppliesBackendRequestTimeout(t *testing.T) {
	timeout := gatewayv1.Duration("3s")
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Timeouts:    &gatewayv1.HTTPRouteTimeouts{BackendRequest: &timeout},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"response_header_timeout":3000000000`) {
		t.Fatalf("expected the backend request timeout on the transport, got:\n%s", out)
	}
}

func TestGetHTTPServerSkipsZeroBackendRequestTimeout(t *testing.T) {
	zero := gatewayv1.Duration("0s")
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Timeouts:    &gatewayv1.HTTPRouteTimeouts{BackendRequest: &zero},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	// The API says a zero duration disables the timeout.
	if strings.Contains(out, "response_header_timeout") {
		t.Fatalf("a zero backend request timeout must not be programmed, got:\n%s", out)
	}
}

// TestGetHTTPServerAppliesRetry covers rules[].retry: attempts are translated
// to Caddy's retries (attempts after the first try) and backoff to try_interval.
func TestGetHTTPServerAppliesRetry(t *testing.T) {
	attempts := 3
	backoff := gatewayv1.Duration("250ms")
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Retry:       &gatewayv1.HTTPRouteRetry{Attempts: &attempts, Backoff: &backoff},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"retries":2`) {
		t.Fatalf("expected 2 retries for 3 attempts, got:\n%s", out)
	}
	if !strings.Contains(out, `"try_interval":250000000`) {
		t.Fatalf("expected the backoff as try_interval, got:\n%s", out)
	}
}

// TestGetHTTPServerRetryKeepsWeights makes sure retry configuration does not
// clobber the selection policy added for weighted backends.
func TestGetHTTPServerRetryKeepsWeights(t *testing.T) {
	attempts := 2
	weightA, weightB := int32(9), int32(1)
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Retry: &gatewayv1.HTTPRouteRetry{Attempts: &attempts},
			BackendRefs: []gatewayv1.HTTPBackendRef{
				lbBackendRef("app-a", &weightA),
				lbBackendRef("app-b", &weightB),
			},
		},
		lbTestService("app-a", "10.43.0.10", nil),
		lbTestService("app-b", "10.43.0.11", nil),
	)

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"retries":1`) {
		t.Fatalf("expected a retry, got:\n%s", out)
	}
	if !strings.Contains(out, `"weights":[9,1]`) {
		t.Fatalf("the weighted selection policy was lost, got:\n%s", out)
	}
}
