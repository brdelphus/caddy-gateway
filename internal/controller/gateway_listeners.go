// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

// attachedRouteSets holds the routes that are attached to a single Gateway,
// already filtered by parentRef.
type attachedRouteSets struct {
	http []gatewayv1.HTTPRoute
	grpc []gatewayv1.GRPCRoute
	tcp  []gatewayv1.TCPRoute
	tls  []gatewayv1.TLSRoute
	udp  []gatewayv1.UDPRoute
}

// listenerStatuses builds the `Gateway.status.listeners` entry for every
// listener of the Gateway.
//
// The Gateway API requires this per-listener view: without it a listener that
// cannot work (unsupported protocol, missing certificate secret, duplicated
// host/port) looks perfectly healthy and no route is ever told why it was not
// attached. `programmed` is the Gateway-level Programmed condition, which the
// per-listener condition mirrors.
func listenerStatuses(ctx context.Context, c client.Client, gw *gatewayv1.Gateway, routes attachedRouteSets, listenerSets []gatewayv1.ListenerSet, programmed metav1.Condition) []gatewayv1.ListenerStatus {
	statuses := make([]gatewayv1.ListenerStatus, 0, len(gw.Spec.Listeners))

	for _, l := range gw.Spec.Listeners {
		ls := gatewayv1.ListenerStatus{
			Name:           l.Name,
			SupportedKinds: supportedKindsForListener(l),
			AttachedRoutes: routes.countForListener(gw, l),
			Conditions:     []metav1.Condition{},
		}

		// Accepted: the listener is something we can actually program.
		if len(ls.SupportedKinds) == 0 {
			ls.Conditions = append(ls.Conditions, metav1.Condition{
				Type:    string(gatewayv1.ListenerConditionAccepted),
				Status:  metav1.ConditionFalse,
				Reason:  string(gatewayv1.ListenerReasonUnsupportedProtocol),
				Message: fmt.Sprintf("Protocol %q is not supported by this Gateway", l.Protocol),
			})
		} else {
			ls.Conditions = append(ls.Conditions, metav1.Condition{
				Type:    string(gatewayv1.ListenerConditionAccepted),
				Status:  metav1.ConditionTrue,
				Reason:  string(gatewayv1.ListenerReasonAccepted),
				Message: "Listener accepted",
			})
		}

		// ResolvedRefs: every certificateRef must point at a Secret we can read.
		if reason, message, ok := resolveCertificateRefs(ctx, c, gw.Namespace, l); !ok {
			ls.Conditions = append(ls.Conditions, metav1.Condition{
				Type:    string(gatewayv1.ListenerConditionResolvedRefs),
				Status:  metav1.ConditionFalse,
				Reason:  string(reason),
				Message: message,
			})
		} else {
			ls.Conditions = append(ls.Conditions, metav1.Condition{
				Type:    string(gatewayv1.ListenerConditionResolvedRefs),
				Status:  metav1.ConditionTrue,
				Reason:  string(gatewayv1.ListenerReasonResolvedRefs),
				Message: "All references resolved",
			})
		}

		// Conflicted: two listeners cannot share a port with overlapping hosts.
		if conflict := conflictingListener(gw, delegatedListeners(listenerSets), l); conflict != "" {
			ls.Conditions = append(ls.Conditions, metav1.Condition{
				Type:    string(gatewayv1.ListenerConditionConflicted),
				Status:  metav1.ConditionTrue,
				Reason:  string(gatewayv1.ListenerReasonHostnameConflict),
				Message: fmt.Sprintf("Listener conflicts with listener %q: both use port %d with overlapping hostnames", conflict, l.Port),
			})
			meta.SetStatusCondition(&ls.Conditions, metav1.Condition{
				Type:    string(gatewayv1.ListenerConditionAccepted),
				Status:  metav1.ConditionFalse,
				Reason:  string(gatewayv1.ListenerReasonHostnameConflict),
				Message: fmt.Sprintf("Listener conflicts with listener %q", conflict),
			})
		} else {
			ls.Conditions = append(ls.Conditions, metav1.Condition{
				Type:    string(gatewayv1.ListenerConditionConflicted),
				Status:  metav1.ConditionFalse,
				Reason:  string(gatewayv1.ListenerReasonNoConflicts),
				Message: "No conflicts",
			})
		}

		// Programmed mirrors the Gateway-level condition.
		ls.Conditions = append(ls.Conditions, metav1.Condition{
			Type:    string(gatewayv1.ListenerConditionProgrammed),
			Status:  programmed.Status,
			Reason:  programmed.Reason,
			Message: programmed.Message,
		})

		ls.Conditions = normalizeConditions(ls.Conditions, gw.GetGeneration())
		statuses = append(statuses, ls)
	}

	return statuses
}

// listenerEntryStatuses builds `ListenerSet.status.listeners`.
//
// A ListenerSet is programmed into the same data plane as its parent Gateway, so
// each of its listeners gets the same conditions the Gateway reports for its
// own. The parent's listeners take part in the conflict check because both lists
// are concatenated when the config is generated; nothing else about the parent
// is exposed, so a set cannot read back what it is not allowed to see.
func listenerEntryStatuses(ctx context.Context, c client.Client, ls *gatewayv1.ListenerSet, gw *gatewayv1.Gateway, routes attachedRouteSets, programmed metav1.Condition) []gatewayv1.ListenerEntryStatus {
	entries := make([]gatewayv1.ListenerEntryStatus, 0, len(ls.Spec.Listeners))

	for _, e := range ls.Spec.Listeners {
		l := listenerOfEntry(e)
		status := gatewayv1.ListenerEntryStatus{
			Name:           e.Name,
			SupportedKinds: supportedKindsForListener(l),
			AttachedRoutes: routes.countForListenerSet(gw, e),
			// Seed with what the entry already reports so a condition that did
			// not change keeps its transition time. Rewriting it every pass
			// would bump the resource version on every reconcile, and the
			// Gateway watches ListenerSets.
			Conditions: previousEntryConditions(ls, e.Name),
		}
		set := func(conditionType gatewayv1.ListenerConditionType, condStatus metav1.ConditionStatus, reason gatewayv1.ListenerConditionReason, message string) {
			meta.SetStatusCondition(&status.Conditions, metav1.Condition{
				Type:               string(conditionType),
				Status:             condStatus,
				Reason:             string(reason),
				Message:            message,
				ObservedGeneration: ls.GetGeneration(),
			})
		}

		// Accepted: the listener is something we can actually program.
		if len(status.SupportedKinds) == 0 {
			set(gatewayv1.ListenerConditionAccepted, metav1.ConditionFalse, gatewayv1.ListenerReasonUnsupportedProtocol,
				fmt.Sprintf("Protocol %q is not supported by this Gateway", l.Protocol))
		} else {
			set(gatewayv1.ListenerConditionAccepted, metav1.ConditionTrue, gatewayv1.ListenerReasonAccepted, "Listener accepted")
		}

		// ResolvedRefs: the certificateRefs resolve inside the ListenerSet's own
		// namespace, not the Gateway's.
		if reason, message, ok := resolveCertificateRefs(ctx, c, ls.Namespace, l); !ok {
			set(gatewayv1.ListenerConditionResolvedRefs, metav1.ConditionFalse, reason, message)
		} else {
			set(gatewayv1.ListenerConditionResolvedRefs, metav1.ConditionTrue, gatewayv1.ListenerReasonResolvedRefs, "All references resolved")
		}

		// Conflicted: same port with overlapping hostnames, against the parent
		// Gateway's listeners and the siblings in this set.
		if conflict := conflictingAmong(mergedListeners(ls, gw.Spec.Listeners, e), l); conflict != "" {
			set(gatewayv1.ListenerConditionConflicted, metav1.ConditionTrue, gatewayv1.ListenerReasonHostnameConflict,
				fmt.Sprintf("Listener conflicts with listener %q: both use port %d with overlapping hostnames", conflict, l.Port))
			set(gatewayv1.ListenerConditionAccepted, metav1.ConditionFalse, gatewayv1.ListenerReasonHostnameConflict,
				fmt.Sprintf("Listener conflicts with listener %q", conflict))
		} else {
			set(gatewayv1.ListenerConditionConflicted, metav1.ConditionFalse, gatewayv1.ListenerReasonNoConflicts, "No conflicts")
		}

		// Programmed mirrors the ListenerSet-level condition, unless this listener
		// was not accepted: nothing of a rejected listener reaches the data plane,
		// so saying it was programmed would contradict its own Accepted condition.
		if rejected, ok := rejectedCondition(status.Conditions); ok {
			set(gatewayv1.ListenerConditionProgrammed, metav1.ConditionFalse, gatewayv1.ListenerConditionReason(rejected.Reason), rejected.Message)
		} else {
			set(gatewayv1.ListenerConditionProgrammed, programmed.Status, gatewayv1.ListenerConditionReason(programmed.Reason), programmed.Message)
		}

		entries = append(entries, status)
	}

	return entries
}

// normalizeConditions fills in what the API server requires of a condition and
// nothing else: a condition that was already stamped keeps its transition time,
// so an unchanged status does not look like a change and trigger another pass.
func normalizeConditions(conditions []metav1.Condition, generation int64) []metav1.Condition {
	now := metav1.NewTime(time.Now())
	for i := range conditions {
		if conditions[i].LastTransitionTime.IsZero() {
			conditions[i].LastTransitionTime = now
		}
		if conditions[i].ObservedGeneration == 0 {
			conditions[i].ObservedGeneration = generation
		}
	}
	return conditions
}

// rejectedCondition returns the Accepted condition when it says the listener was
// not accepted, which is what makes Programmed false.
func rejectedCondition(conditions []metav1.Condition) (metav1.Condition, bool) {
	for _, c := range conditions {
		if c.Type != string(gatewayv1.ListenerConditionAccepted) {
			continue
		}
		if c.Status == metav1.ConditionFalse {
			return c, true
		}
		return metav1.Condition{}, false
	}
	return metav1.Condition{}, false
}

// previousEntryConditions returns the conditions currently reported for one
// listener of the set, so unchanged ones keep their transition time.
func previousEntryConditions(ls *gatewayv1.ListenerSet, name gatewayv1.SectionName) []metav1.Condition {
	for _, entry := range ls.Status.Listeners {
		if entry.Name != name {
			continue
		}
		if len(entry.Conditions) == 0 {
			return nil
		}
		return append([]metav1.Condition(nil), entry.Conditions...)
	}
	return nil
}

// mergedListeners returns the listeners a conflict check for `self` has to look
// at: the parent Gateway's plus this set's siblings. The entry itself is left
// out — ListenerSet and Gateway listener names may collide, so identity cannot
// be decided by name alone.
func mergedListeners(ls *gatewayv1.ListenerSet, parentListeners []gatewayv1.Listener, self gatewayv1.ListenerEntry) []gatewayv1.Listener {
	merged := make([]gatewayv1.Listener, 0, len(parentListeners)+len(ls.Spec.Listeners))
	merged = append(merged, parentListeners...)
	for _, e := range ls.Spec.Listeners {
		if e.Name == self.Name {
			continue
		}
		merged = append(merged, listenerOfEntry(e))
	}
	return merged
}

// listenerOfEntry turns a ListenerSet entry into the Listener shape the shared
// condition helpers work on.
func listenerOfEntry(e gatewayv1.ListenerEntry) gatewayv1.Listener {
	return gatewayv1.Listener{
		Name:          e.Name,
		Hostname:      e.Hostname,
		Port:          e.Port,
		Protocol:      e.Protocol,
		TLS:           e.TLS,
		AllowedRoutes: e.AllowedRoutes,
	}
}

// supportedKindsForListener returns the route kinds a listener can attach.
//
// An explicit `allowedRoutes.kinds` always wins; otherwise the default is the
// set of route kinds this implementation can program for that protocol.
func supportedKindsForListener(l gatewayv1.Listener) []gatewayv1.RouteGroupKind {
	if l.AllowedRoutes != nil && len(l.AllowedRoutes.Kinds) > 0 {
		return l.AllowedRoutes.Kinds
	}

	group := gatewayv1.Group(gatewayv1.GroupName)
	switch l.Protocol {
	case gatewayv1.HTTPProtocolType, gatewayv1.HTTPSProtocolType:
		return []gatewayv1.RouteGroupKind{
			{Group: &group, Kind: "HTTPRoute"},
			{Group: &group, Kind: "GRPCRoute"},
		}
	case gatewayv1.TLSProtocolType:
		return []gatewayv1.RouteGroupKind{
			{Group: &group, Kind: "TLSRoute"},
		}
	case gatewayv1.TCPProtocolType:
		return []gatewayv1.RouteGroupKind{
			{Group: &group, Kind: "TCPRoute"},
		}
	case gatewayv1.UDPProtocolType:
		return []gatewayv1.RouteGroupKind{
			{Group: &group, Kind: "UDPRoute"},
		}
	default:
		// Unknown protocol: nothing can attach.
		return nil
	}
}

// resolveCertificateRefs verifies that every certificateRef of a listener can
// be resolved to a Secret in `namespace` (the namespace of the object that owns
// the listener: the Gateway, or the ListenerSet).
func resolveCertificateRefs(ctx context.Context, c client.Client, namespace string, l gatewayv1.Listener) (gatewayv1.ListenerConditionReason, string, bool) {
	if l.TLS == nil || len(l.TLS.CertificateRefs) == 0 {
		// Nothing to resolve: certificates may come from automation.
		return "", "", true
	}

	for _, ref := range l.TLS.CertificateRefs {
		if ref.Group != nil && *ref.Group != "" {
			return gatewayv1.ListenerReasonInvalidCertificateRef, fmt.Sprintf("certificateRef %q uses unsupported group %q", ref.Name, *ref.Group), false
		}
		if ref.Kind != nil && *ref.Kind != "Secret" {
			return gatewayv1.ListenerReasonInvalidCertificateRef, fmt.Sprintf("certificateRef %q is not a Secret", ref.Name), false
		}

		ns := namespace
		if ref.Namespace != nil {
			ns = string(*ref.Namespace)
		}
		if ns != namespace {
			return gatewayv1.ListenerReasonInvalidCertificateRef, fmt.Sprintf("certificateRef %q must live in namespace %q", ref.Name, namespace), false
		}

		secret := &corev1.Secret{}
		if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: string(ref.Name)}, secret); err != nil {
			if apierrors.IsNotFound(err) {
				return gatewayv1.ListenerReasonInvalidCertificateRef, fmt.Sprintf("Secret %q not found in namespace %q", ref.Name, ns), false
			}
			return gatewayv1.ListenerReasonInvalidCertificateRef, fmt.Sprintf("cannot read Secret %q: %v", ref.Name, err), false
		}
	}

	return "", "", true
}

// conflictingListener reports the name of another listener that clashes with
// this one: same port and overlapping hostnames.
func conflictingListener(gw *gatewayv1.Gateway, delegated []gatewayv1.Listener, l gatewayv1.Listener) gatewayv1.SectionName {
	if conflict := conflictingAmong(gw.Spec.Listeners, l); conflict != "" {
		return conflict
	}
	// A delegated listener is separated by its ListenerSet, not by its name: the
	// same name may legally exist on both sides, so skipping by name here would
	// hide the clash that matters.
	for _, other := range delegated {
		if other.Port != l.Port {
			continue
		}
		if hostnamesOverlap(l.Hostname, other.Hostname) {
			return other.Name
		}
	}
	return ""
}

// delegatedListeners flattens the listeners contributed by the attached
// ListenerSets, so the Gateway can report a clash with one of them.
func delegatedListeners(sets []gatewayv1.ListenerSet) []gatewayv1.Listener {
	listeners := make([]gatewayv1.Listener, 0, len(sets))
	for _, set := range sets {
		for _, entry := range set.Spec.Listeners {
			listeners = append(listeners, listenerOfEntry(entry))
		}
	}
	return listeners
}

// conflictingAmong reports the name of the first listener in `listeners` that
// clashes with `l`. The Gateway's own listeners and those of its ListenerSets
// are concatenated when the config is programmed, so a set listener has to be
// checked against both lists.
func conflictingAmong(listeners []gatewayv1.Listener, l gatewayv1.Listener) gatewayv1.SectionName {
	for _, other := range listeners {
		if other.Name == l.Name {
			continue
		}
		if other.Port != l.Port {
			continue
		}
		if hostnamesOverlap(l.Hostname, other.Hostname) {
			return other.Name
		}
	}
	return ""
}

// hostnamesOverlap reports whether two listener hostnames can match the same
// request. A nil hostname matches everything, and a wildcard matches its whole
// subtree.
func hostnamesOverlap(a, b *gatewayv1.Hostname) bool {
	if a == nil || b == nil {
		// No hostname means every host on that port.
		return true
	}

	av, bv := strings.ToLower(string(*a)), strings.ToLower(string(*b))
	if av == bv {
		return true
	}

	if strings.HasPrefix(av, "*.") {
		return bv == av[2:] || strings.HasSuffix(bv, av[1:])
	}
	if strings.HasPrefix(bv, "*.") {
		return av == bv[2:] || strings.HasSuffix(av, bv[1:])
	}
	return false
}

// countForListener returns how many routes have a parentRef selecting this
// listener.
func (r attachedRouteSets) countForListener(gw *gatewayv1.Gateway, l gatewayv1.Listener) int32 {
	// Only the kinds the listener supports count: a route that names its parent
	// without a sectionName selects every listener, but an HTTPRoute is not
	// attached to a TCP one, and reporting it there inflates the number a tenant
	// reads to know whether anything is actually served.
	supported := map[string]bool{}
	for _, k := range supportedKindsForListener(l) {
		supported[string(k.Kind)] = true
	}

	var n int32

	if supported["HTTPRoute"] {
		for i := range r.http {
			if parentRefsSelectListener(r.http[i].Spec.ParentRefs, r.http[i].Namespace, gw, l) {
				n++
			}
		}
	}
	if supported["GRPCRoute"] {
		for i := range r.grpc {
			if parentRefsSelectListener(r.grpc[i].Spec.ParentRefs, r.grpc[i].Namespace, gw, l) {
				n++
			}
		}
	}
	if supported["TCPRoute"] {
		for i := range r.tcp {
			if parentRefsSelectListener(r.tcp[i].Spec.ParentRefs, r.tcp[i].Namespace, gw, l) {
				n++
			}
		}
	}
	if supported["TLSRoute"] {
		for i := range r.tls {
			if parentRefsSelectListener(r.tls[i].Spec.ParentRefs, r.tls[i].Namespace, gw, l) {
				n++
			}
		}
	}
	if supported["UDPRoute"] {
		for i := range r.udp {
			if parentRefsSelectListener(r.udp[i].Spec.ParentRefs, r.udp[i].Namespace, gw, l) {
				n++
			}
		}
	}

	return n
}

// countForListenerSet returns how many routes have a parentRef selecting this
// listener of the ListenerSet.
//
// A route names the Gateway as its parent, never the set, so the count is the
// Gateway's: what makes the listener real is that the parent carries it.
func (r attachedRouteSets) countForListenerSet(gw *gatewayv1.Gateway, e gatewayv1.ListenerEntry) int32 {
	return r.countForListener(gw, listenerOfEntry(e))
}

// parentRefsSelectListener reports whether any parentRef of a route points at
// this Gateway and selects this listener.
func parentRefsSelectListener(refs []gatewayv1.ParentReference, routeNamespace string, gw *gatewayv1.Gateway, l gatewayv1.Listener) bool {
	for _, ref := range refs {
		if !gateway.IsGateway(ref) {
			continue
		}
		if string(ref.Name) != gw.Name {
			continue
		}
		if gateway.NamespaceDerefOr(ref.Namespace, routeNamespace) != gw.Namespace {
			continue
		}
		// A parentRef without sectionName/port points at every listener.
		if ref.SectionName == nil && ref.Port == nil {
			return true
		}
		if ref.SectionName != nil && *ref.SectionName != l.Name {
			continue
		}
		if ref.Port != nil && *ref.Port != l.Port {
			continue
		}
		return true
	}
	return false
}
