// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddytls"
)

func tlsOptions(kv map[string]string) map[gatewayv1.AnnotationKey]gatewayv1.AnnotationValue {
	out := make(map[gatewayv1.AnnotationKey]gatewayv1.AnnotationValue, len(kv))
	for k, v := range kv {
		out[gatewayv1.AnnotationKey(k)] = gatewayv1.AnnotationValue(v)
	}
	return out
}

func TestGetTLSConnectionPolicy(t *testing.T) {
	t.Run("no options", func(t *testing.T) {
		policy := &caddytls.ConnectionPolicy{}
		if err := applyTLSOptions(policy, nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if policy.ProtocolMin != "" || policy.ProtocolMax != "" || len(policy.ALPN) != 0 {
			t.Fatalf("expected an untouched policy, got %+v", policy)
		}
	})

	t.Run("versions, ciphers, curves, alpn", func(t *testing.T) {
		policy := &caddytls.ConnectionPolicy{}
		err := applyTLSOptions(policy, tlsOptions(map[string]string{
			OptionTLSMinVersion:   "1.2",
			OptionTLSMaxVersion:   "TLS1.3",
			OptionTLSCipherSuites: "TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256, TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384",
			OptionTLSCurves:       "X25519, secp256r1",
			OptionTLSALPN:         "h2, http/1.1",
			OptionTLSDefaultSNI:   "app.delphus.org",
		}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if policy.ProtocolMin != "tls1.2" || policy.ProtocolMax != "tls1.3" {
			t.Fatalf("unexpected versions: %q %q", policy.ProtocolMin, policy.ProtocolMax)
		}
		if len(policy.CipherSuites) != 2 || policy.CipherSuites[1] != "TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384" {
			t.Fatalf("unexpected cipher suites: %v", policy.CipherSuites)
		}
		if len(policy.Curves) != 2 || policy.Curves[0] != "X25519" {
			t.Fatalf("unexpected curves: %v", policy.Curves)
		}
		if len(policy.ALPN) != 2 || policy.ALPN[0] != "h2" {
			t.Fatalf("unexpected alpn: %v", policy.ALPN)
		}
		if policy.DefaultSNI != "app.delphus.org" {
			t.Fatalf("unexpected default sni: %q", policy.DefaultSNI)
		}
		if len(policy.Matchers) != 0 {
			t.Fatalf("expected no matchers so the policy applies to the whole listener, got %v", policy.Matchers)
		}
	})

	t.Run("unknown option is an error", func(t *testing.T) {
		err := applyTLSOptions(&caddytls.ConnectionPolicy{}, tlsOptions(map[string]string{
			"caddy.butlergroup.dev/tls-nao-existe": "1",
		}))
		if err == nil || !strings.Contains(err.Error(), "unsupported listener TLS option") {
			t.Fatalf("expected an unsupported option error, got %v", err)
		}
	})

	t.Run("invalid version is an error", func(t *testing.T) {
		err := applyTLSOptions(&caddytls.ConnectionPolicy{}, tlsOptions(map[string]string{
			OptionTLSMinVersion: "2.0",
		}))
		if err == nil || !strings.Contains(err.Error(), "unsupported TLS version") {
			t.Fatalf("expected an unsupported version error, got %v", err)
		}
	})

	t.Run("min above max is an error", func(t *testing.T) {
		err := applyTLSOptions(&caddytls.ConnectionPolicy{}, tlsOptions(map[string]string{
			OptionTLSMinVersion: "1.3",
			OptionTLSMaxVersion: "1.2",
		}))
		if err == nil || !strings.Contains(err.Error(), "above the maximum") {
			t.Fatalf("expected a min/max error, got %v", err)
		}
	})

	t.Run("empty value is an error", func(t *testing.T) {
		err := applyTLSOptions(&caddytls.ConnectionPolicy{}, tlsOptions(map[string]string{
			OptionTLSMinVersion: "  ",
		}))
		if err == nil || !strings.Contains(err.Error(), "is empty") {
			t.Fatalf("expected an empty option error, got %v", err)
		}
	})
}

// TestGetHTTPServerAppliesTLSOptions checks the options reach the server config
// for the listener.
func TestGetHTTPServerAppliesTLSOptions(t *testing.T) {
	i := prefixTestInput("tls.delphus.org", gatewayv1.HTTPRouteRule{
		BackendRefs: []gatewayv1.HTTPBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: "app",
					Port: prefixPtr(gatewayv1.PortNumber(8080)),
				},
			},
		}},
	})

	listener := i.Gateway.Spec.Listeners[0]
	listener.Protocol = gatewayv1.HTTPSProtocolType
	listener.Port = 443
	listener.TLS = &gatewayv1.ListenerTLSConfig{
		Options: tlsOptions(map[string]string{
			OptionTLSMinVersion: "1.2",
			OptionTLSALPN:       "h2",
		}),
	}

	s, err := i.getHTTPServer(&caddyhttp.Server{}, listener)
	if err != nil {
		t.Fatalf("getHTTPServer: %v", err)
	}
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	config := string(out)
	if !strings.Contains(config, `"protocol_min":"tls1.2"`) {
		t.Fatalf("expected the minimum TLS version, got:\n%s", config)
	}
	if !strings.Contains(config, `"alpn":["h2"]`) {
		t.Fatalf("expected the ALPN list, got:\n%s", config)
	}
}

// TestGetHTTPServerEnablesTLSWithoutHostname covers an HTTPS listener with no
// hostname: there is no SNI matcher to build, but the server still has to
// terminate TLS instead of serving cleartext on its port.
func TestGetHTTPServerEnablesTLSWithoutHostname(t *testing.T) {
	i := prefixTestInput("", gatewayv1.HTTPRouteRule{
		BackendRefs: []gatewayv1.HTTPBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: "app",
					Port: prefixPtr(gatewayv1.PortNumber(8080)),
				},
			},
		}},
	})

	listener := i.Gateway.Spec.Listeners[0]
	listener.Protocol = gatewayv1.HTTPSProtocolType
	listener.Port = 443
	listener.TLS = &gatewayv1.ListenerTLSConfig{Mode: prefixPtr(gatewayv1.TLSModeTerminate)}

	s, err := i.getHTTPServer(&caddyhttp.Server{}, listener)
	if err != nil {
		t.Fatalf("getHTTPServer: %v", err)
	}
	if len(s.TLSConnPolicies) == 0 {
		t.Fatal("expected a connection policy so Caddy terminates TLS on the listener")
	}
}
