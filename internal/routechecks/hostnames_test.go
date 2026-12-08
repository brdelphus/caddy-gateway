// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func hostnamePtr(v string) *gatewayv1.Hostname {
	h := gatewayv1.Hostname(v)
	return &h
}

func TestComputeHostsForParentRefOnlyUsesTheReferencedListener(t *testing.T) {
	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{
			Listeners: []gatewayv1.Listener{
				{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType, Hostname: hostnamePtr("*.delphus.org")},
				{Name: "public", Port: 8080, Protocol: gatewayv1.HTTPProtocolType},
			},
		},
	}

	section := gatewayv1.SectionName("http")
	parent := gatewayv1.ParentReference{Name: "caddy", SectionName: &section}

	// The route hostname does not match the listener named in the parentRef...
	if hosts := computeHostsForParentRef(gw, parent, []gatewayv1.Hostname{"app.other.org"}); len(hosts) != 0 {
		t.Fatalf("expected no hosts for a listener the route does not match, got %v", hosts)
	}

	// ...even though it would match the listener without a hostname.
	if hosts := computeHosts(gw, []gatewayv1.Hostname{"app.other.org"}); len(hosts) == 0 {
		t.Fatal("expected the unrestricted helper to still match the second listener")
	}

	// A hostname inside the wildcard is accepted on the referenced listener.
	hosts := computeHostsForParentRef(gw, parent, []gatewayv1.Hostname{"app.delphus.org"})
	if len(hosts) != 1 || hosts[0] != "app.delphus.org" {
		t.Fatalf("expected the route hostname, got %v", hosts)
	}

	// Without a sectionName or port every listener counts.
	if hosts := computeHostsForParentRef(gw, gatewayv1.ParentReference{Name: "caddy"}, []gatewayv1.Hostname{"app.other.org"}); len(hosts) != 1 {
		t.Fatalf("expected the unrestricted listener to match, got %v", hosts)
	}
}

func TestParentRefListenersByPort(t *testing.T) {
	gw := &gatewayv1.Gateway{
		Spec: gatewayv1.GatewaySpec{
			Listeners: []gatewayv1.Listener{
				{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
				{Name: "public", Port: 8080, Protocol: gatewayv1.HTTPProtocolType},
			},
		},
	}

	port := gatewayv1.PortNumber(8080)
	listeners := parentRefListeners(gw, gatewayv1.ParentReference{Name: "caddy", Port: &port})
	if len(listeners) != 1 || listeners[0].Name != "public" {
		t.Fatalf("expected only the listener on port 8080, got %v", listeners)
	}
}
