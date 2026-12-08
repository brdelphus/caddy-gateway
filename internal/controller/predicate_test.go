// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

// TestGatewayClassWatchPredicate guards the GatewayClass watch. It used to
// reuse hasMatchingController, which only understands *Gateway and returns
// false for every other type, so no GatewayClass event ever reached the
// reconciler and changing spec.parametersRef had no effect until a restart.
func TestGatewayClassWatchPredicate(t *testing.T) {
	ours := &gatewayv1.GatewayClass{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy"},
		Spec:       gatewayv1.GatewayClassSpec{ControllerName: gateway.ControllerName},
	}
	other := &gatewayv1.GatewayClass{
		ObjectMeta: metav1.ObjectMeta{Name: "traefik"},
		Spec:       gatewayv1.GatewayClassSpec{ControllerName: "example.com/other-controller"},
	}

	if matches := objectMatchesControllerName(); !matches(ours) {
		t.Error("objectMatchesControllerName rejected a GatewayClass owned by this controller")
	} else if matches(other) {
		t.Error("objectMatchesControllerName accepted a GatewayClass owned by another controller")
	}

	// Documents the reason the GatewayClass watch cannot use it.
	if hasMatchingController(context.Background(), nil)(ours) {
		t.Error("hasMatchingController unexpectedly accepted a GatewayClass; the GatewayClass watch could use it if that changed")
	}
}
