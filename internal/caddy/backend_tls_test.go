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
	gatewayv1alpha3 "sigs.k8s.io/gateway-api/apis/v1alpha3"
)

// Only the PEM framing matters here: the CA bytes are re-encoded as base64 DER
// and handed to Caddy, which parses them at load time.
const testCAPEM = `-----BEGIN CERTIFICATE-----
YWJj
-----END CERTIFICATE-----
`

func backendTLSTestInput(t *testing.T, policyNamespace string) *Input {
	t.Helper()

	input := lbTestInput(
		gatewayv1.HTTPRouteRule{
			BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
		},
		lbTestService("app-a", "10.43.0.10", nil),
	)

	s := runtime.NewScheme()
	if err := scheme.AddToScheme(s); err != nil {
		t.Fatalf("scheme: %v", err)
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "backend-ca", Namespace: policyNamespace},
		Data:       map[string]string{"ca.crt": testCAPEM},
	}
	input.Client = fake.NewClientBuilder().WithScheme(s).WithObjects(cm).Build()

	input.BackendTLSPolicies = []gatewayv1alpha3.BackendTLSPolicy{{
		ObjectMeta: metav1.ObjectMeta{Name: "app-a", Namespace: policyNamespace},
		Spec: gatewayv1.BackendTLSPolicySpec{
			TargetRefs: []gatewayv1.LocalPolicyTargetReferenceWithSectionName{{
				LocalPolicyTargetReference: gatewayv1.LocalPolicyTargetReference{
					Group: "",
					Kind:  "Service",
					Name:  "app-a",
				},
			}},
			Validation: gatewayv1.BackendTLSPolicyValidation{
				Hostname: "app-a.internal",
				CACertificateRefs: []gatewayv1.LocalObjectReference{{
					Group: "",
					Kind:  "ConfigMap",
					Name:  "backend-ca",
				}},
			},
		},
	}}

	return input
}

// TestGetHTTPServerProgramsBackendTLSPolicy covers the policy actually reaching
// the transport: hostname becomes the verification name, the referenced CA pool
// becomes the trust anchor.
func TestGetHTTPServerProgramsBackendTLSPolicy(t *testing.T) {
	out := serverRoutes(t, backendTLSTestInput(t, "default"))

	if !strings.Contains(out, `"server_name":"app-a.internal"`) {
		t.Fatalf("the policy hostname should be the verification name: %s", out)
	}
	if !strings.Contains(out, `"trusted_ca_certs"`) {
		t.Fatalf("the referenced CA should become the trust pool: %s", out)
	}
}

// TestGetHTTPServerIgnoresBackendTLSPolicyFromAnotherNamespace pins the lookup:
// a policy in another namespace does not describe this Service, even when the
// names match.
func TestGetHTTPServerIgnoresBackendTLSPolicyFromAnotherNamespace(t *testing.T) {
	out := serverRoutes(t, backendTLSTestInput(t, "other"))

	if strings.Contains(out, `"server_name":"app-a.internal"`) {
		t.Fatalf("a policy from another namespace must not apply: %s", out)
	}
}
