// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

func computeHosts[T ~string](gw *gatewayv1.Gateway, hostnames []T) []string {
	hosts := make([]string, 0, len(hostnames))
	for _, listener := range gw.Spec.Listeners {
		hosts = append(hosts, computeHostsForListener(&listener, hostnames)...)
	}

	return hosts
}

// parentRefListeners returns the listeners a parentRef actually points at. A
// sectionName or a port narrows the selection; without either, every listener
// on the Gateway counts.
func parentRefListeners(gw *gatewayv1.Gateway, parentRef gatewayv1.ParentReference) []gatewayv1.Listener {
	if parentRef.SectionName == nil && parentRef.Port == nil {
		return gw.Spec.Listeners
	}

	listeners := make([]gatewayv1.Listener, 0, len(gw.Spec.Listeners))
	for _, l := range gw.Spec.Listeners {
		if parentRef.SectionName != nil && l.Name != *parentRef.SectionName {
			continue
		}
		if parentRef.Port != nil && l.Port != *parentRef.Port {
			continue
		}
		listeners = append(listeners, l)
	}
	return listeners
}

// computeHostsForParentRef is computeHosts restricted to the listeners the
// parentRef references.
func computeHostsForParentRef[T ~string](gw *gatewayv1.Gateway, parentRef gatewayv1.ParentReference, hostnames []T) []string {
	hosts := make([]string, 0, len(hostnames))
	for _, listener := range parentRefListeners(gw, parentRef) {
		hosts = append(hosts, computeHostsForListener(&listener, hostnames)...)
	}
	return hosts
}

func computeHostsForListener[T ~string](listener *gatewayv1.Listener, hostnames []T) []string {
	return gateway.ComputeHosts(toStringSlice(hostnames), (*string)(listener.Hostname))
}

func toStringSlice[T ~string](s []T) []string {
	res := make([]string, 0, len(s))
	for _, h := range s {
		res = append(res, string(h))
	}
	return res
}
