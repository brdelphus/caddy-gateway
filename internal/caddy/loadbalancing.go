// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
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
}

// backendPoolKey identifies the pool a backend belongs to.
func backendPoolKey(bTLSPolicyName string, appProtocol *string) string {
	protocol := ""
	if appProtocol != nil {
		protocol = string(*appProtocol)
	}
	return bTLSPolicyName + "|" + protocol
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
