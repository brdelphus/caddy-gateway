// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddy"
)

// attachListenerSets appends the listeners contributed by the ListenerSets
// attached to the Gateway, so every check that walks gw.Spec.Listeners (section
// name, port, hostname, allowed namespaces) also sees them.
//
// It is best effort: a cluster without the ListenerSet CRD, or without RBAC to
// list it, still routes the Gateway's own listeners.
func attachListenerSets(ctx context.Context, c client.Client, gw *gatewayv1.Gateway) {
	if c == nil || gw.Spec.AllowedListeners == nil {
		return
	}

	list := &gatewayv1.ListenerSetList{}
	if err := c.List(ctx, list); err != nil {
		return
	}

	attached := caddy.FilterListenerSets(list.Items, gw, nil)
	gw.Spec.Listeners = append(gw.Spec.Listeners, caddy.ListenerSetListeners(gw, attached)...)
}
