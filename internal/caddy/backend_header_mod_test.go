// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

type proxyHandler struct {
	Handler   string `json:"handler"`
	Upstreams []struct {
		Dial string `json:"dial"`
	} `json:"upstreams"`
	Headers *struct {
		Request struct {
			Set    map[string][]string `json:"set"`
			Add    map[string][]string `json:"add"`
			Delete []string            `json:"delete"`
		} `json:"request"`
	} `json:"headers"`
}

// proxyHandlers returns every reverse_proxy found in the rendered server.
func proxyHandlers(t *testing.T, out string) []proxyHandler {
	t.Helper()

	var server struct {
		Routes []struct {
			Handle []json.RawMessage `json:"handle"`
		} `json:"routes"`
	}
	if err := json.Unmarshal([]byte(out), &server); err != nil {
		t.Fatalf("unmarshal server: %v (%s)", err, out)
	}

	var found []proxyHandler
	for _, route := range server.Routes {
		for _, raw := range route.Handle {
			var probe struct {
				Handler string `json:"handler"`
			}
			if err := json.Unmarshal(raw, &probe); err != nil {
				continue
			}
			if probe.Handler != "reverse_proxy" {
				continue
			}
			var h proxyHandler
			if err := json.Unmarshal(raw, &h); err != nil {
				t.Fatalf("unmarshal handler: %v", err)
			}
			found = append(found, h)
		}
	}
	return found
}

func backendRefWithSet(name, header, value string) gatewayv1.HTTPBackendRef {
	ref := lbBackendRef(name, nil)
	ref.Filters = []gatewayv1.HTTPRouteFilter{{
		Type: gatewayv1.HTTPRouteFilterRequestHeaderModifier,
		RequestHeaderModifier: &gatewayv1.HTTPHeaderFilter{
			Set: []gatewayv1.HTTPHeader{{Name: gatewayv1.HTTPHeaderName(header), Value: value}},
		},
	}}
	return ref
}

// TestGetHTTPServerAppliesPerBackendRequestHeaders covers
// HTTPRouteBackendRequestHeaderModification: a filter on one backendRef must not
// reach the others, which means separate reverse_proxy handlers.
func TestGetHTTPServerAppliesPerBackendRequestHeaders(t *testing.T) {
	input := lbTestInput(
		gatewayv1.HTTPRouteRule{
			BackendRefs: []gatewayv1.HTTPBackendRef{
				backendRefWithSet("app-a", "X-Backend", "a"),
				lbBackendRef("app-b", nil),
			},
		},
		lbTestService("app-a", "10.43.0.10", nil),
		lbTestService("app-b", "10.43.0.11", nil),
	)

	out := serverRoutes(t, input)
	// Caddy rejects the whole config if the embedded headers block carries its
	// "handler" key, so this has to stay out of the rendered JSON.
	if strings.Contains(out, `\"handler\":\"headers\"`) {
		t.Fatalf("the headers block embedded in reverse_proxy must not set handler: %s", out)
	}

	handlers := proxyHandlers(t, out)
	if len(handlers) != 2 {
		t.Fatalf("expected one handler per backend, got %d", len(handlers))
	}

	for _, h := range handlers {
		if len(h.Upstreams) != 1 {
			t.Fatalf("each handler should carry a single upstream, got %d", len(h.Upstreams))
		}
		dial := h.Upstreams[0].Dial
		if dial == "10.43.0.10:8080" {
			if h.Headers == nil || h.Headers.Request.Set["X-Backend"][0] != "a" {
				t.Fatalf("app-a should receive X-Backend=a, got %+v", h.Headers)
			}
			continue
		}
		if h.Headers != nil && len(h.Headers.Request.Set) > 0 {
			t.Fatalf("app-b must not receive app-a's headers, got %+v", h.Headers.Request.Set)
		}
	}
}

// TestGetHTTPServerKeepsThePoolForIdenticalBackendHeaders is the other half of
// the contract: backends asking for the same headers still share one pool, so
// weights and selection keep working.
func TestGetHTTPServerKeepsThePoolForIdenticalBackendHeaders(t *testing.T) {
	input := lbTestInput(
		gatewayv1.HTTPRouteRule{
			BackendRefs: []gatewayv1.HTTPBackendRef{
				backendRefWithSet("app-a", "X-Backend", "a"),
				backendRefWithSet("app-b", "X-Backend", "a"),
			},
		},
		lbTestService("app-a", "10.43.0.10", nil),
		lbTestService("app-b", "10.43.0.11", nil),
	)

	handlers := proxyHandlers(t, serverRoutes(t, input))
	if len(handlers) != 1 {
		t.Fatalf("identical headers should share one pool, got %d handlers", len(handlers))
	}
	if len(handlers[0].Upstreams) != 2 {
		t.Fatalf("the shared pool should keep both upstreams, got %d", len(handlers[0].Upstreams))
	}
}
