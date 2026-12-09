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

func sessionTestInput(rules ...gatewayv1.GRPCRouteRule) *GRPCRouteInput {
	return &GRPCRouteInput{
		Ctx: context.Background(),
		GRPCRoute: &gatewayv1.GRPCRoute{
			ObjectMeta: metav1.ObjectMeta{Name: "whoami-grpc", Namespace: "demo"},
			Spec: gatewayv1.GRPCRouteSpec{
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

func sessionAccepted(t *testing.T, input *GRPCRouteInput) metav1.Condition {
	t.Helper()
	if len(input.GRPCRoute.Status.Parents) != 1 {
		t.Fatalf("expected one parent status, got %d", len(input.GRPCRoute.Status.Parents))
	}
	for _, c := range input.GRPCRoute.Status.Parents[0].Conditions {
		if c.Type == string(gatewayv1.RouteConditionAccepted) {
			return c
		}
	}
	t.Fatalf("no Accepted condition, got %+v", input.GRPCRoute.Status.Parents[0].Conditions)
	return metav1.Condition{}
}

func TestCheckSupportedSessionPersistenceSupported(t *testing.T) {
	cases := map[string]*gatewayv1.SessionPersistence{
		"cookie with the defaults": {},
		"cookie with a name and a timeout": {
			SessionName:     ptr("sessao"),
			AbsoluteTimeout: ptr(gatewayv1.Duration("1h")),
		},
		"header": {
			Type:        ptr(gatewayv1.HeaderBasedSessionPersistence),
			SessionName: ptr("X-Sessao"),
		},
	}

	for name, sp := range cases {
		t.Run(name, func(t *testing.T) {
			input := sessionTestInput(gatewayv1.GRPCRouteRule{SessionPersistence: sp})

			ok, err := CheckSupportedSessionPersistence(input)
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			if !ok {
				t.Fatalf("expected the rule to be accepted, got %+v", sessionAccepted(t, input))
			}
		})
	}
}

func TestCheckSupportedSessionPersistenceNoPersistence(t *testing.T) {
	input := sessionTestInput(gatewayv1.GRPCRouteRule{})

	ok, err := CheckSupportedSessionPersistence(input)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !ok {
		t.Fatalf("expected the rule to be accepted, got %+v", sessionAccepted(t, input))
	}
	if len(input.GRPCRoute.Status.Parents) != 0 {
		t.Fatalf("expected no status written, got %+v", input.GRPCRoute.Status.Parents)
	}
}

func TestCheckSupportedSessionPersistenceRejected(t *testing.T) {
	cases := map[string]struct {
		sp      *gatewayv1.SessionPersistence
		message string
	}{
		"header without a name": {
			sp: &gatewayv1.SessionPersistence{
				Type: ptr(gatewayv1.HeaderBasedSessionPersistence),
			},
			message: "sessionName",
		},
		"header with an absolute timeout": {
			sp: &gatewayv1.SessionPersistence{
				Type:            ptr(gatewayv1.HeaderBasedSessionPersistence),
				SessionName:     ptr("X-Sessao"),
				AbsoluteTimeout: ptr(gatewayv1.Duration("1h")),
			},
			message: "absoluteTimeout",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			input := sessionTestInput(gatewayv1.GRPCRouteRule{SessionPersistence: tc.sp})

			ok, err := CheckSupportedSessionPersistence(input)
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			if ok {
				t.Fatal("expected the rule to be rejected")
			}

			condition := sessionAccepted(t, input)
			if condition.Status != metav1.ConditionFalse {
				t.Fatalf("expected Accepted=False, got %s", condition.Status)
			}
			if condition.Reason != string(gatewayv1.RouteReasonUnsupportedValue) {
				t.Fatalf("expected reason UnsupportedValue, got %s", condition.Reason)
			}
			if !strings.Contains(condition.Message, tc.message) {
				t.Fatalf("expected the message to mention %q, got %q", tc.message, condition.Message)
			}
		})
	}
}
