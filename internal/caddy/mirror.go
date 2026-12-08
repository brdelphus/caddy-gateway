// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

// requestMirrorHandlerName is the JSON name of the request_mirror handler
// provided by github.com/brdelphus/caddy-request-mirror.
type requestMirrorHandlerName string

// MarshalJSON renders the handler name in the generated configuration.
func (requestMirrorHandlerName) MarshalJSON() ([]byte, error) {
	return []byte(`"request_mirror"`), nil
}

// RequestMirrorHandler mirrors the request to Upstream and lets the original
// request continue to the reverse_proxy that follows it in the same route.
//
// Caddy has no mirroring handler of its own (caddyserver/caddy#4211), so the
// data plane image carries the caddy-request-mirror module. Ordering matters:
// the mirror handler comes before the reverse_proxy of the pool.
type RequestMirrorHandler struct {
	// Handler is the name of this handler for the JSON config.
	// DO NOT USE this. It exists so the generated config carries
	// "handler": "request_mirror".
	Handler requestMirrorHandlerName `json:"handler"`

	// Upstream is the address the copy is sent to (host:port, plain HTTP).
	Upstream string `json:"upstream,omitempty"`
}

// IAmAHandler marks the type as a Caddy HTTP handler.
func (RequestMirrorHandler) IAmAHandler() {}
