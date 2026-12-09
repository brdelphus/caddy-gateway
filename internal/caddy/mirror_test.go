// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func mirrorTestService(name, clusterIP string, port int32) corev1.Service {
	return corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: corev1.ServiceSpec{
			ClusterIP: clusterIP,
			Ports:     []corev1.ServicePort{{Port: port}},
		},
	}
}

func mirrorTestRule(mirrorPort int32) gatewayv1.HTTPRouteRule {
	return gatewayv1.HTTPRouteRule{
		BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app", nil)},
		Filters: []gatewayv1.HTTPRouteFilter{{
			Type: gatewayv1.HTTPRouteFilterRequestMirror,
			RequestMirror: &gatewayv1.HTTPRequestMirrorFilter{
				BackendRef: gatewayv1.BackendObjectReference{
					Name: "espelho",
					Port: prefixPtr(gatewayv1.PortNumber(mirrorPort)),
				},
			},
		}},
	}
}

// TestRequestMirrorIsProgrammedBeforeTheProxy is the point of the filter: the
// mirrored request has to be fired before the request is answered, and it goes
// to the Service address of the mirror BackendRef.
func TestRequestMirrorIsProgrammedBeforeTheProxy(t *testing.T) {
	i := lbTestInput(
		mirrorTestRule(9090),
		lbTestService("app", "10.43.0.10", nil),
		mirrorTestService("espelho", "10.43.0.99", 9090),
	)

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"handler":"request_mirror"`) {
		t.Fatalf("expected a request_mirror handler, got:\n%s", out)
	}
	if !strings.Contains(out, `"upstream":"10.43.0.99:9090"`) {
		t.Fatalf("expected the mirror to dial the mirrored Service, got:\n%s", out)
	}
	mirrorAt := strings.Index(out, `"handler":"request_mirror"`)
	proxyAt := strings.Index(out, `"handler":"reverse_proxy"`)
	if mirrorAt < 0 || proxyAt < 0 {
		t.Fatalf("expected both handlers, got:\n%s", out)
	}
	if mirrorAt > proxyAt {
		t.Fatalf("the mirror must be programmed before the proxy:\n%s", out)
	}
}

// TestRequestMirrorNeedsAResolvableBackend pins the drop path: a mirror that
// points at a Service that does not exist must not be programmed at all,
// instead of dialing an empty address.
func TestRequestMirrorNeedsAResolvableBackend(t *testing.T) {
	i := lbTestInput(
		mirrorTestRule(9090),
		lbTestService("app", "10.43.0.10", nil),
	)

	out := serverRoutes(t, i)

	if strings.Contains(out, `"handler":"request_mirror"`) {
		t.Fatalf("a mirror to a missing Service must not be programmed:\n%s", out)
	}
}
