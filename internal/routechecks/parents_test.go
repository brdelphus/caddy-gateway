// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

func parentRef(name, section string) gatewayv1.ParentReference {
	s := gatewayv1.SectionName(section)
	return gatewayv1.ParentReference{Name: gatewayv1.ObjectName(name), SectionName: &s}
}

func accepted(section string) metav1.Condition {
	return metav1.Condition{
		Type:   string(gatewayv1.RouteConditionAccepted),
		Status: metav1.ConditionTrue,
		Reason: "Accepted",
	}
}

// TestPruneStaleParents keeps the entries the route still points at and the
// entries written by other controllers, and drops the rest.
func TestPruneStaleParents(t *testing.T) {
	parents := []gatewayv1.RouteParentStatus{
		{ControllerName: gateway.ControllerName, ParentRef: parentRef("caddy", "udp-echo")},
		{ControllerName: gateway.ControllerName, ParentRef: parentRef("caddy", "udp-lab")},
		{ControllerName: "example.com/other-controller", ParentRef: parentRef("outro", "x")},
	}

	got := PruneStaleParents(parents, []gatewayv1.ParentReference{parentRef("caddy", "udp-lab")})

	if len(got) != 2 {
		t.Fatalf("expected 2 parents (our live one + the other controller's), got %d: %+v", len(got), got)
	}
	for _, parent := range got {
		if parent.ControllerName == gateway.ControllerName && parent.ParentRef.SectionName != nil &&
			*parent.ParentRef.SectionName != "udp-lab" {
			t.Fatalf("stale parent %q survived", *parent.ParentRef.SectionName)
		}
	}
	if got[len(got)-1].ControllerName != "example.com/other-controller" {
		t.Fatalf("another controller's status must be preserved, got %+v", got)
	}
}

// TestReconcileCycleDoesNotAccumulateParents walks the exact cycle the bug
// needed: status is a copy of the previous reconcile, and the new parentRef is
// merged into it. Without pruning, the old sectionName would live on.
func TestReconcileCycleDoesNotAccumulateParents(t *testing.T) {
	route := &gatewayv1alpha2.UDPRoute{}
	input := &UDPRouteInput{UDPRoute: route}

	// First reconcile: attached to the "udp-echo" listener.
	input.SetParentCondition(parentRef("caddy", "udp-echo"), accepted("udp-echo"))
	if len(route.Status.Parents) != 1 {
		t.Fatalf("expected 1 parent after the first reconcile, got %d", len(route.Status.Parents))
	}

	// Operator renames the listener and points the route at it.
	route.Status.Parents = PruneStaleParents(route.Status.Parents, []gatewayv1.ParentReference{parentRef("caddy", "udp-lab")})
	input.SetParentCondition(parentRef("caddy", "udp-lab"), accepted("udp-lab"))

	if len(route.Status.Parents) != 1 {
		t.Fatalf("expected 1 parent after the rename, got %d: %+v", len(route.Status.Parents), route.Status.Parents)
	}
	if got := route.Status.Parents[0].ParentRef.SectionName; got == nil || *got != "udp-lab" {
		t.Fatalf("expected the parent to be udp-lab, got %+v", got)
	}
}
