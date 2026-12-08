// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func listenerSetClient(t *testing.T, objects ...runtime.Object) *fake.ClientBuilder {
	t.Helper()

	scheme := runtime.NewScheme()
	if err := gatewayv1.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(objects...)
}

// TestAttachListenerSetsMakesSectionNamesRoutable is the regression this
// feature exists for: a route whose parentRef names a listener that only exists
// in a ListenerSet used to be rejected with NoMatchingListenerHostname, because
// the checks only ever walked gw.Spec.Listeners.
func TestAttachListenerSetsMakesSectionNamesRoutable(t *testing.T) {
	set := &gatewayv1.ListenerSet{
		ObjectMeta: metav1.ObjectMeta{Name: "extra-sets", Namespace: "caddy-system"},
		Spec: gatewayv1.ListenerSetSpec{
			ParentRef: gatewayv1.ParentGatewayReference{Name: "caddy"},
			Listeners: []gatewayv1.ListenerEntry{
				{Name: "extra", Port: 8099, Protocol: gatewayv1.HTTPProtocolType},
			},
		},
	}
	c := listenerSetClient(t, set).Build()

	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{
			Listeners: []gatewayv1.Listener{
				{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
			},
			AllowedListeners: &gatewayv1.AllowedListeners{
				Namespaces: &gatewayv1.ListenerNamespaces{From: namespacesFrom(gatewayv1.NamespacesFromSame)},
			},
		},
	}

	section := gatewayv1.SectionName("extra")
	parent := gatewayv1.ParentReference{Name: "caddy", SectionName: &section}

	// Before the merge the section name is unknown to every check.
	if hosts := computeHostsForParentRef(gw, parent, []gatewayv1.Hostname{"set.delphus.org"}); len(hosts) != 0 {
		t.Fatalf("the listener does not exist yet, expected no hosts, got %v", hosts)
	}

	attachListenerSets(context.Background(), c, gw)

	hosts := computeHostsForParentRef(gw, parent, []gatewayv1.Hostname{"set.delphus.org"})
	if len(hosts) != 1 || hosts[0] != "set.delphus.org" {
		t.Fatalf("expected the ListenerSet listener to match, got %v", hosts)
	}

	// A Gateway that does not opt in keeps ignoring the set.
	closed := gw.DeepCopy()
	closed.Spec.Listeners = closed.Spec.Listeners[:1]
	closed.Spec.AllowedListeners = nil
	attachListenerSets(context.Background(), c, closed)
	if len(closed.Spec.Listeners) != 1 {
		t.Fatalf("a Gateway without allowedListeners must not gain listeners, got %+v", closed.Spec.Listeners)
	}
}

func namespacesFrom(from gatewayv1.FromNamespaces) *gatewayv1.FromNamespaces {
	return &from
}
