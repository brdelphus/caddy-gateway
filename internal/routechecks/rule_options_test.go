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

func optionsTestInput(rules ...gatewayv1.HTTPRouteRule) *HTTPRouteInput {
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
				Rules: rules,
			},
		},
	}
}

func TestCheckUnsupportedOptionsAcceptsWhatItPrograms(t *testing.T) {
	backendRequest := gatewayv1.Duration("2s")
	backoff := gatewayv1.Duration("100ms")
	attempts := 4

	input := optionsTestInput(gatewayv1.HTTPRouteRule{
		Timeouts: &gatewayv1.HTTPRouteTimeouts{BackendRequest: &backendRequest},
		Retry:    &gatewayv1.HTTPRouteRetry{Attempts: &attempts, Backoff: &backoff},
	})

	ok, err := CheckUnsupportedOptions(input, input.HTTPRoute.Spec.ParentRefs[0])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatalf("backendRequest timeouts and retries are programmed, the route must be accepted")
	}
}

func TestCheckUnsupportedOptionsRejectsRequestTimeout(t *testing.T) {
	request := gatewayv1.Duration("5s")

	input := optionsTestInput(gatewayv1.HTTPRouteRule{
		Timeouts: &gatewayv1.HTTPRouteTimeouts{Request: &request},
	})

	ok, err := CheckUnsupportedOptions(input, input.HTTPRoute.Spec.ParentRefs[0])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatalf("a total request deadline cannot be programmed, the route must be rejected")
	}

	cond := routeAcceptedCondition(t, input)
	if cond.Status != metav1.ConditionFalse || cond.Reason != string(gatewayv1.RouteReasonUnsupportedValue) {
		t.Fatalf("expected Accepted=False/UnsupportedValue, got %s/%s", cond.Status, cond.Reason)
	}
	if !strings.Contains(cond.Message, "timeouts.request") {
		t.Fatalf("the message should name the option, got %q", cond.Message)
	}
}

func TestCheckUnsupportedOptionsAcceptsRetryCodes(t *testing.T) {
	input := optionsTestInput(gatewayv1.HTTPRouteRule{
		Retry: &gatewayv1.HTTPRouteRetry{
			Codes: []gatewayv1.HTTPRouteRetryStatusCode{503, 502},
		},
	})

	ok, err := CheckUnsupportedOptions(input, input.HTTPRoute.Spec.ParentRefs[0])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatalf("retry.codes is programmed as a CEL retry_match, the route must be accepted: %q",
			routeAcceptedCondition(t, input).Message)
	}
}

func TestCheckUnsupportedOptionsRejectsInvalidRetryCodes(t *testing.T) {
	input := optionsTestInput(gatewayv1.HTTPRouteRule{
		Retry: &gatewayv1.HTTPRouteRetry{
			Codes: []gatewayv1.HTTPRouteRetryStatusCode{42},
		},
	})

	ok, err := CheckUnsupportedOptions(input, input.HTTPRoute.Spec.ParentRefs[0])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatalf("42 is not an HTTP status code, the route must be rejected")
	}
	if cond := routeAcceptedCondition(t, input); !strings.Contains(cond.Message, "retry.codes(invalid)") {
		t.Fatalf("the message should name the option, got %q", cond.Message)
	}
}

func TestCheckUnsupportedOptionsRejectsInvalidDurations(t *testing.T) {
	bad := gatewayv1.Duration("soon")

	input := optionsTestInput(gatewayv1.HTTPRouteRule{
		Timeouts: &gatewayv1.HTTPRouteTimeouts{BackendRequest: &bad},
	})

	ok, err := CheckUnsupportedOptions(input, input.HTTPRoute.Spec.ParentRefs[0])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatalf("an unparseable duration must be rejected, not ignored")
	}
}

// routeAcceptedCondition returns the Accepted condition the check just wrote.
func routeAcceptedCondition(t *testing.T, input *HTTPRouteInput) metav1.Condition {
	t.Helper()

	for _, parent := range input.HTTPRoute.Status.Parents {
		for _, cond := range parent.Conditions {
			if cond.Type == string(gatewayv1.RouteConditionAccepted) {
				return cond
			}
		}
	}
	t.Fatalf("no Accepted condition was set")
	return metav1.Condition{}
}
