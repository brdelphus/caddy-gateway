// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"

	gateway "github.com/butlergroup/caddy-gateway/internal"
)

const (
	tlsTestCert = "-----BEGIN CERTIFICATE-----\nZm9v\n-----END CERTIFICATE-----\n"
	tlsTestKey  = "-----BEGIN PRIVATE KEY-----\nYmFy\n-----END PRIVATE KEY-----\n"
)

func tlsMode(mode gatewayv1.TLSModeType) *gatewayv1.TLSModeType { return &mode }

func tlsSecret() *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "lab-cert", Namespace: "caddy-system"},
		Data: map[string][]byte{
			"tls.crt": []byte(tlsTestCert),
			"tls.key": []byte(tlsTestKey),
		},
	}
}

func tlsListener(name string, port gatewayv1.PortNumber, hostname string, mode *gatewayv1.TLSModeType) gatewayv1.Listener {
	l := gatewayv1.Listener{
		Name:     gatewayv1.SectionName(name),
		Port:     port,
		Protocol: gatewayv1.TLSProtocolType,
	}
	if hostname != "" {
		h := gatewayv1.Hostname(hostname)
		l.Hostname = &h
	}
	if mode != nil {
		l.TLS = &gatewayv1.ListenerTLSConfig{
			Mode: mode,
			CertificateRefs: []gatewayv1.SecretObjectReference{{
				Name: "lab-cert",
			}},
		}
	}
	return l
}

func tlsRoute(namespace, listenerName, hostname, backend string) gatewayv1alpha2.TLSRoute {
	section := gatewayv1.SectionName(listenerName)
	return gatewayv1alpha2.TLSRoute{
		ObjectMeta: metav1.ObjectMeta{Name: "tls-" + listenerName, Namespace: namespace},
		Spec: gatewayv1alpha2.TLSRouteSpec{
			CommonRouteSpec: gatewayv1.CommonRouteSpec{
				ParentRefs: []gatewayv1.ParentReference{{
					Name:        "caddy",
					Namespace:   tlsPtrNamespace("caddy-system"),
					SectionName: &section,
				}},
			},
			Hostnames: []gatewayv1.Hostname{gatewayv1.Hostname(hostname)},
			Rules: []gatewayv1alpha2.TLSRouteRule{{
				BackendRefs: []gatewayv1.BackendRef{{
					BackendObjectReference: gatewayv1.BackendObjectReference{
						Name: gatewayv1.ObjectName(backend),
						Port: tlsPtrPort(80),
					},
				}},
			}},
		},
	}
}

func tlsPtrNamespace(ns string) *gatewayv1.Namespace {
	v := gatewayv1.Namespace(ns)
	return &v
}

func tlsPtrPort(p gatewayv1.PortNumber) *gatewayv1.PortNumber { return &p }

func tlsTestInput(t *testing.T, listeners []gatewayv1.Listener, routes []gatewayv1alpha2.TLSRoute) *Input {
	t.Helper()

	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	for i := range routes {
		routes[i].Status.Parents = []gatewayv1.RouteParentStatus{{
			ParentRef:      routes[i].Spec.ParentRefs[0],
			ControllerName: gateway.ControllerName,
		}}
	}

	return &Input{
		Gateway: &gatewayv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
			Spec:       gatewayv1.GatewaySpec{Listeners: listeners},
		},
		TLSRoutes: routes,
		Services: []corev1.Service{{
			ObjectMeta: metav1.ObjectMeta{Name: "tls-backend", Namespace: "caddy-system"},
			Spec: corev1.ServiceSpec{
				ClusterIP: "10.43.0.20",
				Ports:     []corev1.ServicePort{{Port: 80}},
			},
		}},
		Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(tlsSecret()).Build(),
	}
}

// TestTLSListenerTerminateLoadsTheListenerCertificate pins the bug: a TLS
// listener in Terminate mode programmed a TLS handler with no connection policy
// and no certificate, so the handshake died with "no certificate available".
func TestTLSListenerTerminateLoadsTheListenerCertificate(t *testing.T) {
	input := tlsTestInput(t,
		[]gatewayv1.Listener{tlsListener("terminate", 8444, "term.delphus.org", tlsMode(gatewayv1.TLSModeTerminate))},
		[]gatewayv1alpha2.TLSRoute{tlsRoute("caddy-system", "terminate", "term.delphus.org", "tls-backend")},
	)

	b, err := input.Config()
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	out := string(b)

	if !strings.Contains(out, `"handler":"tls"`) {
		t.Fatalf("the listener must terminate TLS: %s", out)
	}
	if !strings.Contains(out, `"connection_policies":[{"match":{"sni":["term.delphus.org"]}}]`) {
		t.Fatalf("the connection policy must narrow the handshake to the listener hostname: %s", out)
	}
	if !strings.Contains(out, `"load_pem":[{"certificate":"`) {
		t.Fatalf("the listener certificate must be loaded: %s", out)
	}
	if !strings.Contains(out, `"listen":["tcp/:8444"]`) {
		t.Fatalf("the listener must be programmed on its port: %s", out)
	}
}

// TestTLSListenerPassthroughLeavesTheHandshakeAlone keeps Passthrough working:
// no TLS handler, no certificate, the encrypted stream goes straight through.
func TestTLSListenerPassthroughLeavesTheHandshakeAlone(t *testing.T) {
	input := tlsTestInput(t,
		[]gatewayv1.Listener{tlsListener("passthrough", 8443, "pass.delphus.org", tlsMode(gatewayv1.TLSModePassthrough))},
		[]gatewayv1alpha2.TLSRoute{tlsRoute("caddy-system", "passthrough", "pass.delphus.org", "tls-backend")},
	)

	b, err := input.Config()
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	out := string(b)

	if strings.Contains(out, `"handler":"tls"`) {
		t.Fatalf("a passthrough listener must not terminate TLS: %s", out)
	}
	if strings.Contains(out, `"load_pem"`) {
		t.Fatalf("a passthrough listener must not load certificates: %s", out)
	}
}

// TestMixedTLSListenersShareThePort covers TLSRouteModeMixed: Terminate and
// Passthrough on the same port is one layer 4 server, and the terminating route
// has to come first so the SNI match is not shadowed by the passthrough route.
func TestMixedTLSListenersShareThePort(t *testing.T) {
	input := tlsTestInput(t,
		[]gatewayv1.Listener{
			tlsListener("pass", 8445, "pass.delphus.org", tlsMode(gatewayv1.TLSModePassthrough)),
			tlsListener("term", 8445, "term.delphus.org", tlsMode(gatewayv1.TLSModeTerminate)),
		},
		[]gatewayv1alpha2.TLSRoute{
			tlsRoute("caddy-system", "pass", "pass.delphus.org", "tls-backend"),
			tlsRoute("caddy-system", "term", "term.delphus.org", "tls-backend"),
		},
	)

	b, err := input.Config()
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	out := string(b)

	if strings.Count(out, `"listen":["tcp/:8445"]`) != 1 {
		t.Fatalf("both listeners must share one layer 4 server: %s", out)
	}
	term := strings.Index(out, `"sni":["term.delphus.org"]`)
	pass := strings.Index(out, `"sni":["pass.delphus.org"]`)
	if term < 0 || pass < 0 {
		t.Fatalf("both routes must be programmed: %s", out)
	}
	if term > pass {
		t.Fatalf("the terminating route must come first, got term at %d and pass at %d", term, pass)
	}
}
