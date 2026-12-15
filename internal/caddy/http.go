// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
	caddy "github.com/butlergroup/caddy-gateway/internal/caddyv2"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/headers"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/reverseproxy"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/rewrite"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddytls"
)

func (i *Input) getHTTPServer(s *caddyhttp.Server, l gatewayv1.Listener) (*caddyhttp.Server, error) {
	var hostname string
	if l.Hostname != nil {
		hostname = string(*l.Hostname)
	}

	routes := []caddyhttp.Route{}
	for _, hr := range i.HTTPRoutes {
		if !isRouteForListener(i.Gateway, l, hr.Namespace, hr.Status.RouteStatus) {
			continue
		}

		terminal := false
		matchers := []caddyhttp.Match{}
		handlers := []caddyhttp.Handler{}

		// Match hostnames. A route inherits the listener hostname, so what gets
		// programmed is the intersection between the two (a route with no
		// hostnames on a listener with one must not answer for other hosts, and
		// a wildcard listener narrows a route to the wildcard's namespace).
		// ref; https://gateway-api.sigs.k8s.io/references/spec/#gateway.networking.k8s.io/v1.HTTPRouteSpec
		var listenerHostname *string
		if hostname != "" {
			listenerHostname = &hostname
		}
		hosts := gateway.ComputeHosts(hostnamesToStrings(hr.Spec.Hostnames), listenerHostname)
		if len(hosts) == 0 {
			// The route hostnames do not intersect the listener hostname, so
			// this route is not for this listener.
			continue
		}
		// "*" means "any host", which is what an absent host matcher does.
		if !(len(hosts) == 1 && hosts[0] == "*") {
			matcher := caddyhttp.Match{
				Host: make(caddyhttp.MatchHost, len(hosts)),
			}
			copy(matcher.Host, hosts)
			matchers = append(matchers, matcher)
		}

		// Map rules to handlers
		for _, rule := range hr.Spec.Rules {
			matcher := &caddyhttp.Match{}
			// TODO: should each unique matches register a different matcher?
			for _, m := range rule.Matches {
				if m.Path != nil {
					if err := i.getPathMatcher(matcher, m.Path); err != nil {
						return nil, err
					}
				}
				if m.Headers != nil {
					if err := i.getHeaderMatcher(matcher, m.Headers); err != nil {
						return nil, err
					}
				}
				if m.QueryParams != nil {
					if err := i.getQueryMatcher(matcher, m.QueryParams); err != nil {
						return nil, err
					}
				}
				if m.Method != nil {
					if err := i.getMethodMatcher(matcher, m.Method); err != nil {
						return nil, err
					}
				}
			}

			// Hostname rewrites are applied to the upstream request, not to the
			// matcher: the Gateway API says URLRewrite.Hostname replaces the Host
			// header when forwarding, so it belongs in the reverse_proxy handler
			// built further down rather than in a rewrite in the filter chain.
			var backendHostRewrite string
			ruleHandlers := []caddyhttp.Handler{}

			// A rule that proxies to a streaming backend (h2c gRPC or
			// WebSocket) is never wrapped by the WAF: the Coraza middleware
			// buffers the response, so the 101 of an upgrade never reaches the
			// client and gRPC clients time out waiting for the trailer.
			streaming := i.ruleUsesStreamingBackend(hr, rule)
			for _, f := range rule.Filters {
				var handler caddyhttp.Handler
				switch f.Type {
				case gatewayv1.HTTPRouteFilterRequestHeaderModifier:
					v := f.RequestHeaderModifier
					if v == nil {
						break
					}
					handler = headers.Handler{
						Handler: "headers",
						Request: getHeaderReplacements(v.Add, v.Set, v.Remove),
					}
				case gatewayv1.HTTPRouteFilterResponseHeaderModifier:
					v := f.ResponseHeaderModifier
					if v == nil {
						break
					}
					handler = headers.Handler{
						Handler: "headers",
						Response: &headers.RespHeaderOps{
							HeaderOps: getHeaderReplacements(v.Add, v.Set, v.Remove),
							// Deferred so the ops land when the response is
							// written: without it Caddy mutates w.Header()
							// before reverse_proxy copies the upstream headers,
							// so Remove never removed anything the backend sent.
							Deferred: true,
						},
					}
				case gatewayv1.HTTPRouteFilterRequestRedirect:
					v := f.RequestRedirect
					if v == nil {
						break
					}
					var location strings.Builder
					// Set when the redirect replaces a matched path prefix:
					// the request path has to be stripped before the response
					// is written for {http.request.uri} to be correct.
					var redirectStripPrefix string

					// Get the port, if it is not explicitly set, it will be
					// inferred via the scheme or gateway listener later.
					var port int
					if v.Port != nil {
						port = int(*v.Port)
					}

					var scheme string
					if v.Scheme != nil {
						// TODO: normalize to lower-case to be sure?
						scheme = *v.Scheme

						// If no port is specified, the redirect port MUST be derived using the
						// following rules:
						if port == 0 {
							// If redirect scheme is not-empty, the redirect port MUST be the well-known
							// port associated with the redirect scheme.
							switch scheme {
							case "http":
								// Specifically "http" to port 80
								port = 80
							case "https":
								// and "https" to port 443
								port = 443
							default:
								// If the redirect scheme does not have a well-known port,
								// the listener port of the Gateway SHOULD be used.
								port = int(l.Port)
							}
						}
					} else {
						// Keep the scheme the same (this is a Caddy placeholder).
						// TODO: this can cause issues when deciding if we should
						// add the port to the Location header.
						scheme = "{http.request.scheme}"

						// If redirect scheme is empty *and* no port was asked for,
						// the redirect port MUST be the Gateway Listener port.
						// An explicit `requestRedirect.port` outranks it: it is the
						// whole point of a port redirect.
						if port == 0 {
							port = int(l.Port)
						}
					}

					var hostname string
					if v.Hostname != nil {
						hostname = string(*v.Hostname)
					} else {
						// Keep the hostname the same (this is a Caddy placeholder).
						hostname = "{http.request.host}"
					}

					location.WriteString(scheme)
					location.WriteString("://")
					location.WriteString(hostname)

					// Add the port to the Location header if necessary.
					switch {
					case scheme == "http" && port == 80:
						break
					case scheme == "https" && port == 443:
						break
					default:
						location.WriteByte(':')
						location.WriteString(strconv.Itoa(port))
					}

					if v.Path != nil {
						// TODO: try to re-use logic between URLRewrite and this.
						p := *v.Path
						switch p.Type {
						case gatewayv1.FullPathHTTPPathModifier:
							if p.ReplaceFullPath == nil {
								break
							}
							path := *p.ReplaceFullPath
							if !strings.HasPrefix(path, "/") {
								path = "/" + path
							}
							location.WriteString(path)
						case gatewayv1.PrefixMatchHTTPPathModifier:
							if p.ReplacePrefixMatch == nil {
								break
							}
							// The Location has to carry the path *after* the
							// matched prefix. Caddy placeholders cannot replace a
							// prefix, so the request path is stripped right
							// before the response is written and
							// {http.request.uri} supplies what is left.
							redirectStripPrefix = matchedPathPrefix(matcher)
							replacement := *p.ReplacePrefixMatch
							if replacement != "/" && strings.HasSuffix(replacement, "/") {
								replacement = strings.TrimSuffix(replacement, "/")
							}
							if !strings.HasPrefix(replacement, "/") {
								replacement = "/" + replacement
							}
							if replacement == "/" {
								// Nothing to prepend, the stripped path is the
								// whole Location path.
								location.WriteString("{http.request.uri}")
								break
							}
							location.WriteString(replacement)
							location.WriteString("{http.request.uri}")
						}
					} else {
						// Keep the path the same (this is a Caddy placeholder).
						location.WriteString("{http.request.uri}")
					}

					statusCode := 302
					if v.StatusCode != nil {
						statusCode = *v.StatusCode
					}
					// handler was previously a subroute here
					redirect := &caddyhttp.StaticResponse{
						Headers: http.Header{
							textproto.CanonicalMIMEHeaderKey("Location"): {location.String()},
						},
						StatusCode: caddyhttp.WeakString(strconv.Itoa(statusCode)),
					}
					if redirectStripPrefix != "" && redirectStripPrefix != "/" {
						// Rewrite the path, then answer: the placeholder in the
						// Location is rendered from the stripped request.
						handler = &caddyhttp.Subroute{
							Routes: []caddyhttp.Route{{
								Handlers: []caddyhttp.Handler{
									&rewrite.Rewrite{StripPathPrefix: redirectStripPrefix},
									redirect,
								},
							}},
						}
					} else {
						handler = redirect
					}

					// TODO: this is what caddy does for a `redir` directive,
					// but I'm unsure if this is how we should handle it ourselves.
					terminal = true
				case gatewayv1.HTTPRouteFilterURLRewrite:
					v := f.URLRewrite
					if v == nil {
						break
					}
					// TODO: we are going to need to register two handlers here,
					// one for hostname (if present), and another for the path.
					//
					// The other option is to implement a custom handler in caddy
					// that allows us to specify a single handler to handle both
					// actions.
					rw := &rewrite.Rewrite{}
					if v.Hostname != nil {
						backendHostRewrite = string(*v.Hostname)
					}
					if v.Path != nil {
						p := v.Path
						switch p.Type {
						case gatewayv1.FullPathHTTPPathModifier:
							if p.ReplaceFullPath == nil {
								break
							}
							rw.URI = *p.ReplaceFullPath
						case gatewayv1.PrefixMatchHTTPPathModifier:
							if p.ReplacePrefixMatch == nil {
								break
							}
							replacement := *p.ReplacePrefixMatch
							if !strings.HasPrefix(replacement, "/") {
								replacement = "/" + replacement
							}
							prefix := matchedPathPrefix(matcher)
							// The replacement is prepended to whatever path is
							// left, so a trailing slash in it would produce
							// "//foo": Caddy answers that with a 301 to the
							// cleaned path instead of routing the request, which
							// is not what a rewrite means.
							replacement = strings.TrimSuffix(replacement, "/")
							if prefix == "" || prefix == "/" {
								// Nothing to strip: the replacement is simply
								// prepended to the request path.
								rw.URI = replacement + "{http.request.uri}"
								break
							}
							// Caddy has no "replace prefix" rewrite: strip the
							// matched prefix and prepend the replacement to
							// whatever is left. Two handlers, one chain.
							handler = &caddyhttp.Subroute{
								Routes: []caddyhttp.Route{{
									Handlers: []caddyhttp.Handler{
										&rewrite.Rewrite{StripPathPrefix: prefix},
										&rewrite.Rewrite{URI: replacement + "{http.request.uri}"},
									},
								}},
							}
						}
					}
					if handler == nil {
						handler = rw
					}
				case gatewayv1.HTTPRouteFilterRequestMirror:
					v := f.RequestMirror
					if v == nil {
						break
					}
					bor := v.BackendRef
					if bor.Port == nil {
						break
					}
					// A mirrored BackendRef obeys the same rules as a real
					// one: another namespace needs a ReferenceGrant.
					mirrorNamespace := gateway.NamespaceDerefOr(bor.Namespace, hr.Namespace)
					mirrorRefName := bor.Name
					mirrorName := string(bor.Name)
					if mirrorNamespace != hr.Namespace && !i.grantAllows(
						gatewayv1.ReferenceGrantFrom{
							Group:     gatewayv1.Group(gatewayv1.GroupName),
							Kind:      gatewayv1.Kind("HTTPRoute"),
							Namespace: gatewayv1.Namespace(hr.Namespace),
						},
						gatewayv1.ReferenceGrantTo{
							Group: gatewayv1.Group(""),
							Kind:  gatewayv1.Kind("Service"),
							Name:  &mirrorRefName,
						},
						mirrorNamespace,
					) {
						break
					}
					service, ok := i.findService(mirrorNamespace, mirrorName)
					if !ok || service.Spec.ClusterIP == "" {
						break
					}
					handler = &RequestMirrorHandler{
						Upstream: net.JoinHostPort(
							service.Spec.ClusterIP,
							strconv.Itoa(int(*bor.Port)),
						),
					}
				case gatewayv1.HTTPRouteFilterCORS:
					v := f.CORS
					if v == nil {
						// Nothing to program for this filter; move on to the next
						// one instead of leaving a bare break in a switch.
						continue
					}

					// TODO: implement
				case gatewayv1.HTTPRouteFilterExtensionRef:
					v := f.ExtensionRef
					if v == nil {
						continue
					}
					// Not necessary, this is implementation-specific and unused by us (yet)
				}

				if handler == nil {
					continue
				}
				ruleHandlers = append(ruleHandlers, handler)
			}

			if len(rule.BackendRefs) > 0 {
				// Backends are collected into pools instead of one handler per
				// backend: chaining one reverse_proxy per backendRef makes the
				// first one answer every request, which drops the Gateway API
				// weights on the floor. Backends that need a different
				// transport (BackendTLSPolicy, appProtocol) cannot share an
				// upstream pool, so they get their own.
				pools := map[string]*backendPool{}
				var poolKeys []string
				// Weights only mean something inside one reverse_proxy: Caddy's
				// weighted_round_robin distributes across the upstreams of a
				// single handler. Backends that differ in transport settings or
				// header filters land in different handlers, so a weighted rule
				// spanning them would silently send everything to the first.
				weightedSeen := false

				for _, bf := range rule.BackendRefs {
					bor := bf.BackendObjectReference
					if !gateway.IsService(bor) {
						continue
					}

					// Safeguard against nil-pointer dereference.
					if bor.Port == nil {
						continue
					}
					port := int32(*bor.Port)

					// Get the service.
					//
					// TODO: is there a more efficient way to do this?
					// We currently list all services and forward them to the input,
					// then iterate over them.
					//
					// Should we just use the Kubernetes client instead?
					backendNamespace := gateway.NamespaceDerefOr(bor.Namespace, hr.Namespace)
					backendName := bor.Name
					// A BackendRef in another namespace is only valid with a
					// ReferenceGrant stored in that namespace. The route reconciler
					// reports ResolvedRefs=False, but reporting alone did not stop
					// traffic: the Gateway still programmed the upstream, so any
					// namespace could route to another namespace's Services.
					if backendNamespace != hr.Namespace && !i.grantAllows(
						gatewayv1.ReferenceGrantFrom{
							Group:     gatewayv1.Group(gatewayv1.GroupName),
							Kind:      gatewayv1.Kind("HTTPRoute"),
							Namespace: gatewayv1.Namespace(hr.Namespace),
						},
						gatewayv1.ReferenceGrantTo{
							Group: gatewayv1.Group(""),
							Kind:  gatewayv1.Kind("Service"),
							Name:  &backendName,
						},
						backendNamespace,
					) {
						continue
					}
					var service corev1.Service
					for _, s := range i.Services {
						if s.Namespace != backendNamespace {
							continue
						}
						if s.Name != string(bor.Name) {
							continue
						}
						service = s
						break
					}
					if service.Name == "" {
						// Invalid service reference.
						continue
					}

					// Find a matching port on the backend service.
					// TODO: if no matching port is found do we abort?
					var sp corev1.ServicePort
					for _, p := range service.Spec.Ports {
						if p.Port != port {
							continue
						}
						sp = p
						break
					}

					var bTLSPolicy gatewayv1.BackendTLSPolicy
					for _, btp := range i.BackendTLSPolicies {
						// A policy only applies to Services in its own namespace;
						// matching on the name alone hands a route the policy of
						// an unrelated Service that happens to share the name.
						if btp.Namespace != backendNamespace {
							continue
						}
						match := false
						for _, tf := range btp.Spec.TargetRefs {
							if !gateway.IsLocalPolicyTargetService(tf.LocalPolicyTargetReference) {
								continue
							}
							if string(tf.Name) != service.Name {
								continue
							}
							match = true
							break
						}
						if !match {
							continue
						}
						bTLSPolicy = btp
						break
					}

					transport := &reverseproxy.HTTPTransport{}
					// TODO: should we also detect appProtocol as a fallback?
					// If a pod has a trusted certificate, we just need to tell
					// Caddy to use TLS when connecting to the backend, just like
					// if a BackendTLSPolicy with System trust is used.
					if bTLSPolicy.Name != "" {
						tls := &reverseproxy.TLSConfig{}
						policy := bTLSPolicy.Spec.Validation
						if hostname := string(policy.Hostname); hostname != "" {
							tls.ServerName = hostname
						}
						// Check for any custom CAs to load.
						if len(policy.CACertificateRefs) > 0 {
							// Array of base64-encoded DER-encoded CA certificates.
							var certs []string
							for _, ref := range policy.CACertificateRefs {
								pemCerts, err := i.getCAPool(context.Background(), bTLSPolicy.Namespace, ref)
								if err != nil {
									// TODO: log error and continue?
									return nil, err
								}

								// Support multiple CA certificates from one reference.
								// TODO: should we bother trying to de-dupe the certs array?
								for len(pemCerts) > 0 {
									var block *pem.Block
									block, pemCerts = pem.Decode(pemCerts)
									if block == nil {
										break
									}
									if block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
										continue
									}
									certs = append(certs, base64.StdEncoding.EncodeToString(block.Bytes))
								}
							}
							tls.CA = caddytls.InlineCAPool{
								TrustedCACerts: certs,
							}
						}
						// Caddy will default to using system trust for TLS if
						// we don't override the pool.
						transport.TLS = tls
					} else if sp.AppProtocol != nil {
						// ref; https://gateway-api.sigs.k8s.io/guides/backend-protocol/
						switch *sp.AppProtocol {
						case "kubernetes.io/h2c":
							// Enable support for h2c (HTTP/2 over Cleartext).
							transport.Versions = []string{"h2c"}
						case "kubernetes.io/ws":
							// This is only here as it is formally recognized as a possible value by
							// the Gateway API spec.
							//
							// Caddy automatically proxies WebSockets without any additional
							// configuration, hence why this case is empty.
						}
					}

					// Request header modification on the backendRef applies to
					// this backend only, so it is part of the pool key: one
					// reverse_proxy carries one header handler.
					var requestHeaderOps *headers.HeaderOps
					for _, f := range bf.Filters {
						if f.Type != gatewayv1.HTTPRouteFilterRequestHeaderModifier || f.RequestHeaderModifier == nil {
							continue
						}
						v := f.RequestHeaderModifier
						requestHeaderOps = getHeaderReplacements(v.Add, v.Set, v.Remove)
					}

					key := backendPoolKey(bTLSPolicy.Name, sp.AppProtocol, requestHeaderOps)
					pool, ok := pools[key]
					if !ok {
						pool = &backendPool{transport: transport, requestHeaders: requestHeaderOps}
						pools[key] = pool
						poolKeys = append(poolKeys, key)
					}

					weight := 1
					if bf.Weight != nil {
						weight = int(*bf.Weight)
						pool.weighted = true
						weightedSeen = true
					}

					pool.upstreams = append(pool.upstreams, &reverseproxy.Upstream{
						Dial: net.JoinHostPort(service.Spec.ClusterIP, strconv.Itoa(int(port))),
					})
					pool.weights = append(pool.weights, weight)
				}

				if weightedSeen && len(poolKeys) > 1 {
					return nil, fmt.Errorf(`weights require every backend of the rule to share the same transport and header settings; this rule spans %d backend pools (differing appProtocol, BackendTLSPolicy or backend filters)`, len(poolKeys))
				}

				for _, key := range poolKeys {
					pool := pools[key]
					handler := &reverseproxy.Handler{
						Transport: pool.transport,
						Upstreams: pool.upstreams,
					}
					if err := applyRuleTimeouts(handler, rule); err != nil {
						return nil, err
					}
					applyRuleRetry(handler, rule)
					// The pool's header ops are shared by every handler built
					// from it, so copy before merging the Host rewrite in.
					requestHeaderOps := cloneHeaderOps(pool.requestHeaders)
					if backendHostRewrite != "" {
						// Sent to the upstream as its Host (not the client's),
						// which is what the API means by "replace the Host
						// header value during forwarding".
						if requestHeaderOps == nil {
							requestHeaderOps = &headers.HeaderOps{}
						}
						if requestHeaderOps.Set == nil {
							requestHeaderOps.Set = http.Header{}
						}
						requestHeaderOps.Set.Set("Host", backendHostRewrite)
					}
					if requestHeaderOps != nil {
						// Embedded in reverse_proxy, this type must not carry
						// its "handler" key: Caddy rejects the whole config
						// with `unknown field "handler"`.
						handler.Headers = &headers.Handler{Request: requestHeaderOps}
					}
					if pool.weighted {
						// Caddy's upstream has no weight field: the weights are
						// passed to the weighted_round_robin selection policy,
						// in the same order as the upstream pool.
						//
						// Merged, not replaced: retry settings share this struct.
						if handler.LoadBalancing == nil {
							handler.LoadBalancing = &reverseproxy.LoadBalancing{}
						}
						handler.LoadBalancing.SelectionPolicy = weightedRoundRobinPolicy{
							Policy:  "weighted_round_robin",
							Weights: pool.weights,
						}
					}
					ruleHandlers = append(ruleHandlers, handler)
				}
			}

			// The WAF goes first in the chain so Coraza sees the request before
			// any rewrite, header or proxy handler touches it.
			if i.WAF != nil && !streaming {
				ruleHandlers = append([]caddyhttp.Handler{i.WAF}, ruleHandlers...)
			}

			// A CORS filter needs routes of its own: the preflight answer must
			// not reach the backend, and the response headers only apply to
			// allowed origins. Both cases live in a subroute.
			if cors := newCORSPlan(corsFilter(rule)); cors != nil {
				handlers = append(handlers, &caddyhttp.Subroute{
					Routes: cors.routes(*matcher, ruleHandlers),
				})
			} else if !matcher.IsEmpty() {
				handlers = append(handlers, &caddyhttp.Subroute{
					Routes: []caddyhttp.Route{
						{
							MatcherSets: []caddyhttp.Match{*matcher},
							Handlers:    ruleHandlers,
						},
					},
				})
			} else {
				// TODO: check if this logic is correct.
				handlers = append(handlers, ruleHandlers...)
			}
		}

		// If the route has no handlers and no matchers, ignore it.
		if len(handlers) == 0 && len(matchers) == 0 {
			continue
		}

		// Add the route.
		routes = append(routes, caddyhttp.Route{
			MatcherSets: matchers,
			Handlers:    handlers,
			Terminal:    terminal,
		})
	}

	// gRPC routes ride on the HTTP app, programmed with a path derived from the
	// method match and an h2c upstream.
	grpcRoutes, err := i.getGRPCRoutes(l)
	if err != nil {
		return nil, err
	}
	routes = append(routes, grpcRoutes...)

	if len(grpcRoutes) > 0 && l.TLS == nil {
		// gRPC only exists on HTTP/2. A cleartext listener must therefore
		// offer h2c, otherwise the client cannot even complete the
		// handshake: Caddy serves HTTP/1.1 only by default.
		s.Protocols = []string{"h1", "h2", "h2c"}
	}

	s.Routes = orderRoutesForIsolation(append(s.Routes, routes...))

	// TLS may be set at this point, but the mode will be Terminate.
	//
	// Passthrough requires using a Layer 4 TLS listener with Caddy, so it is
	// handled separately.
	if l.TLS == nil {
		// If no TLS configuration is required, return early.
		return s, nil
	}

	// Build the listener's single connection policy.
	//
	// It has to be one policy, not several: Caddy uses the first policy that
	// matches the ClientHello, and a policy without matchers matches
	// everything, so a separate "options" policy behind an SNI-matched one
	// would never apply, and a separate SNI policy in front of an options
	// policy would shadow the options. The listener hostname narrows the SNI,
	// the options apply on top of it.
	//
	// A listener with TLS but no hostname still needs this policy: without any
	// connection policy Caddy treats the server as plain HTTP and the port
	// serves cleartext.
	policy := &caddytls.ConnectionPolicy{}
	if hostname != "" {
		snis, err := json.Marshal([]string{hostname})
		if err != nil {
			return nil, err
		}
		policy.Matchers = caddy.ModuleMap{
			"sni": snis,
		}
	}
	if err := applyTLSOptions(policy, l.TLS.Options); err != nil {
		return nil, err
	}
	if err := i.applyFrontendValidation(policy, l); err != nil {
		return nil, err
	}
	s.TLSConnPolicies = append(s.TLSConnPolicies, policy)

	for _, ref := range l.TLS.CertificateRefs {
		pair, err := i.getCertKeyPEMPair(context.Background(), ref)
		if err != nil {
			// A certificateRef pointing at a Secret that does not exist yet
			// (the ACME bootstrap case: the solver route is not programmed
			// until the config is pushed, and the Secret only appears after
			// the certificate is issued) used to abort the generation of the
			// entire config. The Caddy instance kept serving the previous
			// config, so no route was updated and nothing on the Gateway
			// reported why. Skip only this certificate and keep the rest of
			// the config programmable; the Secret watch re-reconciles as soon
			// as it is created.
			if apierrors.IsNotFound(err) {
				logger.Error(err, "TLS certificate reference not resolved, skipping it",
					"listener", l.Name, "namespace", i.Gateway.Namespace, "secret", ref.Name)
				continue
			}
			return nil, err
		}
		// Ignore empty certificate pairs.
		if pair.CertificatePEM == "" || pair.KeyPEM == "" {
			continue
		}
		i.loadPems = append(i.loadPems, pair)
	}
	return s, nil
}

// cloneHeaderOps copies header operations so a handler built from a shared pool
// can add to them without changing the pool the other handlers use.
func cloneHeaderOps(ops *headers.HeaderOps) *headers.HeaderOps {
	if ops == nil {
		return nil
	}
	out := &headers.HeaderOps{}
	if len(ops.Add) > 0 {
		out.Add = ops.Add.Clone()
	}
	if len(ops.Set) > 0 {
		out.Set = ops.Set.Clone()
	}
	if len(ops.Delete) > 0 {
		out.Delete = append([]string(nil), ops.Delete...)
	}
	return out
}

func getHeaderReplacements(add, set []gatewayv1.HTTPHeader, remove []string) *headers.HeaderOps {
	// Add and Set are http.Header maps: writing a zero-value struct panics with
	// "assignment to entry in nil map" on the first header, which took the whole
	// Gateway reconciler down and blocked every other route on the gateway.
	ops := &headers.HeaderOps{
		Add:    http.Header{},
		Set:    http.Header{},
		Delete: remove,
	}
	for _, h := range add {
		// HeaderModifier "add" appends, keeping any value already present.
		ops.Add.Add(string(h.Name), h.Value)
	}
	// "set" replaces existing values, but must keep every value declared for the
	// same header name in the route, so group them first.
	setValues := make(map[string][]string, len(set))
	setOrder := make([]string, 0, len(set))
	for _, h := range set {
		name := string(h.Name)
		if _, seen := setValues[name]; !seen {
			setOrder = append(setOrder, name)
		}
		setValues[name] = append(setValues[name], h.Value)
	}
	for _, name := range setOrder {
		ops.Set[name] = setValues[name]
	}
	return ops
}

// applyRuleTimeouts programs rules[].timeouts.backendRequest as the transport's
// response header timeout: it bounds how long the upstream may take to start
// answering, which is what the API means by "wait for a response from a
// backend". rules[].timeouts.request (a total deadline for the whole exchange)
// cannot be programmed and is rejected by routechecks instead.
func applyRuleTimeouts(handler *reverseproxy.Handler, rule gatewayv1.HTTPRouteRule) error {
	if rule.Timeouts == nil || rule.Timeouts.BackendRequest == nil {
		return nil
	}
	d, err := time.ParseDuration(string(*rule.Timeouts.BackendRequest))
	if err != nil {
		return fmt.Errorf("invalid backendRequest timeout %q: %w", *rule.Timeouts.BackendRequest, err)
	}
	if d <= 0 {
		return nil
	}
	transport, ok := handler.Transport.(*reverseproxy.HTTPTransport)
	if !ok || transport == nil {
		return fmt.Errorf("cannot apply backendRequest timeout to transport %T", handler.Transport)
	}
	transport.ResponseHeaderTimeout = caddy.Duration(d)
	return nil
}

// applyRuleRetry programs rules[].retry. Caddy retries on connection errors and
// on request matchers, so the status-code based half of the API is rejected in
// routechecks rather than silently ignored.
func applyRuleRetry(handler *reverseproxy.Handler, rule gatewayv1.HTTPRouteRule) {
	if rule.Retry == nil {
		return
	}
	// Retries and their pacing live on the load balancing struct in Caddy's
	// config, so keep whatever selection policy is already there.
	if handler.LoadBalancing == nil {
		handler.LoadBalancing = &reverseproxy.LoadBalancing{}
	}
	if rule.Retry.Attempts != nil {
		// The API counts attempts, Caddy counts retries after the first try.
		if retries := *rule.Retry.Attempts - 1; retries > 0 {
			handler.LoadBalancing.Retries = retries
		}
	}
	if rule.Retry.Backoff != nil {
		if d, err := time.ParseDuration(string(*rule.Retry.Backoff)); err == nil && d > 0 {
			handler.LoadBalancing.TryInterval = caddy.Duration(d)
		}
	}
	if len(rule.Retry.Codes) > 0 {
		// Caddy has no status-code matcher, but it evaluates a CEL expression
		// against the failed attempt, which is where the response status lives.
		codes := make([]string, 0, len(rule.Retry.Codes))
		for _, code := range rule.Retry.Codes {
			codes = append(codes, strconv.Itoa(int(code)))
		}
		handler.LoadBalancing.RetryMatch = []caddyhttp.Match{{
			Expression: &caddyhttp.MatchExpression{
				Expr: "{http.reverse_proxy.status_code} in [" + strings.Join(codes, ", ") + "]",
			},
		}}
	}
}

// orderRoutesForIsolation moves routes that match on host ahead of routes that
// do not, keeping the relative order inside each group.
//
// Multiple listeners may share a port (Caddy binds one server per address), so
// their routes end up in the same server and the first match wins. A listener
// without a hostname produces a catch-all route; programmed before the routes of
// a listener that does claim a hostname on the same port, it swallows that
// traffic — the GatewayAPI listener isolation guarantee. Host matches are the
// narrow cases, so they go first.
func orderRoutesForIsolation(routes []caddyhttp.Route) []caddyhttp.Route {
	specific := make([]caddyhttp.Route, 0, len(routes))
	rest := make([]caddyhttp.Route, 0, len(routes))
	for _, route := range routes {
		if routeMatchesHost(route) {
			specific = append(specific, route)
			continue
		}
		rest = append(rest, route)
	}
	return append(specific, rest...)
}

// routeMatchesHost reports whether any of the route's matcher sets narrows the
// request by host.
func routeMatchesHost(route caddyhttp.Route) bool {
	for _, set := range route.MatcherSets {
		if len(set.Host) > 0 {
			return true
		}
	}
	return false
}

// ruleUsesStreamingBackend reports whether any backend of the rule declares a
// streaming protocol (WebSocket or cleartext gRPC) through appProtocol. Those
// rules must not be wrapped by the WAF.
func (i *Input) ruleUsesStreamingBackend(hr gatewayv1.HTTPRoute, rule gatewayv1.HTTPRouteRule) bool {
	for _, bf := range rule.BackendRefs {
		if bf.Kind != nil && string(*bf.Kind) != "Service" {
			continue
		}
		namespace := string(gateway.NamespaceDerefOr(bf.Namespace, hr.Namespace))
		for _, svc := range i.Services {
			if svc.Namespace != namespace || svc.Name != string(bf.Name) {
				continue
			}
			for _, port := range svc.Spec.Ports {
				if bf.Port != nil && port.Port != int32(*bf.Port) {
					continue
				}
				if port.AppProtocol == nil {
					continue
				}
				switch *port.AppProtocol {
				case "kubernetes.io/ws", "kubernetes.io/h2c":
					return true
				}
			}
		}
	}
	return false
}
