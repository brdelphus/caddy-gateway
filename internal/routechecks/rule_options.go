// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// UnsupportedOptionsRule is implemented by rule types that know which of their
// non-filter options (timeouts, retries, ...) cannot be programmed by this
// implementation.
type UnsupportedOptionsRule interface {
	GetUnsupportedOptions() []string
}

// CheckUnsupportedOptions rejects a Route whose rules ask for behaviour this
// implementation cannot program outside of filters.
//
// Same reasoning as CheckUnsupportedFilters: programming half of what a Route
// asked for while reporting Accepted=True is worse than refusing it, because
// nobody finds out until a request hangs or a retry never happens.
func CheckUnsupportedOptions(input Input, parent gatewayv1.ParentReference) (bool, error) {
	var unsupported []string
	for _, rule := range input.GetRules() {
		if r, ok := rule.(UnsupportedOptionsRule); ok {
			unsupported = append(unsupported, r.GetUnsupportedOptions()...)
		}
	}
	if len(unsupported) == 0 {
		return true, nil
	}

	input.SetParentCondition(parent, metav1.Condition{
		Type:    string(gatewayv1.RouteConditionAccepted),
		Status:  metav1.ConditionFalse,
		Reason:  string(gatewayv1.RouteReasonUnsupportedValue),
		Message: fmt.Sprintf("Route uses options this Gateway cannot program: %s", strings.Join(uniqueSorted(unsupported), ", ")),
	})
	return false, nil
}

// unsupportedHTTPRouteOptions returns the HTTPRoute rule options that cannot be
// programmed by this controller.
func unsupportedHTTPRouteOptions(rule gatewayv1.HTTPRouteRule) []string {
	var unsupported []string

	if t := rule.Timeouts; t != nil {
		// Caddy has no per-route total request deadline: the `timeouts`
		// module only bounds *idle* reads/writes, which is a different
		// promise (a slow-but-alive stream would never trip it). Refuse it
		// rather than silently ignoring the deadline.
		if t.Request != nil {
			unsupported = append(unsupported, "timeouts.request")
		}
		if t.BackendRequest != nil {
			if _, err := parseDuration(*t.BackendRequest); err != nil {
				unsupported = append(unsupported, "timeouts.backendRequest(invalid)")
			}
		}
	}

	if r := rule.Retry; r != nil {
		// Caddy retries on connection errors and on matchers evaluated against
		// the failed attempt, so the status codes become a CEL `retry_match`.
		// Anything outside the HTTP range is a typo we would program verbatim.
		for _, code := range r.Codes {
			if int(code) < 100 || int(code) > 599 {
				unsupported = append(unsupported, "retry.codes(invalid)")
				break
			}
		}
		if r.Attempts != nil && *r.Attempts < 1 {
			unsupported = append(unsupported, "retry.attempts(invalid)")
		}
		if r.Backoff != nil {
			if _, err := parseDuration(*r.Backoff); err != nil {
				unsupported = append(unsupported, "retry.backoff(invalid)")
			}
		}
	}

	return unsupported
}

// parseDuration parses a Gateway API duration ("10s", "500ms", ...).
func parseDuration(d gatewayv1.Duration) (time.Duration, error) {
	return time.ParseDuration(string(d))
}
