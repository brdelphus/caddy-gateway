// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"net/http"
	"sort"
	"strings"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/headers"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddyhttp/reverseproxy"
)

// backendPool groups the backendRefs of one route rule that can share a single
// upstream pool. Backends that need a different transport cannot be mixed:
// one reverse_proxy has one transport, so a BackendTLSPolicy or a different
// appProtocol forces a separate pool.
type backendPool struct {
	transport *reverseproxy.HTTPTransport
	upstreams reverseproxy.UpstreamPool

	// weights are per upstream, in the same order as upstreams.
	weights []int

	// weighted is set as soon as one backendRef carries a weight, which is what
	// makes the pool use weighted round-robin instead of Caddy's default
	// (random) selection.
	weighted bool

	// requestHeaders is the per-backendRef request header modification. It is
	// part of the pool key: one reverse_proxy carries one header handler, so
	// backends that want different headers cannot share an upstream pool.
	requestHeaders *headers.HeaderOps
}

// backendPoolKey identifies the pool a backend belongs to.
func backendPoolKey(bTLSPolicyName string, appProtocol *string, requestHeaders *headers.HeaderOps) string {
	protocol := ""
	if appProtocol != nil {
		protocol = string(*appProtocol)
	}
	return bTLSPolicyName + "|" + protocol + "|" + headerOpsKey(requestHeaders)
}

// headerOpsKey renders header operations as a stable string so two backendRefs
// asking for the same headers land in the same pool, and two asking for
// different ones never do.
func headerOpsKey(ops *headers.HeaderOps) string {
	if ops == nil {
		return ""
	}

	var b strings.Builder
	appendHeaders := func(label string, h http.Header) {
		if len(h) == 0 {
			return
		}
		names := make([]string, 0, len(h))
		for name := range h {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			values := append([]string(nil), h[name]...)
			sort.Strings(values)
			b.WriteString(label)
			b.WriteString(":")
			b.WriteString(strings.ToLower(name))
			b.WriteString("=")
			b.WriteString(strings.Join(values, ","))
			b.WriteString(";")
		}
	}
	appendHeaders("add", ops.Add)
	appendHeaders("set", ops.Set)
	if len(ops.Delete) > 0 {
		names := append([]string(nil), ops.Delete...)
		sort.Strings(names)
		b.WriteString("del=")
		b.WriteString(strings.Join(names, ","))
		b.WriteString(";")
	}
	return b.String()
}

// weightedRoundRobinPolicy is the Caddy module for weighted round-robin
// selection. LoadBalancing.SelectionPolicy is untyped in the config struct, so
// the policy has to be encoded by hand.
type weightedRoundRobinPolicy struct {
	Policy string `json:"policy"`

	// Weights are per upstream, in the same order as the upstream pool. The
	// reverse_proxy upstream has no weight field of its own, so the weights
	// live on the selection policy.
	Weights []int `json:"weights"`
}
