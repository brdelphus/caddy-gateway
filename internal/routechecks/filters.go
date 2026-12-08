// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"fmt"
	"sort"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// CheckUnsupportedFilters rejects a Route whose rules use a filter this
// implementation cannot program.
//
// The config generator used to hit `// TODO: implement` on those filters,
// leave the handler nil and drop the rule, so the Route kept reporting
// `Accepted=True` while the traffic it asked for (a mirror, CORS headers, a
// host rewrite) silently did not happen. A filter that cannot be honoured is
// `Accepted=False`/`UnsupportedValue` per the Gateway API, which also removes
// the Route from the generated config instead of programming it wrong.
func CheckUnsupportedFilters(input Input, parent gatewayv1.ParentReference) (bool, error) {
	var unsupported []string
	for _, rule := range input.GetRules() {
		// Each rule type knows which of its own filters cannot be programmed.
		if r, ok := rule.(UnsupportedFiltersRule); ok {
			unsupported = append(unsupported, r.GetUnsupportedFilters()...)
		}
	}
	if len(unsupported) == 0 {
		return true, nil
	}

	input.SetParentCondition(parent, metav1.Condition{
		Type:    string(gatewayv1.RouteConditionAccepted),
		Status:  metav1.ConditionFalse,
		Reason:  string(gatewayv1.RouteReasonUnsupportedValue),
		Message: fmt.Sprintf("Route uses filters this Gateway cannot program: %s", strings.Join(uniqueSorted(unsupported), ", ")),
	})
	return false, nil
}

// unsupportedHTTPRouteFilters returns the HTTPRoute filters (and filter
// options) that cannot be programmed by this controller.
func unsupportedHTTPRouteFilters(filters []gatewayv1.HTTPRouteFilter) []string {
	var unsupported []string

	var mirrors int
	for _, f := range filters {
		switch f.Type {
		case gatewayv1.HTTPRouteFilterRequestHeaderModifier,
			gatewayv1.HTTPRouteFilterResponseHeaderModifier:
			// Supported.
		case gatewayv1.HTTPRouteFilterRequestMirror:
			// Programmed by the request_mirror handler that the data plane
			// image carries. The Gateway API only allows one mirror per
			// rule, and only a whole-request mirror: Caddy has no way to
			// sample a fraction of the traffic, so `percent`/`fraction`
			// would be silently ignored and are rejected instead.
			mirrors++
			if f.RequestMirror != nil &&
				(f.RequestMirror.Percent != nil || f.RequestMirror.Fraction != nil) {
				unsupported = append(unsupported, "RequestMirrorPercent")
			}
		case gatewayv1.HTTPRouteFilterCORS:
			// Programmed as a preflight answer plus response headers on the
			// routes of allowed origins.
		case gatewayv1.HTTPRouteFilterExtensionRef:
			unsupported = append(unsupported, "ExtensionRef")
		case gatewayv1.HTTPRouteFilterRequestRedirect:
			// Programmed, including ReplacePrefixMatch. The status code has
			// to be checked separately: see unsupportedRedirectStatusCode.
		case gatewayv1.HTTPRouteFilterURLRewrite:
			// Path rewrites are programmed, including ReplacePrefixMatch (see
			// the strip+prepend chain in internal/caddy/http.go), and
			// Hostname is programmed as the upstream Host header.
		default:
			unsupported = append(unsupported, string(f.Type))
		}

		if code, ok := unsupportedRedirectStatusCode(f); ok {
			unsupported = append(unsupported, code)
		}
	}

	// One mirror per rule: the generated config carries a single
	// request_mirror handler, a second one would replace the first and the
	// traffic would go somewhere the route never asked for.
	if mirrors > 1 {
		unsupported = append(unsupported, "RequestMirrorMultiple")
	}

	return unsupported
}

// supportedRedirectStatusCodes are the redirect codes this controller knows how
// to program: the two core codes plus the ones advertised through the
// HTTPRoute{303,307,308}RedirectStatusCode features.
var supportedRedirectStatusCodes = map[int]struct{}{
	301: {},
	302: {},
	303: {},
	307: {},
	308: {},
}

// unsupportedRedirectStatusCode reports a RequestRedirect status code this
// controller cannot program, returning the message fragment to report.
//
// The generator writes statusCode straight into a static_response, so an
// unknown code does not degrade into a plain 3xx — it produces a response with
// a Location header and a status that is not a redirect, which no client will
// follow. The API anticipates this: it keeps adding codes to the enum and says
// implementations must set Accepted=False/UnsupportedValue for unknown values
// instead of guessing.
func unsupportedRedirectStatusCode(f gatewayv1.HTTPRouteFilter) (string, bool) {
	if f.Type != gatewayv1.HTTPRouteFilterRequestRedirect || f.RequestRedirect == nil {
		return "", false
	}
	v := f.RequestRedirect
	if v.StatusCode == nil {
		// The API default (302) applies.
		return "", false
	}
	if _, ok := supportedRedirectStatusCodes[*v.StatusCode]; ok {
		return "", false
	}

	return fmt.Sprintf("RequestRedirect.statusCode %d", *v.StatusCode), true
}

// UnsupportedFiltersRule is implemented by the route rule types that know which
// of their filters this controller cannot program.
type UnsupportedFiltersRule interface {
	GetUnsupportedFilters() []string
}

// uniqueSorted removes duplicates and sorts the filter names, so the condition
// message is stable across reconciles.
func uniqueSorted(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
