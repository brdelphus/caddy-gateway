// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
)

func tlsListenerWithSecret(hostname gatewayv1.Hostname, secretName string) gatewayv1.Listener {
	mode := gatewayv1.TLSModeTerminate
	return gatewayv1.Listener{
		Name:     "https",
		Port:     443,
		Protocol: gatewayv1.HTTPSProtocolType,
		Hostname: &hostname,
		TLS: &gatewayv1.ListenerTLSConfig{
			Mode: &mode,
			CertificateRefs: []gatewayv1.SecretObjectReference{
				{Name: gatewayv1.ObjectName(secretName)},
			},
		},
	}
}

// TestGetHTTPServerMissingCertificateSecret covers the case where a listener
// references a Secret that does not exist yet, which is what an ACME bootstrap
// looks like: the certificate is only issued after the solver route is
// programmed, but the config carrying that route could not be generated while
// the missing Secret aborted the whole config.
func TestGetHTTPServerMissingCertificateSecret(t *testing.T) {
	hostname := gatewayv1.Hostname("gw.example.com")

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "tls", Namespace: "default"},
		Data: map[string][]byte{
			"tls.crt": []byte("cert"),
			"tls.key": []byte("key"),
		},
	}

	tests := []struct {
		name       string
		secretName string
		objects    []runtime.Object
		wantPems   int
	}{
		{
			name:       "missing secret no longer aborts generation",
			secretName: "missing",
			objects:    []runtime.Object{secret},
			wantPems:   0,
		},
		{
			name:       "existing secret is loaded",
			secretName: "tls",
			objects:    []runtime.Object{secret},
			wantPems:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := corev1.AddToScheme(scheme); err != nil {
				t.Fatalf("add corev1 to scheme: %v", err)
			}
			i := &Input{
				Gateway: &gatewayv1.Gateway{
					ObjectMeta: metav1.ObjectMeta{Name: "gw", Namespace: "default"},
				},
				Client: fake.NewClientBuilder().
					WithScheme(scheme).
					WithRuntimeObjects(tt.objects...).
					Build(),
			}

			server, err := i.getHTTPServer(&caddyhttp.Server{}, tlsListenerWithSecret(hostname, tt.secretName))
			if err != nil {
				t.Fatalf("getHTTPServer returned an error, want the config to keep being generated: %v", err)
			}
			if server == nil {
				t.Fatal("getHTTPServer returned a nil server")
			}
			if len(i.loadPems) != tt.wantPems {
				t.Errorf("got %d loaded PEM pairs, want %d", len(i.loadPems), tt.wantPems)
			}
			if len(server.TLSConnPolicies) != 1 {
				t.Errorf("got %d TLS connection policies, want 1", len(server.TLSConnPolicies))
			}
		})
	}
}
