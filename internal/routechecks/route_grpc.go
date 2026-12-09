// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"context"
	"fmt"
	"reflect"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

// GRPCRouteInput adapts a GRPCRoute to the shared route validators, so a gRPC
// route gets the same acceptance and resolved-refs checks an HTTPRoute does.
type GRPCRouteInput struct {
	Ctx       context.Context
	Client    client.Client
	Grants    *gatewayv1beta1.ReferenceGrantList
	GRPCRoute *gatewayv1.GRPCRoute

	gateways map[gatewayv1.ParentReference]*gatewayv1.Gateway
}

func (g *GRPCRouteInput) SetParentCondition(ref gatewayv1.ParentReference, condition metav1.Condition) {
	condition.LastTransitionTime = metav1.NewTime(time.Now())
	condition.ObservedGeneration = g.GRPCRoute.GetGeneration()

	g.mergeStatusConditions(ref, []metav1.Condition{
		condition,
	})
}

func (g *GRPCRouteInput) SetAllParentCondition(condition metav1.Condition) {
	condition.LastTransitionTime = metav1.NewTime(time.Now())
	condition.ObservedGeneration = g.GRPCRoute.GetGeneration()

	for _, parent := range g.GRPCRoute.Spec.ParentRefs {
		g.mergeStatusConditions(parent, []metav1.Condition{
			condition,
		})
	}
}

func (g *GRPCRouteInput) mergeStatusConditions(parentRef gatewayv1.ParentReference, updates []metav1.Condition) {
	index := -1
	for i, parent := range g.GRPCRoute.Status.RouteStatus.Parents {
		if reflect.DeepEqual(parent.ParentRef, parentRef) {
			index = i
			break
		}
	}
	if index != -1 {
		g.GRPCRoute.Status.RouteStatus.Parents[index].Conditions = merge(g.GRPCRoute.Status.RouteStatus.Parents[index].Conditions, updates...)
		return
	}
	g.GRPCRoute.Status.RouteStatus.Parents = append(g.GRPCRoute.Status.RouteStatus.Parents, gatewayv1.RouteParentStatus{
		ParentRef:      parentRef,
		ControllerName: gateway.ControllerName,
		Conditions:     updates,
	})
}

func (g *GRPCRouteInput) GetGrants() []gatewayv1beta1.ReferenceGrant {
	return g.Grants.Items
}

func (g *GRPCRouteInput) GetNamespace() string {
	return g.GRPCRoute.GetNamespace()
}

func (g *GRPCRouteInput) GetGVK() schema.GroupVersionKind {
	return gatewayv1.SchemeGroupVersion.WithKind("GRPCRoute")
}

func (g *GRPCRouteInput) GetRules() []GenericRule {
	rules := make([]GenericRule, len(g.GRPCRoute.Spec.Rules))
	for i, rule := range g.GRPCRoute.Spec.Rules {
		rules[i] = &GRPCRouteRule{rule}
	}
	return rules
}

func (g *GRPCRouteInput) GetClient() client.Client {
	return g.Client
}

func (g *GRPCRouteInput) GetContext() context.Context {
	return g.Ctx
}

func (g *GRPCRouteInput) GetHostnames() []gatewayv1.Hostname {
	return g.GRPCRoute.Spec.Hostnames
}

func (g *GRPCRouteInput) GetGateway(parent gatewayv1.ParentReference) (*gatewayv1.Gateway, error) {
	if g.gateways == nil {
		g.gateways = make(map[gatewayv1.ParentReference]*gatewayv1.Gateway)
	}
	if gw, exists := g.gateways[parent]; exists {
		return gw, nil
	}

	ns := gateway.NamespaceDerefOr(parent.Namespace, g.GetNamespace())
	gw := &gatewayv1.Gateway{}
	if err := g.Client.Get(g.Ctx, client.ObjectKey{Namespace: ns, Name: string(parent.Name)}, gw); err != nil {
		if !apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("error while getting gateway: %w", err)
		}
		return nil, fmt.Errorf("gateway %q (%q) does not exist: %w", parent.Name, ns, err)
	}

	attachListenerSets(g.Ctx, g.Client, gw)

	g.gateways[parent] = gw
	return gw, nil
}

// GRPCRouteRule implements the GenericRule interface for GRPCRoute.
type GRPCRouteRule struct {
	Rule gatewayv1.GRPCRouteRule
}

func (t *GRPCRouteRule) GetBackendRefs() []gatewayv1.BackendRef {
	var refs []gatewayv1.BackendRef
	for _, backend := range t.Rule.BackendRefs {
		refs = append(refs, backend.BackendRef)
	}
	for _, f := range t.Rule.Filters {
		if f.Type == gatewayv1.GRPCRouteFilterRequestMirror {
			if f.RequestMirror == nil {
				continue
			}
			refs = append(refs, gatewayv1.BackendRef{
				BackendObjectReference: f.RequestMirror.BackendRef,
			})
		}
	}
	return refs
}

// GetSessionPersistence implements SessionPersistenceRule.
func (t *GRPCRouteRule) GetSessionPersistence() *gatewayv1.SessionPersistence {
	return t.Rule.SessionPersistence
}
