// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
)

func tlsListener(hostname *gatewayv1.Hostname) gatewayv1.Listener {
	mode := gatewayv1.TLSModeTerminate
	return gatewayv1.Listener{
		Name:     "https",
		Port:     443,
		Protocol: gatewayv1.HTTPSProtocolType,
		Hostname: hostname,
		TLS: &gatewayv1.ListenerTLSConfig{
			Mode: &mode,
		},
	}
}

func TestGetHTTPServerTLSConnectionPolicy(t *testing.T) {
	hostname := gatewayv1.Hostname("gw.example.com")

	tests := []struct {
		name         string
		listener     gatewayv1.Listener
		wantPolicies int
		wantSNIMatch bool
	}{
		{
			name:         "tls listener with hostname matches on sni",
			listener:     tlsListener(&hostname),
			wantPolicies: 1,
			wantSNIMatch: true,
		},
		{
			// Regression: a listener without a hostname used to get no
			// connection policy at all, so Caddy had the certificate loaded but
			// no policy to serve it with and every handshake failed.
			name:         "tls listener without hostname still gets a policy",
			listener:     tlsListener(nil),
			wantPolicies: 1,
			wantSNIMatch: false,
		},
		{
			name: "plain http listener gets no policy",
			listener: gatewayv1.Listener{
				Name:     "http",
				Port:     80,
				Protocol: gatewayv1.HTTPProtocolType,
			},
			wantPolicies: 0,
			wantSNIMatch: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			i := &Input{}
			server, err := i.getHTTPServer(&caddyhttp.Server{}, tt.listener)
			if err != nil {
				t.Fatalf("getHTTPServer: %v", err)
			}
			if len(server.TLSConnPolicies) != tt.wantPolicies {
				t.Fatalf("got %d TLS connection policies, want %d", len(server.TLSConnPolicies), tt.wantPolicies)
			}
			if tt.wantPolicies == 0 {
				return
			}
			_, hasSNI := server.TLSConnPolicies[0].Matchers["sni"]
			if hasSNI != tt.wantSNIMatch {
				t.Errorf("sni matcher present = %v, want %v", hasSNI, tt.wantSNIMatch)
			}
		})
	}
}
