// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func listenerTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		corev1.AddToScheme,
		gatewayv1.AddToScheme,
		gatewayv1.AddToScheme,
		gatewayv1.AddToScheme,
		gatewayv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatalf("adding to scheme: %v", err)
		}
	}
	return scheme
}

func ptr[T any](v T) *T { return &v }

func listenerTestGateway(listeners ...gatewayv1.Listener) *gatewayv1.Gateway {
	return &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec:       gatewayv1.GatewaySpec{Listeners: listeners},
	}
}

func listenerTestSecret(name string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "caddy-system"},
		Type:       corev1.SecretTypeTLS,
		Data:       map[string][]byte{"tls.crt": []byte("x"), "tls.key": []byte("y")},
	}
}

func programmedCondition() metav1.Condition {
	return metav1.Condition{
		Status:  metav1.ConditionTrue,
		Reason:  string(gatewayv1.ListenerReasonProgrammed),
		Message: "Listener programmed",
	}
}

func conditionOf(t *testing.T, ls gatewayv1.ListenerStatus, conditionType gatewayv1.ListenerConditionType) metav1.Condition {
	t.Helper()
	for _, c := range ls.Conditions {
		if c.Type == string(conditionType) {
			return c
		}
	}
	t.Fatalf("listener %q has no %q condition, got %+v", ls.Name, conditionType, ls.Conditions)
	return metav1.Condition{}
}

func TestSupportedKindsForListener(t *testing.T) {
	group := gatewayv1.Group(gatewayv1.GroupName)

	cases := []struct {
		name     string
		listener gatewayv1.Listener
		want     []string
	}{
		{
			name:     "http",
			listener: gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
			want:     []string{"HTTPRoute", "GRPCRoute"},
		},
		{
			name:     "https",
			listener: gatewayv1.Listener{Name: "https", Port: 443, Protocol: gatewayv1.HTTPSProtocolType},
			want:     []string{"HTTPRoute", "GRPCRoute"},
		},
		{
			name:     "tls",
			listener: gatewayv1.Listener{Name: "tls", Port: 8443, Protocol: gatewayv1.TLSProtocolType},
			want:     []string{"TLSRoute"},
		},
		{
			name:     "tcp",
			listener: gatewayv1.Listener{Name: "tcp", Port: 9000, Protocol: gatewayv1.TCPProtocolType},
			want:     []string{"TCPRoute"},
		},
		{
			name:     "udp",
			listener: gatewayv1.Listener{Name: "udp", Port: 9001, Protocol: gatewayv1.UDPProtocolType},
			want:     []string{"UDPRoute"},
		},
		{
			name: "explicit allowedRoutes wins",
			listener: gatewayv1.Listener{
				Name:     "http",
				Port:     80,
				Protocol: gatewayv1.HTTPProtocolType,
				AllowedRoutes: &gatewayv1.AllowedRoutes{
					Kinds: []gatewayv1.RouteGroupKind{{Group: &group, Kind: "HTTPRoute"}},
				},
			},
			want: []string{"HTTPRoute"},
		},
		{
			name:     "unknown protocol supports nothing",
			listener: gatewayv1.Listener{Name: "weird", Port: 1234, Protocol: gatewayv1.ProtocolType("SCTP")},
			want:     nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := supportedKindsForListener(tc.listener)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d kinds, want %d (%+v)", len(got), len(tc.want), got)
			}
			for i, kind := range tc.want {
				if string(got[i].Kind) != kind {
					t.Fatalf("kind %d = %q, want %q", i, got[i].Kind, kind)
				}
			}
		})
	}
}

func TestListenerStatusesAttachedRoutes(t *testing.T) {
	gw := listenerTestGateway(
		gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
		gatewayv1.Listener{Name: "https", Port: 443, Protocol: gatewayv1.HTTPSProtocolType},
	)

	httpRoute := func(name string, section *gatewayv1.SectionName) gatewayv1.HTTPRoute {
		ref := gatewayv1.ParentReference{
			Name:      "caddy",
			Namespace: ptr(gatewayv1.Namespace("caddy-system")),
		}
		if section != nil {
			ref.SectionName = section
		}
		return gatewayv1.HTTPRoute{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "demo"},
			Spec:       gatewayv1.HTTPRouteSpec{CommonRouteSpec: gatewayv1.CommonRouteSpec{ParentRefs: []gatewayv1.ParentReference{ref}}},
		}
	}

	grpcRoute := gatewayv1.GRPCRoute{
		ObjectMeta: metav1.ObjectMeta{Name: "grpc", Namespace: "demo"},
		Spec: gatewayv1.GRPCRouteSpec{
			CommonRouteSpec: gatewayv1.CommonRouteSpec{
				ParentRefs: []gatewayv1.ParentReference{{
					Name:        "caddy",
					Namespace:   ptr(gatewayv1.Namespace("caddy-system")),
					SectionName: ptr(gatewayv1.SectionName("https")),
				}},
			},
		},
	}

	sets := attachedRouteSets{
		http: []gatewayv1.HTTPRoute{
			httpRoute("only-http", ptr(gatewayv1.SectionName("http"))),
			httpRoute("every-listener", nil),
		},
		grpc: []gatewayv1.GRPCRoute{grpcRoute},
	}

	c := fake.NewClientBuilder().WithScheme(listenerTestScheme(t)).Build()
	statuses := listenerStatuses(context.Background(), c, gw, sets, nil, programmedCondition())
	if len(statuses) != 2 {
		t.Fatalf("expected 2 listener statuses, got %d", len(statuses))
	}

	byName := map[gatewayv1.SectionName]gatewayv1.ListenerStatus{}
	for _, ls := range statuses {
		byName[ls.Name] = ls
	}

	if got := byName["http"].AttachedRoutes; got != 2 {
		t.Fatalf("http listener attached routes = %d, want 2", got)
	}
	if got := byName["https"].AttachedRoutes; got != 2 {
		t.Fatalf("https listener attached routes = %d, want 2 (the route without sectionName plus the gRPC route)", got)
	}

	if c := conditionOf(t, byName["http"], gatewayv1.ListenerConditionAccepted); c.Status != metav1.ConditionTrue {
		t.Fatalf("expected accepted=true, got %+v", c)
	}
	if c := conditionOf(t, byName["http"], gatewayv1.ListenerConditionProgrammed); c.Status != metav1.ConditionTrue {
		t.Fatalf("expected programmed=true, got %+v", c)
	}
}

func TestListenerStatusesResolvedRefsMissingSecret(t *testing.T) {
	gw := listenerTestGateway(gatewayv1.Listener{
		Name:     "https",
		Port:     443,
		Protocol: gatewayv1.HTTPSProtocolType,
		TLS: &gatewayv1.ListenerTLSConfig{
			Mode: ptr(gatewayv1.TLSModeTerminate),
			CertificateRefs: []gatewayv1.SecretObjectReference{{
				Kind: ptr(gatewayv1.Kind("Secret")),
				Name: "gateway-tls",
			}},
		},
	})

	// Missing secret: ResolvedRefs must be false, and the listener must say why.
	c := fake.NewClientBuilder().WithScheme(listenerTestScheme(t)).Build()
	statuses := listenerStatuses(context.Background(), c, gw, attachedRouteSets{}, nil, programmedCondition())
	cond := conditionOf(t, statuses[0], gatewayv1.ListenerConditionResolvedRefs)
	if cond.Status != metav1.ConditionFalse {
		t.Fatalf("expected resolvedRefs=false for a missing secret, got %+v", cond)
	}
	if cond.Reason != string(gatewayv1.ListenerReasonInvalidCertificateRef) {
		t.Fatalf("expected reason InvalidCertificateRef, got %q", cond.Reason)
	}

	// With the secret present the reference resolves.
	c = fake.NewClientBuilder().
		WithScheme(listenerTestScheme(t)).
		WithObjects(listenerTestSecret("gateway-tls")).
		Build()
	statuses = listenerStatuses(context.Background(), c, gw, attachedRouteSets{}, nil, programmedCondition())
	cond = conditionOf(t, statuses[0], gatewayv1.ListenerConditionResolvedRefs)
	if cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected resolvedRefs=true with the secret in place, got %+v", cond)
	}
}

func TestListenerStatusesConflict(t *testing.T) {
	gw := listenerTestGateway(
		// Two listeners on port 80 where one has no hostname at all: they can
		// both match the same request.
		gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
		gatewayv1.Listener{
			Name:     "http-lab",
			Port:     80,
			Protocol: gatewayv1.HTTPProtocolType,
			Hostname: ptr(gatewayv1.Hostname("lab.delphus.org")),
		},
	)

	c := fake.NewClientBuilder().WithScheme(listenerTestScheme(t)).Build()
	statuses := listenerStatuses(context.Background(), c, gw, attachedRouteSets{}, nil, programmedCondition())

	for _, ls := range statuses {
		conflicted := conditionOf(t, ls, gatewayv1.ListenerConditionConflicted)
		if conflicted.Status != metav1.ConditionTrue {
			t.Fatalf("listener %q: expected conflicted=true, got %+v", ls.Name, conflicted)
		}
		accepted := conditionOf(t, ls, gatewayv1.ListenerConditionAccepted)
		if accepted.Status != metav1.ConditionFalse {
			t.Fatalf("listener %q: expected accepted=false on a conflict, got %+v", ls.Name, accepted)
		}
	}
}

func TestListenerStatusesNoConflictOnDifferentPorts(t *testing.T) {
	gw := listenerTestGateway(
		gatewayv1.Listener{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
		gatewayv1.Listener{Name: "https", Port: 443, Protocol: gatewayv1.HTTPSProtocolType},
	)

	c := fake.NewClientBuilder().WithScheme(listenerTestScheme(t)).Build()
	statuses := listenerStatuses(context.Background(), c, gw, attachedRouteSets{}, nil, programmedCondition())

	for _, ls := range statuses {
		if c := conditionOf(t, ls, gatewayv1.ListenerConditionConflicted); c.Status != metav1.ConditionFalse {
			t.Fatalf("listener %q: expected conflicted=false, got %+v", ls.Name, c)
		}
	}
}

func TestHostnamesOverlap(t *testing.T) {
	host := func(v string) *gatewayv1.Hostname { return ptr(gatewayv1.Hostname(v)) }

	cases := []struct {
		a, b *gatewayv1.Hostname
		want bool
	}{
		{nil, host("a.example.com"), true},
		{host("a.example.com"), host("a.example.com"), true},
		{host("a.example.com"), host("b.example.com"), false},
		{host("*.example.com"), host("a.example.com"), true},
		{host("*.example.com"), host("example.com"), true},
		{host("*.example.com"), host("a.other.com"), false},
	}

	for _, tc := range cases {
		if got := hostnamesOverlap(tc.a, tc.b); got != tc.want {
			t.Fatalf("hostnamesOverlap(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func listenerTestSet(listeners ...gatewayv1.ListenerEntry) *gatewayv1.ListenerSet {
	group := gatewayv1.Group(gatewayv1.GroupName)
	kind := gatewayv1.Kind("ListenerSet")
	return &gatewayv1.ListenerSet{
		ObjectMeta: metav1.ObjectMeta{Name: "edge", Namespace: "caddy-system"},
		Spec: gatewayv1.ListenerSetSpec{
			ParentRef: gatewayv1.ParentGatewayReference{
				Group: &group,
				Kind:  &kind,
				Name:  "caddy",
			},
			Listeners: listeners,
		},
	}
}

func listenerEntryCondition(t *testing.T, entry gatewayv1.ListenerEntryStatus, conditionType gatewayv1.ListenerConditionType) metav1.Condition {
	t.Helper()
	for _, c := range entry.Conditions {
		if c.Type == string(conditionType) {
			return c
		}
	}
	t.Fatalf("listener entry %q has no %q condition, got %+v", entry.Name, conditionType, entry.Conditions)
	return metav1.Condition{}
}

// A ListenerSet has to report per-listener status the same way the Gateway does:
// without it a delegated listener that cannot be programmed has no condition to
// read, and the only symptom is a route that never attaches.
func TestListenerEntryStatuses(t *testing.T) {
	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{
			Listeners: []gatewayv1.Listener{{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType}},
		},
	}

	ls := listenerTestSet(
		gatewayv1.ListenerEntry{Name: "edge-http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
		gatewayv1.ListenerEntry{Name: "edge-weird", Port: 1234, Protocol: gatewayv1.ProtocolType("SCTP")},
		gatewayv1.ListenerEntry{
			Name:     "edge-tls",
			Port:     8443,
			Protocol: gatewayv1.HTTPSProtocolType,
			TLS: &gatewayv1.ListenerTLSConfig{
				Mode:            ptr(gatewayv1.TLSModeTerminate),
				CertificateRefs: []gatewayv1.SecretObjectReference{{Name: "missing"}},
			},
		},
	)

	// The route names the Gateway, and picks the delegated listener by name.
	route := gatewayv1.HTTPRoute{
		ObjectMeta: metav1.ObjectMeta{Name: "edge-route", Namespace: "lab-apps"},
		Spec: gatewayv1.HTTPRouteSpec{CommonRouteSpec: gatewayv1.CommonRouteSpec{
			ParentRefs: []gatewayv1.ParentReference{{
				Name:        "caddy",
				Namespace:   ptr(gatewayv1.Namespace("caddy-system")),
				SectionName: ptr(gatewayv1.SectionName("edge-http")),
			}},
		}},
	}

	c := fake.NewClientBuilder().WithScheme(listenerTestScheme(t)).Build()
	statuses := listenerEntryStatuses(context.Background(), c, ls, gw, attachedRouteSets{http: []gatewayv1.HTTPRoute{route}}, programmedCondition())
	if len(statuses) != 3 {
		t.Fatalf("expected 3 listener entries, got %d", len(statuses))
	}

	byName := map[gatewayv1.SectionName]gatewayv1.ListenerEntryStatus{}
	for _, s := range statuses {
		byName[s.Name] = s
	}

	httpEntry := byName["edge-http"]
	if httpEntry.AttachedRoutes != 1 {
		t.Fatalf("edge-http attached routes = %d, want 1", httpEntry.AttachedRoutes)
	}
	// The parent Gateway has a listener on the same port with no hostname: the
	// two can match the same request.
	if c := listenerEntryCondition(t, httpEntry, gatewayv1.ListenerConditionConflicted); c.Status != metav1.ConditionTrue {
		t.Fatalf("expected edge-http conflicted=true against the parent listener, got %+v", c)
	}
	if c := listenerEntryCondition(t, httpEntry, gatewayv1.ListenerConditionAccepted); c.Status != metav1.ConditionFalse {
		t.Fatalf("expected edge-http accepted=false on a conflict, got %+v", c)
	}
	// Rejected listener: nothing of it reaches the data plane, so Programmed
	// cannot claim otherwise.
	if c := listenerEntryCondition(t, httpEntry, gatewayv1.ListenerConditionProgrammed); c.Status != metav1.ConditionFalse {
		t.Fatalf("expected edge-http programmed=false on a rejected listener, got %+v", c)
	}

	weird := byName["edge-weird"]
	if len(weird.SupportedKinds) != 0 {
		t.Fatalf("expected no supported kinds for an unknown protocol, got %+v", weird.SupportedKinds)
	}
	if c := listenerEntryCondition(t, weird, gatewayv1.ListenerConditionAccepted); c.Reason != string(gatewayv1.ListenerReasonUnsupportedProtocol) {
		t.Fatalf("expected reason UnsupportedProtocol, got %+v", c)
	}

	tlsEntry := byName["edge-tls"]
	if c := listenerEntryCondition(t, tlsEntry, gatewayv1.ListenerConditionResolvedRefs); c.Status != metav1.ConditionFalse {
		t.Fatalf("expected resolvedRefs=false for the missing secret, got %+v", c)
	}
	if c := listenerEntryCondition(t, tlsEntry, gatewayv1.ListenerConditionConflicted); c.Status != metav1.ConditionFalse {
		t.Fatalf("expected no conflict on a free port, got %+v", c)
	}
}

// A set listener only clashes with the parent when port and hostnames really
// overlap.
func TestListenerEntryStatusesNoConflictAcrossHosts(t *testing.T) {
	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{Listeners: []gatewayv1.Listener{{
			Name:     "http",
			Port:     80,
			Protocol: gatewayv1.HTTPProtocolType,
			Hostname: ptr(gatewayv1.Hostname("www.delphus.org")),
		}}},
	}
	ls := listenerTestSet(gatewayv1.ListenerEntry{
		Name:     "edge-http",
		Port:     80,
		Protocol: gatewayv1.HTTPProtocolType,
		Hostname: ptr(gatewayv1.Hostname("edge.delphus.org")),
	})

	c := fake.NewClientBuilder().WithScheme(listenerTestScheme(t)).Build()
	statuses := listenerEntryStatuses(context.Background(), c, ls, gw, attachedRouteSets{}, programmedCondition())
	if len(statuses) != 1 {
		t.Fatalf("expected 1 listener entry, got %d", len(statuses))
	}
	if c := listenerEntryCondition(t, statuses[0], gatewayv1.ListenerConditionConflicted); c.Status != metav1.ConditionFalse {
		t.Fatalf("expected no conflict, got %+v", c)
	}
	if c := listenerEntryCondition(t, statuses[0], gatewayv1.ListenerConditionAccepted); c.Status != metav1.ConditionTrue {
		t.Fatalf("expected accepted=true, got %+v", c)
	}
}

// A parentRef without sectionName selects every listener, but a route whose kind
// the listener does not support is not attached to it: counting it there reports
// traffic the listener cannot serve.
func TestCountForListenerRespectsSupportedKinds(t *testing.T) {
	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{Listeners: []gatewayv1.Listener{
			{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
			{Name: "tcp", Port: 9000, Protocol: gatewayv1.TCPProtocolType},
		}},
	}

	parent := []gatewayv1.ParentReference{{Name: "caddy", Namespace: ptr(gatewayv1.Namespace("caddy-system"))}}
	routes := attachedRouteSets{
		http: []gatewayv1.HTTPRoute{{ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "lab"}, Spec: gatewayv1.HTTPRouteSpec{
			CommonRouteSpec: gatewayv1.CommonRouteSpec{ParentRefs: parent},
		}}},
		tcp: []gatewayv1.TCPRoute{{ObjectMeta: metav1.ObjectMeta{Name: "t", Namespace: "lab"}, Spec: gatewayv1.TCPRouteSpec{
			CommonRouteSpec: gatewayv1.CommonRouteSpec{ParentRefs: parent},
		}}},
	}

	if got := routes.countForListener(gw, gw.Spec.Listeners[0]); got != 1 {
		t.Fatalf("http listener attached routes = %d, want 1 (only the HTTPRoute)", got)
	}
	if got := routes.countForListener(gw, gw.Spec.Listeners[1]); got != 1 {
		t.Fatalf("tcp listener attached routes = %d, want 1 (only the TCPRoute)", got)
	}
}

// The Gateway's own listener shares the port space with the delegated ones: when
// a ListenerSet puts a listener on a port already claimed by a catch-all, both
// sides are in conflict and both must say so.
func TestListenerStatusesConflictsWithDelegatedListener(t *testing.T) {
	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{Listeners: []gatewayv1.Listener{
			{Name: "http", Port: 80, Protocol: gatewayv1.HTTPProtocolType},
		}},
	}
	// A listener delegated from a ListenerSet on the same port, different name.
	set := *listenerTestSet(gatewayv1.ListenerEntry{
		Name:     "edge-http",
		Port:     80,
		Protocol: gatewayv1.HTTPProtocolType,
		Hostname: ptr(gatewayv1.Hostname("edge.delphus.org")),
	})

	c := fake.NewClientBuilder().WithScheme(listenerTestScheme(t)).Build()
	statuses := listenerStatuses(context.Background(), c, gw, attachedRouteSets{}, []gatewayv1.ListenerSet{set}, programmedCondition())
	if len(statuses) != 1 {
		t.Fatalf("expected 1 listener, got %d", len(statuses))
	}
	conflict := listenerEntryCondition(t, gatewayv1.ListenerEntryStatus(statuses[0]), gatewayv1.ListenerConditionConflicted)
	if conflict.Status != metav1.ConditionTrue {
		t.Fatalf("expected the Gateway listener to report a conflict with the delegated one, got %+v", conflict)
	}
	if !strings.Contains(conflict.Message, "edge-http") {
		t.Fatalf("expected the conflict to name the delegated listener, got %q", conflict.Message)
	}
}
