// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"
)

type fakeInput struct {
	gw         *gatewayv1.Gateway
	conditions map[string]metav1.Condition
}

func (f *fakeInput) GetRules() []GenericRule                    { return nil }
func (f *fakeInput) GetNamespace() string                       { return "demo" }
func (f *fakeInput) GetClient() client.Client                   { return nil }
func (f *fakeInput) GetContext() context.Context                { return context.Background() }
func (f *fakeInput) GetGrants() []gatewayv1beta1.ReferenceGrant { return nil }
func (f *fakeInput) GetHostnames() []gatewayv1.Hostname         { return nil }
func (f *fakeInput) GetGVK() schema.GroupVersionKind {
	return schema.GroupVersionKind{
		Group:   gatewayv1.GroupName,
		Version: "v1",
		Kind:    "HTTPRoute",
	}
}

func (f *fakeInput) GetGateway(_ gatewayv1.ParentReference) (*gatewayv1.Gateway, error) {
	return f.gw, nil
}

func (f *fakeInput) SetParentCondition(_ gatewayv1.ParentReference, condition metav1.Condition) {
	if f.conditions == nil {
		f.conditions = map[string]metav1.Condition{}
	}
	f.conditions[condition.Type] = condition
}

func (f *fakeInput) SetAllParentCondition(condition metav1.Condition) {
	f.SetParentCondition(gatewayv1.ParentReference{}, condition)
}

func kindsGateway() *gatewayv1.Gateway {
	exampleGroup := gatewayv1.Group("example.com")
	return &gatewayv1.Gateway{
		Spec: gatewayv1.GatewaySpec{
			Listeners: []gatewayv1.Listener{
				{
					Name:     "http",
					Protocol: gatewayv1.HTTPProtocolType,
					Port:     80,
					AllowedRoutes: &gatewayv1.AllowedRoutes{
						Namespaces: &gatewayv1.RouteNamespaces{From: ptr(gatewayv1.NamespacesFromAll)},
					},
				},
				{
					Name:     "outro-grupo",
					Protocol: gatewayv1.HTTPProtocolType,
					Port:     8443,
					AllowedRoutes: &gatewayv1.AllowedRoutes{
						Kinds: []gatewayv1.RouteGroupKind{
							{Group: &exampleGroup, Kind: "HTTPRoute"},
						},
						Namespaces: &gatewayv1.RouteNamespaces{From: ptr(gatewayv1.NamespacesFromAll)},
					},
				},
			},
		},
	}
}

func ptr[T any](v T) *T { return &v }

// TestCheckGatewayRouteKindAllowedListenerScope covers a restriction declared
// on one listener leaking to the whole Gateway: an HTTPRoute attaching to the
// plain "http" listener used to be rejected because another listener only
// allowed HTTPRoutes from an unrelated API group.
func TestCheckGatewayRouteKindAllowedListenerScope(t *testing.T) {
	tests := []struct {
		name       string
		parentRef  gatewayv1.ParentReference
		wantOK     bool
		wantReason string
	}{
		{
			name:      "no sectionName, one listener without kind restrictions",
			parentRef: gatewayv1.ParentReference{Name: "caddy"},
			wantOK:    true,
		},
		{
			name:      "sectionName pointing at the unrestricted listener",
			parentRef: gatewayv1.ParentReference{Name: "caddy", SectionName: ptr(gatewayv1.SectionName("http"))},
			wantOK:    true,
		},
		{
			name:       "sectionName pointing at the foreign-group listener",
			parentRef:  gatewayv1.ParentReference{Name: "caddy", SectionName: ptr(gatewayv1.SectionName("outro-grupo"))},
			wantOK:     false,
			wantReason: string(gatewayv1.RouteReasonNotAllowedByListeners),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := &fakeInput{gw: kindsGateway()}
			ok, err := CheckGatewayRouteKindAllowed(input, tt.parentRef)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok != tt.wantOK {
				t.Fatalf("allowed = %v, want %v", ok, tt.wantOK)
			}
			if tt.wantOK {
				return
			}
			cond, found := input.conditions[string(gatewayv1.RouteConditionAccepted)]
			if !found {
				t.Fatal("expected an Accepted condition to be set")
			}
			if cond.Reason != tt.wantReason {
				t.Errorf("reason = %q, want %q", cond.Reason, tt.wantReason)
			}
		})
	}
}
