// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	caddy "github.com/butlergroup/caddy-gateway/internal/caddyv2"
)

// sessionSelectionPolicy maps a route rule's `sessionPersistence` onto the
// Caddy selection policy that implements it, returning nil when there is
// nothing to program.
//
// The API describes session persistence through a cookie or through a header
// the client already sends, and Caddy has a selection policy for each:
// `cookie` picks an upstream with the fallback policy and pins it in a cookie
// it writes to the response, `header` hashes the header value the client sends.
// `absoluteTimeout` only exists for the cookie case, as the cookie's max_age;
// the variants Caddy cannot express are rejected before they get here, in
// routechecks.CheckSupportedSessionPersistence.
func sessionSelectionPolicy(sp *gatewayv1.SessionPersistence) any {
	if sp == nil {
		return nil
	}

	persistenceType := gatewayv1.CookieBasedSessionPersistence
	if sp.Type != nil {
		persistenceType = *sp.Type
	}

	switch persistenceType {
	case gatewayv1.CookieBasedSessionPersistence:
		policy := cookieHashSelection{Policy: "cookie"}
		if sp.SessionName != nil {
			policy.Name = *sp.SessionName
		}
		if sp.AbsoluteTimeout != nil {
			// The API carries durations as strings ("1h30m"), so they are
			// parsed with Caddy's parser, which understands the same units.
			maxAge, err := caddy.ParseDuration(string(*sp.AbsoluteTimeout))
			if err != nil {
				// Rejected by the route checks; the CRD pattern already keeps
				// a malformed duration out.
				return nil
			}
			policy.MaxAge = caddy.Duration(maxAge)
		}
		return policy
	case gatewayv1.HeaderBasedSessionPersistence:
		if sp.SessionName == nil || *sp.SessionName == "" {
			// Rejected by the route checks: there is no header to hash.
			return nil
		}
		return headerHashSelection{Policy: "header", Field: *sp.SessionName}
	}

	return nil
}
