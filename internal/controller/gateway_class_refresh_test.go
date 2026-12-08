// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

func gatewayClass(name string, controllerName gatewayv1.GatewayController, reported []gatewayv1.SupportedFeature) *gatewayv1.GatewayClass {
	return &gatewayv1.GatewayClass{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       gatewayv1.GatewayClassSpec{ControllerName: controllerName},
		Status:     gatewayv1.GatewayClassStatus{SupportedFeatures: reported},
	}
}

// TestStaleGatewayClasses covers the reason a new image used to leave the class
// advertising the previous build: the feature list is not in the GatewayClass,
// so nothing reconciled it. Only the classes we own, and only those whose
// status does not match this build, are returned.
func TestStaleGatewayClasses(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := gatewayv1.AddToScheme(scheme); err != nil {
		t.Fatalf("add gatewayv1 to scheme: %v", err)
	}

	ours := gatewayv1.GatewayController(gateway.ControllerName)
	// The status a previous build left behind: fewer features than now.
	outdated := []gatewayv1.SupportedFeature{{Name: "Gateway"}}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		gatewayClass("desatualizado", ours, outdated),
		gatewayClass("atualizado", ours, supportedFeatures()),
		gatewayClass("de-outro-controller", "example.com/outro", outdated),
	).Build()

	stale, err := staleGatewayClasses(context.Background(), c)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(stale) != 1 {
		names := make([]string, 0, len(stale))
		for _, gwc := range stale {
			names = append(names, gwc.Name)
		}
		t.Fatalf("expected only the outdated class, got %v", names)
	}
	if stale[0].Name != "desatualizado" {
		t.Fatalf("expected the outdated class, got %q", stale[0].Name)
	}
}

// TestSameFeatures catches a reordering bug: the API requires an ordered list,
// so a class reporting the right features in a different order still has to be
// rewritten.
func TestSameFeatures(t *testing.T) {
	a := []gatewayv1.SupportedFeature{{Name: "Gateway"}, {Name: "HTTPRoute"}}
	b := []gatewayv1.SupportedFeature{{Name: "Gateway"}, {Name: "HTTPRoute"}}
	if !sameFeatures(a, b) {
		t.Fatal("identical lists should compare equal")
	}

	if sameFeatures(a, []gatewayv1.SupportedFeature{{Name: "HTTPRoute"}, {Name: "Gateway"}}) {
		t.Fatal("the order matters, the API wants the list sorted")
	}
	if sameFeatures(a, []gatewayv1.SupportedFeature{{Name: "Gateway"}}) {
		t.Fatal("a shorter list is a different list")
	}
}
