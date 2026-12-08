// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// resolveGatewayAddresses turns the data plane's load balancer ingress (and the
// addresses the Gateway asked for) into status.addresses.
//
// Three cases, per the Gateway API:
//
//   - spec.addresses unset: report whatever the data plane got. If it got
//     nothing, report nothing — an empty address list is valid (AddressEmpty)
//     and must not make the Gateway look broken, which is what happened while
//     this returned "load balancer status is not ready" unconditionally.
//   - spec.addresses set and every requested address is one the data plane
//     actually serves on: report exactly what was asked for.
//   - spec.addresses set but the data plane does not serve on it: report
//     AddressNotAssigned. Claiming the address anyway would send traffic to a
//     black hole; the operator has to point the Service (or its chart values)
//     at that address.
func resolveGatewayAddresses(spec []gatewayv1.GatewaySpecAddress, ingress []corev1.LoadBalancerIngress) ([]gatewayv1.GatewayStatusAddress, gatewayv1.GatewayConditionReason, error) {
	assigned := make([]gatewayv1.GatewayStatusAddress, 0, len(ingress))
	for _, s := range ingress {
		if s.IP != "" {
			assigned = append(assigned, gatewayv1.GatewayStatusAddress{
				Type:  GatewayAddressTypePtr(gatewayv1.IPAddressType),
				Value: s.IP,
			})
		}
		if s.Hostname != "" {
			assigned = append(assigned, gatewayv1.GatewayStatusAddress{
				Type:  GatewayAddressTypePtr(gatewayv1.HostnameAddressType),
				Value: s.Hostname,
			})
		}
	}

	if len(spec) == 0 {
		return assigned, "", nil
	}

	requested := make([]gatewayv1.GatewayStatusAddress, 0, len(spec))
	for _, want := range spec {
		if !addressIsAssigned(want, assigned) {
			return nil, gatewayv1.GatewayReasonAddressNotAssigned,
				fmt.Errorf("address %q requested by spec.addresses is not served by the data plane", want.Value)
		}
		requested = append(requested, gatewayv1.GatewayStatusAddress{
			Type:  want.Type,
			Value: want.Value,
		})
	}
	return requested, "", nil
}

// addressIsAssigned reports whether the requested address is one of the
// addresses the data plane actually serves on. An omitted type matches any
// type, as the API reads a nil type as "implementation decides".
func addressIsAssigned(want gatewayv1.GatewaySpecAddress, assigned []gatewayv1.GatewayStatusAddress) bool {
	for _, have := range assigned {
		if have.Value != want.Value {
			continue
		}
		if want.Type == nil || have.Type == nil || *want.Type == *have.Type {
			return true
		}
	}
	return false
}
