// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"net"
	"regexp"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1alpha3 "sigs.k8s.io/gateway-api/apis/v1alpha3"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/headers"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/reverseproxy"
)

// getGRPCRoutes translates every GRPCRoute attached to the given listener into
// Caddy routes.
//
// A gRPC call is an HTTP/2 request whose path is `/<package.Service>/<Method>`
// and whose content type is `application/grpc`, so the whole thing is
// programmed on the HTTP app: the path comes from the method match, the
// traffic is pinned to gRPC with the `protocol` matcher and the upstream is a
// reverse_proxy speaking h2c (or TLS when the backend has a
// BackendTLSPolicy).
func (i *Input) getGRPCRoutes(l gatewayv1.Listener) ([]caddyhttp.Route, error) {
	var routes []caddyhttp.Route

	for _, gr := range i.GRPCRoutes {
		if !isRouteForListener(i.Gateway, l, gr.Namespace, gr.Status.RouteStatus) {
			continue
		}

		// Match hostnames if any are specified.
		matchers := []caddyhttp.Match{}
		if len(gr.Spec.Hostnames) > 0 {
			matcher := caddyhttp.Match{
				Host: make(caddyhttp.MatchHost, len(gr.Spec.Hostnames)),
			}
			for n, h := range gr.Spec.Hostnames {
				matcher.Host[n] = string(h)
			}
			matchers = append(matchers, matcher)
		}

		handlers := []caddyhttp.Handler{}
		for _, rule := range gr.Spec.Rules {
			ruleMatchers := []caddyhttp.Match{}
			for _, m := range rule.Matches {
				matcher := caddyhttp.Match{
					// gRPC only exists on HTTP/2 with the gRPC content type;
					// matching it keeps plain HTTP requests away from the
					// upstream instead of forwarding garbage to it.
					Protocol: caddyhttp.MatchProtocol("grpc"),
				}
				if err := getGRPCMethodMatcher(&matcher, m.Method); err != nil {
					return nil, err
				}
				getGRPCHeaderMatcher(&matcher, m.Headers)
				ruleMatchers = append(ruleMatchers, matcher)
			}

			ruleHandlers := []caddyhttp.Handler{}
			for _, f := range rule.Filters {
				switch f.Type {
				case gatewayv1.GRPCRouteFilterRequestHeaderModifier:
					v := f.RequestHeaderModifier
					if v == nil {
						continue
					}
					ruleHandlers = append(ruleHandlers, headers.Handler{
						Handler: "headers",
						Request: getHeaderReplacements(v.Add, v.Set, v.Remove),
					})
				case gatewayv1.GRPCRouteFilterResponseHeaderModifier:
					v := f.ResponseHeaderModifier
					if v == nil {
						continue
					}
					ruleHandlers = append(ruleHandlers, headers.Handler{
						Handler: "headers",
						Response: &headers.RespHeaderOps{
							HeaderOps: getHeaderReplacements(v.Add, v.Set, v.Remove),
						},
					})
				}
			}

			ruleHandlers = append(ruleHandlers, i.getGRPCBackendHandlers(&gr, rule)...)

			if len(ruleHandlers) == 0 {
				continue
			}

			// A rule without matches applies to every gRPC request on this
			// host, so it is emitted straight into the route; anything with a
			// match goes into a subroute to keep the conditions local to it.
			if len(ruleMatchers) == 0 {
				handlers = append(handlers, ruleHandlers...)
				continue
			}
			handlers = append(handlers, &caddyhttp.Subroute{
				Routes: []caddyhttp.Route{
					{
						MatcherSets: ruleMatchers,
						Handlers:    ruleHandlers,
					},
				},
			})
		}

		if len(handlers) == 0 {
			// Nothing to program for this route.
			continue
		}

		routes = append(routes, caddyhttp.Route{
			MatcherSets: matchers,
			Handlers:    handlers,
		})
	}

	return routes, nil
}

// getGRPCMethodMatcher maps a gRPC method match onto a path matcher.
// ref; https://gateway-api.sigs.k8s.io/reference/spec/#gateway.networking.k8s.io/v1.GRPCMethodMatch
func getGRPCMethodMatcher(matcher *caddyhttp.Match, m *gatewayv1.GRPCMethodMatch) error {
	if m == nil {
		return nil
	}

	var service, method string
	if m.Service != nil {
		service = *m.Service
	}
	if m.Method != nil {
		method = *m.Method
	}
	if service == "" && method == "" {
		return nil
	}

	exact := m.Type == nil || *m.Type == gatewayv1.GRPCMethodMatchExact
	if exact {
		switch {
		case service != "" && method != "":
			matcher.Path = caddyhttp.MatchPath{"/" + service + "/" + method}
		case service != "":
			// Only the service was given: every method of that service.
			matcher.Path = caddyhttp.MatchPath{"/" + service + "/*"}
		default:
			// Only the method was given: the service is any single segment.
			matcher.PathRE = &caddyhttp.MatchPathRE{
				MatchRegexp: caddyhttp.MatchRegexp{
					Pattern: "^/[^/]+/" + regexp.QuoteMeta(method) + "$",
				},
			}
		}
		return nil
	}

	// RegularExpression: the service and method are regexes for their own
	// path segment, so an omitted part becomes "any segment".
	if service == "" {
		service = "[^/]+"
	}
	if method == "" {
		method = "[^/]+"
	}
	matcher.PathRE = &caddyhttp.MatchPathRE{
		MatchRegexp: caddyhttp.MatchRegexp{
			Pattern: "^/" + service + "/" + method + "$",
		},
	}
	return nil
}

// getGRPCHeaderMatcher maps gRPC header matches onto header matchers.
func getGRPCHeaderMatcher(matcher *caddyhttp.Match, headerMatches []gatewayv1.GRPCHeaderMatch) {
	for _, h := range headerMatches {
		name := string(h.Name)
		if h.Type != nil && *h.Type == gatewayv1.GRPCHeaderMatchRegularExpression {
			if matcher.HeaderRE == nil {
				matcher.HeaderRE = caddyhttp.MatchHeaderRE{}
			}
			matcher.HeaderRE[name] = &caddyhttp.MatchRegexp{Pattern: h.Value}
			continue
		}
		if matcher.Header == nil {
			matcher.Header = caddyhttp.MatchHeader{}
		}
		matcher.Header[name] = append(matcher.Header[name], h.Value)
	}
}

// getGRPCBackendHandlers builds the reverse_proxy handler(s) for a gRPC rule.
//
// gRPC on the wire is HTTP/2, so the upstream transport is pinned to h2c
// unless a BackendTLSPolicy says the backend speaks TLS. Upstreams that share
// the same transport are pooled into a single handler; otherwise the first
// handler would answer every request, as happened with HTTPRoute in v0.2.73.
func (i *Input) getGRPCBackendHandlers(gr *gatewayv1.GRPCRoute, rule gatewayv1.GRPCRouteRule) []caddyhttp.Handler {
	var handlers []caddyhttp.Handler
	upstreams := reverseproxy.UpstreamPool{}

	for _, bf := range rule.BackendRefs {
		bor := bf.BackendObjectReference
		if !gateway.IsService(bor) || bor.Port == nil {
			continue
		}

		backendNamespace := gateway.NamespaceDerefOr(bor.Namespace, gr.Namespace)
		// A backend in another namespace is only reachable with a
		// ReferenceGrant stored in that namespace.
		if backendNamespace != gr.Namespace {
			backendName := bor.Name
			if !i.grantAllows(
				gatewayv1beta1.ReferenceGrantFrom{
					Group:     gatewayv1.Group(gatewayv1.GroupName),
					Kind:      gatewayv1.Kind("GRPCRoute"),
					Namespace: gatewayv1.Namespace(gr.Namespace),
				},
				gatewayv1beta1.ReferenceGrantTo{
					Group: gatewayv1.Group(""),
					Kind:  gatewayv1.Kind("Service"),
					Name:  &backendName,
				},
				backendNamespace,
			) {
				continue
			}
		}

		service, found := i.findService(backendNamespace, string(bor.Name))
		if !found || service.Spec.ClusterIP == "" {
			continue
		}

		upstreams = append(upstreams, &reverseproxy.Upstream{
			Dial: net.JoinHostPort(service.Spec.ClusterIP, strconv.Itoa(int(*bor.Port))),
		})
	}

	if len(upstreams) == 0 {
		return handlers
	}

	transport := &reverseproxy.HTTPTransport{Versions: []string{"h2c"}}
	if policy, ok := i.backendTLSPolicyFor(gr.Namespace, upstreams); ok {
		tls := &reverseproxy.TLSConfig{}
		if hostname := string(policy.Spec.Validation.Hostname); hostname != "" {
			tls.ServerName = hostname
		}
		transport = &reverseproxy.HTTPTransport{TLS: tls}
	}

	handler := &reverseproxy.Handler{
		Transport: transport,
		Upstreams: upstreams,
	}
	// Session persistence is a selection policy: the upstream is chosen once
	// and the choice is pinned for the following requests of the same session.
	if selectionPolicy := sessionSelectionPolicy(rule.SessionPersistence); selectionPolicy != nil {
		handler.LoadBalancing = &reverseproxy.LoadBalancing{
			SelectionPolicy: selectionPolicy,
		}
	}

	return append(handlers, handler)
}

func (i *Input) findService(namespace, name string) (corev1.Service, bool) {
	for _, s := range i.Services {
		if s.Namespace == namespace && s.Name == name {
			return s, true
		}
	}
	return corev1.Service{}, false
}

// backendTLSPolicyFor reports whether any BackendTLSPolicy targets one of the
// Services already collected for a route.
func (i *Input) backendTLSPolicyFor(namespace string, upstreams reverseproxy.UpstreamPool) (gatewayv1alpha3.BackendTLSPolicy, bool) {
	if len(i.BackendTLSPolicies) == 0 {
		// Keep the signature simple: callers only care about a policy existing.
		return gatewayv1alpha3.BackendTLSPolicy{}, false
	}
	dials := make(map[string]struct{}, len(upstreams))
	for _, u := range upstreams {
		dials[u.Dial] = struct{}{}
	}
	for _, btp := range i.BackendTLSPolicies {
		if btp.Namespace != namespace {
			continue
		}
		for _, ref := range btp.Spec.TargetRefs {
			if !gateway.IsLocalPolicyTargetService(ref.LocalPolicyTargetReference) {
				continue
			}
			service, found := i.findService(namespace, string(ref.Name))
			if !found {
				continue
			}
			for _, sp := range service.Spec.Ports {
				if _, ok := dials[net.JoinHostPort(service.Spec.ClusterIP, strconv.Itoa(int(sp.Port)))]; ok {
					return btp, true
				}
			}
		}
	}
	return gatewayv1alpha3.BackendTLSPolicy{}, false
}
