// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"encoding/json"
	"strings"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// collectByKey walks the rendered config and returns every string stored under
// key, with the JSON escaping already resolved.
func collectByKey(t *testing.T, out, key string) []string {
	t.Helper()

	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}

	var found []string
	var walk func(v any)
	walk = func(v any) {
		switch value := v.(type) {
		case map[string]any:
			for k, nested := range value {
				if k == key {
					if s, ok := nested.(string); ok {
						found = append(found, s)
					}
				}
				walk(nested)
			}
		case []any:
			for _, nested := range value {
				walk(nested)
			}
		}
	}
	walk(doc)
	return found
}

func corsRuleInput(t *testing.T, cors *gatewayv1.HTTPCORSFilter) *Input {
	t.Helper()

	rule := gatewayv1.HTTPRouteRule{
		Filters: []gatewayv1.HTTPRouteFilter{{
			Type: gatewayv1.HTTPRouteFilterCORS,
			CORS: cors,
		}},
		BackendRefs: []gatewayv1.HTTPBackendRef{lbBackendRef("app-a", nil)},
	}
	return lbTestInput(rule, lbTestService("app-a", "10.43.0.10", nil))
}

// TestGetHTTPServerProgramsCORSWildcard covers the simple case: every origin is
// allowed, so the answer can be a plain wildcard and the preflight never has to
// reach the backend.
func TestGetHTTPServerProgramsCORSWildcard(t *testing.T) {
	out := serverRoutes(t, corsRuleInput(t, &gatewayv1.HTTPCORSFilter{
		AllowOrigins: []gatewayv1.CORSOrigin{"*"},
	}))

	if !strings.Contains(out, `"handler":"subroute"`) {
		t.Fatalf("the CORS filter has to be programmed as a subroute: %s", out)
	}
	if !strings.Contains(out, `"status_code":204`) {
		t.Fatalf("missing the preflight answer: %s", out)
	}
	if !strings.Contains(out, `"Access-Control-Allow-Origin":["*"]`) {
		t.Fatalf("missing the wildcard allow-origin (or the preflight headers): %s", out)
	}
	if !strings.Contains(out, `"Access-Control-Allow-Methods"`) {
		t.Fatalf("the preflight has to advertise the methods: %s", out)
	}
}

// TestGetHTTPServerReflectsListedOrigins is the interesting half: only the
// configured origins get a CORS answer, and the value is reflected because the
// filter also allows credentials (the wildcard is invalid there).
func TestGetHTTPServerReflectsListedOrigins(t *testing.T) {
	out := serverRoutes(t, corsRuleInput(t, &gatewayv1.HTTPCORSFilter{
		AllowOrigins:     []gatewayv1.CORSOrigin{"https://app.delphus.org"},
		AllowCredentials: func() *bool { b := true; return &b }(),
		MaxAge:           600,
	}))

	if !strings.Contains(out, `{http.request.header.Origin}`) {
		t.Fatalf("the allowed origin should be reflected: %s", out)
	}
	// CEL refuses `\.`: the pattern has to reach it doubled, or Caddy rejects
	// the whole config and every route on the port goes stale.
	exprs := collectByKey(t, out, "expression")
	if len(exprs) == 0 {
		t.Fatalf("no expression matcher rendered: %s", out)
	}
	var originExpr string
	for _, expr := range exprs {
		if strings.Contains(expr, ".matches(") {
			originExpr = expr
		}
	}
	if originExpr == "" {
		t.Fatalf("missing the origin matcher, got %v", exprs)
	}
	if !strings.Contains(originExpr, `\.`) {
		t.Fatalf("the CEL pattern must escape its backslashes: %s", originExpr)
	}
	if !strings.Contains(out, `"Access-Control-Allow-Credentials":["true"]`) {
		t.Fatalf("missing allow-credentials: %s", out)
	}
	if !strings.Contains(out, `"Access-Control-Max-Age":["600"]`) {
		t.Fatalf("missing max-age: %s", out)
	}
	if !strings.Contains(out, `"Vary":["Origin"]`) {
		t.Fatalf("a reflected origin has to vary: %s", out)
	}
}

// TestGetHTTPServerIgnoresEmptyCORS keeps the filter a no-op when it allows no
// origin at all, instead of answering with an empty policy.
func TestGetHTTPServerIgnoresEmptyCORS(t *testing.T) {
	out := serverRoutes(t, corsRuleInput(t, &gatewayv1.HTTPCORSFilter{}))

	if strings.Contains(out, "Access-Control-") {
		t.Fatalf("an empty CORS filter must not add headers: %s", out)
	}
	if strings.Contains(out, `"handler":"subroute"`) {
		t.Fatalf("an empty CORS filter must not wrap the rule: %s", out)
	}
}
