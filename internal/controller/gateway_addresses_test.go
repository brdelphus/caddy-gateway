// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func addrType(t gatewayv1.AddressType) *gatewayv1.AddressType { return &t }

func TestResolveGatewayAddresses(t *testing.T) {
	ingress := []corev1.LoadBalancerIngress{{IP: "168.138.145.174"}}

	cases := map[string]struct {
		spec      []gatewayv1.GatewaySpecAddress
		ingress   []corev1.LoadBalancerIngress
		want      []gatewayv1.GatewayStatusAddress
		wantErr   bool
		wantEmpty bool
	}{
		"dynamic address, nothing requested": {
			ingress: ingress,
			want:    []gatewayv1.GatewayStatusAddress{{Type: addrType(gatewayv1.IPAddressType), Value: "168.138.145.174"}},
		},
		// AddressEmpty: no address assigned is valid, not a failure.
		"no address at all": {
			wantEmpty: true,
		},
		"static address that the data plane serves": {
			spec:    []gatewayv1.GatewaySpecAddress{{Type: addrType(gatewayv1.IPAddressType), Value: "168.138.145.174"}},
			ingress: ingress,
			want:    []gatewayv1.GatewayStatusAddress{{Type: addrType(gatewayv1.IPAddressType), Value: "168.138.145.174"}},
		},
		"static address with no type matches any": {
			spec:    []gatewayv1.GatewaySpecAddress{{Value: "168.138.145.174"}},
			ingress: ingress,
			want:    []gatewayv1.GatewayStatusAddress{{Value: "168.138.145.174"}},
		},
		"static hostname served by the LB": {
			spec:    []gatewayv1.GatewaySpecAddress{{Type: addrType(gatewayv1.HostnameAddressType), Value: "gw.delphus.org"}},
			ingress: []corev1.LoadBalancerIngress{{Hostname: "gw.delphus.org"}},
			want:    []gatewayv1.GatewayStatusAddress{{Type: addrType(gatewayv1.HostnameAddressType), Value: "gw.delphus.org"}},
		},
		// Claiming an address the data plane does not serve would black-hole
		// traffic, so the request is refused instead.
		"static address not served": {
			spec:    []gatewayv1.GatewaySpecAddress{{Type: addrType(gatewayv1.IPAddressType), Value: "203.0.113.10"}},
			ingress: ingress,
			wantErr: true,
		},
		"static address but nothing assigned yet": {
			spec:    []gatewayv1.GatewaySpecAddress{{Type: addrType(gatewayv1.IPAddressType), Value: "168.138.145.174"}},
			wantErr: true,
		},
		"wrong type for the same value": {
			spec:    []gatewayv1.GatewaySpecAddress{{Type: addrType(gatewayv1.HostnameAddressType), Value: "168.138.145.174"}},
			ingress: ingress,
			wantErr: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, reason, err := resolveGatewayAddresses(tc.spec, tc.ingress)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got %#v", got)
				}
				if reason != gatewayv1.GatewayReasonAddressNotAssigned {
					t.Fatalf("expected AddressNotAssigned, got %q", reason)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantEmpty {
				if len(got) != 0 {
					t.Fatalf("expected no addresses, got %#v", got)
				}
				return
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
			for i := range got {
				if got[i].Value != tc.want[i].Value {
					t.Fatalf("got %q, want %q", got[i].Value, tc.want[i].Value)
				}
				if (got[i].Type == nil) != (tc.want[i].Type == nil) {
					t.Fatalf("type mismatch on %q", got[i].Value)
				}
				if got[i].Type != nil && *got[i].Type != *tc.want[i].Type {
					t.Fatalf("got type %q, want %q", *got[i].Type, *tc.want[i].Type)
				}
			}
		})
	}
}
