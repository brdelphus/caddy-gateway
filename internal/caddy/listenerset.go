// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"
)

// FilterListenerSets keeps the sets that really attach to this Gateway: the
// parentRef has to point at the Gateway and the namespace has to be admitted by
// `spec.allowedListeners` (plus a ReferenceGrant when it is cross-namespace).
func FilterListenerSets(
	sets []gatewayv1.ListenerSet,
	gw *gatewayv1.Gateway,
	grants []gatewayv1beta1.ReferenceGrant,
) []gatewayv1.ListenerSet {
	allowed := gw.Spec.AllowedListeners
	if allowed == nil || allowed.Namespaces == nil || allowed.Namespaces.From == nil {
		// Opt-in: without allowedListeners the Gateway admits no set at all.
		return nil
	}

	from := *allowed.Namespaces.From
	if from != gatewayv1.NamespacesFromSame && from != gatewayv1.NamespacesFromAll {
		return nil
	}

	attached := make([]gatewayv1.ListenerSet, 0, len(sets))
	for _, ls := range sets {
		if ls.Spec.ParentRef.Name != gatewayv1.ObjectName(gw.Name) {
			continue
		}
		if ls.Spec.ParentRef.Group != nil && *ls.Spec.ParentRef.Group != gatewayv1.GroupName {
			continue
		}
		if ls.Spec.ParentRef.Kind != nil && *ls.Spec.ParentRef.Kind != "Gateway" {
			continue
		}
		if ls.Spec.ParentRef.Namespace != nil && string(*ls.Spec.ParentRef.Namespace) != gw.Namespace {
			continue
		}
		if ls.Namespace != gw.Namespace {
			if from != gatewayv1.NamespacesFromAll {
				continue
			}
			if !ListenerSetGranted(grants, ls.Namespace, gw.Namespace) {
				continue
			}
		}
		attached = append(attached, ls)
	}
	return attached
}

// ListenerSetGranted reports whether a ReferenceGrant in the Gateway namespace
// lets a ListenerSet in `from` attach to it.
func ListenerSetGranted(grants []gatewayv1beta1.ReferenceGrant, from, to string) bool {
	for _, grant := range grants {
		if grant.Namespace != to {
			continue
		}
		allowsFrom := false
		for _, ref := range grant.Spec.From {
			if string(ref.Group) == gatewayv1.GroupName &&
				string(ref.Kind) == "ListenerSet" &&
				string(ref.Namespace) == from {
				allowsFrom = true
				break
			}
		}
		if !allowsFrom {
			continue
		}
		for _, ref := range grant.Spec.To {
			if string(ref.Group) == gatewayv1.GroupName && (string(ref.Kind) == "Gateway" || ref.Kind == "") {
				return true
			}
		}
	}
	return false
}

// ListenerSetListeners flattens the listeners contributed by the attached sets,
// honouring the precedence the spec mandates: the Gateway owns its ports first,
// then the sets, oldest first.
func ListenerSetListeners(gw *gatewayv1.Gateway, sets []gatewayv1.ListenerSet) []gatewayv1.Listener {
	if len(sets) == 0 {
		return nil
	}

	taken := make(map[gatewayv1.PortNumber]struct{}, len(gw.Spec.Listeners))
	for _, l := range gw.Spec.Listeners {
		taken[l.Port] = struct{}{}
	}

	listeners := make([]gatewayv1.Listener, 0, len(sets))
	for _, ls := range sets {
		for _, entry := range ls.Spec.Listeners {
			if _, ok := taken[entry.Port]; ok {
				continue
			}
			taken[entry.Port] = struct{}{}
			listeners = append(listeners, listenerFromEntry(entry))
		}
	}
	return listeners
}

// listenerFromEntry turns a ListenerSet listener into the Gateway listener type
// the rest of the config generator works with. Both carry the same fields.
func listenerFromEntry(entry gatewayv1.ListenerEntry) gatewayv1.Listener {
	return gatewayv1.Listener{
		Name:          entry.Name,
		Hostname:      entry.Hostname,
		Port:          entry.Port,
		Protocol:      entry.Protocol,
		TLS:           entry.TLS,
		AllowedRoutes: entry.AllowedRoutes,
	}
}

// listenersOfListenerSets is the Input view of ListenerSetListeners.
func (i *Input) listenersOfListenerSets() []gatewayv1.Listener {
	return ListenerSetListeners(i.Gateway, i.ListenerSets)
}
