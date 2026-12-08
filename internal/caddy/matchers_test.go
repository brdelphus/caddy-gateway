// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func headerMatchRule(headers []gatewayv1.HTTPHeaderMatch) gatewayv1.HTTPRouteRule {
	return gatewayv1.HTTPRouteRule{
		Matches: []gatewayv1.HTTPRouteMatch{{
			Path: &gatewayv1.HTTPPathMatch{
				Type:  prefixPtr(gatewayv1.PathMatchPathPrefix),
				Value: prefixPtr("/"),
			},
			Headers: headers,
		}},
		BackendRefs: []gatewayv1.HTTPBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: "app",
					Port: prefixPtr(gatewayv1.PortNumber(8080)),
				},
			},
		}},
	}
}

// TestHeaderMatchIsProgrammed is the regression for the `// TODO: implement`
// that left header matches out of the config: the rule then matched every
// request, so a Route that asked for `X-Rota: especial` answered for the whole
// host.
func TestHeaderMatchIsProgrammed(t *testing.T) {
	i := prefixTestInput("header.delphus.org", headerMatchRule([]gatewayv1.HTTPHeaderMatch{{
		Name:  "X-Rota",
		Value: "especial",
	}}))

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"header":{"x-rota":["especial"]}`) {
		t.Fatalf("expected the header match in the route matcher, got:\n%s", out)
	}
}

// TestHeaderMatchAcceptsSeveralHeaders pins the AND: every header in the list
// has to match, so both keys end up in the same matcher.
func TestHeaderMatchAcceptsSeveralHeaders(t *testing.T) {
	i := prefixTestInput("header2.delphus.org", headerMatchRule([]gatewayv1.HTTPHeaderMatch{
		{Name: "X-Rota", Value: "especial"},
		{Name: "X-Ambiente", Value: "prod"},
	}))

	out := serverRoutes(t, i)

	for _, want := range []string{`"x-rota":["especial"]`, `"x-ambiente":["prod"]`} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %s in the matcher, got:\n%s", want, out)
		}
	}
}

// TestHeaderMatchRegularExpression pins the other match type the API defines.
func TestHeaderMatchRegularExpression(t *testing.T) {
	i := prefixTestInput("header3.delphus.org", headerMatchRule([]gatewayv1.HTTPHeaderMatch{{
		Name:  "X-Versao",
		Type:  prefixPtr(gatewayv1.HeaderMatchRegularExpression),
		Value: "^v[0-9]+$",
	}}))

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"header_regexp":{"x-versao":{"pattern":"^v[0-9]+$"}}`) {
		t.Fatalf("expected a header regexp matcher, got:\n%s", out)
	}
}
