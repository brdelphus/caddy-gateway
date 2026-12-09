// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"context"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/log"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

// staleGatewayClasses returns the GatewayClasses owned by this controller whose
// status reports a feature list that differs from the one this build
// implements.
//
// `supportedFeatures()` is baked into the binary, so shipping a new image
// changes the status that *should* be on every GatewayClass while the
// GatewayClass itself does not change. The controller only watches
// GatewayClasses, so nothing reconciles and the class keeps advertising the
// features of the previous build — a new feature is invisible until something
// unrelated touches the object.
func staleGatewayClasses(ctx context.Context, c client.Reader) ([]gatewayv1.GatewayClass, error) {
	list := &gatewayv1.GatewayClassList{}
	if err := c.List(ctx, list); err != nil {
		return nil, err
	}

	want := supportedFeatures()
	var stale []gatewayv1.GatewayClass
	for _, gwc := range list.Items {
		if !gateway.MatchesControllerName(gwc.Spec.ControllerName) {
			continue
		}
		if !sameFeatures(gwc.Status.SupportedFeatures, want) {
			stale = append(stale, gwc)
		}
	}

	return stale, nil
}

// sameFeatures reports whether two feature lists advertise the same features in
// the same order.
func sameFeatures(a, b []gatewayv1.SupportedFeature) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name {
			return false
		}
	}

	return true
}

// enqueueStaleGatewayClasses pushes every GatewayClass whose status is out of
// date into the work queue once the cache is warm, so a restarted (or upgraded)
// controller refreshes what it advertises without waiting for an unrelated
// event.
func (r *GatewayClassReconciler) enqueueStaleGatewayClasses(mgr ctrl.Manager, out chan<- event.GenericEvent) {
	ctx := context.Background()
	log := log.Log.WithName("gatewayclass-refresh")

	if !mgr.GetCache().WaitForCacheSync(ctx) {
		return
	}

	stale, err := staleGatewayClasses(ctx, mgr.GetClient())
	if err != nil {
		log.Error(err, "Failed to list GatewayClasses for a status refresh")
		return
	}
	if len(stale) == 0 {
		return
	}

	log.Info("Refreshing GatewayClass status for the running build", "count", len(stale))
	for i := range stale {
		out <- event.GenericEvent{Object: &stale[i]}
	}
}
