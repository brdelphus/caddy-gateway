// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// TestIsKindAllowedGroup verifies that allowedRoutes.kinds honours the group.
// The group used to be ignored, so a listener accepted a route kind by name
// alone and a kind from an unrelated API group matched as well.
func TestIsKindAllowedGroup(t *testing.T) {
	group := func(g string) *gatewayv1.Group {
		v := gatewayv1.Group(g)
		return &v
	}

	otherGroup := group("example.com")
	gwapiGroup := group(gatewayv1.GroupName)

	tests := []struct {
		name     string
		kinds    []gatewayv1.RouteGroupKind
		route    *gatewayv1.HTTPRoute
		expected bool
	}{
		{
			name:     "nil group defaults to the Gateway API group",
			kinds:    []gatewayv1.RouteGroupKind{{Kind: "HTTPRoute"}},
			route:    &gatewayv1.HTTPRoute{},
			expected: true,
		},
		{
			name:     "explicit Gateway API group is accepted",
			kinds:    []gatewayv1.RouteGroupKind{{Group: gwapiGroup, Kind: "HTTPRoute"}},
			route:    &gatewayv1.HTTPRoute{},
			expected: true,
		},
		{
			name:     "kind from another group is rejected",
			kinds:    []gatewayv1.RouteGroupKind{{Group: otherGroup, Kind: "HTTPRoute"}},
			route:    &gatewayv1.HTTPRoute{},
			expected: false,
		},
		{
			name:     "kind that does not match the route is rejected",
			kinds:    []gatewayv1.RouteGroupKind{{Kind: "TCPRoute"}},
			route:    &gatewayv1.HTTPRoute{},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listener := gatewayv1.Listener{
				Name:          "http",
				Port:          80,
				Protocol:      gatewayv1.HTTPProtocolType,
				AllowedRoutes: &gatewayv1.AllowedRoutes{Kinds: tt.kinds},
			}
			if got := isKindAllowed(listener, tt.route); got != tt.expected {
				t.Errorf("isKindAllowed() = %v, want %v", got, tt.expected)
			}
		})
	}
}
