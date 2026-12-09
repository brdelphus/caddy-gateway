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
	gatewayv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

// attachedRouteSets holds the routes that are attached to a single Gateway,
// already filtered by parentRef.
type attachedRouteSets struct {
	http []gatewayv1.HTTPRoute
	grpc []gatewayv1.GRPCRoute
	tcp  []gatewayv1alpha2.TCPRoute
	tls  []gatewayv1alpha2.TLSRoute
	udp  []gatewayv1alpha2.UDPRoute
}

// listenerStatuses builds the `Gateway.status.listeners` entry for every
// listener of the Gateway.
//
// The Gateway API requires this per-listener view: without it a listener that
// cannot work (unsupported protocol, missing certificate secret, duplicated
// host/port) looks perfectly healthy and no route is ever told why it was not
// attached. `programmed` is the Gateway-level Programmed condition, which the
// per-listener condition mirrors.
func listenerStatuses(ctx context.Context, c client.Client, gw *gatewayv1.Gateway, routes attachedRouteSets, programmed metav1.Condition) []gatewayv1.ListenerStatus {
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
		if reason, message, ok := resolveCertificateRefs(ctx, c, gw, l); !ok {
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
		if conflict := conflictingListener(gw, l); conflict != "" {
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

// normalizeConditions stamps the observed generation and a transition time on
// every condition, so the API server accepts them.
func normalizeConditions(conditions []metav1.Condition, generation int64) []metav1.Condition {
	now := metav1.NewTime(time.Now())
	for i := range conditions {
		conditions[i].LastTransitionTime = now
		conditions[i].ObservedGeneration = generation
	}
	return conditions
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
// be resolved to a Secret in the Gateway's namespace.
func resolveCertificateRefs(ctx context.Context, c client.Client, gw *gatewayv1.Gateway, l gatewayv1.Listener) (gatewayv1.ListenerConditionReason, string, bool) {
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

		ns := gw.Namespace
		if ref.Namespace != nil {
			ns = string(*ref.Namespace)
		}
		if ns != gw.Namespace {
			return gatewayv1.ListenerReasonInvalidCertificateRef, fmt.Sprintf("certificateRef %q must live in the Gateway namespace %q", ref.Name, gw.Namespace), false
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
func conflictingListener(gw *gatewayv1.Gateway, l gatewayv1.Listener) gatewayv1.SectionName {
	for _, other := range gw.Spec.Listeners {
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
	var n int32

	for i := range r.http {
		if parentRefsSelectListener(r.http[i].Spec.ParentRefs, r.http[i].Namespace, gw, l) {
			n++
		}
	}
	for i := range r.grpc {
		if parentRefsSelectListener(r.grpc[i].Spec.ParentRefs, r.grpc[i].Namespace, gw, l) {
			n++
		}
	}
	for i := range r.tcp {
		if parentRefsSelectListener(r.tcp[i].Spec.ParentRefs, r.tcp[i].Namespace, gw, l) {
			n++
		}
	}
	for i := range r.tls {
		if parentRefsSelectListener(r.tls[i].Spec.ParentRefs, r.tls[i].Namespace, gw, l) {
			n++
		}
	}
	for i := range r.udp {
		if parentRefsSelectListener(r.udp[i].Spec.ParentRefs, r.udp[i].Namespace, gw, l) {
			n++
		}
	}

	return n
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
