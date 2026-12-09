// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package routechecks

import (
	"fmt"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// SessionPersistenceRule is implemented by the route rule types that carry
// `sessionPersistence`; GRPCRoute is the only one today.
type SessionPersistenceRule interface {
	GetSessionPersistence() *gatewayv1.SessionPersistence
}

// CheckSupportedSessionPersistence rejects a Route whose rules ask for a
// session persistence variant this implementation cannot program.
//
// Leaving it to the config generator would repeat the filter mistake: the rule
// is accepted and the affinity the route asked for silently does not happen.
// The API marks session persistence as an Extended feature, so an unsupported
// variant is `Accepted=False`/`UnsupportedValue`.
func CheckSupportedSessionPersistence(input Input) (bool, error) {
	var unsupported []string
	for _, rule := range input.GetRules() {
		r, ok := rule.(SessionPersistenceRule)
		if !ok {
			continue
		}
		unsupported = append(unsupported, unsupportedSessionPersistence(r.GetSessionPersistence())...)
	}
	if len(unsupported) == 0 {
		return true, nil
	}

	input.SetAllParentCondition(metav1.Condition{
		Type:    string(gatewayv1.RouteConditionAccepted),
		Status:  metav1.ConditionFalse,
		Reason:  string(gatewayv1.RouteReasonUnsupportedValue),
		Message: fmt.Sprintf("Route uses session persistence this Gateway cannot program: %s", strings.Join(uniqueSorted(unsupported), ", ")),
	})
	return false, nil
}

// unsupportedSessionPersistence returns the session persistence options that
// cannot be programmed for one rule.
func unsupportedSessionPersistence(sp *gatewayv1.SessionPersistence) []string {
	if sp == nil {
		return nil
	}

	var unsupported []string

	persistenceType := gatewayv1.CookieBasedSessionPersistence
	if sp.Type != nil {
		persistenceType = *sp.Type
	}

	switch persistenceType {
	case gatewayv1.CookieBasedSessionPersistence:
		// Programmed with Caddy's cookie selection policy, which writes the
		// cookie and honours absoluteTimeout as the cookie's max_age.
	case gatewayv1.HeaderBasedSessionPersistence:
		// Programmed by hashing a header the client sends. There is no cookie,
		// so the gateway has nowhere to track a lifetime: an absoluteTimeout
		// would be silently ignored and is rejected instead. The header name
		// has no default, unlike the cookie name.
		if sp.SessionName == nil || *sp.SessionName == "" {
			unsupported = append(unsupported, "SessionPersistence.sessionName (required for type Header)")
		}
		if sp.AbsoluteTimeout != nil {
			unsupported = append(unsupported, "SessionPersistence.absoluteTimeout (type Header has no cookie to expire)")
		}
	default:
		unsupported = append(unsupported, "SessionPersistence.type "+string(persistenceType))
	}

	return unsupported
}
