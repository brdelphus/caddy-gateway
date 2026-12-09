// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func namespaceScopeScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("adding corev1 to scheme: %v", err)
	}
	if err := discoveryv1.AddToScheme(scheme); err != nil {
		t.Fatalf("adding discoveryv1 to scheme: %v", err)
	}
	if err := gatewayv1.AddToScheme(scheme); err != nil {
		t.Fatalf("adding gatewayv1 to scheme: %v", err)
	}
	return scheme
}

// Two Gateways called "caddy", each in its own namespace, each with its own
// data plane: the controller must program (and report the address of) the data
// plane that lives in the Gateway's namespace. Picking any object carrying the
// owning-gateway label sends the config of one namespace to the pods of
// another — it "works" only while a single Gateway exists.
func TestGetEndpointSliceScopedToGatewayNamespace(t *testing.T) {
	const other = "aa-other" // sorts first, so an unscoped List picks it
	const mine = "zz-lab"

	scheme := namespaceScopeScheme(t)
	cli := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&discoveryv1.EndpointSlice{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "caddy-other",
				Namespace: other,
				Labels:    map[string]string{owningGatewayLabel: "caddy"},
			},
			AddressType: discoveryv1.AddressTypeIPv4,
			Endpoints: []discoveryv1.Endpoint{{
				Addresses: []string{"10.42.0.1"},
			}},
		},
		&discoveryv1.EndpointSlice{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "caddy-mine",
				Namespace: mine,
				Labels:    map[string]string{owningGatewayLabel: "caddy"},
			},
			AddressType: discoveryv1.AddressTypeIPv4,
			Endpoints: []discoveryv1.Endpoint{{
				Addresses: []string{"10.42.9.9"},
			}},
		},
	).Build()

	r := &GatewayReconciler{Client: cli}
	gw := &gatewayv1.Gateway{ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: mine}}

	eps, err := r.getEndpointSlice(context.Background(), gw)
	if err != nil {
		t.Fatalf("getEndpointSlice: %v", err)
	}
	if eps.Namespace != mine {
		t.Fatalf("endpoint slice from namespace %q, want %q", eps.Namespace, mine)
	}
	if got := eps.Endpoints[0].Addresses[0]; got != "10.42.9.9" {
		t.Fatalf("programmed address %q, want %q", got, "10.42.9.9")
	}
}

func TestSetAddressStatusScopedToGatewayNamespace(t *testing.T) {
	const other = "aa-other"
	const mine = "zz-lab"

	scheme := namespaceScopeScheme(t)
	cli := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "caddy",
				Namespace: other,
				Labels:    map[string]string{owningGatewayLabel: "caddy"},
			},
			Spec: corev1.ServiceSpec{
				Type:  corev1.ServiceTypeLoadBalancer,
				Ports: []corev1.ServicePort{{Name: "http", Port: 80}},
			},
			Status: corev1.ServiceStatus{
				LoadBalancer: corev1.LoadBalancerStatus{
					Ingress: []corev1.LoadBalancerIngress{{IP: "168.138.145.174"}},
				},
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "caddy",
				Namespace: mine,
				Labels:    map[string]string{owningGatewayLabel: "caddy"},
			},
			Spec: corev1.ServiceSpec{
				Type:  corev1.ServiceTypeLoadBalancer,
				Ports: []corev1.ServicePort{{Name: "http", Port: 80}},
			},
			Status: corev1.ServiceStatus{
				LoadBalancer: corev1.LoadBalancerStatus{
					Ingress: []corev1.LoadBalancerIngress{{IP: "10.99.0.2"}},
				},
			},
		},
	).Build()

	r := &GatewayReconciler{Client: cli}
	gw := &gatewayv1.Gateway{ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: mine}}

	if _, err := r.setAddressStatus(context.Background(), gw); err != nil {
		t.Fatalf("setAddressStatus: %v", err)
	}
	if len(gw.Status.Addresses) != 1 {
		t.Fatalf("got %d addresses, want 1: %+v", len(gw.Status.Addresses), gw.Status.Addresses)
	}
	if got := gw.Status.Addresses[0].Value; got != "10.99.0.2" {
		t.Fatalf("gateway reports address %q, want the LoadBalancer of its own namespace (%q)", got, "10.99.0.2")
	}
}
