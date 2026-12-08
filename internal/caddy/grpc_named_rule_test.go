// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// TestGetGRPCRoutesIgnoresRuleNames covers GRPCRouteNamedRouteRule: the name is
// a label for the rule, not routing configuration, so the generated routes must
// be identical whether the rules are named or not.
func TestGetGRPCRoutesIgnoresRuleNames(t *testing.T) {
	gw := grpcTestGateway(gatewayv1.Listener{
		Name:     "http",
		Port:     80,
		Protocol: gatewayv1.HTTPProtocolType,
	})

	match := func() []gatewayv1.GRPCRouteMatch {
		return []gatewayv1.GRPCRouteMatch{{
			Method: &gatewayv1.GRPCMethodMatch{
				Type:    ptr(gatewayv1.GRPCMethodMatchExact),
				Service: ptr("api.v1.Users"),
				Method:  ptr("Get"),
			},
			Headers: []gatewayv1.GRPCHeaderMatch{{Name: "x-tenant", Value: "a"}},
		}}
	}
	backend := func() []gatewayv1.GRPCBackendRef {
		return []gatewayv1.GRPCBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: "whoami-grpc",
					Port: ptr(gatewayv1.PortNumber(9000)),
				},
			},
		}}
	}

	routes := func(rules []gatewayv1.GRPCRouteRule) string {
		i := &Input{
			Gateway:    gw,
			Services:   []corev1.Service{grpcTestService("whoami-grpc", "10.43.57.28", 9000)},
			GRPCRoutes: []gatewayv1.GRPCRoute{grpcTestRoute("http", rules)},
		}
		out, err := i.getGRPCRoutes(gw.Spec.Listeners[0])
		if err != nil {
			t.Fatalf("getGRPCRoutes: %v", err)
		}
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return string(b)
	}

	unnamed := routes([]gatewayv1.GRPCRouteRule{
		{Matches: match(), BackendRefs: backend()},
		{BackendRefs: backend()},
	})
	named := routes([]gatewayv1.GRPCRouteRule{
		{
			Name:        ptr(gatewayv1.SectionName("usuarios")),
			Matches:     match(),
			BackendRefs: backend(),
		},
		{
			Name:        ptr(gatewayv1.SectionName("resto")),
			BackendRefs: backend(),
		},
	})

	if named != unnamed {
		t.Fatalf("naming a rule changed the generated config\n named: %s\nunnamed: %s", named, unnamed)
	}
}
