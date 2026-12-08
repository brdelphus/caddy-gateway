// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// TestGetHTTPServerProgramsQueryParamMatches covers HTTPRouteQueryParamMatching.
//
// The matcher was accepted by the API and then dropped on the floor by the
// generator: a rule that asked for `?debug=true` matched every request to the
// path. The GatewayClass advertised the feature, so nothing warned the
// operator — the rule just routed more traffic than it said it would.
func TestGetHTTPServerProgramsQueryParamMatches(t *testing.T) {
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Matches: []gatewayv1.HTTPRouteMatch{{
				QueryParams: []gatewayv1.HTTPQueryParamMatch{
					{Name: "debug", Value: "true"},
					{Name: "env", Value: "prod"},
				},
			}},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	for _, want := range []string{`"query":{"debug":["true"],"env":["prod"]}`} {
		if !strings.Contains(out, want) {
			t.Fatalf("query params were dropped, want %s in:\n%s", want, out)
		}
	}
}

// TestGetHTTPServerProgramsMultipleQueryValues checks that two matches on the
// same key become two accepted values, not one overwriting the other.
func TestGetHTTPServerProgramsMultipleQueryValues(t *testing.T) {
	i := lbTestInput(
		gatewayv1.HTTPRouteRule{
			Matches: []gatewayv1.HTTPRouteMatch{{
				QueryParams: []gatewayv1.HTTPQueryParamMatch{
					{Name: "tag", Value: "a"},
					{Name: "tag", Value: "b"},
				},
			}},
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"query":{"tag":["a","b"]}`) {
		t.Fatalf("expected both values for the same query key, got:\n%s", out)
	}
}
