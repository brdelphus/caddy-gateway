// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func frontendMTLSInput(t *testing.T, mode gatewayv1.FrontendValidationModeType) *Input {
	t.Helper()

	input := prefixTestInput("mtls.delphus.org", gatewayv1.HTTPRouteRule{})
	listener := &input.Gateway.Spec.Listeners[0]
	listener.Protocol = gatewayv1.HTTPSProtocolType
	listener.TLS = &gatewayv1.ListenerTLSConfig{Mode: ptr(gatewayv1.TLSModeTerminate)}
	input.Gateway.Spec.TLS = &gatewayv1.GatewayTLSConfig{
		Frontend: &gatewayv1.FrontendTLSConfig{
			Default: gatewayv1.TLSConfig{
				Validation: &gatewayv1.FrontendTLSValidation{
					CACertificateRefs: []gatewayv1.ObjectReference{{
						Group: "",
						Kind:  "ConfigMap",
						Name:  "client-ca",
					}},
					Mode: mode,
				},
			},
		},
	}

	s := runtime.NewScheme()
	if err := scheme.AddToScheme(s); err != nil {
		t.Fatalf("scheme: %v", err)
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "client-ca", Namespace: "caddy-system"},
		Data:       map[string]string{"ca.crt": testCAPEM},
	}
	input.Client = fake.NewClientBuilder().WithScheme(s).WithObjects(cm).Build()

	return input
}

// TestGetHTTPServerProgramsFrontendClientAuthentication covers
// listener.tls.frontend: the listener asks for a client certificate and verifies
// it against the configured CA.
func TestGetHTTPServerProgramsFrontendClientAuthentication(t *testing.T) {
	out := serverRoutes(t, frontendMTLSInput(t, gatewayv1.AllowValidOnly))

	if !strings.Contains(out, `"client_authentication"`) {
		t.Fatalf("the listener should ask for a client certificate: %s", out)
	}
	if !strings.Contains(out, `"mode":"require_and_verify"`) {
		t.Fatalf("AllowValidOnly means the certificate has to verify: %s", out)
	}
	if !strings.Contains(out, `"trusted_ca_certs"`) {
		t.Fatalf("the referenced CA should be the trust anchor: %s", out)
	}
}

// TestGetHTTPServerAllowsInsecureFallback pins the downgraded mode: the
// certificate is requested but the connection is not refused without it.
func TestGetHTTPServerAllowsInsecureFallback(t *testing.T) {
	out := serverRoutes(t, frontendMTLSInput(t, gatewayv1.AllowInsecureFallback))

	if !strings.Contains(out, `"mode":"request"`) {
		t.Fatalf("AllowInsecureFallback should not refuse the connection: %s", out)
	}
	if strings.Contains(out, `"mode":"require_and_verify"`) {
		t.Fatalf("AllowInsecureFallback was programmed as a hard requirement: %s", out)
	}
}
