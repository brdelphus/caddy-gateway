// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"fmt"
	"regexp"
	"strings"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
)

// getPathMatcher .
// ref; https://caddyserver.com/docs/json/apps/http/servers/routes/match/path/
func (i *Input) getPathMatcher(matcher *caddyhttp.Match, path *gatewayv1.HTTPPathMatch) error {
	if path == nil || path.Value == nil {
		return nil
	}
	value := *path.Value
	if value == "" {
		return nil
	}
	var matchType gatewayv1.PathMatchType
	if path.Type == nil {
		matchType = gatewayv1.PathMatchPathPrefix
	} else {
		matchType = *path.Type
	}

	// If the path is `/` and the match type is a PathPrefix,
	// ignore it. This is just a verbose way of saying "match
	// all paths".
	if value == "/" && matchType == gatewayv1.PathMatchPathPrefix {
		return nil
	}

	switch matchType {
	case gatewayv1.PathMatchExact:
		matcher.Path = caddyhttp.MatchPath{value}
	case gatewayv1.PathMatchPathPrefix:
		matcher.Path = caddyhttp.MatchPath{value + "*"}
	case gatewayv1.PathMatchRegularExpression:
		matcher.PathRE = &caddyhttp.MatchPathRE{
			MatchRegexp: caddyhttp.MatchRegexp{
				Pattern: value,
			},
		}
	}
	return nil
}

// getHeaderMatcher .
// ref; https://caddyserver.com/docs/json/apps/http/servers/routes/match/header/
//
// A header match used to be a `// TODO: implement`, which returned nil and left
// the matcher empty: every rule guarded by a header match accepted *all*
// traffic, so a Route that asked for `X-Rota: especial` stole the whole host.
// Caddy matches different header keys with AND and the values of one key with
// OR, which is exactly what the API means by a list of header matches (the API
// forbids two entries for the same name, so there is no AND-on-the-same-key
// case to build).
func (i *Input) getHeaderMatcher(matcher *caddyhttp.Match, v []gatewayv1.HTTPHeaderMatch) error {
	if len(v) == 0 {
		return nil
	}

	for _, m := range v {
		name := strings.ToLower(string(m.Name))

		matchType := gatewayv1.HeaderMatchExact
		if m.Type != nil {
			matchType = *m.Type
		}

		switch matchType {
		case gatewayv1.HeaderMatchRegularExpression:
			if _, err := regexp.Compile(string(m.Value)); err != nil {
				return fmt.Errorf("invalid regular expression for header %q: %w", name, err)
			}
			if matcher.HeaderRE == nil {
				matcher.HeaderRE = caddyhttp.MatchHeaderRE{}
			}
			matcher.HeaderRE[name] = &caddyhttp.MatchRegexp{Pattern: string(m.Value)}
		case gatewayv1.HeaderMatchExact:
			if matcher.Header == nil {
				matcher.Header = caddyhttp.MatchHeader{}
			}
			matcher.Header[name] = append(matcher.Header[name], string(m.Value))
		default:
			return fmt.Errorf("unsupported header match type %q", matchType)
		}
	}

	return nil
}

// getQueryMatcher .
// ref; https://caddyserver.com/docs/json/apps/http/servers/routes/match/query/
// ref; https://caddyserver.com/docs/json/apps/http/servers/routes/match/query/
//
// Every match on the same key adds another accepted value: the API treats a
// list of query param matches as "any of these", not "the last one wins".
func (i *Input) getQueryMatcher(matcher *caddyhttp.Match, v []gatewayv1.HTTPQueryParamMatch) error {
	if v == nil {
		return nil
	}

	if matcher.Query == nil {
		matcher.Query = caddyhttp.MatchQuery{}
	}
	for _, m := range v {
		name := string(m.Name)
		matcher.Query[name] = append(matcher.Query[name], m.Value)
	}
	return nil
}

// getMethodMatcher .
// ref; https://caddyserver.com/docs/json/apps/http/servers/routes/match/method/
func (i *Input) getMethodMatcher(matcher *caddyhttp.Match, m *gatewayv1.HTTPMethod) error {
	if m == nil {
		return nil
	}
	matcher.Method = caddyhttp.MatchMethod{string(*m)}
	return nil
}

// matchedPathPrefix returns the literal path prefix used by a rule's path
// match, without the "*" Caddy appends to PathPrefix matches. It returns an
// empty string when the matcher does not use a path prefix match, so callers
// know there is no prefix to strip.
func matchedPathPrefix(matcher *caddyhttp.Match) string {
	if matcher == nil || len(matcher.Path) == 0 {
		return ""
	}
	prefix := matcher.Path[0]
	if !strings.HasSuffix(prefix, "*") {
		return ""
	}
	return strings.TrimSuffix(prefix, "*")
}

// hostnamesToStrings converts route hostnames into the plain string slice
// ComputeHosts expects.
func hostnamesToStrings(hostnames []gatewayv1.Hostname) []string {
	out := make([]string, 0, len(hostnames))
	for _, h := range hostnames {
		out = append(out, string(h))
	}
	return out
}
