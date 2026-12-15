// SPDX-License-Identifier: Apache-2.0

package caddy

import (
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// TestGetHTTPServerResponseHeaderModifierIsDeferred covers a real defect: the
// ResponseHeaderModifier was programmed without "deferred", and Caddy applies
// non-deferred response header ops to w.Header() before running the next
// handler — i.e. before reverse_proxy copies the upstream headers. Remove
// therefore never removed anything a backend sent (set worked only because
// nothing overwrote it). "deferred" makes Caddy write the ops when the response
// is written, after the upstream headers are in place.
func TestGetHTTPServerResponseHeaderModifierIsDeferred(t *testing.T) {
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Filters: []gatewayv1.HTTPRouteFilter{{
				Type: gatewayv1.HTTPRouteFilterResponseHeaderModifier,
				ResponseHeaderModifier: &gatewayv1.HTTPHeaderFilter{
					Set:    []gatewayv1.HTTPHeader{{Name: "X-Served-By", Value: "gateway"}},
					Remove: []string{"X-Backend", "Server"},
				},
			}},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"handler":"headers"`) {
		t.Fatalf("expected a headers handler, got:\n%s", out)
	}
	if !strings.Contains(out, `"deferred":true`) {
		t.Fatalf("response header ops must be deferred, got:\n%s", out)
	}
	if !strings.Contains(out, `"delete":["X-Backend","Server"]`) {
		t.Fatalf("remove ops were dropped, got:\n%s", out)
	}
}

// TestGetHTTPServerRequestHeaderModifierStaysImmediate is the counterpart: a
// request header modifier must NOT be deferred — it has to change the request
// before the proxy dials the upstream.
func TestGetHTTPServerRequestHeaderModifierStaysImmediate(t *testing.T) {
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

	if strings.Contains(out, `"deferred":true`) {
		t.Fatalf("request header ops must not be deferred, got:\n%s", out)
	}
}
