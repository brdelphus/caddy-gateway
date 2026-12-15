// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/headers"
)

// defaultCORSMethods is what a preflight answer advertises when the filter does
// not restrict the methods itself, matching the API default.
const defaultCORSMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS, HEAD"

// corsFilter returns the CORS filter of a rule, if any. The API allows at most
// one per rule, so the first one wins.
func corsFilter(rule gatewayv1.HTTPRouteRule) *gatewayv1.HTTPCORSFilter {
	for _, f := range rule.Filters {
		if f.Type == gatewayv1.HTTPRouteFilterCORS && f.CORS != nil {
			return f.CORS
		}
	}
	return nil
}

// corsPlan is the Caddy-side view of a CORS filter: the response headers to add
// and the expression deciding which origins get them.
type corsPlan struct {
	// response holds the headers added to actual (non-preflight) responses.
	response http.Header
	// preflight holds the extra headers of the preflight answer.
	preflight http.Header
	// originExpr matches an allowed Origin, empty when every origin is allowed
	// and the answer can be a plain wildcard.
	originExpr string
}

// newCORSPlan translates the filter, or returns nil when the filter would not
// allow any origin and therefore has nothing to do.
func newCORSPlan(f *gatewayv1.HTTPCORSFilter) *corsPlan {
	if f == nil || len(f.AllowOrigins) == 0 {
		return nil
	}

	withCredentials := f.AllowCredentials != nil && *f.AllowCredentials

	allowAll := false
	patterns := make([]string, 0, len(f.AllowOrigins))
	for _, origin := range f.AllowOrigins {
		if string(origin) == "*" {
			allowAll = true
			continue
		}
		patterns = append(patterns, originPattern(string(origin)))
	}
	if !allowAll && len(patterns) == 0 {
		return nil
	}

	plan := &corsPlan{
		response:  http.Header{},
		preflight: http.Header{},
	}

	// `*` cannot be echoed back when credentials are involved: browsers reject
	// the wildcard there, so the request origin is reflected instead.
	if allowAll && !withCredentials {
		plan.response.Set("Access-Control-Allow-Origin", "*")
	} else {
		plan.response.Set("Access-Control-Allow-Origin", "{http.request.header.Origin}")
		plan.response.Set("Vary", "Origin")
		if !allowAll {
			plan.originExpr = fmt.Sprintf(
				`{http.request.header.Origin}.matches("%s")`,
				celStringEscape(strings.Join(patterns, "|")),
			)
		}
	}

	if withCredentials {
		plan.response.Set("Access-Control-Allow-Credentials", "true")
	}

	if len(f.ExposeHeaders) > 0 {
		names := make([]string, 0, len(f.ExposeHeaders))
		for _, name := range f.ExposeHeaders {
			names = append(names, string(name))
		}
		plan.response.Set("Access-Control-Expose-Headers", strings.Join(names, ", "))
	}

	methods := defaultCORSMethods
	if len(f.AllowMethods) > 0 {
		values := make([]string, 0, len(f.AllowMethods))
		for _, method := range f.AllowMethods {
			values = append(values, string(method))
		}
		methods = strings.Join(values, ", ")
	}
	plan.preflight.Set("Access-Control-Allow-Methods", methods)

	// Reflecting the requested headers keeps the common "no allowHeaders"
	// configuration working for any header the browser asks about.
	allowHeaders := "{http.request.header.Access-Control-Request-Headers}"
	if len(f.AllowHeaders) > 0 {
		names := make([]string, 0, len(f.AllowHeaders))
		for _, name := range f.AllowHeaders {
			names = append(names, string(name))
		}
		allowHeaders = strings.Join(names, ", ")
	}
	plan.preflight.Set("Access-Control-Allow-Headers", allowHeaders)

	if f.MaxAge > 0 {
		plan.preflight.Set("Access-Control-Max-Age", strconv.Itoa(int(f.MaxAge)))
	}

	return plan
}

// celStringEscape makes a regular expression safe inside a CEL string literal.
// CEL refuses unknown escapes, so a pattern like `app\.example\.com` has to
// reach it with every backslash doubled, otherwise the whole config is rejected
// with "token recognition error".
func celStringEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`)
}

// originPattern turns an API origin into a regular expression body: every byte
// is escaped except the wildcard, which matches anything.
func originPattern(origin string) string {
	parts := strings.Split(origin, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return "^" + strings.Join(parts, ".*") + "$"
}

// andExpr combines the expression a rule already carries with a new one.
func andExpr(existing *caddyhttp.MatchExpression, expr string) *caddyhttp.MatchExpression {
	if existing != nil && existing.Expr != "" {
		return &caddyhttp.MatchExpression{Expr: "(" + existing.Expr + ") && (" + expr + ")"}
	}
	return &caddyhttp.MatchExpression{Expr: expr}
}

// routes renders the CORS filter as routes:
//
//  1. the preflight answer, which must not reach the backend;
//  2. the routes that carry the CORS response headers;
//  3. the untouched routes, for requests from origins the filter rejects.
func (p *corsPlan) routes(base caddyhttp.Match, handlers []caddyhttp.Handler) []caddyhttp.Route {
	originExpr := p.originExpr
	if originExpr == "" {
		originExpr = `{http.request.header.Origin} != ""`
	}

	// The preflight is an OPTIONS request, so a method restriction on the rule
	// cannot apply to it.
	preflightMatch := base
	preflightMatch.Method = nil
	preflightMatch.Expression = andExpr(base.Expression,
		`{http.request.method} == "OPTIONS" && `+
			`{http.request.header.Access-Control-Request-Method} != "" && `+
			originExpr,
	)

	preflightHeaders := http.Header{}
	for name, values := range p.response {
		preflightHeaders[name] = append([]string(nil), values...)
	}
	for name, values := range p.preflight {
		preflightHeaders[name] = append([]string(nil), values...)
	}

	preflight := caddyhttp.Route{
		MatcherSets: []caddyhttp.Match{preflightMatch},
		Handlers: []caddyhttp.Handler{&caddyhttp.StaticResponse{
			Handler:    caddyhttp.StaticResponseHandlerName("static_response"),
			StatusCode: caddyhttp.WeakString("204"),
			Headers:    preflightHeaders,
		}},
	}

	corsHandlers := make([]caddyhttp.Handler, 0, len(handlers)+1)
	corsHandlers = append(corsHandlers, &headers.Handler{
		Handler: headers.HandlerName("headers"),
		Response: &headers.RespHeaderOps{
			HeaderOps: &headers.HeaderOps{Set: p.response},
			// Deferred: the CORS filter is a response header operation and
			// must win over whatever the upstream itself sends.
			Deferred: true,
		},
	})
	corsHandlers = append(corsHandlers, handlers...)

	matched := base
	matched.Expression = andExpr(base.Expression, originExpr)

	routes := []caddyhttp.Route{
		preflight,
		{MatcherSets: []caddyhttp.Match{matched}, Handlers: corsHandlers},
	}
	if p.originExpr != "" {
		// Requests from origins the filter rejects still belong to the route,
		// they just do not get any CORS header.
		rejected := caddyhttp.Route{Handlers: handlers}
		if !base.IsEmpty() {
			rejected.MatcherSets = []caddyhttp.Match{base}
		}
		routes = append(routes, rejected)
	}
	return routes
}
