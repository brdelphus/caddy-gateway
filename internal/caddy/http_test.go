// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
)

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

// TestGetHTTPServerPrefixRewriteToRootKeepsOneSlash is the regression for the
// 301: replacing the prefix with "/" built "/" + "/coisa" = "//coisa", and
// Caddy answers a double slash with a canonical-path redirect instead of
// routing the request, so a valid rewrite became a redirect to a rewritten URL.
func TestGetHTTPServerPrefixRewriteToRootKeepsOneSlash(t *testing.T) {
	i := prefixTestInput("root-rewrite.delphus.org", gatewayv1.HTTPRouteRule{
		Matches: []gatewayv1.HTTPRouteMatch{{
			Path: &gatewayv1.HTTPPathMatch{
				Type:  prefixPtr(gatewayv1.PathMatchPathPrefix),
				Value: prefixPtr("/api"),
			},
		}},
		Filters: []gatewayv1.HTTPRouteFilter{{
			Type: gatewayv1.HTTPRouteFilterURLRewrite,
			URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
				Path: &gatewayv1.HTTPPathModifier{
					Type:               gatewayv1.PrefixMatchHTTPPathModifier,
					ReplacePrefixMatch: prefixPtr("/"),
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

	if !strings.Contains(out, `"strip_path_prefix":"/api"`) {
		t.Fatalf("expected the matched prefix to be stripped, got:\n%s", out)
	}
	if strings.Contains(out, `"uri":"/{http.request.uri}"`) {
		t.Fatalf("a replacement of \"/\" must not prepend another slash, got:\n%s", out)
	}
	if !strings.Contains(out, `"uri":"{http.request.uri}"`) {
		t.Fatalf("expected the stripped path to be kept as it is, got:\n%s", out)
	}
}

// TestGetHTTPServerCatchAllRewriteToRootKeepsOneSlash is the same bug on the
// catch-all branch, where there is no prefix to strip.
func TestGetHTTPServerCatchAllRewriteToRootKeepsOneSlash(t *testing.T) {
	i := prefixTestInput("root-catchall.delphus.org", gatewayv1.HTTPRouteRule{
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
					ReplacePrefixMatch: prefixPtr("/"),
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

	if strings.Contains(out, `"uri":"/{http.request.uri}"`) {
		t.Fatalf("a replacement of \"/\" must not prepend another slash, got:\n%s", out)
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

func TestGetHTTPServerInheritsListenerHostname(t *testing.T) {
	// A route without hostnames on a listener with a hostname must only answer
	// for the listener hostname.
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
	i.Gateway.Spec.Listeners[0].Hostname = prefixPtr(gatewayv1.Hostname("api.delphus.org"))

	out := serverRoutes(t, i)

	if !strings.Contains(out, `"host":["api.delphus.org"]`) {
		t.Fatalf("expected the listener hostname to be programmed, got:\n%s", out)
	}
}

func TestGetHTTPServerNarrowsRouteToWildcardListener(t *testing.T) {
	// A wildcard listener serves its namespace: foo.delphus.org is inside,
	// app.other.org is not and must not be programmed at all.
	i := prefixTestInput("foo.delphus.org", gatewayv1.HTTPRouteRule{
		BackendRefs: []gatewayv1.HTTPBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: "app",
					Port: prefixPtr(gatewayv1.PortNumber(8080)),
				},
			},
		}},
	})
	i.Gateway.Spec.Listeners[0].Hostname = prefixPtr(gatewayv1.Hostname("*.delphus.org"))

	out := serverRoutes(t, i)
	if !strings.Contains(out, `"host":["foo.delphus.org"]`) {
		t.Fatalf("expected the route hostname inside the wildcard, got:\n%s", out)
	}

	// Same listener, route hostname outside the wildcard -> no route at all.
	j := prefixTestInput("app.other.org", gatewayv1.HTTPRouteRule{
		BackendRefs: []gatewayv1.HTTPBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: "app",
					Port: prefixPtr(gatewayv1.PortNumber(8080)),
				},
			},
		}},
	})
	j.Gateway.Spec.Listeners[0].Hostname = prefixPtr(gatewayv1.Hostname("*.delphus.org"))

	out = serverRoutes(t, j)
	if strings.Contains(out, "app.other.org") || strings.Contains(out, "reverse_proxy") {
		t.Fatalf("expected the route to be skipped, got:\n%s", out)
	}
}

func TestGetHTTPServerCatchAllListenerKeepsRouteHostname(t *testing.T) {
	i := prefixTestInput("any.delphus.org", gatewayv1.HTTPRouteRule{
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

	// No listener hostname: the route hostname is used as-is, not "*".
	if !strings.Contains(out, `"host":["any.delphus.org"]`) {
		t.Fatalf("expected the route hostname, got:\n%s", out)
	}
}
