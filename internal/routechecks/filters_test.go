// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"context"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func ptr[T any](v T) *T { return &v }

func filterTestRoute(filters ...gatewayv1.HTTPRouteFilter) *HTTPRouteInput {
	return &HTTPRouteInput{
		Ctx: context.Background(),
		HTTPRoute: &gatewayv1.HTTPRoute{
			ObjectMeta: metav1.ObjectMeta{Name: "rota", Namespace: "demo"},
			Spec: gatewayv1.HTTPRouteSpec{
				CommonRouteSpec: gatewayv1.CommonRouteSpec{
					ParentRefs: []gatewayv1.ParentReference{{
						Name:      "caddy",
						Namespace: ptr(gatewayv1.Namespace("caddy-system")),
					}},
				},
				Rules: []gatewayv1.HTTPRouteRule{{Filters: filters}},
			},
		},
	}
}

func acceptedCondition(t *testing.T, input *HTTPRouteInput) metav1.Condition {
	t.Helper()
	if len(input.HTTPRoute.Status.Parents) != 1 {
		t.Fatalf("expected one parent status, got %d", len(input.HTTPRoute.Status.Parents))
	}
	for _, c := range input.HTTPRoute.Status.Parents[0].Conditions {
		if c.Type == string(gatewayv1.RouteConditionAccepted) {
			return c
		}
	}
	t.Fatalf("no Accepted condition, got %+v", input.HTTPRoute.Status.Parents[0].Conditions)
	return metav1.Condition{}
}

func TestCheckUnsupportedFiltersSupported(t *testing.T) {
	cases := map[string]gatewayv1.HTTPRouteFilter{
		"request header modifier": {
			Type: gatewayv1.HTTPRouteFilterRequestHeaderModifier,
			RequestHeaderModifier: &gatewayv1.HTTPHeaderFilter{
				Set: []gatewayv1.HTTPHeader{{Name: "X-Test", Value: "1"}},
			},
		},
		"response header modifier": {
			Type:                   gatewayv1.HTTPRouteFilterResponseHeaderModifier,
			ResponseHeaderModifier: &gatewayv1.HTTPHeaderFilter{},
		},
		"url rewrite with full path replacement": {
			Type: gatewayv1.HTTPRouteFilterURLRewrite,
			URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
				Path: &gatewayv1.HTTPPathModifier{
					Type:            gatewayv1.FullPathHTTPPathModifier,
					ReplaceFullPath: ptr("/novo"),
				},
			},
		},
		"url rewrite stripping the prefix": {
			Type: gatewayv1.HTTPRouteFilterURLRewrite,
			URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
				Path: &gatewayv1.HTTPPathModifier{
					Type:               gatewayv1.PrefixMatchHTTPPathModifier,
					ReplacePrefixMatch: ptr("/"),
				},
			},
		},
		"redirect with a full path": {
			Type: gatewayv1.HTTPRouteFilterRequestRedirect,
			RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{
				Path: &gatewayv1.HTTPPathModifier{
					Type:            gatewayv1.FullPathHTTPPathModifier,
					ReplaceFullPath: ptr("/novo"),
				},
			},
		},
		"url rewrite replacing a prefix": {
			Type: gatewayv1.HTTPRouteFilterURLRewrite,
			URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
				Path: &gatewayv1.HTTPPathModifier{
					Type:               gatewayv1.PrefixMatchHTTPPathModifier,
					ReplacePrefixMatch: ptr("/outro"),
				},
			},
		},
		"redirect replacing a prefix": {
			Type: gatewayv1.HTTPRouteFilterRequestRedirect,
			RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{
				Path: &gatewayv1.HTTPPathModifier{
					Type:               gatewayv1.PrefixMatchHTTPPathModifier,
					ReplacePrefixMatch: ptr("/outro"),
				},
			},
		},
		"url rewrite replacing the hostname": {
			Type: gatewayv1.HTTPRouteFilterURLRewrite,
			URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
				Hostname: ptr(gatewayv1.PreciseHostname("interno.svc")),
			},
		},
		"cors": {
			Type: gatewayv1.HTTPRouteFilterCORS,
			CORS: &gatewayv1.HTTPCORSFilter{
				AllowOrigins: []gatewayv1.CORSOrigin{"https://app.delphus.org"},
			},
		},
		"request mirror": {
			Type: gatewayv1.HTTPRouteFilterRequestMirror,
			RequestMirror: &gatewayv1.HTTPRequestMirrorFilter{
				BackendRef: gatewayv1.BackendObjectReference{Name: "espelho", Port: ptr(gatewayv1.PortNumber(80))},
			},
		},
	}

	for name, filter := range cases {
		t.Run(name, func(t *testing.T) {
			input := filterTestRoute(filter)
			parent := input.HTTPRoute.Spec.ParentRefs[0]

			ok, err := CheckUnsupportedFilters(input, parent)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !ok {
				t.Fatalf("filter should be supported, got Accepted=%+v", acceptedCondition(t, input))
			}
		})
	}
}

func TestCheckUnsupportedFiltersRejected(t *testing.T) {
	cases := map[string]struct {
		filter   gatewayv1.HTTPRouteFilter
		expected string
	}{
		"request mirror with a percentage": {
			filter: gatewayv1.HTTPRouteFilter{
				Type: gatewayv1.HTTPRouteFilterRequestMirror,
				RequestMirror: &gatewayv1.HTTPRequestMirrorFilter{
					BackendRef: gatewayv1.BackendObjectReference{Name: "espelho"},
					Percent:    ptr(int32(10)),
				},
			},
			expected: "RequestMirrorPercent",
		},
		"extension ref": {
			filter: gatewayv1.HTTPRouteFilter{
				Type:         gatewayv1.HTTPRouteFilterExtensionRef,
				ExtensionRef: &gatewayv1.LocalObjectReference{Group: "example.com", Kind: "Qualquer", Name: "x"},
			},
			expected: "ExtensionRef",
		},
		// The API keeps adding codes to the redirect enum and says unknown
		// values must make the Route Accepted=False/UnsupportedValue. The
		// generator writes statusCode straight into a static_response, so an
		// unknown code becomes a response that is not a redirect at all.
		"redirect with an unsupported status code": {
			filter: gatewayv1.HTTPRouteFilter{
				Type: gatewayv1.HTTPRouteFilterRequestRedirect,
				RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{
					StatusCode: ptr(200),
				},
			},
			expected: "statusCode 200",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			input := filterTestRoute(tc.filter)
			parent := input.HTTPRoute.Spec.ParentRefs[0]

			ok, err := CheckUnsupportedFilters(input, parent)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok {
				t.Fatalf("filter %s should be rejected", tc.expected)
			}

			cond := acceptedCondition(t, input)
			if cond.Status != metav1.ConditionFalse {
				t.Fatalf("expected Accepted=False, got %+v", cond)
			}
			if cond.Reason != string(gatewayv1.RouteReasonUnsupportedValue) {
				t.Fatalf("expected reason UnsupportedValue, got %q", cond.Reason)
			}
			if !strings.Contains(cond.Message, tc.expected) {
				t.Fatalf("message %q does not mention %q", cond.Message, tc.expected)
			}
		})
	}
}

func TestCheckUnsupportedFiltersDeduplicates(t *testing.T) {
	unsupported := gatewayv1.HTTPRouteFilter{
		Type:         gatewayv1.HTTPRouteFilterExtensionRef,
		ExtensionRef: &gatewayv1.LocalObjectReference{Group: "example.com", Kind: "Qualquer", Name: "x"},
	}

	input := filterTestRoute(unsupported)
	input.HTTPRoute.Spec.Rules = []gatewayv1.HTTPRouteRule{
		{Filters: []gatewayv1.HTTPRouteFilter{unsupported}},
		{Filters: []gatewayv1.HTTPRouteFilter{unsupported}},
	}

	if ok, _ := CheckUnsupportedFilters(input, input.HTTPRoute.Spec.ParentRefs[0]); ok {
		t.Fatal("expected the route to be rejected")
	}

	message := acceptedCondition(t, input).Message
	if strings.Count(message, "ExtensionRef") != 1 {
		t.Fatalf("expected ExtensionRef to be reported once, got %q", message)
	}
}
