// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/rewrite"
)

func prefixPtr[T any](v T) *T { return &v }

// prefixTestInput builds a single-listener Gateway with one HTTPRoute attached.
func prefixTestInput(host string, rule gatewayv1.HTTPRouteRule) *Input {
	gw := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "caddy", Namespace: "caddy-system"},
		Spec: gatewayv1.GatewaySpec{
			Listeners: []gatewayv1.Listener{{
				Name:     "http",
				Port:     80,
				Protocol: gatewayv1.HTTPProtocolType,
			}},
		},
	}

	route := gatewayv1.HTTPRoute{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
		Spec: gatewayv1.HTTPRouteSpec{
			Hostnames: []gatewayv1.Hostname{gatewayv1.Hostname(host)},
			Rules:     []gatewayv1.HTTPRouteRule{rule},
		},
		Status: gatewayv1.HTTPRouteStatus{
			RouteStatus: gatewayv1.RouteStatus{
				Parents: []gatewayv1.RouteParentStatus{{
					ParentRef: gatewayv1.ParentReference{
						Name:        "caddy",
						Namespace:   prefixPtr(gatewayv1.Namespace("caddy-system")),
						SectionName: prefixPtr(gatewayv1.SectionName("http")),
					},
					ControllerName: gateway.ControllerName,
				}},
			},
		},
	}

	return &Input{
		Gateway:    gw,
		HTTPRoutes: []gatewayv1.HTTPRoute{route},
	}
}

// serverRoutes renders the HTTP server for the Gateway's first listener as JSON
// so tests can assert on the generated config without depending on Go types.
func serverRoutes(t *testing.T, i *Input) string {
	t.Helper()

	s, err := i.getHTTPServer(&caddyhttp.Server{}, i.Gateway.Spec.Listeners[0])
	if err != nil {
		t.Fatalf("getHTTPServer: %v", err)
	}
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(out)
}

func TestGetHTTPServerRewritesArbitraryPathPrefix(t *testing.T) {
	i := prefixTestInput("rewrite.delphus.org", gatewayv1.HTTPRouteRule{
		Matches: []gatewayv1.HTTPRouteMatch{{
			Path: &gatewayv1.HTTPPathMatch{
				Type:  prefixPtr(gatewayv1.PathMatchPathPrefix),
				Value: prefixPtr("/old"),
			},
		}},
		Filters: []gatewayv1.HTTPRouteFilter{{
			Type: gatewayv1.HTTPRouteFilterURLRewrite,
			URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
				Path: &gatewayv1.HTTPPathModifier{
					Type:               gatewayv1.PrefixMatchHTTPPathModifier,
					ReplacePrefixMatch: prefixPtr("/new"),
				},
			},
		}},
		BackendRefs: []gatewayv1.HTTPBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: "app",
					Port: prefixPtr(gatewayv1.PortNumber(8080)),
				},
			},
		}},
	})

	out := serverRoutes(t, i)

	// The matched prefix is stripped first...
	if !strings.Contains(out, `"strip_path_prefix":"/old"`) {
		t.Fatalf("expected the matched prefix to be stripped, got:\n%s", out)
	}
	// ...then the replacement is prepended to what is left.
	if !strings.Contains(out, `"uri":"/new{http.request.uri}"`) {
		t.Fatalf("expected the replacement to be prepended, got:\n%s", out)
	}
}

func TestGetHTTPServerRewritesPrefixFromCatchAllMatch(t *testing.T) {
	i := prefixTestInput("rewrite-root.delphus.org", gatewayv1.HTTPRouteRule{
		Matches: []gatewayv1.HTTPRouteMatch{{
			Path: &gatewayv1.HTTPPathMatch{
				Type:  prefixPtr(gatewayv1.PathMatchPathPrefix),
				Value: prefixPtr("/"),
			},
		}},
		Filters: []gatewayv1.HTTPRouteFilter{{
			Type: gatewayv1.HTTPRouteFilterURLRewrite,
			URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
				Path: &gatewayv1.HTTPPathModifier{
					Type:               gatewayv1.PrefixMatchHTTPPathModifier,
					ReplacePrefixMatch: prefixPtr("/api"),
				},
			},
		}},
		BackendRefs: []gatewayv1.HTTPBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: "app",
					Port: prefixPtr(gatewayv1.PortNumber(8080)),
				},
			},
		}},
	})

	out := serverRoutes(t, i)

	// There is no prefix to strip, so a single rewrite prepends the replacement.
	if strings.Contains(out, "strip_path_prefix") {
		t.Fatalf("expected no prefix strip for a catch-all match, got:\n%s", out)
	}
	if !strings.Contains(out, `"uri":"/api{http.request.uri}"`) {
		t.Fatalf("expected the replacement to be prepended, got:\n%s", out)
	}
}

func TestGetHTTPServerRedirectsReplacingPathPrefix(t *testing.T) {
	i := prefixTestInput("redirect.delphus.org", gatewayv1.HTTPRouteRule{
		Matches: []gatewayv1.HTTPRouteMatch{{
			Path: &gatewayv1.HTTPPathMatch{
				Type:  prefixPtr(gatewayv1.PathMatchPathPrefix),
				Value: prefixPtr("/old"),
			},
		}},
		Filters: []gatewayv1.HTTPRouteFilter{{
			Type: gatewayv1.HTTPRouteFilterRequestRedirect,
			RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{
				StatusCode: prefixPtr(301),
				Path: &gatewayv1.HTTPPathModifier{
					Type:               gatewayv1.PrefixMatchHTTPPathModifier,
					ReplacePrefixMatch: prefixPtr("/new"),
				},
			},
		}},
	})

	out := serverRoutes(t, i)

	// The Location must keep the rest of the path, which means the request
	// path is stripped before the response is written.
	if !strings.Contains(out, `"strip_path_prefix":"/old"`) {
		t.Fatalf("expected the matched prefix to be stripped, got:\n%s", out)
	}
	if !strings.Contains(out, "/new{http.request.uri}") {
		t.Fatalf("expected the Location to carry the replacement and the rest of the path, got:\n%s", out)
	}
	if !strings.Contains(out, `"status_code":"301"`) && !strings.Contains(out, `"status_code":301`) {
		t.Fatalf("expected the requested status code, got:\n%s", out)
	}
}

// TestPrefixRewriteHandlersChain documents the shape used to replace a path
// prefix: a strip followed by a prepend, in that order, in one chain.
func TestMatchedPathPrefix(t *testing.T) {
	cases := []struct {
		name   string
		path   caddyhttp.MatchPath
		expect string
	}{
		{name: "prefix", path: caddyhttp.MatchPath{"/old*"}, expect: "/old"},
		{name: "root prefix", path: caddyhttp.MatchPath{"/*"}, expect: "/"},
		{name: "exact", path: caddyhttp.MatchPath{"/old"}, expect: ""},
		{name: "no path match", path: nil, expect: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := matchedPathPrefix(&caddyhttp.Match{Path: tc.path})
			if got != tc.expect {
				t.Fatalf("matchedPathPrefix(%v) = %q, want %q", tc.path, got, tc.expect)
			}
		})
	}

	if got := matchedPathPrefix(nil); got != "" {
		t.Fatalf("matchedPathPrefix(nil) = %q, want an empty string", got)
	}
}

var _ = rewrite.Rewrite{}
