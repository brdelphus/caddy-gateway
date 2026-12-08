// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"
)

func listenerSetEntry(name string, port gatewayv1.PortNumber) gatewayv1.ListenerEntry {
	return gatewayv1.ListenerEntry{
		Name:     gatewayv1.SectionName(name),
		Port:     port,
		Protocol: gatewayv1.HTTPProtocolType,
		AllowedRoutes: &gatewayv1.AllowedRoutes{
			Namespaces: &gatewayv1.RouteNamespaces{From: ptr(gatewayv1.NamespacesFromAll)},
		},
	}
}

func listenerSetTestInput(t *testing.T, entries ...gatewayv1.ListenerEntry) *Input {
	t.Helper()

	input := lbTestInput(
		gatewayv1.HTTPRouteRule{BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)}},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	input.ListenerSets = append(input.ListenerSets, gatewayv1.ListenerSet{
		ObjectMeta: metav1.ObjectMeta{Name: "ls", Namespace: "demo"},
		Spec: gatewayv1.ListenerSetSpec{
			ParentRef: gatewayv1.ParentGatewayReference{Name: "lb"},
			Listeners: entries,
		},
	})
	return input
}

// TestConfigProgramsListenerSetListeners is the point of the feature: a listener
// declared on a ListenerSet ends up on the data plane like any other.
func TestConfigProgramsListenerSetListeners(t *testing.T) {
	input := listenerSetTestInput(t, listenerSetEntry("extra", 8099))

	b, err := input.Config()
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	out := string(b)

	if !strings.Contains(out, `"listen":[":8099"]`) {
		t.Fatalf("the ListenerSet listener was not programmed: %s", out)
	}
	if !strings.Contains(out, `"listen":[":80"]`) {
		t.Fatalf("the Gateway listener should still be there: %s", out)
	}
}

// TestConfigListenerSetDoesNotStealAPort keeps the Gateway authoritative: a set
// cannot reprogram a port the Gateway already owns.
func TestConfigListenerSetDoesNotStealAPort(t *testing.T) {
	input := listenerSetTestInput(t, listenerSetEntry("conflito", 80))

	if got := input.listenersOfListenerSets(); len(got) != 0 {
		t.Fatalf("a listener on an already used port must be dropped, got %+v", got)
	}
}

func listenerSetTestGateway(allowed *gatewayv1.AllowedListeners) *gatewayv1.Gateway {
	return &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{
			Listeners:        []gatewayv1.Listener{{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}},
			AllowedListeners: allowed,
		},
	}
}

func sameNamespaceListeners() *gatewayv1.AllowedListeners {
	return &gatewayv1.AllowedListeners{
		Namespaces: &gatewayv1.ListenerNamespaces{From: ptr(gatewayv1.NamespacesFromSame)},
	}
}

// TestFilterListenerSetsRequiresOptIn pins the opt-in semantics: a Gateway that
// never declared allowedListeners attaches no set, and a set in another
// namespace needs both `from: All` and a ReferenceGrant.
func TestFilterListenerSetsRequiresOptIn(t *testing.T) {
	local := gatewayv1.ListenerSet{
		ObjectMeta: metav1.ObjectMeta{Name: "local", Namespace: "caddy-system"},
		Spec: gatewayv1.ListenerSetSpec{
			ParentRef: gatewayv1.ParentGatewayReference{Name: "caddy"},
			Listeners: []gatewayv1.ListenerEntry{listenerSetEntry("extra", 8099)},
		},
	}
	remote := local
	remote.Name = "remote"
	remote.Namespace = "demo"

	sets := []gatewayv1.ListenerSet{local, remote}

	if got := FilterListenerSets(sets, listenerSetTestGateway(nil), nil); len(got) != 0 {
		t.Fatalf("without allowedListeners no set may attach, got %d", len(got))
	}

	got := FilterListenerSets(sets, listenerSetTestGateway(sameNamespaceListeners()), nil)
	if len(got) != 1 || got[0].Name != "local" {
		t.Fatalf("expected only the same-namespace set, got %+v", got)
	}

	all := &gatewayv1.AllowedListeners{
		Namespaces: &gatewayv1.ListenerNamespaces{From: ptr(gatewayv1.NamespacesFromAll)},
	}
	if got := FilterListenerSets(sets, listenerSetTestGateway(all), nil); len(got) != 1 {
		t.Fatalf("without a ReferenceGrant the cross-namespace set must stay out, got %d", len(got))
	}

	grants := []gatewayv1beta1.ReferenceGrant{{
		ObjectMeta: metav1.ObjectMeta{Name: "grant", Namespace: "caddy-system"},
		Spec: gatewayv1beta1.ReferenceGrantSpec{
			From: []gatewayv1beta1.ReferenceGrantFrom{{
				Group:     gatewayv1.GroupName,
				Kind:      "ListenerSet",
				Namespace: "demo",
			}},
			To: []gatewayv1beta1.ReferenceGrantTo{{Group: gatewayv1.GroupName, Kind: "Gateway"}},
		},
	}}
	if got := FilterListenerSets(sets, listenerSetTestGateway(all), grants); len(got) != 2 {
		t.Fatalf("a ReferenceGrant must admit the remote set, got %d", len(got))
	}
}

// TestListenerSetListenersSkipForeignParents keeps a set that names another
// Gateway out of the merge.
func TestListenerSetListenersSkipForeignParents(t *testing.T) {
	other := gatewayv1.ListenerSet{
		ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: "caddy-system"},
		Spec: gatewayv1.ListenerSetSpec{
			ParentRef: gatewayv1.ParentGatewayReference{Name: "outro-gateway"},
			Listeners: []gatewayv1.ListenerEntry{listenerSetEntry("extra", 8099)},
		},
	}

	got := FilterListenerSets([]gatewayv1.ListenerSet{other}, listenerSetTestGateway(sameNamespaceListeners()), nil)
	if len(got) != 0 {
		t.Fatalf("a set pointing at another Gateway must be ignored, got %+v", got)
	}
}
