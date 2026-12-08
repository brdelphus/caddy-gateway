// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"reflect"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

// PruneStaleParents drops the parent entries this controller wrote for a
// parentRef the route no longer has.
//
// Status is rebuilt from a copy of the previous reconcile and the conditions
// are merged into it, so a parentRef that disappears from the spec (renamed
// sectionName, removed parent) keeps its last status forever. The route then
// shows an `Accepted=False` parent next to the `Accepted=True` one that is
// actually serving traffic: the operator reads a broken route that works, and
// nothing short of deleting the route clears it.
//
// Entries written by another controller are left alone — a route may be
// attached to several Gateways, and dropping a sibling controller's status
// would be worse than the bug.
func PruneStaleParents(parents []gatewayv1.RouteParentStatus, refs []gatewayv1.ParentReference) []gatewayv1.RouteParentStatus {
	if len(parents) == 0 {
		return parents
	}

	kept := make([]gatewayv1.RouteParentStatus, 0, len(parents))
	for _, parent := range parents {
		if parent.ControllerName != gateway.ControllerName {
			kept = append(kept, parent)
			continue
		}

		stale := true
		for _, ref := range refs {
			if sameParentRef(parent.ParentRef, ref) {
				stale = false
				break
			}
		}
		if !stale {
			kept = append(kept, parent)
		}
	}
	return kept
}

// sameParentRef compares the fields that identify a parent, filling in the
// defaults the API assigns so a spec written with an explicit
// `group: gateway.networking.k8s.io` matches a status written without it.
func sameParentRef(a, b gatewayv1.ParentReference) bool {
	return groupOf(a.Group) == groupOf(b.Group) &&
		kindOf(a.Kind) == kindOf(b.Kind) &&
		a.Name == b.Name &&
		namespaceOf(a.Namespace) == namespaceOf(b.Namespace) &&
		reflect.DeepEqual(a.SectionName, b.SectionName) &&
		reflect.DeepEqual(a.Port, b.Port)
}

func groupOf(g *gatewayv1.Group) gatewayv1.Group {
	if g == nil {
		return gatewayv1.GroupName
	}
	return *g
}

func kindOf(k *gatewayv1.Kind) gatewayv1.Kind {
	if k == nil {
		return "Gateway"
	}
	return *k
}

func namespaceOf(n *gatewayv1.Namespace) gatewayv1.Namespace {
	if n == nil {
		return ""
	}
	return *n
}
