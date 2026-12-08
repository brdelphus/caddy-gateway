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

	for _, f := range filters {
		switch f.Type {
		case gatewayv1.HTTPRouteFilterRequestHeaderModifier,
			gatewayv1.HTTPRouteFilterResponseHeaderModifier:
			// Supported.
		case gatewayv1.HTTPRouteFilterRequestMirror:
			unsupported = append(unsupported, "RequestMirror")
		case gatewayv1.HTTPRouteFilterCORS:
			unsupported = append(unsupported, "CORS")
		case gatewayv1.HTTPRouteFilterExtensionRef:
			unsupported = append(unsupported, "ExtensionRef")
		case gatewayv1.HTTPRouteFilterRequestRedirect:
			if f.RequestRedirect != nil && f.RequestRedirect.Path != nil &&
				f.RequestRedirect.Path.Type == gatewayv1.PrefixMatchHTTPPathModifier {
				unsupported = append(unsupported, "RequestRedirect(ReplacePrefixMatch)")
			}
		case gatewayv1.HTTPRouteFilterURLRewrite:
			if f.URLRewrite == nil {
				continue
			}
			if f.URLRewrite.Hostname != nil {
				unsupported = append(unsupported, "URLRewrite(Hostname)")
			}
			if p := f.URLRewrite.Path; p != nil && p.Type == gatewayv1.PrefixMatchHTTPPathModifier {
				// Only the "strip the prefix" case is implemented.
				if p.ReplacePrefixMatch == nil || *p.ReplacePrefixMatch != "/" {
					unsupported = append(unsupported, "URLRewrite(ReplacePrefixMatch)")
				}
			}
		default:
			unsupported = append(unsupported, string(f.Type))
		}
	}

	return unsupported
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
