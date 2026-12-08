// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// namedRuleInput builds an Input whose route carries the given rules.
func namedRuleInput(rules []gatewayv1.HTTPRouteRule, services ...corev1.Service) *Input {
	i := prefixTestInput("lb.delphus.org", rules[0])
	i.HTTPRoutes[0].Spec.Rules = rules
	i.Services = services
	return i
}

// TestGetHTTPServerIgnoresRuleNames covers HTTPRouteNamedRouteRule: a rule name
// is a label for the rule (status, tooling), it does not change routing.
// Programmed traffic has to stay identical whether the rules are named or not —
// a name leaking into the generated config, or a rule being dropped because it
// has one, would mean the feature is only "supported" in the status list.
func TestGetHTTPServerIgnoresRuleNames(t *testing.T) {
	apiMatch := func() []gatewayv1.HTTPRouteMatch {
		return []gatewayv1.HTTPRouteMatch{{
			Path: &gatewayv1.HTTPPathMatch{
				Type:  prefixPtr(gatewayv1.PathMatchPathPrefix),
				Value: prefixPtr("/api"),
			},
		}}
	}

	unnamed := namedRuleInput([]gatewayv1.HTTPRouteRule{
		{Matches: apiMatch(), BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)}},
		{BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-b", nil)}},
	}, lbTestService("app-a", "10.43.0.10", nil), lbTestService("app-b", "10.43.0.11", nil))

	named := namedRuleInput([]gatewayv1.HTTPRouteRule{
		{
			Name:        prefixPtr(gatewayv1.SectionName("api-prefixo")),
			Matches:     apiMatch(),
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		{
			Name:        prefixPtr(gatewayv1.SectionName("resto")),
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-b", nil)},
		},
	}, lbTestService("app-a", "10.43.0.10", nil), lbTestService("app-b", "10.43.0.11", nil))

	got, want := serverRoutes(t, named), serverRoutes(t, unnamed)
	if got != want {
		t.Fatalf("naming a rule changed the generated config\n named: %s\nunnamed: %s", got, want)
	}
	if !strings.Contains(got, `"10.43.0.10:8080"`) || !strings.Contains(got, `"10.43.0.11:8080"`) {
		t.Fatalf("both named rules should still be programmed, got:\n%s", got)
	}
}
