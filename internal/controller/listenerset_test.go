// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddy"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"
)

// TestListenerSetGranted covers the cross-namespace rule: a ReferenceGrant in
// the Gateway namespace has to allow the ListenerSet namespace.
func TestListenerSetGranted(t *testing.T) {
	grants := []gatewayv1beta1.ReferenceGrant{{
		ObjectMeta: metav1.ObjectMeta{Name: "g", Namespace: "caddy-system"},
		Spec: gatewayv1beta1.ReferenceGrantSpec{
			From: []gatewayv1beta1.ReferenceGrantFrom{{
				Group:     gatewayv1.GroupName,
				Kind:      "ListenerSet",
				Namespace: gatewayv1beta1.Namespace("demo"),
			}},
			To: []gatewayv1beta1.ReferenceGrantTo{{
				Group: gatewayv1.GroupName,
				Kind:  "Gateway",
			}},
		},
	}}

	if !caddy.ListenerSetGranted(grants, "demo", "caddy-system") {
		t.Fatal("the grant should allow demo -> caddy-system")
	}
	if caddy.ListenerSetGranted(grants, "outro", "caddy-system") {
		t.Fatal("the grant must not allow another namespace")
	}
}
